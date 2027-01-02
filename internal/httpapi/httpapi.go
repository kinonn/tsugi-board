// Package httpapi exposes TsugiBoard's REST surface, event long-polling,
// image storage, and embedded docs/web assets. Handlers are thin adapters over
// internal/service; all domain rules live in the service layer.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"tsugi-board/docs"
	"tsugi-board/internal/service"
	"tsugi-board/internal/store"
	"tsugi-board/web"
)

const (
	defaultImageMaxBytes = 10 << 20
	maxJSONBodyBytes     = 1 << 20
	multipartOverhead    = 1 << 20
	defaultEventsWait    = 25
	maxEventsWait        = 60
	eventBatchLimit      = 1000
	restCaller           = "human"
)

// Config configures the HTTP API.
type Config struct {
	DataDir       string
	ImageMaxBytes int64
	MCPHTTP       bool
	// MCPHandler is mounted at /mcp only when MCPHTTP is true and the handler
	// is non-nil. Task 5 supplies it; Task 4 leaves it nil.
	MCPHandler http.Handler
}

// Server is the HTTP API handler.
type Server struct {
	store  *store.Store
	svc    *service.Service
	cfg    Config
	notify *notifier
	mux    *http.ServeMux
}

type notifier struct {
	mu sync.Mutex
	ch chan struct{}
}

func newNotifier() *notifier {
	return &notifier{ch: make(chan struct{})}
}

func (n *notifier) notify() {
	n.mu.Lock()
	close(n.ch)
	n.ch = make(chan struct{})
	n.mu.Unlock()
}

func (n *notifier) wait() <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.ch
}

// New builds the HTTP API over a store and service. svc may be nil, in which
// case service.New(st) is used.
func New(st *store.Store, svc *service.Service, cfg Config) *Server {
	if svc == nil && st != nil {
		svc = service.New(st)
	}
	if cfg.ImageMaxBytes <= 0 {
		cfg.ImageMaxBytes = defaultImageMaxBytes
	}
	if strings.TrimSpace(cfg.DataDir) == "" {
		cfg.DataDir = "./data"
	}
	s := &Server{
		store:  st,
		svc:    svc,
		cfg:    cfg,
		notify: newNotifier(),
		mux:    http.NewServeMux(),
	}
	if st != nil {
		st.SetEventNotifier(s.notify.notify)
	}
	s.routes()
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /api-docs", s.handleDocs)

	s.mux.HandleFunc("GET /api/board", s.handleBoard)

	s.mux.HandleFunc("GET /api/tasks", s.handleExportTasks)
	s.mux.HandleFunc("POST /api/tasks", s.handleCreateTask)
	s.mux.HandleFunc("GET /api/tasks/{ref}", s.handleGetTask)
	s.mux.HandleFunc("PATCH /api/tasks/{ref}", s.handlePatchTask)
	s.mux.HandleFunc("DELETE /api/tasks/{ref}", s.handleDeleteTask)
	s.mux.HandleFunc("POST /api/tasks/{ref}/comments", s.handleAddComment)
	s.mux.HandleFunc("POST /api/tasks/{ref}/images", s.handleUploadImage)
	s.mux.HandleFunc("POST /api/tasks/{ref}/claim", s.handleClaimTask)
	s.mux.HandleFunc("POST /api/tasks/{ref}/release", s.handleReleaseTask)

	s.mux.HandleFunc("GET /api/images/{taskID}/{filename}", s.handleServeImage)

	s.mux.HandleFunc("GET /api/projects", s.handleListProjects)
	s.mux.HandleFunc("POST /api/projects", s.handleCreateProject)
	s.mux.HandleFunc("PUT /api/projects/reorder", s.handleReorderProjects)
	s.mux.HandleFunc("PATCH /api/projects/{slug}", s.handleRenameProject)
	s.mux.HandleFunc("POST /api/projects/{slug}/archive", s.handleArchiveProject)
	s.mux.HandleFunc("POST /api/projects/{slug}/restore", s.handleRestoreProject)

	s.mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	s.mux.HandleFunc("PATCH /api/settings", s.handlePatchSettings)

	s.mux.HandleFunc("GET /api/events", s.handleEvents)

	if s.cfg.MCPHTTP && s.cfg.MCPHandler != nil {
		s.mux.Handle("/mcp", s.cfg.MCPHandler)
	} else if !s.cfg.MCPHTTP {
		s.mux.HandleFunc("/mcp", http.NotFound)
		s.mux.HandleFunc("/mcp/", http.NotFound)
	}

	// Root catch-all serves the embedded web shell and static assets.
	s.mux.Handle("/", http.FileServerFS(web.FS))
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok")
}

func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(docs.OpenAPI)
}

// ---- JSON helpers ----

type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string { return e.msg }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeErr(w http.ResponseWriter, err error) {
	writeError(w, statusForError(err), err.Error())
}

func statusForError(err error) int {
	switch {
	case errors.Is(err, service.ErrValidation),
		errors.Is(err, service.ErrHiddenProperty),
		errors.Is(err, service.ErrCycle):
		return http.StatusBadRequest
	case errors.Is(err, store.ErrNotFound), errors.Is(err, service.ErrNoTask):
		return http.StatusNotFound
	case errors.Is(err, service.ErrClaimed):
		return http.StatusConflict
	default:
		if strings.Contains(strings.ToLower(err.Error()), "constraint") {
			return http.StatusConflict
		}
		return http.StatusInternalServerError
	}
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return &apiError{status: http.StatusRequestEntityTooLarge, msg: "request body too large"}
		}
		return &apiError{status: http.StatusBadRequest, msg: "invalid JSON body: " + err.Error()}
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return &apiError{status: http.StatusRequestEntityTooLarge, msg: "request body too large"}
		}
		return &apiError{status: http.StatusBadRequest, msg: "invalid JSON body: trailing data"}
	}
	return nil
}

func decodeOrWrite(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := decodeJSONBody(w, r, dst); err != nil {
		var ae *apiError
		if errors.As(err, &ae) {
			writeError(w, ae.status, ae.msg)
		} else {
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return false
	}
	return true
}

// ---- Board ----

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	doneAll := q.Get("done") == "all"
	board, err := s.svc.Board(r.Context(), strings.TrimSpace(q.Get("project")), q.Get("q"), doneAll)
	if err != nil {
		writeErr(w, err)
		return
	}
	tasks := make([]service.TaskOut, 0)
	for _, status := range store.ColumnOrder {
		if items, ok := board[status]; ok {
			tasks = append(tasks, items...)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

// ---- Tasks ----

// handleExportTasks serves the explicit export/backup read: every task in all
// statuses, including columns hidden by board toggles. Board and MCP list
// keep their §12.2 hidden-column exclusion rules.
func (s *Server) handleExportTasks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("all") != "true" {
		writeError(w, http.StatusBadRequest,
			"service: validation failed: all=true is required on GET /api/tasks (use /api/board for board views)")
		return
	}
	tasks, err := s.svc.ExportTasks(r.Context(), strings.TrimSpace(q.Get("project")))
	if err != nil {
		writeErr(w, err)
		return
	}
	if tasks == nil {
		tasks = []service.TaskOut{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var in service.CreateInput
	if !decodeOrWrite(w, r, &in) {
		return
	}
	out, err := s.svc.CreateTask(r.Context(), in, restCaller)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

type taskDetailOut struct {
	Task         service.TaskOut         `json:"task"`
	Comments     *[]service.CommentOut   `json:"comments,omitempty"`
	WaitsOn      []string                `json:"waits_on"`
	Blocks       []string                `json:"blocks"`
	StageHistory []service.StageEntryOut `json:"stage_history"`
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	detail, err := s.svc.GetTaskDetail(r.Context(), service.TaskRef(r.PathValue("ref")))
	if err != nil {
		writeErr(w, err)
		return
	}
	out := taskDetailOut{
		Task:         detail.Task,
		WaitsOn:      detail.WaitsOn,
		Blocks:       detail.Blocks,
		StageHistory: detail.StageHistory,
	}
	if out.WaitsOn == nil {
		out.WaitsOn = []string{}
	}
	if out.Blocks == nil {
		out.Blocks = []string{}
	}
	if out.StageHistory == nil {
		out.StageHistory = []service.StageEntryOut{}
	}
	if detail.Comments != nil {
		comments := detail.Comments
		out.Comments = &comments
	}
	writeJSON(w, http.StatusOK, out)
}

type patchTaskRequest struct {
	service.Patch
	Comment  *string `json:"comment,omitempty"`
	Position *int    `json:"position,omitempty"`
}

func patchIsEmpty(p service.Patch) bool {
	return p.Title == nil && p.Description == nil && p.DueDate == nil && p.Status == nil &&
		p.Tags == nil && p.URL == nil && p.Human == nil && p.Priority == nil &&
		p.Project == nil && p.WaitsOn == nil && p.Escalated == nil && p.Archived == nil &&
		p.Blocked == nil
}

func (s *Server) handlePatchTask(w http.ResponseWriter, r *http.Request) {
	var req patchTaskRequest
	if !decodeOrWrite(w, r, &req) {
		return
	}
	ref := service.TaskRef(r.PathValue("ref"))
	if req.Position != nil && *req.Position < 0 {
		writeError(w, http.StatusBadRequest, "service: validation failed: position must be non-negative")
		return
	}
	hasOther := req.Comment != nil || !patchIsEmpty(req.Patch)
	if req.Position != nil && !hasOther {
		out, err := s.svc.Reorder(r.Context(), ref, *req.Position)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	out, err := s.svc.UpdateTask(r.Context(), ref, req.Patch, req.Comment, restCaller)
	if err != nil {
		writeErr(w, err)
		return
	}
	if req.Position != nil {
		out, err = s.svc.Reorder(r.Context(), ref, *req.Position)
		if err != nil {
			writeErr(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type claimTaskRequest struct {
	Agent string `json:"agent,omitempty"`
	Claim string `json:"claim,omitempty"`
	Force bool   `json:"force,omitempty"`
}

func (s *Server) handleClaimTask(w http.ResponseWriter, r *http.Request) {
	var req claimTaskRequest
	if !decodeOrWrite(w, r, &req) {
		return
	}
	caller := strings.TrimSpace(req.Agent)
	if caller == "" {
		caller = "agent"
	}
	task, claim, err := s.svc.ClaimTask(r.Context(), service.TaskRef(r.PathValue("ref")), caller, req.Claim, req.Force)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"task": task, "claim": claim})
}

func (s *Server) handleReleaseTask(w http.ResponseWriter, r *http.Request) {
	var req claimTaskRequest
	if !decodeOrWrite(w, r, &req) {
		return
	}
	caller := strings.TrimSpace(req.Agent)
	if caller == "" {
		caller = "human"
	}
	task, err := s.svc.ReleaseTask(r.Context(), service.TaskRef(r.PathValue("ref")), caller, req.Claim, req.Force)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteTask(r.Context(), service.TaskRef(r.PathValue("ref")), restCaller); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleAddComment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Body string `json:"body"`
	}
	if !decodeOrWrite(w, r, &req) {
		return
	}
	out, err := s.svc.AddComment(r.Context(), service.TaskRef(r.PathValue("ref")), req.Body, restCaller)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// ---- Images ----

func safeBasename(raw string) string {
	raw = strings.ReplaceAll(raw, "\\", "/")
	name := filepath.Base(raw)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || name == "/" {
		return "image"
	}
	name = strings.Map(func(r rune) rune {
		if r == 0 || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		return "image"
	}
	return name
}

func splitExt(name string) (string, string) {
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext), ext
}

func uniqueImagePath(dir, name string) (string, string, error) {
	base, ext := splitExt(name)
	for i := 0; i < 10000; i++ {
		candidate := name
		if i > 0 {
			candidate = fmt.Sprintf("%s-%d%s", base, i, ext)
		}
		full := filepath.Join(dir, candidate)
		f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_ = f.Close()
			// Caller reopens or truncates; return the reserved path.
			return candidate, full, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", "", err
		}
	}
	return "", "", fmt.Errorf("could not allocate unique image filename")
}

func (s *Server) handleUploadImage(w http.ResponseWriter, r *http.Request) {
	detail, _, err := s.svc.GetTask(r.Context(), service.TaskRef(r.PathValue("ref")))
	if err != nil {
		writeErr(w, err)
		return
	}
	taskID := detail.ID
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.ImageMaxBytes+multipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart body: "+err.Error())
		return
	}

	var (
		savedName string
		savedPath string
		found     bool
	)
	for {
		part, perr := mr.NextPart()
		if errors.Is(perr, io.EOF) {
			break
		}
		if perr != nil {
			var mbe *http.MaxBytesError
			if errors.As(perr, &mbe) {
				writeError(w, http.StatusRequestEntityTooLarge, "image upload too large")
			} else {
				writeError(w, http.StatusBadRequest, "invalid multipart body: "+perr.Error())
			}
			return
		}
		if part.FileName() == "" && part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		if found {
			_ = part.Close()
			continue
		}
		found = true
		name := safeBasename(part.FileName())
		dir := filepath.Join(s.cfg.DataDir, "images", strconv.FormatInt(taskID, 10))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			_ = part.Close()
			writeError(w, http.StatusInternalServerError, "could not store image")
			return
		}
		var full string
		name, full, err = uniqueImagePath(dir, name)
		if err != nil {
			_ = part.Close()
			writeError(w, http.StatusInternalServerError, "could not store image")
			return
		}
		f, err := os.OpenFile(full, os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = part.Close()
			writeError(w, http.StatusInternalServerError, "could not store image")
			return
		}
		written, copyErr := io.Copy(f, io.LimitReader(part, s.cfg.ImageMaxBytes+1))
		closeErr := f.Close()
		_ = part.Close()
		if copyErr != nil {
			_ = os.Remove(full)
			var mbe *http.MaxBytesError
			if errors.As(copyErr, &mbe) {
				writeError(w, http.StatusRequestEntityTooLarge, "image upload too large")
			} else {
				writeError(w, http.StatusBadRequest, "could not read image upload")
			}
			return
		}
		if closeErr != nil {
			_ = os.Remove(full)
			writeError(w, http.StatusInternalServerError, "could not store image")
			return
		}
		if written > s.cfg.ImageMaxBytes {
			_ = os.Remove(full)
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("image exceeds %d bytes", s.cfg.ImageMaxBytes))
			return
		}
		savedName = name
		savedPath = full
	}
	if !found {
		writeError(w, http.StatusBadRequest, "image file is required")
		return
	}
	img, err := s.svc.AddImage(r.Context(), service.TaskRef(r.PathValue("ref")), savedName, restCaller)
	if err != nil {
		_ = os.Remove(savedPath)
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":       img.ID,
		"filename": img.Filename,
		"url":      fmt.Sprintf("/api/images/%d/%s", taskID, url.PathEscape(img.Filename)),
	})
}

func (s *Server) handleServeImage(w http.ResponseWriter, r *http.Request) {
	taskID, err := strconv.ParseInt(r.PathValue("taskID"), 10, 64)
	if err != nil || taskID <= 0 {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	name := r.PathValue("filename")
	if name == "" || name == "." || name == ".." ||
		strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) ||
		filepath.Base(name) != name {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	full := filepath.Join(s.cfg.DataDir, "images", strconv.FormatInt(taskID, 10), name)
	f, err := os.Open(full)
	if err != nil {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	head := make([]byte, 512)
	n, _ := f.Read(head)
	ct := http.DetectContentType(head[:n])
	if ct == "application/octet-stream" {
		if byExt := mime.TypeByExtension(filepath.Ext(name)); byExt != "" {
			ct = byExt
		}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read image")
		return
	}
	w.Header().Set("Content-Type", ct)
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// ---- Projects ----

type projectOut struct {
	ID        int64     `json:"id"`
	Slug      string    `json:"slug"`
	Name      string    `json:"name"`
	Archived  bool      `json:"archived"`
	Position  int       `json:"position"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func projectJSON(p store.Project) projectOut {
	return projectOut{
		ID: p.ID, Slug: p.Slug, Name: p.Name, Archived: p.Archived,
		Position: p.Position, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := s.svc.ListProjects(r.Context(), true)
	if err != nil {
		writeErr(w, err)
		return
	}
	out := make([]projectOut, 0, len(projects))
	for _, p := range projects {
		out = append(out, projectJSON(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": out})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decodeOrWrite(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "service: validation failed: name is required")
		return
	}
	p, err := s.svc.CreateProject(r.Context(), name, restCaller)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, projectJSON(p))
}

func (s *Server) handleRenameProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decodeOrWrite(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "service: validation failed: name is required")
		return
	}
	p, err := s.svc.RenameProject(r.Context(), r.PathValue("slug"), name, restCaller)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, projectJSON(p))
}

func (s *Server) handleArchiveProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.svc.ArchiveProject(r.Context(), r.PathValue("slug"), restCaller)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, projectJSON(p))
}

func (s *Server) handleRestoreProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.svc.RestoreProject(r.Context(), r.PathValue("slug"), restCaller)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, projectJSON(p))
}

func (s *Server) handleReorderProjects(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slugs []string `json:"slugs"`
	}
	if !decodeOrWrite(w, r, &req) {
		return
	}
	if req.Slugs == nil {
		writeError(w, http.StatusBadRequest, "service: validation failed: slugs is required")
		return
	}
	if err := s.svc.ReorderProjectsBySlugs(r.Context(), req.Slugs, restCaller); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- Settings ----

type settingsOut struct {
	BacklogEnabled   bool     `json:"backlog_enabled"`
	ClosedEnabled    bool     `json:"closed_enabled"`
	PriorityEnabled  bool     `json:"priority_enabled"`
	HiddenProperties []string `json:"hidden_properties"`
	Theme            string   `json:"theme"`
	Language         string   `json:"language"`
	EventsRetention  int      `json:"events_retention"`
}

func settingsJSON(s store.Settings) settingsOut {
	hidden := append([]string{}, s.HiddenProperties...)
	if hidden == nil {
		hidden = []string{}
	}
	return settingsOut{
		BacklogEnabled:   s.BacklogEnabled,
		ClosedEnabled:    s.ClosedEnabled,
		PriorityEnabled:  s.PriorityEnabled,
		HiddenProperties: hidden,
		Theme:            s.Theme,
		Language:         s.Language,
		EventsRetention:  s.EventsRetention,
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.svc.GetSettings(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settingsJSON(settings))
}

func (s *Server) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	var patch service.SettingsPatch
	if !decodeOrWrite(w, r, &patch) {
		return
	}
	settings, err := s.svc.SetSettings(r.Context(), patch, restCaller)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settingsJSON(settings))
}

// ---- Events ----

type eventOut struct {
	ID          int64           `json:"id"`
	At          time.Time       `json:"at"`
	Kind        store.EventKind `json:"kind"`
	Task        string          `json:"task,omitempty"`
	Project     string          `json:"project,omitempty"`
	From        string          `json:"from,omitempty"`
	To          string          `json:"to,omitempty"`
	Author      string          `json:"author,omitempty"`
	FromProject string          `json:"from_project,omitempty"`
	ToProject   string          `json:"to_project,omitempty"`
}

type eventsOut struct {
	Events []eventOut `json:"events"`
	Last   string     `json:"last"`
	Reset  bool       `json:"reset,omitempty"`
}

func eventFromStore(ev store.Event) eventOut {
	return eventOut{
		ID: ev.Seq, At: ev.At, Kind: ev.Kind, Task: ev.TaskRef,
		Project: ev.ProjectSlug, From: ev.From, To: ev.To, Author: ev.Author,
		FromProject: ev.FromProject, ToProject: ev.ToProject,
	}
}

func parseWait(r *http.Request) (int, error) {
	raw := r.URL.Query().Get("wait")
	if raw == "" {
		return defaultEventsWait, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid wait seconds %q", raw)
	}
	if n > maxEventsWait {
		n = maxEventsWait
	}
	return n, nil
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	sinceRaw := q.Get("since")
	project := strings.TrimSpace(q.Get("project"))
	wait, err := parseWait(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	deadline := time.Now().Add(time.Duration(wait) * time.Second)

	var (
		afterSeq    int64
		initialized bool
	)
	writeEvents := func(events []eventOut, last string, reset bool) {
		if events == nil {
			events = []eventOut{}
		}
		writeJSON(w, http.StatusOK, eventsOut{Events: events, Last: last, Reset: reset})
	}

	for {
		oldest, head, err := s.store.EventBounds(ctx)
		if err != nil {
			writeErr(w, err)
			return
		}
		if !initialized {
			if sinceRaw == "" {
				afterSeq = head
			} else {
				seq, derr := store.DecodeCursor(sinceRaw)
				if derr != nil || seq > head || (oldest > 0 && seq < oldest-1) {
					writeEvents([]eventOut{}, store.EncodeCursor(head), true)
					return
				}
				afterSeq = seq
			}
			initialized = true
		} else {
			if afterSeq > head || (oldest > 0 && afterSeq < oldest-1) {
				writeEvents([]eventOut{}, store.EncodeCursor(head), true)
				return
			}
		}

		// Capture the wake channel before querying so an append committed
		// between the query and the wait cannot be missed.
		wake := s.notify.wait()
		events, err := s.store.ListEventsSince(ctx, afterSeq, project, eventBatchLimit)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			writeErr(w, err)
			return
		}
		if len(events) > 0 {
			out := make([]eventOut, 0, len(events))
			for _, ev := range events {
				out = append(out, eventFromStore(ev))
			}
			lastSeq := events[len(events)-1].Seq
			if len(events) < eventBatchLimit && head > lastSeq {
				lastSeq = head
			}
			writeEvents(out, store.EncodeCursor(lastSeq), false)
			return
		}
		if afterSeq < head {
			// Non-matching events (project filter) advanced the global head;
			// advance our cursor and keep waiting for a matching event.
			afterSeq = head
		}
		if wait == 0 || !time.Now().Before(deadline) {
			writeEvents([]eventOut{}, store.EncodeCursor(head), false)
			return
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			writeEvents([]eventOut{}, store.EncodeCursor(head), false)
			return
		}
		timer := time.NewTimer(remaining)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-wake:
			timer.Stop()
		case <-timer.C:
			// Loop once more to pick up anything appended right at the
			// deadline; the deadline check then returns if still empty.
		}
	}
}
