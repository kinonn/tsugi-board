package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tsugi-board/internal/service"
)

func noEnv(string) string { return "" }

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestAddSendsExpectedJSONAndPrintsRef(t *testing.T) {
	var (
		mu      sync.Mutex
		gotBody service.CreateInput
		gotPath string
		gotMeth string
		hits    int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		hits++
		gotMeth = r.Method
		gotPath = r.URL.Path
		if r.Method != http.MethodPost || r.URL.Path != "/api/tasks" {
			http.Error(w, "unexpected route", http.StatusNotFound)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		if err := json.Unmarshal(body, &gotBody); err != nil {
			t.Errorf("decode body %s: %v", body, err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":12,"project":"api","number":12,"ref":"api#12","title":"Fix login","status":"todo","human":true,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}`)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	code := Main([]string{
		"add", "Fix login",
		"-p", "api",
		"-d", "Details",
		"--tags", "bug,ui",
		"--priority", "P1",
		"--status", "todo",
		"--waits-on", "api#3,api#4",
		"--waits-on", "api#5",
		"--human",
		"--server", srv.URL,
	}, &stdout, &stderr, noEnv, "dev")

	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}
	if stdout.String() != "api#12\n" {
		t.Errorf("stdout = %q, want %q", stdout.String(), "api#12\n")
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
	if hits != 1 || gotMeth != http.MethodPost || gotPath != "/api/tasks" {
		t.Errorf("request hits=%d method=%s path=%s", hits, gotMeth, gotPath)
	}
	p1 := "P1"
	want := service.CreateInput{
		Project:     "api",
		Title:       "Fix login",
		Description: "Details",
		Tags:        []string{"bug", "ui"},
		Priority:    &p1,
		Status:      "todo",
		Human:       true,
		WaitsOn:     []string{"api#3", "api#4", "api#5"},
	}
	if !reflect.DeepEqual(gotBody, want) {
		t.Errorf("request body = %+v, want %+v", gotBody, want)
	}
}

func TestAddServerErrorGoesToStderrAndFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"service: validation failed: title is required"}`)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	code := Main([]string{"add", "Bad", "-p", "api", "--server", srv.URL}, &stdout, &stderr, noEnv, "dev")
	if code == 0 {
		t.Fatalf("exit code = 0, want nonzero")
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), "title is required") {
		t.Errorf("stderr = %q, want server error", stderr.String())
	}
}

func TestServerURLPrecedence(t *testing.T) {
	newServer := func(label string, hits *int) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*hits++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":1,"project":"p","number":1,"ref":"`+label+`#1","title":"T","status":"todo","human":false,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}`)
		}))
	}

	var envHits, flagHits int
	envSrv := newServer("env", &envHits)
	defer envSrv.Close()
	flagSrv := newServer("flag", &flagHits)
	defer flagSrv.Close()
	env := envMap(map[string]string{"TSUGI_SERVER_URL": envSrv.URL})

	t.Run("env used when flag absent", func(t *testing.T) {
		var out, errb bytes.Buffer
		code := Main([]string{"add", "T", "-p", "p"}, &out, &errb, env, "dev")
		if code != 0 {
			t.Fatalf("code=%d stderr=%q", code, errb.String())
		}
		if out.String() != "env#1\n" {
			t.Errorf("stdout = %q, want env#1", out.String())
		}
	})

	t.Run("flag beats env after subcommand", func(t *testing.T) {
		var out, errb bytes.Buffer
		code := Main([]string{"add", "T", "-p", "p", "--server", flagSrv.URL}, &out, &errb, env, "dev")
		if code != 0 {
			t.Fatalf("code=%d stderr=%q", code, errb.String())
		}
		if out.String() != "flag#1\n" {
			t.Errorf("stdout = %q, want flag#1", out.String())
		}
	})

	t.Run("flag beats env before subcommand", func(t *testing.T) {
		var out, errb bytes.Buffer
		code := Main([]string{"--server", flagSrv.URL, "add", "T", "-p", "p"}, &out, &errb, env, "dev")
		if code != 0 {
			t.Fatalf("code=%d stderr=%q", code, errb.String())
		}
		if out.String() != "flag#1\n" {
			t.Errorf("stdout = %q, want flag#1", out.String())
		}
	})

	if envHits != 1 {
		t.Errorf("env server hits = %d, want 1", envHits)
	}
	if flagHits != 2 {
		t.Errorf("flag server hits = %d, want 2", flagHits)
	}
}

// exportFixture stands in for TsugiBoard for export golden tests. It serves
// two projects in sidebar order (zeta before alpha), a board payload with all
// statuses (including done and closed), and per-task detail with comments.
type exportFixture struct {
	mu             sync.Mutex
	tasksAll       string
	tasksProject   string
	boardDone      string
	boardProject   string
	detailRequests []string
}

func newExportServer(t *testing.T, fx *exportFixture) *httptest.Server {
	t.Helper()
	tasks := []map[string]any{
		{"id": 10, "project": "zeta", "number": 1, "ref": "zeta#1", "title": "First zeta", "description": "Zeta description", "status": "todo", "tags": []string{"bug", "ui"}, "human": false, "comments": 2, "images": 2, "priority": "P1", "created_at": "2026-01-02T03:04:05Z", "updated_at": "2026-01-02T03:05:05Z"},
		{"id": 11, "project": "alpha", "number": 1, "ref": "alpha#1", "title": "Alpha todo", "status": "todo", "human": false, "created_at": "2026-01-02T03:06:05Z", "updated_at": "2026-01-02T03:07:05Z"},
		{"id": 12, "project": "zeta", "number": 2, "ref": "zeta#2", "title": "Zeta doing", "status": "doing", "human": true, "comments": 1, "created_at": "2026-01-02T03:08:05Z", "updated_at": "2026-01-02T03:09:05Z"},
		{"id": 13, "project": "alpha", "number": 2, "ref": "alpha#2", "title": "Alpha done", "status": "done", "human": false, "comments": 1, "created_at": "2026-01-02T03:10:05Z", "updated_at": "2026-01-02T03:11:05Z"},
		{"id": 14, "project": "zeta", "number": 3, "ref": "zeta#3", "title": "Zeta closed", "status": "closed", "human": false, "created_at": "2026-01-02T03:12:05Z", "updated_at": "2026-01-02T03:13:05Z"},
	}
	details := map[string]map[string]any{
		"zeta#1": {"task": tasks[0], "comments": []map[string]any{
			{"id": 100, "task_id": 10, "body": "Looks good", "author": "alice", "created_at": "2026-01-03T00:00:00Z"},
			{"id": 101, "task_id": 10, "body": "Ship it", "author": "bob", "created_at": "2026-01-04T00:00:00Z"},
		}, "waits_on": []string{}, "blocks": []string{}},
		"alpha#1": {"task": tasks[1], "comments": []any{}, "waits_on": []string{}, "blocks": []string{}},
		"zeta#2": {"task": tasks[2], "comments": []map[string]any{
			{"id": 102, "task_id": 12, "body": "Waiting on review", "author": "agent", "created_at": "2026-01-05T00:00:00Z"},
		}, "waits_on": []string{}, "blocks": []string{}},
		"alpha#2": {"task": tasks[3], "comments": []map[string]any{
			{"id": 103, "task_id": 13, "body": "Done!", "author": "carol", "created_at": "2026-01-06T00:00:00Z"},
		}, "waits_on": []string{}, "blocks": []string{}},
		"zeta#3": {"task": tasks[4], "waits_on": []string{}, "blocks": []string{}},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/projects":
			_, _ = io.WriteString(w, `{"projects":[`+
				`{"id":2,"slug":"zeta","name":"Project Zeta","archived":false,"position":0,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},`+
				`{"id":1,"slug":"alpha","name":"Alpha","archived":false,"position":1,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks":
			all := r.URL.Query().Get("all")
			project := r.URL.Query().Get("project")
			fx.mu.Lock()
			fx.tasksAll = all
			fx.tasksProject = project
			fx.mu.Unlock()
			if all != "true" {
				http.Error(w, `{"error":"all=true is required"}`, http.StatusBadRequest)
				return
			}
			selected := tasks
			if project != "" {
				selected = nil
				for _, task := range tasks {
					if task["project"] == project {
						selected = append(selected, task)
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tasks": selected})
		case r.Method == http.MethodGet && r.URL.Path == "/api/board":
			fx.mu.Lock()
			fx.boardDone = r.URL.Query().Get("done")
			fx.boardProject = r.URL.Query().Get("project")
			project := fx.boardProject
			fx.mu.Unlock()
			selected := tasks
			if project != "" {
				selected = nil
				for _, task := range tasks {
					if task["project"] == project {
						selected = append(selected, task)
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tasks": selected})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/tasks/"):
			escaped := strings.TrimPrefix(r.URL.EscapedPath(), "/api/tasks/")
			ref, err := url.PathUnescape(escaped)
			if err != nil {
				http.Error(w, "bad ref", http.StatusBadRequest)
				return
			}
			fx.mu.Lock()
			fx.detailRequests = append(fx.detailRequests, ref)
			fx.mu.Unlock()
			detail, ok := details[ref]
			if !ok {
				http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(detail)
		default:
			http.Error(w, "unexpected route "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func readGolden(t *testing.T, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	return string(body)
}

func TestExportMarkdownGolden(t *testing.T) {
	fx := &exportFixture{}
	srv := newExportServer(t, fx)
	var out, errb bytes.Buffer
	code := Main([]string{"export", "--server", srv.URL}, &out, &errb, noEnv, "dev")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errb.String())
	}
	if errb.Len() != 0 {
		t.Errorf("stderr = %q, want empty", errb.String())
	}
	want := readGolden(t, "export.md")
	if out.String() != want {
		t.Errorf("markdown export mismatch\n--- got ---\n%s\n--- want ---\n%s", out.String(), want)
	}
	if fx.tasksAll != "true" {
		t.Errorf("export all query = %q, want true", fx.tasksAll)
	}
	if fx.tasksProject != "" {
		t.Errorf("export project query = %q, want empty", fx.tasksProject)
	}
	if fx.boardDone != "" {
		t.Errorf("legacy board endpoint used (%q), want export read /api/tasks?all=true", fx.boardDone)
	}
	wantRefs := []string{"zeta#1", "zeta#2", "zeta#3", "alpha#1", "alpha#2"}
	if !reflect.DeepEqual(fx.detailRequests, wantRefs) {
		t.Errorf("detail request order = %v, want %v", fx.detailRequests, wantRefs)
	}
}

func TestExportJSONGolden(t *testing.T) {
	fx := &exportFixture{}
	srv := newExportServer(t, fx)
	var out, errb bytes.Buffer
	code := Main([]string{"export", "-f", "json", "--server", srv.URL}, &out, &errb, noEnv, "dev")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errb.String())
	}
	want := readGolden(t, "export.json")
	if out.String() != want {
		t.Errorf("json export mismatch\n--- got ---\n%s\n--- want ---\n%s", out.String(), want)
	}
}

func TestExportProjectFilterAndOutputFile(t *testing.T) {
	fx := &exportFixture{}
	srv := newExportServer(t, fx)
	tmp := t.TempDir()
	outFile := filepath.Join(tmp, "zeta.md")
	var out, errb bytes.Buffer
	code := Main([]string{"export", "-p", "zeta", "-o", outFile, "--server", srv.URL}, &out, &errb, noEnv, "dev")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errb.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty when -o is used", out.String())
	}
	if errb.Len() != 0 {
		t.Errorf("stderr = %q", errb.String())
	}
	if fx.tasksProject != "zeta" {
		t.Errorf("export project query = %q, want zeta", fx.tasksProject)
	}
	body, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read output file: %v", err)
	}
	text := string(body)
	if !strings.Contains(text, "zeta#1") || !strings.Contains(text, "zeta#2") || !strings.Contains(text, "zeta#3") {
		t.Errorf("filtered export missing zeta tasks:\n%s", text)
	}
	if strings.Contains(text, "alpha#1") || strings.Contains(text, "alpha#2") {
		t.Errorf("filtered export leaked alpha tasks:\n%s", text)
	}
	if fx.tasksAll != "true" {
		t.Errorf("export all query = %q, want true", fx.tasksAll)
	}
}

func TestExportInvalidFormatIsUsageError(t *testing.T) {
	var out, errb bytes.Buffer
	code := Main([]string{"export", "-f", "xml"}, &out, &errb, noEnv, "dev")
	if code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out.String())
	}
	if !strings.Contains(errb.String(), "usage:") {
		t.Errorf("stderr = %q, want usage", errb.String())
	}
}

func TestMCPOutputContainsURLAndSnippets(t *testing.T) {
	var out, errb bytes.Buffer
	code := Main([]string{"mcp", "--server", "http://pi.local:4242/"}, &out, &errb, noEnv, "dev")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errb.String())
	}
	text := out.String()
	for _, want := range []string{
		"http://pi.local:4242/mcp",
		"claude mcp add --transport http",
		"~/.codex/config.toml",
		"~/.gemini/settings.json",
		"httpUrl",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("mcp output missing %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "http://pi.local:4242/mcp\"") || !strings.Contains(text, "\"httpUrl\": \"http://pi.local:4242/mcp\"") {
		t.Errorf("mcp output missing proper URL forms:\n%s", text)
	}
}

func TestMCPDefaultsAndEnvPrecedence(t *testing.T) {
	var out, errb bytes.Buffer
	code := Main([]string{"mcp"}, &out, &errb, envMap(map[string]string{"TSUGI_SERVER_URL": "http://envhost:9000"}), "dev")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errb.String())
	}
	if !strings.Contains(out.String(), "http://envhost:9000/mcp") {
		t.Errorf("mcp env output missing env URL:\n%s", out.String())
	}

	out.Reset()
	errb.Reset()
	code = Main([]string{"mcp"}, &out, &errb, noEnv, "dev")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errb.String())
	}
	if !strings.Contains(out.String(), "http://localhost:4242/mcp") {
		t.Errorf("mcp default output missing default URL:\n%s", out.String())
	}
}

func TestVersion(t *testing.T) {
	var out, errb bytes.Buffer
	code := Main([]string{"--version"}, &out, &errb, noEnv, "1.2.3")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errb.String())
	}
	if out.String() != "tsugi 1.2.3\n" {
		t.Errorf("stdout = %q, want %q", out.String(), "tsugi 1.2.3\n")
	}
	if errb.Len() != 0 {
		t.Errorf("stderr = %q, want empty", errb.String())
	}
}

func TestUnknownAndRemovedSubcommandsExitTwo(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer srv.Close()
	env := envMap(map[string]string{"TSUGI_SERVER_URL": srv.URL})

	for _, sub := range []string{"connect", "share", "join", "sync", "service", "update", "bogus", ""} {
		t.Run("sub="+sub, func(t *testing.T) {
			args := []string{}
			if sub != "" {
				args = append(args, sub)
			}
			var out, errb bytes.Buffer
			code := Main(args, &out, &errb, env, "dev")
			if code != 2 {
				t.Fatalf("code = %d, want 2 (stderr=%q)", code, errb.String())
			}
			if out.Len() != 0 {
				t.Errorf("stdout = %q, want empty", out.String())
			}
			if !strings.Contains(errb.String(), "usage:") {
				t.Errorf("stderr = %q, want usage", errb.String())
			}
		})
	}
	if hits != 0 {
		t.Errorf("server hits = %d, want 0", hits)
	}
}

func TestAddUsageErrors(t *testing.T) {
	tests := [][]string{
		{"add"},
		{"add", "title", "extra"},
		{"add", "title", "--bogus"},
		{"export", "extra"},
	}
	for _, args := range tests {
		var out, errb bytes.Buffer
		code := Main(args, &out, &errb, noEnv, "dev")
		if code != 2 {
			t.Errorf("args %v: code = %d, want 2 (stderr=%q)", args, code, errb.String())
		}
		if out.Len() != 0 {
			t.Errorf("args %v: stdout = %q, want empty", args, out.String())
		}
		if !strings.Contains(errb.String(), "usage:") {
			t.Errorf("args %v: stderr = %q, want usage", args, errb.String())
		}
	}
}

func TestExportIncludesHiddenColumnTasksFromAllStatusesRead(t *testing.T) {
	tasks := []map[string]any{
		{"id": 1, "project": "zeta", "number": 1, "ref": "zeta#1", "title": "Todo visible", "status": "todo", "human": false, "created_at": "2026-01-02T03:04:05Z", "updated_at": "2026-01-02T03:05:05Z"},
		{"id": 2, "project": "zeta", "number": 2, "ref": "zeta#2", "title": "Backlog hidden", "status": "backlog", "human": false, "created_at": "2026-01-02T03:06:05Z", "updated_at": "2026-01-02T03:07:05Z"},
		{"id": 3, "project": "zeta", "number": 3, "ref": "zeta#3", "title": "Closed hidden", "status": "closed", "human": false, "created_at": "2026-01-02T03:08:05Z", "updated_at": "2026-01-02T03:09:05Z"},
	}
	byRef := map[string]map[string]any{}
	for _, task := range tasks {
		byRef[task["ref"].(string)] = task
	}
	var (
		mu          sync.Mutex
		tasksAll    string
		boardCalled bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/projects":
			_, _ = io.WriteString(w, `{"projects":[{"id":1,"slug":"zeta","name":"Zeta","archived":false,"position":0,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks":
			all := r.URL.Query().Get("all")
			mu.Lock()
			tasksAll = all
			mu.Unlock()
			if all != "true" {
				http.Error(w, `{"error":"all=true is required"}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tasks": tasks})
		case r.Method == http.MethodGet && r.URL.Path == "/api/board":
			mu.Lock()
			boardCalled = true
			mu.Unlock()
			// Hidden columns excluded: only the todo task is present.
			_ = json.NewEncoder(w).Encode(map[string]any{"tasks": tasks[:1]})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/tasks/"):
			escaped := strings.TrimPrefix(r.URL.EscapedPath(), "/api/tasks/")
			ref, err := url.PathUnescape(escaped)
			if err != nil {
				http.Error(w, "bad ref", http.StatusBadRequest)
				return
			}
			task, ok := byRef[ref]
			if !ok {
				http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"task": task, "comments": []any{}, "waits_on": []string{}, "blocks": []string{},
			})
		default:
			http.Error(w, "unexpected route "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	var out, errb bytes.Buffer
	code := Main([]string{"export", "-f", "json", "--server", srv.URL}, &out, &errb, noEnv, "dev")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errb.String())
	}
	var exported struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	if err := json.Unmarshal(out.Bytes(), &exported); err != nil {
		t.Fatalf("decode export json: %v\n%s", err, out.String())
	}
	gotRefs := map[string]bool{}
	for _, task := range exported.Tasks {
		gotRefs[task.Ref] = true
	}
	for _, want := range []string{"zeta#1", "zeta#2", "zeta#3"} {
		if !gotRefs[want] {
			t.Errorf("export missing %s (all statuses required): %v", want, gotRefs)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if tasksAll != "true" {
		t.Errorf("GET /api/tasks all query = %q, want true", tasksAll)
	}
	if boardCalled {
		t.Errorf("export used /api/board instead of /api/tasks?all=true")
	}
}

func TestExportFallsBackToBoardWhenAllStatusesReadUnavailable(t *testing.T) {
	task := map[string]any{
		"id": 7, "project": "alpha", "number": 1, "ref": "alpha#1",
		"title": "Fallback task", "status": "todo", "human": false,
		"created_at": "2026-01-02T03:04:05Z", "updated_at": "2026-01-02T03:05:05Z",
	}
	var (
		mu         sync.Mutex
		tasksHits  int
		boardDone  string
		boardCalls int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/projects":
			_, _ = io.WriteString(w, `{"projects":[{"id":1,"slug":"alpha","name":"Alpha","archived":false,"position":0,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks":
			mu.Lock()
			tasksHits++
			mu.Unlock()
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		case r.Method == http.MethodGet && r.URL.Path == "/api/board":
			mu.Lock()
			boardCalls++
			boardDone = r.URL.Query().Get("done")
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"tasks": []map[string]any{task}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/tasks/"):
			escaped := strings.TrimPrefix(r.URL.EscapedPath(), "/api/tasks/")
			ref, err := url.PathUnescape(escaped)
			if err != nil || ref != "alpha#1" {
				http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"task": task, "comments": []any{}, "waits_on": []string{}, "blocks": []string{},
			})
		default:
			http.Error(w, "unexpected route "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	var out, errb bytes.Buffer
	code := Main([]string{"export", "-f", "md", "--server", srv.URL}, &out, &errb, noEnv, "dev")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errb.String())
	}
	if !strings.Contains(out.String(), "alpha#1") || !strings.Contains(out.String(), "Fallback task") {
		t.Fatalf("fallback export missing task:\n%s", out.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if tasksHits == 0 {
		t.Errorf("export never attempted /api/tasks?all=true")
	}
	if boardCalls != 1 || boardDone != "all" {
		t.Errorf("fallback board calls=%d done=%q, want 1 call with done=all", boardCalls, boardDone)
	}
}

func TestMarkdownExportIncludesDueDate(t *testing.T) {
	var b strings.Builder
	task := service.TaskOut{
		ID: 1, Project: "api", Number: 2, Ref: "api#2",
		Title: "Ship it", Status: "todo", DueDate: "2027-03-04",
	}
	writeMarkdownTask(&b, task, nil)
	if !strings.Contains(b.String(), "- Due: 2027-03-04\n") {
		t.Fatalf("markdown export missing due date:\n%s", b.String())
	}
}

func TestMarkdownExportMarksArchivedTask(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	var b strings.Builder
	task := service.TaskOut{
		ID: 1, Project: "api", Number: 2, Ref: "api#2",
		Title: "Old", Status: "todo", ArchivedAt: &at,
	}
	writeMarkdownTask(&b, task, nil)
	if !strings.Contains(b.String(), "- Archived: yes\n") {
		t.Fatalf("markdown export missing archived marker:\n%s", b.String())
	}
}
