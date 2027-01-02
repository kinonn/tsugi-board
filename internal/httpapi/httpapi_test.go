package httpapi_test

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
	"strings"
	"testing"
	"time"

	"tsugi-board/internal/httpapi"
	"tsugi-board/internal/service"
	"tsugi-board/internal/store"
)

type testEnv struct {
	t       *testing.T
	server  *httptest.Server
	store   *store.Store
	svc     *service.Service
	dataDir string
}

type envOption func(*httpapi.Config)

func withMCPDisabled() envOption {
	return func(c *httpapi.Config) { c.MCPHTTP = false }
}

func withImageLimit(n int64) envOption {
	return func(c *httpapi.Config) { c.ImageMaxBytes = n }
}

func newTestEnv(t *testing.T, opts ...envOption) *testEnv {
	t.Helper()
	dataDir := t.TempDir()
	st, err := store.Open(filepath.Join(dataDir, "tsugi.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(st)
	cfg := httpapi.Config{
		DataDir:       dataDir,
		ImageMaxBytes: 10 << 20,
		MCPHTTP:       true,
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	api := httpapi.New(st, svc, cfg)
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	return &testEnv{t: t, server: srv, store: st, svc: svc, dataDir: dataDir}
}

func (e *testEnv) do(method, path string, body any) (int, []byte) {
	e.t.Helper()
	var reader io.Reader
	switch v := body.(type) {
	case nil:
	case []byte:
		reader = bytes.NewReader(v)
	case string:
		reader = strings.NewReader(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			e.t.Fatalf("marshal request: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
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
		e.t.Fatalf("read response: %v", err)
	}
	return resp.StatusCode, raw
}

func (e *testEnv) doJSON(method, path string, body any, wantStatus int, out any) []byte {
	e.t.Helper()
	status, raw := e.do(method, path, body)
	if status != wantStatus {
		e.t.Fatalf("%s %s status = %d, want %d; body=%s", method, path, status, wantStatus, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			e.t.Fatalf("decode %s %s response: %v; body=%s", method, path, err, raw)
		}
	}
	return raw
}

func (e *testEnv) createProject(name string) map[string]any {
	e.t.Helper()
	var p map[string]any
	e.doJSON(http.MethodPost, "/api/projects", map[string]any{"name": name}, http.StatusCreated, &p)
	return p
}

func (e *testEnv) createTask(body map[string]any) service.TaskOut {
	e.t.Helper()
	var task service.TaskOut
	e.doJSON(http.MethodPost, "/api/tasks", body, http.StatusCreated, &task)
	return task
}

func writeMultipart(t *testing.T, field, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	return &buf, mw.FormDataContentType()
}

type eventsResponse struct {
	Events []map[string]any `json:"events"`
	Last   string           `json:"last"`
	Reset  bool             `json:"reset"`
}

func (e *testEnv) events(since string, wait int, project string) eventsResponse {
	e.t.Helper()
	q := url.Values{}
	if since != "" {
		q.Set("since", since)
	}
	q.Set("wait", fmt.Sprintf("%d", wait))
	if project != "" {
		q.Set("project", project)
	}
	var out eventsResponse
	e.doJSON(http.MethodGet, "/api/events?"+q.Encode(), nil, http.StatusOK, &out)
	return out
}

func (e *testEnv) initialCursor() string {
	e.t.Helper()
	return e.events("", 0, "").Last
}

func TestBoardShapeOrderAndDoneCap(t *testing.T) {
	env := newTestEnv(t)
	env.createProject("API")

	// Position/column ordering: todo before doing, position asc within column.
	todo2 := env.createTask(map[string]any{
		"project": "api", "title": "todo pos 2", "status": "todo", "position": 2,
	})
	todo1 := env.createTask(map[string]any{
		"project": "api", "title": "todo pos 1", "status": "todo", "position": 1,
	})
	doing := env.createTask(map[string]any{
		"project": "api", "title": "doing task", "status": "doing", "position": 0,
	})

	var board struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/board?project=api", nil, http.StatusOK, &board)
	if len(board.Tasks) != 3 {
		t.Fatalf("board tasks len = %d, want 3", len(board.Tasks))
	}
	if board.Tasks[0].ID != todo1.ID || board.Tasks[1].ID != todo2.ID || board.Tasks[2].ID != doing.ID {
		t.Fatalf("board order = [%d %d %d], want todo1=%d todo2=%d doing=%d",
			board.Tasks[0].ID, board.Tasks[1].ID, board.Tasks[2].ID, todo1.ID, todo2.ID, doing.ID)
	}
	if board.Tasks[0].Ref != fmt.Sprintf("api#%d", todo1.Number) {
		t.Errorf("task ref = %q, want api#%d", board.Tasks[0].Ref, todo1.Number)
	}

	// 55 done tasks: default caps to newest 50, done=all returns all 55 plus
	// the 3 earlier tasks.
	doneProject := env.createProject("Done Project")
	doneSlug := doneProject["slug"].(string)
	doneIDs := make([]int64, 0, 55)
	for i := 0; i < 55; i++ {
		task := env.createTask(map[string]any{
			"project": doneSlug,
			"title":   fmt.Sprintf("done %d", i),
			"status":  "done",
		})
		doneIDs = append(doneIDs, task.ID)
	}

	var capped struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/board?project="+doneSlug, nil, http.StatusOK, &capped)
	if len(capped.Tasks) != 50 {
		t.Fatalf("capped board len = %d, want 50", len(capped.Tasks))
	}
	present := map[int64]bool{}
	for _, task := range capped.Tasks {
		present[task.ID] = true
	}
	for _, oldID := range doneIDs[:5] {
		if present[oldID] {
			t.Errorf("capped board unexpectedly contains old task id %d", oldID)
		}
	}
	if !present[doneIDs[54]] {
		t.Errorf("capped board missing newest done task %d", doneIDs[54])
	}

	var all struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/board?project="+doneSlug+"&done=all", nil, http.StatusOK, &all)
	if len(all.Tasks) != 55 {
		t.Fatalf("done=all board len = %d, want 55", len(all.Tasks))
	}

	// Filter query q and unknown project handling.
	env.createTask(map[string]any{
		"project": "api", "title": "fix login bug", "tags": []string{"bug"},
	})
	var filtered struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/board?project=api&q="+url.QueryEscape("tag:bug"), nil, http.StatusOK, &filtered)
	if len(filtered.Tasks) != 1 || filtered.Tasks[0].Title != "fix login bug" {
		t.Fatalf("filtered board = %+v, want single fix login bug", filtered.Tasks)
	}
}

func TestTaskCRUDCommentsAndDetail(t *testing.T) {
	env := newTestEnv(t)
	env.createProject("API")

	priority := "P1"
	var created service.TaskOut
	env.doJSON(http.MethodPost, "/api/tasks", map[string]any{
		"project": "api", "title": "First task", "description": "details",
		"tags": []string{"one"}, "priority": priority, "url": "https://example.test/x",
	}, http.StatusCreated, &created)
	if created.ID == 0 || created.Ref != "api#1" || created.Project != "api" {
		t.Fatalf("created task = %+v", created)
	}
	if created.Priority == nil || *created.Priority != "P1" {
		t.Fatalf("created priority = %v, want P1", created.Priority)
	}

	var blocker service.TaskOut
	env.doJSON(http.MethodPost, "/api/tasks", map[string]any{
		"project": "api", "title": "Waiting task", "waits_on": []string{created.Ref},
	}, http.StatusCreated, &blocker)

	var detail struct {
		Task     service.TaskOut      `json:"task"`
		Comments []service.CommentOut `json:"comments"`
		WaitsOn  []string             `json:"waits_on"`
		Blocks   []string             `json:"blocks"`
	}
	env.doJSON(http.MethodGet, "/api/tasks/"+url.PathEscape(created.Ref), nil, http.StatusOK, &detail)
	if detail.Task.ID != created.ID {
		t.Fatalf("detail task id = %d, want %d", detail.Task.ID, created.ID)
	}
	if detail.Blocks == nil || len(detail.Blocks) != 1 || detail.Blocks[0] != blocker.Ref {
		t.Fatalf("detail blocks = %v, want [%s]", detail.Blocks, blocker.Ref)
	}
	if detail.Comments == nil {
		t.Errorf("detail comments = nil, want empty slice")
	}
	if detail.WaitsOn == nil || len(detail.WaitsOn) != 0 {
		t.Errorf("detail waits_on = %v, want empty slice", detail.WaitsOn)
	}

	// PATCH status + atomic comment; REST caller is "human" -> taken_by set.
	var patched service.TaskOut
	env.doJSON(http.MethodPatch, fmt.Sprintf("/api/tasks/%d", created.ID), map[string]any{
		"status":  "doing",
		"comment": "starting work",
	}, http.StatusOK, &patched)
	if patched.Status != store.StatusDoing {
		t.Fatalf("patched status = %q, want doing", patched.Status)
	}
	if patched.TakenBy != "human" {
		t.Fatalf("patched taken_by = %q, want human", patched.TakenBy)
	}

	var comment service.CommentOut
	env.doJSON(http.MethodPost, "/api/tasks/"+url.PathEscape(created.Ref)+"/comments",
		map[string]any{"body": "a note"}, http.StatusCreated, &comment)
	if comment.Body != "a note" || comment.Author != "human" {
		t.Fatalf("comment = %+v, want body a note author human", comment)
	}

	env.doJSON(http.MethodGet, "/api/tasks/"+url.PathEscape(created.Ref), nil, http.StatusOK, &detail)
	if len(detail.Comments) != 2 {
		t.Fatalf("detail comments len = %d, want 2: %+v", len(detail.Comments), detail.Comments)
	}
	if detail.Comments[0].Author != "human" || detail.Comments[1].Author != "human" {
		t.Errorf("comment authors = %q, %q; want human", detail.Comments[0].Author, detail.Comments[1].Author)
	}

	// Pure position reorder works via PATCH position.
	env.doJSON(http.MethodPatch, fmt.Sprintf("/api/tasks/%d", created.ID),
		map[string]any{"position": 5}, http.StatusOK, &patched)

	// Strict JSON: unknown fields rejected.
	status, raw := env.do("POST", "/api/tasks", `{"project":"api","title":"x","bogus":true}`)
	if status != http.StatusBadRequest || !strings.Contains(string(raw), "error") {
		t.Fatalf("unknown field POST /api/tasks = %d %s, want 400 error", status, raw)
	}
	status, _ = env.do("PATCH", fmt.Sprintf("/api/tasks/%d", created.ID), `{"title":"x","nope":1}`)
	if status != http.StatusBadRequest {
		t.Fatalf("unknown field PATCH = %d, want 400", status)
	}

	// Validation and unknown refs.
	status, _ = env.do("POST", "/api/tasks", map[string]any{"project": "api"})
	if status != http.StatusBadRequest {
		t.Fatalf("missing title POST = %d, want 400", status)
	}
	status, _ = env.do("PATCH", fmt.Sprintf("/api/tasks/%d", created.ID), `{}`)
	if status != http.StatusBadRequest {
		t.Fatalf("empty PATCH = %d, want 400", status)
	}
	status, _ = env.do("GET", "/api/tasks/404", nil)
	if status != http.StatusNotFound {
		t.Fatalf("GET missing task = %d, want 404", status)
	}
	status, _ = env.do("DELETE", "/api/tasks/api%23999", nil)
	if status != http.StatusNotFound {
		t.Fatalf("DELETE missing task ref = %d, want 404", status)
	}

	// Self waits_on cycle rejected 400.
	status, _ = env.do("PATCH", fmt.Sprintf("/api/tasks/%d", created.ID),
		map[string]any{"waits_on": []string{created.Ref}})
	if status != http.StatusBadRequest {
		t.Fatalf("self waits_on PATCH = %d, want 400", status)
	}

	// Delete.
	env.doJSON(http.MethodDelete, fmt.Sprintf("/api/tasks/%d", created.ID), nil, http.StatusOK, nil)
	status, _ = env.do("GET", fmt.Sprintf("/api/tasks/%d", created.ID), nil)
	if status != http.StatusNotFound {
		t.Fatalf("GET after delete = %d, want 404", status)
	}
}

func TestProjectsAndSettings(t *testing.T) {
	env := newTestEnv(t)

	var list struct {
		Projects []map[string]any `json:"projects"`
	}
	env.doJSON(http.MethodGet, "/api/projects", nil, http.StatusOK, &list)
	if list.Projects == nil || len(list.Projects) != 0 {
		t.Fatalf("initial projects = %#v, want empty slice", list.Projects)
	}

	first := env.createProject("My API!")
	if first["slug"] != "my-api" {
		t.Fatalf("first slug = %v, want my-api", first["slug"])
	}
	second := env.createProject("My API!")
	if second["slug"] != "my-api-2" {
		t.Fatalf("second slug = %v, want my-api-2", second["slug"])
	}

	var renamed map[string]any
	env.doJSON(http.MethodPatch, "/api/projects/my-api", map[string]any{"name": "Renamed"}, http.StatusOK, &renamed)
	if renamed["name"] != "Renamed" || renamed["slug"] != "my-api" {
		t.Fatalf("renamed project = %v", renamed)
	}
	// Slug is immutable: no slug field accepted, unknown fields rejected.
	status, _ := env.do("PATCH", "/api/projects/my-api", `{"slug":"other"}`)
	if status != http.StatusBadRequest {
		t.Fatalf("PATCH project slug = %d, want 400", status)
	}
	status, _ = env.do("PATCH", "/api/projects/missing", map[string]any{"name": "X"})
	if status != http.StatusNotFound {
		t.Fatalf("PATCH missing project = %d, want 404", status)
	}

	var archived map[string]any
	env.doJSON(http.MethodPost, "/api/projects/my-api/archive", nil, http.StatusOK, &archived)
	if archived["archived"] != true {
		t.Fatalf("archived = %v, want true", archived["archived"])
	}
	env.doJSON(http.MethodGet, "/api/projects", nil, http.StatusOK, &list)
	foundArchived := false
	for _, p := range list.Projects {
		if p["slug"] == "my-api" && p["archived"] == true {
			foundArchived = true
		}
	}
	if !foundArchived {
		t.Fatalf("archived project missing from GET /api/projects: %v", list.Projects)
	}
	var restored map[string]any
	env.doJSON(http.MethodPost, "/api/projects/my-api/restore", nil, http.StatusOK, &restored)
	if restored["archived"] != false {
		t.Fatalf("restored = %v, want archived false", restored["archived"])
	}
	status, _ = env.do("POST", "/api/projects/missing/archive", nil)
	if status != http.StatusNotFound {
		t.Fatalf("archive missing = %d, want 404", status)
	}

	env.doJSON(http.MethodPut, "/api/projects/reorder",
		map[string]any{"slugs": []string{"my-api-2", "my-api"}}, http.StatusOK, nil)
	env.doJSON(http.MethodGet, "/api/projects", nil, http.StatusOK, &list)
	if len(list.Projects) != 2 || list.Projects[0]["slug"] != "my-api-2" || list.Projects[1]["slug"] != "my-api" {
		t.Fatalf("reordered projects = %v", list.Projects)
	}

	// Settings GET defaults.
	var settings map[string]any
	env.doJSON(http.MethodGet, "/api/settings", nil, http.StatusOK, &settings)
	if settings["backlog_enabled"] != false || settings["closed_enabled"] != false || settings["priority_enabled"] != true {
		t.Fatalf("default settings = %v", settings)
	}
	if settings["events_retention"] != float64(1000) {
		t.Fatalf("default retention = %v, want 1000", settings["events_retention"])
	}
	// Settings PATCH.
	env.doJSON(http.MethodPatch, "/api/settings", map[string]any{
		"backlog_enabled": true,
		"theme":           "dark",
	}, http.StatusOK, &settings)
	if settings["backlog_enabled"] != true || settings["theme"] != "dark" {
		t.Fatalf("patched settings = %v", settings)
	}
	status, _ = env.do("PATCH", "/api/settings", map[string]any{"theme": "neon"})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid theme PATCH = %d, want 400", status)
	}
	status, _ = env.do("PATCH", "/api/settings", `{"bogus":true}`)
	if status != http.StatusBadRequest {
		t.Fatalf("unknown settings field = %d, want 400", status)
	}
}

func TestHiddenPropertyViaREST(t *testing.T) {
	env := newTestEnv(t)
	env.createProject("API")
	task := env.createTask(map[string]any{
		"project": "api", "title": "visible", "tags": []string{"a"}, "description": "d",
	})

	env.doJSON(http.MethodPatch, "/api/settings", map[string]any{
		"hidden_properties": []string{"tags", "comments", "images"},
	}, http.StatusOK, nil)

	// Writes to hidden properties rejected with 400 naming the property.
	status, raw := env.do("POST", "/api/tasks", map[string]any{
		"project": "api", "title": "new", "tags": []string{"b"},
	})
	if status != http.StatusBadRequest || !strings.Contains(string(raw), "tags") {
		t.Fatalf("create hidden tags = %d %s, want 400 naming tags", status, raw)
	}
	status, raw = env.do("PATCH", fmt.Sprintf("/api/tasks/%d", task.ID), map[string]any{
		"description": "changed",
	})
	if status != http.StatusOK {
		t.Fatalf("PATCH description while only tags/comments/images hidden = %d %s, want 200", status, raw)
	}
	status, raw = env.do("PATCH", fmt.Sprintf("/api/tasks/%d", task.ID), map[string]any{
		"tags": []string{"b"},
	})
	if status != http.StatusBadRequest || !strings.Contains(string(raw), "tags") {
		t.Fatalf("PATCH hidden tags = %d %s, want 400 naming tags", status, raw)
	}
	status, raw = env.do("POST", "/api/tasks/"+url.PathEscape(task.Ref)+"/comments",
		map[string]any{"body": "hello"})
	if status != http.StatusBadRequest || !strings.Contains(string(raw), "comments") {
		t.Fatalf("comment while hidden = %d %s, want 400 naming comments", status, raw)
	}

	// Reads omit hidden properties.
	var board struct {
		Tasks []map[string]any `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/board?project=api", nil, http.StatusOK, &board)
	if len(board.Tasks) == 0 {
		t.Fatal("board empty")
	}
	for _, key := range []string{"tags", "comments", "images"} {
		if _, exists := board.Tasks[0][key]; exists {
			t.Errorf("hidden property %q leaked in board payload: %v", key, board.Tasks[0])
		}
	}
	if board.Tasks[0]["description"] != "changed" {
		t.Errorf("visible description = %v, want changed", board.Tasks[0]["description"])
	}

	var detail map[string]any
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/tasks/%d", task.ID), nil, http.StatusOK, &detail)
	if _, exists := detail["comments"]; exists {
		t.Errorf("hidden comments thread leaked in detail payload: %v", detail)
	}

	// Images upload while hidden also rejected naming images.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", "x.png")
	_, _ = part.Write([]byte("\x89PNG\r\n\x1a\n1234"))
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost,
		fmt.Sprintf("%s/api/tasks/%d/images", env.server.URL, task.ID), &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rawImg, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(rawImg), "images") {
		t.Fatalf("image upload while hidden = %d %s, want 400 naming images", resp.StatusCode, rawImg)
	}
}

func TestEventsLongPollResetFilterAndSettings(t *testing.T) {
	env := newTestEnv(t)
	env.createProject("API")
	env.createProject("Other")

	head := env.initialCursor()
	if head == "" {
		t.Fatal("initial cursor empty")
	}

	// Long-poll waits for create and returns task.created well under 1s.
	type pollResult struct {
		resp eventsResponse
		dur  time.Duration
		err  error
	}
	ch := make(chan pollResult, 1)
	start := time.Now()
	go func() {
		q := url.Values{"since": {head}, "wait": {"10"}}
		resp, err := http.Get(env.server.URL + "/api/events?" + q.Encode())
		if err != nil {
			ch <- pollResult{err: err}
			return
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out eventsResponse
		if err := json.Unmarshal(raw, &out); err != nil {
			ch <- pollResult{err: err}
			return
		}
		ch <- pollResult{resp: out, dur: time.Since(start)}
	}()
	// Give the poller a moment to establish its wait, then mutate.
	time.Sleep(50 * time.Millisecond)
	task := env.createTask(map[string]any{"project": "api", "title": "event task"})
	res := <-ch
	if res.err != nil {
		t.Fatalf("long-poll error: %v", res.err)
	}
	if res.dur > time.Second {
		t.Fatalf("long-poll took %v after create, want <1s", res.dur)
	}
	if len(res.resp.Events) != 1 {
		t.Fatalf("events = %v, want 1", res.resp.Events)
	}
	ev := res.resp.Events[0]
	if ev["kind"] != "task.created" || ev["task"] != task.Ref || ev["project"] != "api" {
		t.Fatalf("task.created event = %v", ev)
	}
	if ev["id"] == nil || ev["at"] == nil || ev["author"] != "human" {
		t.Errorf("event missing fields: %v", ev)
	}
	if res.resp.Last == "" || res.resp.Last == head {
		t.Errorf("last = %q, want advanced from %q", res.resp.Last, head)
	}
	if res.resp.Reset {
		t.Errorf("reset = true on normal poll")
	}

	// Wait timeout returns empty events and a valid same cursor when idle.
	timeoutStart := time.Now()
	empty := env.events(res.resp.Last, 1, "")
	if elapsed := time.Since(timeoutStart); elapsed < 700*time.Millisecond {
		t.Errorf("wait=1 returned after %v, want ~1s wait", elapsed)
	}
	if len(empty.Events) != 0 {
		t.Fatalf("timeout events = %v, want empty", empty.Events)
	}
	if empty.Last == "" || empty.Reset {
		t.Errorf("timeout response last=%q reset=%v", empty.Last, empty.Reset)
	}

	// Unknown / foreign cursors reset to current head.
	for _, bad := range []string{"bogus", "999.deadbeef", "12.00000000"} {
		reset := env.events(bad, 0, "")
		if !reset.Reset {
			t.Errorf("cursor %q: reset=false, want true", bad)
		}
		if len(reset.Events) != 0 {
			t.Errorf("cursor %q: events=%v, want empty", bad, reset.Events)
		}
		if reset.Last == "" {
			t.Errorf("cursor %q: last empty", bad)
		}
	}

	// Project filter: events in other project are not returned.
	cur := env.events("", 0, "").Last
	env.createTask(map[string]any{"project": "other", "title": "other task"})
	apiPoll := env.events(cur, 0, "api")
	if len(apiPoll.Events) != 0 {
		t.Fatalf("api filtered events = %v, want none for other project", apiPoll.Events)
	}
	otherPoll := env.events(cur, 0, "other")
	if len(otherPoll.Events) != 1 || otherPoll.Events[0]["project"] != "other" {
		t.Fatalf("other filtered events = %v, want one other event", otherPoll.Events)
	}

	// Cross-project move emits two task.moved events under both projects.
	beforeMove := env.events("", 0, "").Last
	var moved service.TaskOut
	env.doJSON(http.MethodPatch, fmt.Sprintf("/api/tasks/%d", task.ID),
		map[string]any{"project": "other"}, http.StatusOK, &moved)
	allMove := env.events(beforeMove, 0, "")
	movedEvents := 0
	oldProjectEv, newProjectEv := false, false
	for _, ev := range allMove.Events {
		if ev["kind"] == "task.moved" {
			movedEvents++
			if ev["project"] == "api" && ev["from_project"] == "api" && ev["to_project"] == "other" {
				oldProjectEv = true
			}
			if ev["project"] == "other" && ev["from_project"] == "api" && ev["to_project"] == "other" {
				newProjectEv = true
			}
		}
	}
	if movedEvents != 2 || !oldProjectEv || !newProjectEv {
		t.Fatalf("cross-project move events = %v, want 2 task.moved (old+new project)", allMove.Events)
	}
	apiMove := env.events(beforeMove, 0, "api")
	otherMove := env.events(beforeMove, 0, "other")
	if len(apiMove.Events) == 0 || len(otherMove.Events) == 0 {
		t.Fatalf("project filtered cross-project events: api=%v other=%v", apiMove.Events, otherMove.Events)
	}

	// Settings PATCH emits settings.updated to a live poller.
	beforeSettings := env.events("", 0, "").Last
	settingsCh := make(chan eventsResponse, 1)
	go func() {
		q := url.Values{"since": {beforeSettings}, "wait": {"5"}}
		resp, err := http.Get(env.server.URL + "/api/events?" + q.Encode())
		if err != nil {
			settingsCh <- eventsResponse{}
			return
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out eventsResponse
		_ = json.Unmarshal(raw, &out)
		settingsCh <- out
	}()
	time.Sleep(50 * time.Millisecond)
	env.doJSON(http.MethodPatch, "/api/settings", map[string]any{"language": "zh"}, http.StatusOK, nil)
	settingsEv := <-settingsCh
	if len(settingsEv.Events) != 1 || settingsEv.Events[0]["kind"] != "settings.updated" {
		t.Fatalf("settings events = %v, want settings.updated", settingsEv.Events)
	}

	// Trimming retention below the cursor resets instead of silently skipping
	// events.
	oldCursor := env.events("", 0, "").Last
	for i := 0; i < 4; i++ {
		env.createProject(fmt.Sprintf("trim-%d", i))
	}
	env.doJSON(http.MethodPatch, "/api/settings", map[string]any{"events_retention": 2}, http.StatusOK, nil)
	trimReset := env.events(oldCursor, 0, "")
	if !trimReset.Reset {
		t.Fatalf("trimmed cursor did not reset: %+v", trimReset)
	}
}

func TestImagesUploadServeAndOversize(t *testing.T) {
	env := newTestEnv(t)
	env.createProject("API")
	task := env.createTask(map[string]any{"project": "api", "title": "with image"})

	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR" + strings.Repeat("x", 32))
	buf, contentType := writeMultipart(t, "file", "../../evil.png", png)
	req, err := http.NewRequest(http.MethodPost,
		fmt.Sprintf("%s/api/tasks/%d/images", env.server.URL, task.ID), buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("image upload status = %d body=%s, want 201", resp.StatusCode, raw)
	}
	var uploaded struct {
		ID       int64  `json:"id"`
		Filename string `json:"filename"`
		URL      string `json:"url"`
	}
	if err := json.Unmarshal(raw, &uploaded); err != nil {
		t.Fatalf("decode upload: %v body=%s", err, raw)
	}
	if uploaded.ID == 0 || uploaded.Filename == "" || uploaded.URL == "" {
		t.Fatalf("uploaded = %+v", uploaded)
	}
	if strings.ContainsAny(uploaded.Filename, `/\`) || strings.Contains(uploaded.Filename, "..") {
		t.Fatalf("uploaded filename not traversal-safe: %q", uploaded.Filename)
	}
	storedPath := filepath.Join(env.dataDir, "images", fmt.Sprintf("%d", task.ID), uploaded.Filename)
	if _, err := os.Stat(storedPath); err != nil {
		t.Fatalf("stored image missing at %s: %v", storedPath, err)
	}
	if _, err := os.Stat(filepath.Join(env.dataDir, "images", "evil.png")); err == nil {
		t.Fatalf("upload escaped task directory")
	}

	getResp, err := http.Get(env.server.URL + uploaded.URL)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(getResp.Body)
	getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("GET image status = %d, want 200", getResp.StatusCode)
	}
	if !bytes.Equal(got, png) {
		t.Fatalf("served image bytes differ: got %d want %d", len(got), len(png))
	}
	if ct := getResp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/png") {
		t.Fatalf("served content-type = %q, want image/png", ct)
	}

	// Image count visible on task.
	var gotTask service.TaskOut
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/tasks/%d", task.ID), nil, http.StatusOK, nil)
	var detail struct {
		Task service.TaskOut `json:"task"`
	}
	env.doJSON(http.MethodGet, fmt.Sprintf("/api/tasks/%d", task.ID), nil, http.StatusOK, &detail)
	gotTask = detail.Task
	if gotTask.Images != 1 {
		t.Fatalf("task images count = %d, want 1", gotTask.Images)
	}

	// Traversal attempts fail.
	for _, p := range []string{
		fmt.Sprintf("/api/images/%d/..%%2F..%%2Ftsugi.db", task.ID),
		fmt.Sprintf("/api/images/%d/..%%2Ftsugi.db", task.ID),
		fmt.Sprintf("/api/images/%d/tsugi.db", task.ID),
	} {
		r, err := http.Get(env.server.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode == http.StatusOK {
			t.Fatalf("traversal GET %s returned 200: %s", p, body)
		}
	}

	// Unknown/invalid task ref -> 404/400, empty missing task.
	buf2, ct2 := writeMultipart(t, "file", "x.png", png)
	req2, _ := http.NewRequest(http.MethodPost,
		fmt.Sprintf("%s/api/tasks/9999/images", env.server.URL), buf2)
	req2.Header.Set("Content-Type", ct2)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNotFound {
		t.Fatalf("upload to missing task = %d, want 404", resp2.StatusCode)
	}

	// Oversize upload > default 10 MiB -> 413.
	oversize := bytes.Repeat([]byte("a"), 10<<20+1)
	buf3, ct3 := writeMultipart(t, "file", "big.png", oversize)
	req3, _ := http.NewRequest(http.MethodPost,
		fmt.Sprintf("%s/api/tasks/%d/images", env.server.URL, task.ID), buf3)
	req3.Header.Set("Content-Type", ct3)
	resp3, err := http.DefaultClient.Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	raw3, _ := io.ReadAll(resp3.Body)
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize upload = %d %s, want 413", resp3.StatusCode, raw3)
	}
}

func TestHealthDocsWebAndMCPDisabled(t *testing.T) {
	env := newTestEnv(t)
	status, raw := env.do(http.MethodGet, "/healthz", nil)
	if status != http.StatusOK || strings.TrimSpace(string(raw)) != "ok" {
		t.Fatalf("/healthz = %d %q, want 200 ok", status, raw)
	}
	status, raw = env.do(http.MethodGet, "/api-docs", nil)
	if status != http.StatusOK {
		t.Fatalf("/api-docs = %d, want 200", status)
	}
	doc := string(raw)
	for _, want := range []string{"openapi: 3.", "/api/board", "/api/events", "/api/tasks", "/api/images"} {
		if !strings.Contains(doc, want) {
			t.Errorf("/api-docs missing %q", want)
		}
	}
	status, raw = env.do(http.MethodGet, "/", nil)
	if status != http.StatusOK || !strings.Contains(string(raw), "TsugiBoard") {
		t.Fatalf("GET / = %d %q, want web shell", status, raw)
	}
	// /mcp is unconditional 404 in Task 4 (enabled/disabled both unregistered
	// until Task 5; disabled must explicitly 404).
	status, _ = env.do(http.MethodGet, "/mcp", nil)
	if status != http.StatusNotFound {
		t.Fatalf("enabled-but-unmounted /mcp = %d, want 404", status)
	}

	disabled := newTestEnv(t, withMCPDisabled())
	status, _ = disabled.do(http.MethodGet, "/mcp", nil)
	if status != http.StatusNotFound {
		t.Fatalf("disabled /mcp = %d, want 404", status)
	}
	status, _ = disabled.do(http.MethodPost, "/mcp", []byte(`{}`))
	if status != http.StatusNotFound {
		t.Fatalf("disabled POST /mcp = %d, want 404", status)
	}

	// Ensure store/service path works for a direct service mutation and is
	// observable through the HTTP board (thin adapter over shared service).
	env.createProject("Direct")
	if _, err := env.svc.CreateTask(context.Background(), service.CreateInput{
		Project: "direct", Title: "from service",
	}, "agent"); err != nil {
		t.Fatalf("svc.CreateTask: %v", err)
	}
	var board struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/board?project=direct", nil, http.StatusOK, &board)
	if len(board.Tasks) != 1 || board.Tasks[0].Title != "from service" {
		t.Fatalf("board after direct service create = %+v", board.Tasks)
	}
}

func TestExportTasksAllIncludesHiddenColumns(t *testing.T) {
	env := newTestEnv(t)
	env.createProject("API")
	env.doJSON(http.MethodPatch, "/api/settings", map[string]any{
		"backlog_enabled": true,
		"closed_enabled":  true,
	}, http.StatusOK, nil)

	backlog := env.createTask(map[string]any{
		"project": "api", "title": "hidden backlog", "status": "backlog",
		"priority": "P1", "position": 2,
	})
	todo := env.createTask(map[string]any{
		"project": "api", "title": "visible todo", "status": "todo", "position": 1,
	})
	closed := env.createTask(map[string]any{
		"project": "api", "title": "hidden closed", "status": "closed",
		"priority": "P0", "position": 3,
	})

	env.doJSON(http.MethodPatch, "/api/settings", map[string]any{
		"backlog_enabled": false,
		"closed_enabled":  false,
	}, http.StatusOK, nil)

	// Board excludes hidden columns.
	var board struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/board?project=api", nil, http.StatusOK, &board)
	if len(board.Tasks) != 1 || board.Tasks[0].ID != todo.ID {
		t.Fatalf("board with hidden columns = %+v, want only todo %s", board.Tasks, todo.Ref)
	}

	// The export read requires all=true explicitly.
	if status, _ := env.do(http.MethodGet, "/api/tasks?project=api", nil); status != http.StatusBadRequest {
		t.Fatalf("GET /api/tasks without all=true = %d, want 400", status)
	}

	var exported struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/tasks?all=true&project=api", nil, http.StatusOK, &exported)
	if len(exported.Tasks) != 3 {
		t.Fatalf("GET /api/tasks?all=true len = %d, want 3: %+v", len(exported.Tasks), exported.Tasks)
	}
	want := []struct {
		id     int64
		status store.TaskStatus
	}{
		{backlog.ID, store.StatusBacklog},
		{todo.ID, store.StatusTodo},
		{closed.ID, store.StatusClosed},
	}
	for i, w := range want {
		got := exported.Tasks[i]
		if got.ID != w.id || got.Status != w.status {
			t.Errorf("exported[%d] = id %d status %q, want id %d status %q",
				i, got.ID, got.Status, w.id, w.status)
		}
	}

	// Project scoping and empty result shape.
	var other struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/tasks?all=true&project=other", nil, http.StatusOK, &other)
	if other.Tasks == nil || len(other.Tasks) != 0 {
		t.Fatalf("GET /api/tasks?all=true&project=other = %#v, want empty array", other.Tasks)
	}
}

func TestDueDateViaREST(t *testing.T) {
	env := newTestEnv(t)
	env.createProject("Plan")

	task := env.createTask(map[string]any{
		"project": "plan", "title": "Dated", "due_date": "2027-04-05",
	})
	if task.DueDate != "2027-04-05" {
		t.Fatalf("POST /api/tasks due_date = %q, want 2027-04-05", task.DueDate)
	}
	status, raw := env.do(http.MethodPatch, "/api/tasks/"+url.PathEscape(task.Ref), map[string]any{
		"due_date": "2027-04-06",
	})
	if status != http.StatusOK {
		t.Fatalf("PATCH due_date status = %d body=%s", status, raw)
	}
	var patched service.TaskOut
	if err := json.Unmarshal(raw, &patched); err != nil {
		t.Fatalf("decode patch: %v", err)
	}
	if patched.DueDate != "2027-04-06" {
		t.Fatalf("PATCH due_date = %q, want 2027-04-06", patched.DueDate)
	}
	status, raw = env.do(http.MethodPost, "/api/tasks", map[string]any{
		"project": "plan", "title": "Bad", "due_date": "2027-04-31",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid due_date status = %d body=%s, want 400", status, raw)
	}
}

func TestTaskArchiveViaREST(t *testing.T) {
	env := newTestEnv(t)
	env.createProject("Archive")
	task := env.createTask(map[string]any{"project": "archive", "title": "Archived task"})

	var archived service.TaskOut
	env.doJSON(http.MethodPatch, "/api/tasks/"+url.PathEscape(task.Ref), map[string]any{"archived": true}, http.StatusOK, &archived)
	if archived.ArchivedAt == nil {
		t.Fatalf("PATCH archived true missing archived_at: %+v", archived)
	}

	var board struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/board?project=archive&done=all", nil, http.StatusOK, &board)
	if len(board.Tasks) != 0 {
		t.Fatalf("default board included archived task: %+v", board.Tasks)
	}
	env.doJSON(http.MethodGet, "/api/board?project=archive&done=all&q=is%3Aarchived", nil, http.StatusOK, &board)
	if len(board.Tasks) != 1 || board.Tasks[0].Ref != task.Ref {
		t.Fatalf("board is:archived = %+v, want %s", board.Tasks, task.Ref)
	}

	// Direct fetch and export include the archived task.
	var detail struct {
		Task service.TaskOut `json:"task"`
	}
	env.doJSON(http.MethodGet, "/api/tasks/"+url.PathEscape(task.Ref), nil, http.StatusOK, &detail)
	if detail.Task.ArchivedAt == nil {
		t.Fatalf("direct fetch archived task missing archived_at: %+v", detail.Task)
	}
	var exported struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.doJSON(http.MethodGet, "/api/tasks?all=true", nil, http.StatusOK, &exported)
	if len(exported.Tasks) != 1 || exported.Tasks[0].ArchivedAt == nil {
		t.Fatalf("export missing archived task: %+v", exported.Tasks)
	}

	var restored service.TaskOut
	env.doJSON(http.MethodPatch, "/api/tasks/"+url.PathEscape(task.Ref), map[string]any{"archived": false}, http.StatusOK, &restored)
	if restored.ArchivedAt != nil {
		t.Fatalf("restored task still archived: %+v", restored)
	}
}

func TestClaimsViaREST(t *testing.T) {
	env := newTestEnv(t)
	env.createProject("Claims")
	task := env.createTask(map[string]any{"project": "claims", "title": "Locked"})

	var claimed struct {
		Task  service.TaskOut `json:"task"`
		Claim string          `json:"claim"`
	}
	env.doJSON(http.MethodPost, "/api/tasks/"+url.PathEscape(task.Ref)+"/claim",
		map[string]any{"agent": "claude"}, http.StatusCreated, &claimed)
	if claimed.Claim == "" || !claimed.Task.Claimed || claimed.Task.TakenBy != "claude" {
		t.Fatalf("claim response = %+v", claimed)
	}
	// Key is not in task JSON.
	raw, _ := json.Marshal(claimed.Task)
	if strings.Contains(string(raw), claimed.Claim) || strings.Contains(string(raw), "claim_key") {
		t.Fatalf("claim key leaked in task JSON: %s", raw)
	}

	// Mutating PATCH without key is 409; comment-only allowed; key works.
	status, body := env.do(http.MethodPatch, "/api/tasks/"+url.PathEscape(task.Ref), map[string]any{"title": "Hijack"})
	if status != http.StatusConflict {
		t.Fatalf("unclaimed PATCH status = %d body=%s, want 409", status, body)
	}
	status, body = env.do(http.MethodPatch, "/api/tasks/"+url.PathEscape(task.Ref), map[string]any{"comment": "peer note"})
	if status != http.StatusOK {
		t.Fatalf("comment-only PATCH status = %d body=%s, want 200", status, body)
	}
	var blocked service.TaskOut
	env.doJSON(http.MethodPatch, "/api/tasks/"+url.PathEscape(task.Ref),
		map[string]any{"claim": claimed.Claim, "blocked": true}, http.StatusOK, &blocked)
	if !blocked.Blocked || !blocked.Claimed {
		t.Fatalf("blocked PATCH = %+v", blocked)
	}
	// Human force override works.
	var forced service.TaskOut
	env.doJSON(http.MethodPatch, "/api/tasks/"+url.PathEscape(task.Ref),
		map[string]any{"force": true, "title": "Human edit"}, http.StatusOK, &forced)
	if forced.Title != "Human edit" || !forced.Claimed {
		t.Fatalf("force PATCH = %+v", forced)
	}

	// Pure position reorder is claim-locked; comment+position is too and
	// must not save the comment when refused.
	status, body = env.do(http.MethodPatch, "/api/tasks/"+url.PathEscape(task.Ref), map[string]any{"position": 7})
	if status != http.StatusConflict {
		t.Fatalf("position without claim status = %d body=%s, want 409", status, body)
	}
	status, body = env.do(http.MethodPatch, "/api/tasks/"+url.PathEscape(task.Ref), map[string]any{
		"position": 7, "comment": "refused comment",
	})
	if status != http.StatusConflict {
		t.Fatalf("position+comment without claim status = %d body=%s, want 409", status, body)
	}
	var detail struct {
		Comments []service.CommentOut `json:"comments"`
	}
	env.doJSON(http.MethodGet, "/api/tasks/"+url.PathEscape(task.Ref), nil, http.StatusOK, &detail)
	for _, c := range detail.Comments {
		if c.Body == "refused comment" {
			t.Fatalf("refused position+comment update saved the comment: %+v", detail.Comments)
		}
	}
	var reordered service.TaskOut
	env.doJSON(http.MethodPatch, "/api/tasks/"+url.PathEscape(task.Ref),
		map[string]any{"position": 7, "claim": claimed.Claim}, http.StatusOK, &reordered)
	if !reordered.Claimed || reordered.Blocked == false {
		t.Fatalf("position with claim = %+v", reordered)
	}
	env.doJSON(http.MethodPatch, "/api/tasks/"+url.PathEscape(task.Ref),
		map[string]any{"position": 8, "force": true, "comment": "forced reorder"}, http.StatusOK, &reordered)

	// Release with a wrong key is rejected with 409.
	status, body = env.do(http.MethodPost, "/api/tasks/"+url.PathEscape(task.Ref)+"/release",
		map[string]any{"claim": "wrong"})
	if status != http.StatusConflict {
		t.Fatalf("release wrong key status = %d body=%s, want 409", status, body)
	}

	// Release with the key returns to todo and clears the claim.
	var released struct {
		Task service.TaskOut `json:"task"`
	}
	env.doJSON(http.MethodPost, "/api/tasks/"+url.PathEscape(task.Ref)+"/release",
		map[string]any{"agent": "claude", "claim": claimed.Claim}, http.StatusOK, &released)
	if released.Task.Status != store.StatusTodo || released.Task.Claimed || released.Task.TakenBy != "" {
		t.Fatalf("release response = %+v", released.Task)
	}
}
