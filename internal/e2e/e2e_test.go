package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tsugi-board/internal/cli"
	"tsugi-board/internal/httpapi"
	"tsugi-board/internal/mcpserver"
	"tsugi-board/internal/service"
	"tsugi-board/internal/store"
)

type e2eEnv struct {
	t        *testing.T
	server   *httptest.Server
	store    *store.Store
	svc      *service.Service
	dataDir  string
	mcp      *mcp.ClientSession
	clientID string
}

func newE2EEnv(t *testing.T) *e2eEnv {
	t.Helper()
	dataDir := t.TempDir()
	st, err := store.Open(filepath.Join(dataDir, "tsugi.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(st)
	api := httpapi.New(st, svc, httpapi.Config{
		DataDir:       dataDir,
		ImageMaxBytes: 10 << 20,
		MCPHTTP:       true,
		MCPHandler:    mcpserver.New(svc),
	})
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)

	clientName := "e2e-agent"
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: clientName, Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatalf("MCP connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return &e2eEnv{
		t: t, server: srv, store: st, svc: svc, dataDir: dataDir,
		mcp: session, clientID: clientName,
	}
}

// ---- HTTP helpers ----

func (e *e2eEnv) request(method, path string, body any) (int, []byte) {
	e.t.Helper()
	var reader io.Reader
	switch v := body.(type) {
	case nil:
	case []byte:
		reader = bytes.NewReader(v)
	case string:
		reader = strings.NewReader(v)
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			e.t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatalf("new request %s %s: %v", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("read %s %s response: %v", method, path, err)
	}
	return resp.StatusCode, raw
}

func (e *e2eEnv) doJSON(method, path string, body any, wantStatus int, out any) []byte {
	e.t.Helper()
	status, raw := e.request(method, path, body)
	if status != wantStatus {
		e.t.Fatalf("%s %s = %d, want %d; body=%s", method, path, status, wantStatus, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			e.t.Fatalf("decode %s %s: %v; body=%s", method, path, err, raw)
		}
	}
	return raw
}

type projectOut struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
	Position int    `json:"position"`
}

func (e *e2eEnv) createProject(name string) projectOut {
	e.t.Helper()
	var p projectOut
	e.doJSON(http.MethodPost, "/api/projects", map[string]any{"name": name}, http.StatusCreated, &p)
	return p
}

func (e *e2eEnv) listProjects() []projectOut {
	e.t.Helper()
	var out struct {
		Projects []projectOut `json:"projects"`
	}
	e.doJSON(http.MethodGet, "/api/projects", nil, http.StatusOK, &out)
	return out.Projects
}

func (e *e2eEnv) createTask(body map[string]any) service.TaskOut {
	e.t.Helper()
	var task service.TaskOut
	e.doJSON(http.MethodPost, "/api/tasks", body, http.StatusCreated, &task)
	return task
}

func (e *e2eEnv) patchTask(ref string, body map[string]any) service.TaskOut {
	e.t.Helper()
	var task service.TaskOut
	e.doJSON(http.MethodPatch, "/api/tasks/"+url.PathEscape(ref), body, http.StatusOK, &task)
	return task
}

type taskDetail struct {
	Task     service.TaskOut      `json:"task"`
	Comments []service.CommentOut `json:"comments"`
	WaitsOn  []string             `json:"waits_on"`
	Blocks   []string             `json:"blocks"`
}

func (e *e2eEnv) getTask(ref string) taskDetail {
	e.t.Helper()
	var d taskDetail
	e.doJSON(http.MethodGet, "/api/tasks/"+url.PathEscape(ref), nil, http.StatusOK, &d)
	return d
}

func (e *e2eEnv) patchSettings(patch map[string]any) map[string]any {
	e.t.Helper()
	var out map[string]any
	e.doJSON(http.MethodPatch, "/api/settings", patch, http.StatusOK, &out)
	return out
}

func (e *e2eEnv) board(query url.Values) []service.TaskOut {
	e.t.Helper()
	path := "/api/board"
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	var out struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	e.doJSON(http.MethodGet, path, nil, http.StatusOK, &out)
	return out.Tasks
}

func (e *e2eEnv) boardQuery(project, q string) []service.TaskOut {
	e.t.Helper()
	vals := url.Values{}
	if project != "" {
		vals.Set("project", project)
	}
	if q != "" {
		vals.Set("q", q)
	}
	return e.board(vals)
}

type eventsResponse struct {
	Events []eventOut `json:"events"`
	Last   string     `json:"last"`
	Reset  bool       `json:"reset"`
}

type eventOut struct {
	ID          int64  `json:"id"`
	At          string `json:"at"`
	Kind        string `json:"kind"`
	Task        string `json:"task"`
	Project     string `json:"project"`
	From        string `json:"from"`
	To          string `json:"to"`
	Author      string `json:"author"`
	FromProject string `json:"from_project"`
	ToProject   string `json:"to_project"`
}

func (e *e2eEnv) events(since string, wait int, project string) eventsResponse {
	e.t.Helper()
	vals := url.Values{}
	vals.Set("wait", strconv.Itoa(wait))
	if since != "" {
		vals.Set("since", since)
	}
	if project != "" {
		vals.Set("project", project)
	}
	var out eventsResponse
	e.doJSON(http.MethodGet, "/api/events?"+vals.Encode(), nil, http.StatusOK, &out)
	return out
}

type pollResult struct {
	resp eventsResponse
	dur  time.Duration
	err  error
}

func (e *e2eEnv) pollAsync(since string, wait int, project string) <-chan pollResult {
	ch := make(chan pollResult, 1)
	start := time.Now()
	go func() {
		vals := url.Values{}
		vals.Set("since", since)
		vals.Set("wait", strconv.Itoa(wait))
		if project != "" {
			vals.Set("project", project)
		}
		resp, err := http.Get(e.server.URL + "/api/events?" + vals.Encode())
		if err != nil {
			ch <- pollResult{err: err}
			return
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			ch <- pollResult{err: err}
			return
		}
		if resp.StatusCode != http.StatusOK {
			ch <- pollResult{err: fmt.Errorf("events status %d: %s", resp.StatusCode, raw)}
			return
		}
		var out eventsResponse
		if err := json.Unmarshal(raw, &out); err != nil {
			ch <- pollResult{err: err}
			return
		}
		ch <- pollResult{resp: out, dur: time.Since(start)}
	}()
	return ch
}

func (e *e2eEnv) uploadImage(ref, filename string, content []byte) (int, []byte) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		e.t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		e.t.Fatalf("write multipart: %v", err)
	}
	if err := mw.Close(); err != nil {
		e.t.Fatalf("close multipart: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost,
		e.server.URL+"/api/tasks/"+url.PathEscape(ref)+"/images", &buf)
	if err != nil {
		e.t.Fatalf("new upload request: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("upload image: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// ---- MCP helpers ----

func (e *e2eEnv) tool(name string, args map[string]any) (*mcp.CallToolResult, string) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if args == nil {
		args = map[string]any{}
	}
	res, err := e.mcp.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		e.t.Fatalf("MCP CallTool(%s): %v", name, err)
	}
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return res, strings.Join(parts, "\n")
}

func (e *e2eEnv) callOK(name string, args map[string]any, out any) string {
	e.t.Helper()
	res, text := e.tool(name, args)
	if res.IsError {
		e.t.Fatalf("MCP %s returned isError: %s", name, text)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(text), out); err != nil {
			e.t.Fatalf("MCP %s result %q is not JSON: %v", name, text, err)
		}
	}
	return text
}

func (e *e2eEnv) callErr(name string, args map[string]any) string {
	e.t.Helper()
	res, text := e.tool(name, args)
	if !res.IsError {
		e.t.Fatalf("MCP %s succeeded, want isError; content=%s", name, text)
	}
	return text
}

// ---- assertion helpers ----

func taskRefs(tasks []service.TaskOut) []string {
	out := make([]string, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, t.Ref)
	}
	return out
}

func assertRefs(t *testing.T, label string, got []string, want ...string) {
	t.Helper()
	g := append([]string{}, got...)
	w := append([]string{}, want...)
	sort.Strings(g)
	sort.Strings(w)
	if strings.Join(g, ",") != strings.Join(w, ",") {
		t.Fatalf("%s: refs = %v, want %v", label, g, w)
	}
}

func assertBoardRefs(t *testing.T, env *e2eEnv, label, project, q string, want ...string) {
	t.Helper()
	assertRefs(t, label, taskRefs(env.boardQuery(project, q)), want...)
}

func containsRef(tasks []service.TaskOut, ref string) bool {
	for _, t := range tasks {
		if t.Ref == ref {
			return true
		}
	}
	return false
}

func containsProject(projects []projectOut, slug string) (projectOut, bool) {
	for _, p := range projects {
		if p.Slug == slug {
			return p, true
		}
	}
	return projectOut{}, false
}

func envLookup(values map[string]string) func(string) string {
	return func(k string) string { return values[k] }
}

// ---- §11 criterion 2: Human flow via REST ----

func TestSpec11HumanFlow(t *testing.T) {
	env := newE2EEnv(t)

	// Full mux sanity: health, docs, and embedded web shell are all served.
	if status, raw := env.request(http.MethodGet, "/healthz", nil); status != http.StatusOK || strings.TrimSpace(string(raw)) != "ok" {
		t.Fatalf("/healthz = %d %q, want 200 ok", status, raw)
	}
	if status, raw := env.request(http.MethodGet, "/api-docs", nil); status != http.StatusOK || !strings.Contains(string(raw), "/api/tasks") {
		t.Fatalf("/api-docs = %d, missing /api/tasks", status)
	}
	if status, raw := env.request(http.MethodGet, "/", nil); status != http.StatusOK || !strings.Contains(string(raw), "TsugiBoard") {
		t.Fatalf("GET / = %d, missing TsugiBoard shell", status)
	}

	// Enable optional columns so backlog/closed moves and filters are legal.
	settings := env.patchSettings(map[string]any{"backlog_enabled": true, "closed_enabled": true})
	if settings["backlog_enabled"] != true || settings["closed_enabled"] != true {
		t.Fatalf("settings after enable = %v", settings)
	}

	p := env.createProject("Human Flow")
	if p.Slug != "human-flow" {
		t.Fatalf("project slug = %q, want human-flow", p.Slug)
	}

	blocker := env.createTask(map[string]any{
		"project": "human-flow", "title": "Blocker task",
		"description": "root description", "tags": []string{"backend", "urgent"},
		"priority": "P1", "url": "https://example.test/blocker", "status": "todo", "position": 1,
	})
	waiting := env.createTask(map[string]any{
		"project": "human-flow", "title": "Waiting task",
		"description": "waits on blocker", "tags": []string{"frontend"},
		"priority": "P2", "status": "todo", "position": 2,
		"waits_on": []string{blocker.Ref},
	})
	human := env.createTask(map[string]any{
		"project": "human-flow", "title": "Human only",
		"tags": []string{"urgent"}, "priority": "P0", "status": "todo",
		"human": true, "position": 3,
	})
	movable := env.createTask(map[string]any{
		"project": "human-flow", "title": "Movable card",
		"description": "will move", "tags": []string{"ops", "needs review"},
		"priority": "P3", "url": "https://example.test/move", "status": "todo", "position": 4,
	})
	bare := env.createTask(map[string]any{
		"project": "human-flow", "title": "Bare task",
		"status": "todo", "position": 5,
	})

	if blocker.Priority == nil || *blocker.Priority != "P1" {
		t.Fatalf("blocker priority = %v, want P1", blocker.Priority)
	}
	if len(waiting.WaitsOn) != 1 || waiting.WaitsOn[0] != blocker.Ref {
		t.Fatalf("waiting task waits_on = %v, want [%s]", waiting.WaitsOn, blocker.Ref)
	}
	if !human.Human {
		t.Fatalf("human flag not set: %+v", human)
	}

	// Filters: tag, status, project, title, description, url, id, is, priority, has/no.
	assertBoardRefs(t, env, "tag:backend", "", "tag:backend", blocker.Ref)
	assertBoardRefs(t, env, `tag:"needs review"`, "", `tag:"needs review"`, movable.Ref)
	assertBoardRefs(t, env, "status:todo", "", "status:todo",
		blocker.Ref, waiting.Ref, human.Ref, movable.Ref, bare.Ref)
	assertBoardRefs(t, env, "project:human-flow", "", "project:human-flow",
		blocker.Ref, waiting.Ref, human.Ref, movable.Ref, bare.Ref)
	assertBoardRefs(t, env, "title:Movable", "", "title:movable", movable.Ref)
	assertBoardRefs(t, env, "description:root", "", "description:root", blocker.Ref)
	assertBoardRefs(t, env, "url:blocker", "", "url:blocker", blocker.Ref)
	assertBoardRefs(t, env, "id:public-ref", "", "id:"+movable.Ref, movable.Ref)
	assertBoardRefs(t, env, "is:human", "", "is:human", human.Ref)
	assertBoardRefs(t, env, "is:waiting", "", "is:waiting", waiting.Ref)
	assertBoardRefs(t, env, "priority:<=P1", "", "priority:<=P1", blocker.Ref, human.Ref)
	assertBoardRefs(t, env, "priority:P2", "", "priority:P2", waiting.Ref, bare.Ref)
	assertBoardRefs(t, env, "priority:P2..P3", "", "priority:P2..P3",
		waiting.Ref, movable.Ref, bare.Ref)
	assertBoardRefs(t, env, "has:priority", "", "has:priority",
		blocker.Ref, waiting.Ref, human.Ref, movable.Ref)
	assertBoardRefs(t, env, "no:priority", "", "no:priority", bare.Ref)
	assertBoardRefs(t, env, "has:tags", "", "has:tags",
		blocker.Ref, waiting.Ref, human.Ref, movable.Ref)
	assertBoardRefs(t, env, "no:tags", "", "no:tags", bare.Ref)
	assertBoardRefs(t, env, "has:url", "", "has:url", blocker.Ref, movable.Ref)
	assertBoardRefs(t, env, "no:url", "", "no:url", waiting.Ref, human.Ref, bare.Ref)
	assertBoardRefs(t, env, "has:description", "", "has:description",
		blocker.Ref, waiting.Ref, movable.Ref)
	assertBoardRefs(t, env, "no:description", "", "no:description", human.Ref, bare.Ref)

	today := time.Now().Format("2006-01-02")
	assertBoardRefs(t, env, "created:<=today", "", "created:<="+today,
		blocker.Ref, waiting.Ref, human.Ref, movable.Ref, bare.Ref)
	assertBoardRefs(t, env, "created:>today", "", "created:>"+today)

	// Comment via REST and comment-count/comment-text filters.
	var c1 service.CommentOut
	env.doJSON(http.MethodPost, "/api/tasks/"+url.PathEscape(blocker.Ref)+"/comments",
		map[string]any{"body": "First human comment"}, http.StatusCreated, &c1)
	if c1.Author != "human" || c1.Body != "First human comment" {
		t.Fatalf("comment = %+v", c1)
	}
	env.doJSON(http.MethodPost, "/api/tasks/"+url.PathEscape(movable.Ref)+"/comments",
		map[string]any{"body": "Second comment one"}, http.StatusCreated, nil)
	env.doJSON(http.MethodPost, "/api/tasks/"+url.PathEscape(movable.Ref)+"/comments",
		map[string]any{"body": "Second comment two"}, http.StatusCreated, nil)

	assertBoardRefs(t, env, "comment:first", "", "comment:first", blocker.Ref)
	assertBoardRefs(t, env, "comments:1", "", "comments:1", blocker.Ref)
	assertBoardRefs(t, env, "comments:2", "", "comments:2", movable.Ref)
	assertBoardRefs(t, env, "comments:>=2", "", "comments:>=2", movable.Ref)
	assertBoardRefs(t, env, "comments:0", "", "comments:0",
		waiting.Ref, human.Ref, bare.Ref)
	assertBoardRefs(t, env, "has:comments", "", "has:comments", blocker.Ref, movable.Ref)
	assertBoardRefs(t, env, "no:comments", "", "no:comments",
		waiting.Ref, human.Ref, bare.Ref)

	// Image upload + fetch round-trip; image existence/count filters.
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR" + strings.Repeat("i", 48))
	status, raw := env.uploadImage(movable.Ref, "screenshot.png", png)
	if status != http.StatusCreated {
		t.Fatalf("image upload = %d %s, want 201", status, raw)
	}
	var uploaded struct {
		ID       int64  `json:"id"`
		Filename string `json:"filename"`
		URL      string `json:"url"`
	}
	if err := json.Unmarshal(raw, &uploaded); err != nil {
		t.Fatalf("decode upload: %v body=%s", err, raw)
	}
	if uploaded.ID == 0 || uploaded.Filename == "" || !strings.HasPrefix(uploaded.URL, "/api/images/") {
		t.Fatalf("uploaded = %+v", uploaded)
	}
	resp, err := http.Get(env.server.URL + uploaded.URL)
	if err != nil {
		t.Fatalf("GET image: %v", err)
	}
	gotImg, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET image = %d, want 200", resp.StatusCode)
	}
	if !bytes.Equal(gotImg, png) {
		t.Fatalf("served image bytes differ: got %d want %d", len(gotImg), len(png))
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/png") {
		t.Fatalf("image content-type = %q, want image/png", ct)
	}
	if d := env.getTask(movable.Ref); d.Task.Images != 1 {
		t.Fatalf("task images count = %d, want 1", d.Task.Images)
	}
	assertBoardRefs(t, env, "images:1", "", "images:1", movable.Ref)
	assertBoardRefs(t, env, "has:images", "", "has:images", movable.Ref)
	assertBoardRefs(t, env, "no:images", "", "no:images",
		blocker.Ref, waiting.Ref, human.Ref, bare.Ref)

	// Move a task across every column including backlog and closed via PATCH.
	for _, step := range []string{"backlog", "doing", "review", "done", "closed"} {
		moved := env.patchTask(bare.Ref, map[string]any{"status": step})
		if string(moved.Status) != step {
			t.Fatalf("PATCH status=%s -> %q", step, moved.Status)
		}
		if d := env.getTask(bare.Ref); string(d.Task.Status) != step {
			t.Fatalf("after move to %s GET status = %q", step, d.Task.Status)
		}
	}
	assertBoardRefs(t, env, "status:closed", "", "status:closed", bare.Ref)
	assertBoardRefs(t, env, "status:todo", "", "status:todo",
		blocker.Ref, waiting.Ref, human.Ref, movable.Ref)
	assertBoardRefs(t, env, "status:all", "", "status:all",
		blocker.Ref, waiting.Ref, human.Ref, movable.Ref, bare.Ref)

	// Archive/restore + GET /api/projects and MCP list_projects exclusion rule.
	empty := env.createProject("Archived Empty")
	env.doJSON(http.MethodPost, "/api/projects/"+empty.Slug+"/archive", nil, http.StatusOK, nil)
	var archivedHuman projectOut
	env.doJSON(http.MethodPost, "/api/projects/human-flow/archive", nil, http.StatusOK, &archivedHuman)
	if !archivedHuman.Archived {
		t.Fatalf("archived human-flow = %+v", archivedHuman)
	}
	projects := env.listProjects()
	if got, ok := containsProject(projects, "human-flow"); !ok || !got.Archived {
		t.Fatalf("GET /api/projects missing archived human-flow: %+v", projects)
	}
	if got, ok := containsProject(projects, "archived-empty"); !ok || !got.Archived {
		t.Fatalf("GET /api/projects missing archived-empty: %+v", projects)
	}

	type mcpProjects struct {
		Projects []struct {
			Slug      string `json:"slug"`
			Name      string `json:"name"`
			Archived  bool   `json:"archived"`
			OpenCount int    `json:"open_count"`
		} `json:"projects"`
	}
	var listed mcpProjects
	env.callOK("list_projects", nil, &listed)
	seen := map[string]struct {
		archived bool
		open     int
	}{}
	for _, mp := range listed.Projects {
		seen[mp.Slug] = struct {
			archived bool
			open     int
		}{mp.Archived, mp.OpenCount}
	}
	if _, present := seen["archived-empty"]; present {
		t.Fatalf("MCP list_projects included archived project with no open tasks: %+v", listed.Projects)
	}
	humanEntry, present := seen["human-flow"]
	if !present || !humanEntry.archived || humanEntry.open != 4 {
		t.Fatalf("MCP list_projects human-flow = %+v present=%v, want archived=true open_count=4", humanEntry, present)
	}

	var restored projectOut
	env.doJSON(http.MethodPost, "/api/projects/human-flow/restore", nil, http.StatusOK, &restored)
	if restored.Archived {
		t.Fatalf("restored human-flow = %+v", restored)
	}
	projects = env.listProjects()
	if got, ok := containsProject(projects, "human-flow"); !ok || got.Archived {
		t.Fatalf("GET /api/projects human-flow after restore = %+v ok=%v", got, ok)
	}
	listed.Projects = nil
	env.callOK("list_projects", nil, &listed)
	for _, mp := range listed.Projects {
		if mp.Slug == "human-flow" && mp.Archived {
			t.Fatalf("MCP list_projects still archived after restore: %+v", mp)
		}
	}
}

// ---- §11 criterion 3: Agent flow via real MCP client ----

func TestSpec11AgentMCPFlow(t *testing.T) {
	env := newE2EEnv(t)

	// Exhaustive eight-tool surface.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	toolsRes, err := env.mcp.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("MCP ListTools: %v", err)
	}
	gotTools := make([]string, 0, len(toolsRes.Tools))
	for _, tool := range toolsRes.Tools {
		gotTools = append(gotTools, tool.Name)
	}
	sort.Strings(gotTools)
	wantTools := []string{"add_task", "claim_task", "get_task", "list_projects", "list_tasks", "next_task", "release_task", "update_task"}
	if strings.Join(gotTools, ",") != strings.Join(wantTools, ",") {
		t.Fatalf("MCP tools = %v, want exactly %v", gotTools, wantTools)
	}

	env.patchSettings(map[string]any{"backlog_enabled": true, "closed_enabled": true})
	p := env.createProject("Agent Flow")
	if p.Slug != "agent-flow" {
		t.Fatalf("project slug = %q", p.Slug)
	}

	add := func(args map[string]any) service.TaskOut {
		t.Helper()
		var task service.TaskOut
		env.callOK("add_task", args, &task)
		return task
	}

	// Higher-priority fixtures that next_task must skip.
	blocker := add(map[string]any{
		"project": "agent-flow", "title": "Doing blocker",
		"status": "doing", "priority": "P0",
	})
	humanFx := add(map[string]any{
		"project": "agent-flow", "title": "Human fixture",
		"status": "todo", "priority": "P0", "human": true,
	})
	waitingFx := add(map[string]any{
		"project": "agent-flow", "title": "Waiting fixture",
		"status": "todo", "priority": "P0", "waits_on": []string{blocker.Ref},
	})
	closedFx := add(map[string]any{
		"project": "agent-flow", "title": "Closed fixture",
		"status": "closed", "priority": "P0",
	})
	backlogFx := add(map[string]any{
		"project": "agent-flow", "title": "Backlog fixture",
		"status": "backlog", "priority": "P0",
	})
	doneFx := add(map[string]any{
		"project": "agent-flow", "title": "Done fixture",
		"status": "done", "priority": "P0",
	})
	// The one eligible task: lower priority than all skipped fixtures.
	candidate := add(map[string]any{
		"project": "agent-flow", "title": "Eligible agent task",
		"description": "handoff candidate", "status": "todo",
		"priority": "P1", "tags": []string{"agent-task"},
	})
	if candidate.Ref == "" || candidate.Status != store.StatusTodo {
		t.Fatalf("add_task result = %+v", candidate)
	}
	if candidate.Priority == nil || *candidate.Priority != "P1" || len(candidate.Tags) != 1 {
		t.Fatalf("add_task detail = %+v", candidate)
	}

	var next struct {
		Task  *service.TaskOut `json:"task"`
		Claim string           `json:"claim"`
	}
	env.callOK("next_task", map[string]any{"project": "agent-flow"}, &next)
	if next.Task == nil {
		t.Fatal("next_task returned null, want eligible candidate")
	}
	if next.Claim == "" || !next.Task.Claimed {
		t.Fatalf("next_task claim missing: task=%+v claim=%q", next.Task, next.Claim)
	}
	if next.Task.Ref != candidate.Ref {
		t.Fatalf("next_task claimed %q, want %q", next.Task.Ref, candidate.Ref)
	}
	if next.Task.Status != store.StatusDoing {
		t.Fatalf("next_task status = %q, want doing", next.Task.Status)
	}
	if next.Task.TakenBy != env.clientID {
		t.Fatalf("next_task taken_by = %q, want clientInfo name %q", next.Task.TakenBy, env.clientID)
	}

	// Skipped fixtures remain untouched.
	for _, fx := range []struct {
		ref    string
		status store.TaskStatus
	}{
		{humanFx.Ref, store.StatusTodo},
		{waitingFx.Ref, store.StatusTodo},
		{closedFx.Ref, store.StatusClosed},
		{backlogFx.Ref, store.StatusBacklog},
		{doneFx.Ref, store.StatusDone},
	} {
		var detail struct {
			Task service.TaskOut `json:"task"`
		}
		env.callOK("get_task", map[string]any{"ref": fx.ref}, &detail)
		if detail.Task.Status != fx.status {
			t.Errorf("fixture %s status = %q, want %q", fx.ref, detail.Task.Status, fx.status)
		}
		if detail.Task.TakenBy != "" {
			t.Errorf("fixture %s taken_by = %q, want empty", fx.ref, detail.Task.TakenBy)
		}
	}

	// Atomic handoff: review + escalated + comment signed by clientInfo.
	handoffComment := "Completed: candidate work\nRemaining: none\nVerified: e2e\nNext step: human review"
	var updated service.TaskOut
	env.callOK("update_task", map[string]any{
		"ref":       candidate.Ref,
		"status":    "review",
		"escalated": true,
		"comment":   handoffComment,
		"claim":     next.Claim,
	}, &updated)
	if updated.Status != store.StatusReview || !updated.Escalated {
		t.Fatalf("handoff task = %+v, want review+escalated", updated)
	}
	if updated.TakenBy != "" {
		t.Fatalf("taken_by after leaving doing = %q, want empty", updated.TakenBy)
	}

	var detail struct {
		Task     service.TaskOut      `json:"task"`
		Comments []service.CommentOut `json:"comments"`
		WaitsOn  []string             `json:"waits_on"`
		Blocks   []string             `json:"blocks"`
	}
	env.callOK("get_task", map[string]any{"ref": candidate.Ref}, &detail)
	if detail.Task.Status != store.StatusReview || !detail.Task.Escalated {
		t.Fatalf("get_task after handoff = %+v", detail.Task)
	}
	if len(detail.Comments) != 1 {
		t.Fatalf("comments after handoff = %+v, want 1", detail.Comments)
	}
	if detail.Comments[0].Author != env.clientID || detail.Comments[0].Body != handoffComment {
		t.Fatalf("handoff comment = %+v, want author %q", detail.Comments[0], env.clientID)
	}

	// Refused oversize and empty-comment updates save nothing (task + events).
	before := env.getTask(candidate.Ref)
	beforeCursor := env.events("", 0, "").Last

	msg := env.callErr("update_task", map[string]any{
		"ref": candidate.Ref, "status": "todo", "escalated": false,
		"comment": strings.Repeat("x", 16385),
	})
	if !strings.Contains(msg, "comment exceeds") {
		t.Fatalf("oversize comment error = %q, want 16384-byte limit message", msg)
	}
	msg = env.callErr("update_task", map[string]any{
		"ref": candidate.Ref, "status": "todo", "comment": "",
	})
	if !strings.Contains(msg, "empty comment") {
		t.Fatalf("empty comment error = %q, want empty comment message", msg)
	}

	after := env.getTask(candidate.Ref)
	if after.Task.Status != before.Task.Status ||
		after.Task.Escalated != before.Task.Escalated ||
		after.Task.Title != before.Task.Title ||
		!after.Task.UpdatedAt.Equal(before.Task.UpdatedAt) {
		t.Fatalf("refused updates mutated task: before=%+v after=%+v", before.Task, after.Task)
	}
	if len(after.Comments) != len(before.Comments) {
		t.Fatalf("refused updates changed comments: before=%d after=%d",
			len(before.Comments), len(after.Comments))
	}
	eventsAfter := env.events(beforeCursor, 0, "")
	if len(eventsAfter.Events) != 0 {
		t.Fatalf("refused updates appended events: %+v", eventsAfter.Events)
	}
	if eventsAfter.Last != beforeCursor {
		t.Fatalf("events cursor moved after refused updates: %q -> %q",
			beforeCursor, eventsAfter.Last)
	}
}

// ---- §11 criterion 4 (events): long-poll, reset, cross-project, settings ----

func TestSpec11EventsLongPoll(t *testing.T) {
	env := newE2EEnv(t)
	env.createProject("Event Old")
	env.createProject("Event New")
	task := env.createTask(map[string]any{
		"project": "event-old", "title": "Move me", "status": "todo",
	})

	// Long-poll delivers task.moved (from/to) within ~1s of a PATCH drag.
	cursor := env.events("", 0, "").Last
	if cursor == "" {
		t.Fatal("initial event cursor empty")
	}
	poll := env.pollAsync(cursor, 5, "event-old")
	time.Sleep(50 * time.Millisecond)
	moved := env.patchTask(task.Ref, map[string]any{"status": "doing"})
	if moved.Status != store.StatusDoing {
		t.Fatalf("PATCH move status = %q", moved.Status)
	}
	var res pollResult
	select {
	case res = <-poll:
	case <-time.After(6 * time.Second):
		t.Fatal("long-poll did not return within 6s")
	}
	if res.err != nil {
		t.Fatalf("long-poll error: %v", res.err)
	}
	if res.dur > time.Second {
		t.Fatalf("long-poll returned after %v, want <=1s after move", res.dur)
	}
	if res.resp.Reset {
		t.Fatalf("long-poll unexpected reset: %+v", res.resp)
	}
	if len(res.resp.Events) != 1 {
		t.Fatalf("long-poll events = %+v, want 1 task.moved", res.resp.Events)
	}
	ev := res.resp.Events[0]
	if ev.Kind != "task.moved" || ev.Task != task.Ref || ev.Project != "event-old" ||
		ev.From != "todo" || ev.To != "doing" || ev.Author != "human" {
		t.Fatalf("long-poll event = %+v, want task.moved todo->doing under event-old", ev)
	}
	if res.resp.Last == "" || res.resp.Last == cursor {
		t.Fatalf("long-poll last = %q, want advanced from %q", res.resp.Last, cursor)
	}

	// Unknown/foreign cursor -> reset:true + fresh last, no events.
	reset := env.events("not-a-real-cursor", 0, "")
	if !reset.Reset || len(reset.Events) != 0 || reset.Last == "" {
		t.Fatalf("unknown cursor response = %+v, want reset:true with fresh last", reset)
	}

	// Cross-project move emits two task.moved events under BOTH projects with
	// from_project/to_project.
	beforeMove := env.events("", 0, "").Last
	crossed := env.patchTask(task.Ref, map[string]any{
		"project": "event-new", "status": "review",
	})
	if crossed.Project != "event-new" || crossed.Status != store.StatusReview {
		t.Fatalf("cross-project PATCH task = %+v", crossed)
	}
	allMove := env.events(beforeMove, 0, "")
	if len(allMove.Events) != 2 {
		t.Fatalf("cross-project move events = %+v, want exactly 2 task.moved", allMove.Events)
	}
	oldSide, newSide := false, false
	for _, e := range allMove.Events {
		if e.Kind != "task.moved" || e.Task != crossed.Ref ||
			e.FromProject != "event-old" || e.ToProject != "event-new" ||
			e.From != "doing" || e.To != "review" {
			t.Fatalf("cross-project event = %+v", e)
		}
		if e.Project == "event-old" {
			oldSide = true
		}
		if e.Project == "event-new" {
			newSide = true
		}
	}
	if !oldSide || !newSide {
		t.Fatalf("cross-project events missing old/new project side: %+v", allMove.Events)
	}
	oldFiltered := env.events(beforeMove, 0, "event-old")
	newFiltered := env.events(beforeMove, 0, "event-new")
	if len(oldFiltered.Events) == 0 || len(newFiltered.Events) == 0 {
		t.Fatalf("project-filtered cross-project events: old=%+v new=%+v",
			oldFiltered.Events, newFiltered.Events)
	}
	for _, e := range append(oldFiltered.Events, newFiltered.Events...) {
		if e.Kind != "task.moved" || e.FromProject != "event-old" || e.ToProject != "event-new" {
			t.Fatalf("filtered cross-project event = %+v", e)
		}
	}

	// Settings toggle emits settings.updated.
	beforeSettings := env.events("", 0, "").Last
	env.patchSettings(map[string]any{"priority_enabled": false})
	settingsEv := env.events(beforeSettings, 0, "")
	foundSettings := false
	for _, e := range settingsEv.Events {
		if e.Kind == "settings.updated" {
			foundSettings = true
		}
	}
	if !foundSettings {
		t.Fatalf("settings toggle events = %+v, want settings.updated", settingsEv.Events)
	}
}

// ---- §11 criterion 2/4 (toggles): hide/restore integrity + hidden properties ----

func TestSpec11ToggleHideRestore(t *testing.T) {
	env := newE2EEnv(t)
	p := env.createProject("Toggle Board")
	if p.Slug != "toggle-board" {
		t.Fatalf("project slug = %q", p.Slug)
	}
	env.patchSettings(map[string]any{"backlog_enabled": true, "closed_enabled": true})

	backlogA := env.createTask(map[string]any{
		"project": "toggle-board", "title": "Backlog A",
		"status": "backlog", "priority": "P0", "position": 5, "tags": []string{"keep-a"},
	})
	backlogB := env.createTask(map[string]any{
		"project": "toggle-board", "title": "Backlog B",
		"status": "backlog", "priority": "P1", "position": 1, "tags": []string{"keep-b"},
	})
	todo := env.createTask(map[string]any{
		"project": "toggle-board", "title": "Todo visible",
		"status": "todo", "priority": "P2", "position": 2,
	})
	tagged := env.createTask(map[string]any{
		"project": "toggle-board", "title": "Tagged task",
		"status": "todo", "priority": "P3", "position": 3,
		"tags": []string{"bug", "ui"}, "description": "keep desc",
	})
	if todo.Ref == "" || tagged.Ref == "" {
		t.Fatal("task creation failed")
	}

	// Before hiding: backlog tasks visible in position order (B pos1, A pos5).
	beforeBoard := env.boardQuery("toggle-board", "")
	var beforeBacklog []string
	beforePrio := map[string]string{}
	for _, task := range beforeBoard {
		if task.Status == store.StatusBacklog {
			beforeBacklog = append(beforeBacklog, task.Ref)
		}
		if task.Priority != nil {
			beforePrio[task.Ref] = *task.Priority
		}
	}
	assertRefs(t, "backlog order before hide", beforeBacklog, backlogB.Ref, backlogA.Ref)
	if beforePrio[backlogA.Ref] != "P0" || beforePrio[backlogB.Ref] != "P1" {
		t.Fatalf("priorities before hide = %v", beforePrio)
	}

	// Hide backlog: board and list_tasks exclude; direct GET still works with real status.
	env.patchSettings(map[string]any{"backlog_enabled": false})
	hiddenBoard := env.boardQuery("toggle-board", "")
	if containsRef(hiddenBoard, backlogA.Ref) || containsRef(hiddenBoard, backlogB.Ref) {
		t.Fatalf("board still contains hidden backlog tasks: %v", taskRefs(hiddenBoard))
	}
	if !containsRef(hiddenBoard, todo.Ref) || !containsRef(hiddenBoard, tagged.Ref) {
		t.Fatalf("board missing visible tasks: %v", taskRefs(hiddenBoard))
	}
	var mcpListed struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.callOK("list_tasks", map[string]any{"project": "toggle-board"}, &mcpListed)
	if containsRef(mcpListed.Tasks, backlogA.Ref) || containsRef(mcpListed.Tasks, backlogB.Ref) {
		t.Fatalf("MCP list_tasks leaked hidden backlog tasks: %v", taskRefs(mcpListed.Tasks))
	}
	if !containsRef(mcpListed.Tasks, todo.Ref) || !containsRef(mcpListed.Tasks, tagged.Ref) {
		t.Fatalf("MCP list_tasks missing visible tasks: %v", taskRefs(mcpListed.Tasks))
	}
	for _, want := range []struct {
		ref  string
		prio string
	}{
		{backlogA.Ref, "P0"},
		{backlogB.Ref, "P1"},
	} {
		d := env.getTask(want.ref)
		if d.Task.Status != store.StatusBacklog {
			t.Fatalf("direct GET %s status = %q, want backlog", want.ref, d.Task.Status)
		}
		if d.Task.Priority == nil || *d.Task.Priority != want.prio {
			t.Fatalf("direct GET %s priority = %v, want %s", want.ref, d.Task.Priority, want.prio)
		}
	}

	// Re-enable: positions (order) and priorities restored exactly.
	env.patchSettings(map[string]any{"backlog_enabled": true})
	afterBoard := env.boardQuery("toggle-board", "")
	var afterBacklog []string
	for _, task := range afterBoard {
		if task.Status == store.StatusBacklog {
			afterBacklog = append(afterBacklog, task.Ref)
		}
	}
	assertRefs(t, "backlog order after restore", afterBacklog, backlogB.Ref, backlogA.Ref)
	for _, task := range afterBoard {
		if task.Ref == backlogA.Ref {
			if task.Priority == nil || *task.Priority != "P0" || len(task.Tags) != 1 || task.Tags[0] != "keep-a" {
				t.Fatalf("backlogA restored = %+v", task)
			}
		}
		if task.Ref == backlogB.Ref {
			if task.Priority == nil || *task.Priority != "P1" || len(task.Tags) != 1 || task.Tags[0] != "keep-b" {
				t.Fatalf("backlogB restored = %+v", task)
			}
		}
	}

	// Hidden tags: REST + MCP writes rejected; reads omit; unhide restores.
	env.patchSettings(map[string]any{"hidden_properties": []string{"tags"}})

	status, raw := env.request(http.MethodPost, "/api/tasks", map[string]any{
		"project": "toggle-board", "title": "REST hidden write", "tags": []string{"x"},
	})
	if status != http.StatusBadRequest || !strings.Contains(string(raw), "tags") {
		t.Fatalf("REST create with hidden tags = %d %s, want 400 naming tags", status, raw)
	}
	status, raw = env.request(http.MethodPatch, "/api/tasks/"+url.PathEscape(tagged.Ref),
		map[string]any{"tags": []string{"changed"}})
	if status != http.StatusBadRequest || !strings.Contains(string(raw), "tags") {
		t.Fatalf("REST PATCH hidden tags = %d %s, want 400 naming tags", status, raw)
	}
	msg := env.callErr("add_task", map[string]any{
		"project": "toggle-board", "title": "MCP hidden write", "tags": []string{"x"},
	})
	if !strings.Contains(msg, "tags") || !strings.Contains(msg, "hidden property") {
		t.Fatalf("MCP add_task hidden tags error = %q", msg)
	}
	msg = env.callErr("update_task", map[string]any{
		"ref": tagged.Ref, "tags": []string{"changed"},
	})
	if !strings.Contains(msg, "tags") || !strings.Contains(msg, "hidden property") {
		t.Fatalf("MCP update_task hidden tags error = %q", msg)
	}

	// Reads omit tags everywhere (REST board/detail + MCP get/list).
	for _, task := range env.boardQuery("toggle-board", "") {
		if len(task.Tags) != 0 {
			t.Errorf("board leaked hidden tags for %s: %v", task.Ref, task.Tags)
		}
	}
	detail := env.getTask(tagged.Ref)
	if len(detail.Task.Tags) != 0 {
		t.Fatalf("GET task leaked hidden tags: %v", detail.Task.Tags)
	}
	var mcpDetail struct {
		Task service.TaskOut `json:"task"`
	}
	env.callOK("get_task", map[string]any{"ref": tagged.Ref}, &mcpDetail)
	if len(mcpDetail.Task.Tags) != 0 {
		t.Fatalf("MCP get_task leaked hidden tags: %v", mcpDetail.Task.Tags)
	}
	mcpListed.Tasks = nil
	env.callOK("list_tasks", map[string]any{"project": "toggle-board"}, &mcpListed)
	for _, task := range mcpListed.Tasks {
		if len(task.Tags) != 0 {
			t.Errorf("MCP list_tasks leaked hidden tags for %s: %v", task.Ref, task.Tags)
		}
	}
	assertBoardRefs(t, env, "hidden tag filter", "toggle-board", "tag:bug")

	// Unhide restores tags exactly.
	env.patchSettings(map[string]any{"hidden_properties": []string{}})
	restored := env.getTask(tagged.Ref)
	if len(restored.Task.Tags) != 2 || restored.Task.Tags[0] != "bug" || restored.Task.Tags[1] != "ui" {
		t.Fatalf("tags after unhide = %v, want [bug ui]", restored.Task.Tags)
	}
	assertBoardRefs(t, env, "tag filter after unhide", "toggle-board", "tag:bug", tagged.Ref)
}

// ---- §11 criterion 2/5: CLI round-trip + all-status export gap ----

func TestSpec11CLIRoundTripAndExport(t *testing.T) {
	env := newE2EEnv(t)
	p := env.createProject("CLI Project")
	if p.Slug != "cli-project" {
		t.Fatalf("project slug = %q", p.Slug)
	}

	// Create tasks in optional columns while enabled, then disable those
	// columns so they are hidden from board/list_tasks but must still export.
	env.patchSettings(map[string]any{"backlog_enabled": true, "closed_enabled": true})
	backlogTask := env.createTask(map[string]any{
		"project": "cli-project", "title": "Hidden backlog export",
		"status": "backlog", "priority": "P1", "tags": []string{"backlog-tag"},
	})
	closedTask := env.createTask(map[string]any{
		"project": "cli-project", "title": "Hidden closed export",
		"status": "closed", "priority": "P2",
	})
	visibleTask := env.createTask(map[string]any{
		"project": "cli-project", "title": "Visible todo",
		"status": "todo", "priority": "P3",
	})
	env.patchSettings(map[string]any{"backlog_enabled": false, "closed_enabled": false})

	// CLI add against the real server URL via env (in-process Main).
	var out, errb bytes.Buffer
	code := cli.Main([]string{
		"add", "CLI task", "-p", "cli-project",
		"--tags", "cli,export", "--priority", "P1",
	}, &out, &errb, envLookup(map[string]string{"TSUGI_SERVER_URL": env.server.URL}), "e2e")
	if code != 0 {
		t.Fatalf("cli add exit = %d stderr=%q", code, errb.String())
	}
	ref := strings.TrimSpace(out.String())
	if !strings.HasPrefix(ref, "cli-project#") {
		t.Fatalf("cli add printed ref %q, want cli-project#N", ref)
	}
	created := env.getTask(ref)
	if created.Task.Title != "CLI task" {
		t.Fatalf("CLI-created task = %+v", created.Task)
	}
	if len(created.Task.Tags) != 2 || created.Task.Tags[0] != "cli" || created.Task.Tags[1] != "export" {
		t.Fatalf("CLI-created tags = %v", created.Task.Tags)
	}
	if created.Task.Priority == nil || *created.Task.Priority != "P1" {
		t.Fatalf("CLI-created priority = %v", created.Task.Priority)
	}

	// Add a human comment so export proves comments are included.
	if _, raw := env.request(http.MethodPost, "/api/tasks/"+url.PathEscape(ref)+"/comments",
		map[string]any{"body": "CLI task comment body"}); !strings.Contains(string(raw), "CLI task comment body") {
		t.Fatalf("comment creation response = %s", raw)
	}

	// Board and MCP list_tasks exclude hidden-column tasks; export-all endpoint includes them.
	board := env.boardQuery("cli-project", "")
	if containsRef(board, backlogTask.Ref) || containsRef(board, closedTask.Ref) {
		t.Fatalf("board leaked hidden-column tasks: %v", taskRefs(board))
	}
	if !containsRef(board, visibleTask.Ref) || !containsRef(board, ref) {
		t.Fatalf("board missing visible tasks: %v", taskRefs(board))
	}
	var mcpListed struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.callOK("list_tasks", map[string]any{"project": "cli-project"}, &mcpListed)
	if containsRef(mcpListed.Tasks, backlogTask.Ref) || containsRef(mcpListed.Tasks, closedTask.Ref) {
		t.Fatalf("MCP list_tasks leaked hidden-column tasks: %v", taskRefs(mcpListed.Tasks))
	}
	if !containsRef(mcpListed.Tasks, visibleTask.Ref) || !containsRef(mcpListed.Tasks, ref) {
		t.Fatalf("MCP list_tasks missing visible tasks: %v", taskRefs(mcpListed.Tasks))
	}

	// Export-support read: GET /api/tasks?all=true returns all statuses incl hidden columns.
	var allTasks struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/tasks?all=true&project=cli-project", nil, http.StatusOK, &allTasks)
	if !containsRef(allTasks.Tasks, backlogTask.Ref) || !containsRef(allTasks.Tasks, closedTask.Ref) ||
		!containsRef(allTasks.Tasks, visibleTask.Ref) || !containsRef(allTasks.Tasks, ref) {
		t.Fatalf("GET /api/tasks?all=true missing tasks: %v", taskRefs(allTasks.Tasks))
	}
	// Missing all=true is rejected, keeping the new read strictly explicit.
	if status, _ := env.request(http.MethodGet, "/api/tasks?project=cli-project", nil); status != http.StatusBadRequest {
		t.Fatalf("GET /api/tasks without all=true = %d, want 400", status)
	}

	// CLI export markdown: contains the CLI task + comment and hidden-column tasks.
	out.Reset()
	errb.Reset()
	code = cli.Main([]string{"export", "-f", "md", "--server", env.server.URL},
		&out, &errb, envLookup(nil), "e2e")
	if code != 0 {
		t.Fatalf("cli export md exit = %d stderr=%q", code, errb.String())
	}
	md := out.String()
	for _, want := range []string{
		ref, "CLI task", "CLI task comment body", "**human**",
		backlogTask.Ref, "Hidden backlog export",
		closedTask.Ref, "Hidden closed export",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown export missing %q:\n%s", want, md)
		}
	}

	// CLI export JSON: board payload shape with tasks + comments, all statuses.
	out.Reset()
	errb.Reset()
	code = cli.Main([]string{"export", "-f", "json", "--server", env.server.URL},
		&out, &errb, envLookup(nil), "e2e")
	if code != 0 {
		t.Fatalf("cli export json exit = %d stderr=%q", code, errb.String())
	}
	var exported struct {
		Tasks    []service.TaskOut               `json:"tasks"`
		Comments map[string][]service.CommentOut `json:"comments"`
	}
	if err := json.Unmarshal(out.Bytes(), &exported); err != nil {
		t.Fatalf("decode json export: %v\n%s", err, out.String())
	}
	if !containsRef(exported.Tasks, ref) ||
		!containsRef(exported.Tasks, backlogTask.Ref) ||
		!containsRef(exported.Tasks, closedTask.Ref) {
		t.Fatalf("json export tasks = %v, want CLI + hidden backlog/closed", taskRefs(exported.Tasks))
	}
	comments := exported.Comments[ref]
	if len(comments) != 1 || comments[0].Body != "CLI task comment body" || comments[0].Author != "human" {
		t.Fatalf("json export comments[%s] = %+v", ref, comments)
	}

	// Export -o writes one file instead of stdout.
	tmp := t.TempDir()
	outPath := filepath.Join(tmp, "export.json")
	out.Reset()
	errb.Reset()
	code = cli.Main([]string{"export", "-f", "json", "-p", "cli-project", "-o", outPath,
		"--server", env.server.URL}, &out, &errb, envLookup(nil), "e2e")
	if code != 0 {
		t.Fatalf("cli export -o exit = %d stderr=%q", code, errb.String())
	}
	if out.Len() != 0 {
		t.Fatalf("cli export -o wrote stdout: %q", out.String())
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read export file: %v", err)
	}
	if !strings.Contains(string(data), ref) || !strings.Contains(string(data), backlogTask.Ref) {
		t.Fatalf("export file missing tasks:\n%s", data)
	}
}
