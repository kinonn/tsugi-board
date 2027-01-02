package mcpserver_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tsugi-board/internal/mcpserver"
	"tsugi-board/internal/service"
	"tsugi-board/internal/store"
)

type testEnv struct {
	t      *testing.T
	svc    *service.Service
	srv    *httptest.Server
	client *mcp.ClientSession
}

func newTestEnv(t *testing.T, clientName string) *testEnv {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "tsugi.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(st)
	srv := httptest.NewServer(mcpserver.New(svc))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: clientName, Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL}, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return &testEnv{t: t, svc: svc, srv: srv, client: session}
}

func (e *testEnv) call(name string, args map[string]any) (*mcp.CallToolResult, string) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var paramsArgs any = args
	if args == nil {
		paramsArgs = map[string]any{}
	}
	res, err := e.client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: paramsArgs})
	if err != nil {
		e.t.Fatalf("CallTool(%s) protocol error: %v", name, err)
	}
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return res, strings.Join(parts, "\n")
}

func (e *testEnv) callOK(name string, args map[string]any, out any) string {
	e.t.Helper()
	res, text := e.call(name, args)
	if res.IsError {
		e.t.Fatalf("tool %s returned isError: %s", name, text)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(text), out); err != nil {
			e.t.Fatalf("tool %s result %q is not JSON: %v", name, text, err)
		}
	}
	return text
}

func (e *testEnv) callErr(name string, args map[string]any) string {
	e.t.Helper()
	res, text := e.call(name, args)
	if !res.IsError {
		e.t.Fatalf("tool %s succeeded, want isError result; content=%s", name, text)
	}
	return text
}

func (e *testEnv) createProject(name string) string {
	e.t.Helper()
	p, err := e.svc.CreateProject(context.Background(), name)
	if err != nil {
		e.t.Fatalf("CreateProject(%q): %v", name, err)
	}
	return p.Slug
}

func TestToolsListExactlyEight(t *testing.T) {
	env := newTestEnv(t, "claude-code")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := env.client.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	want := map[string]bool{
		"list_projects": true,
		"list_tasks":    true,
		"get_task":      true,
		"next_task":     true,
		"add_task":      true,
		"update_task":   true,
		"claim_task":    true,
		"release_task":  true,
	}
	if len(res.Tools) != len(want) {
		t.Fatalf("tools count = %d, want %d: %v", len(res.Tools), len(want), toolNames(res.Tools))
	}
	var updateDesc, getDesc string
	for _, tool := range res.Tools {
		if !want[tool.Name] {
			t.Fatalf("unexpected tool %q (got %v)", tool.Name, toolNames(res.Tools))
		}
		delete(want, tool.Name)
		if strings.TrimSpace(tool.Description) == "" {
			t.Errorf("tool %s has empty description", tool.Name)
		}
		if tool.Name == "update_task" {
			updateDesc = tool.Description
		}
		if tool.Name == "get_task" {
			getDesc = tool.Description
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing tools: %v", want)
	}
	for _, phrase := range []string{
		"Completed", "Remaining", "Verified", "Next step",
		"review", "escalated", "comment", "resume",
	} {
		if !strings.Contains(updateDesc, phrase) {
			t.Errorf("update_task description missing handoff guidance %q: %s", phrase, updateDesc)
		}
	}
	if !strings.Contains(strings.ToLower(getDesc), "resume") {
		t.Errorf("get_task description missing resume guidance: %s", getDesc)
	}
}

func toolNames(tools []*mcp.Tool) []string {
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Name)
	}
	return out
}

func TestAddNextUpdateGetHandoffRoundTrip(t *testing.T) {
	env := newTestEnv(t, "claude-code")
	env.createProject("API")

	var added service.TaskOut
	env.callOK("add_task", map[string]any{
		"project":     "api",
		"title":       "Fix bug",
		"description": "details",
		"tags":        []string{"bug"},
		"url":         "https://example.test/1",
		"priority":    "P1",
		"status":      "todo",
		"human":       false,
	}, &added)
	if added.Ref != "api#1" || added.Title != "Fix bug" || added.Status != store.StatusTodo {
		t.Fatalf("added task = %+v", added)
	}
	if added.Priority == nil || *added.Priority != "P1" {
		t.Fatalf("added priority = %v, want P1", added.Priority)
	}
	if len(added.Tags) != 1 || added.Tags[0] != "bug" {
		t.Fatalf("added tags = %v", added.Tags)
	}

	var next struct {
		Task  *service.TaskOut `json:"task"`
		Claim string           `json:"claim"`
	}
	env.callOK("next_task", map[string]any{"project": "api"}, &next)
	if next.Task == nil {
		t.Fatal("next_task returned null task, want claimed task")
	}
	if next.Task.Ref != added.Ref || next.Task.Status != store.StatusDoing {
		t.Fatalf("claimed task = %+v", next.Task)
	}
	if next.Task.TakenBy != "claude-code" {
		t.Fatalf("taken_by = %q, want claude-code", next.Task.TakenBy)
	}
	if next.Claim == "" || !next.Task.Claimed {
		t.Fatalf("next_task claim = %q task.claimed=%v, want keyed claim", next.Claim, next.Task.Claimed)
	}

	comment := "Completed: fixed parser\nRemaining: none\nVerified: go test\nNext step: human review"
	var updated service.TaskOut
	env.callOK("update_task", map[string]any{
		"ref":       added.Ref,
		"status":    "review",
		"escalated": true,
		"comment":   comment,
		"claim":     next.Claim,
	}, &updated)
	if updated.Status != store.StatusReview || !updated.Escalated {
		t.Fatalf("updated task = %+v, want review+escalated", updated)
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
	env.callOK("get_task", map[string]any{"ref": added.Ref}, &detail)
	if detail.Task.Ref != added.Ref || detail.Task.Status != store.StatusReview || !detail.Task.Escalated {
		t.Fatalf("get_task task = %+v", detail.Task)
	}
	if len(detail.Comments) != 1 {
		t.Fatalf("get_task comments = %+v, want 1", detail.Comments)
	}
	if detail.Comments[0].Author != "claude-code" || detail.Comments[0].Body != comment {
		t.Fatalf("comment = %+v", detail.Comments[0])
	}
	if detail.WaitsOn == nil || len(detail.WaitsOn) != 0 {
		t.Fatalf("waits_on = %#v, want empty array", detail.WaitsOn)
	}
	if detail.Blocks == nil || len(detail.Blocks) != 0 {
		t.Fatalf("blocks = %#v, want empty array", detail.Blocks)
	}
}

func TestGetTaskWaitsOnAndBlocksPublicRefs(t *testing.T) {
	env := newTestEnv(t, "agent-one")
	env.createProject("API")

	var first, second service.TaskOut
	env.callOK("add_task", map[string]any{"project": "api", "title": "First"}, &first)
	env.callOK("add_task", map[string]any{
		"project":  "api",
		"title":    "Second",
		"waits_on": []string{first.Ref},
	}, &second)

	type detailOut struct {
		Task    service.TaskOut `json:"task"`
		WaitsOn []string        `json:"waits_on"`
		Blocks  []string        `json:"blocks"`
	}
	var d1, d2 detailOut
	env.callOK("get_task", map[string]any{"ref": first.Ref}, &d1)
	env.callOK("get_task", map[string]any{"ref": second.Ref}, &d2)
	if len(d1.WaitsOn) != 0 || len(d1.Blocks) != 1 || d1.Blocks[0] != second.Ref {
		t.Fatalf("first detail waits_on=%v blocks=%v, want blocks [%s]", d1.WaitsOn, d1.Blocks, second.Ref)
	}
	if len(d2.WaitsOn) != 1 || d2.WaitsOn[0] != first.Ref || len(d2.Blocks) != 0 {
		t.Fatalf("second detail waits_on=%v blocks=%v, want waits_on [%s]", d2.WaitsOn, d2.Blocks, first.Ref)
	}
}

func TestListProjectsExcludesArchivedWithNoOpenTasks(t *testing.T) {
	env := newTestEnv(t, "claude-code")
	env.createProject("Alpha")
	beta := env.createProject("Beta")
	gamma := env.createProject("Gamma")
	ctx := context.Background()
	if _, err := env.svc.CreateTask(ctx, service.CreateInput{
		Project: gamma, Title: "open", Status: store.StatusTodo,
	}, "human"); err != nil {
		t.Fatalf("CreateTask open: %v", err)
	}
	if _, err := env.svc.CreateTask(ctx, service.CreateInput{
		Project: gamma, Title: "done", Status: store.StatusDone,
	}, "human"); err != nil {
		t.Fatalf("CreateTask done: %v", err)
	}
	if _, err := env.svc.ArchiveProject(ctx, beta, "human"); err != nil {
		t.Fatalf("ArchiveProject beta: %v", err)
	}
	if _, err := env.svc.ArchiveProject(ctx, gamma, "human"); err != nil {
		t.Fatalf("ArchiveProject gamma: %v", err)
	}

	var out struct {
		Projects []struct {
			Slug      string `json:"slug"`
			Name      string `json:"name"`
			Archived  bool   `json:"archived"`
			OpenCount int    `json:"open_count"`
		} `json:"projects"`
	}
	env.callOK("list_projects", nil, &out)
	if len(out.Projects) != 2 {
		t.Fatalf("projects = %+v, want alpha and gamma", out.Projects)
	}
	bySlug := map[string]int{}
	for i, p := range out.Projects {
		bySlug[p.Slug] = i
	}
	alphaIdx, ok := bySlug["alpha"]
	if !ok {
		t.Fatalf("alpha missing from %+v", out.Projects)
	}
	if alpha := out.Projects[alphaIdx]; alpha.Archived || alpha.OpenCount != 0 || alpha.Name != "Alpha" {
		t.Fatalf("alpha entry = %+v", alpha)
	}
	gammaIdx, ok := bySlug["gamma"]
	if !ok {
		t.Fatalf("gamma missing from %+v", out.Projects)
	}
	if archivedGamma := out.Projects[gammaIdx]; !archivedGamma.Archived || archivedGamma.OpenCount != 1 {
		t.Fatalf("gamma entry = %+v", archivedGamma)
	}
	if _, found := bySlug["beta"]; found {
		t.Fatalf("archived project beta with no open tasks was returned: %+v", out.Projects)
	}
}

func TestListTasksHonoursDoneExclusionAndHiddenFilter(t *testing.T) {
	env := newTestEnv(t, "claude-code")
	slug := env.createProject("API")
	ctx := context.Background()
	if _, err := env.svc.CreateTask(ctx, service.CreateInput{
		Project: slug, Title: "open", Tags: []string{"bug"},
	}, "human"); err != nil {
		t.Fatalf("CreateTask open: %v", err)
	}
	if _, err := env.svc.CreateTask(ctx, service.CreateInput{
		Project: slug, Title: "finished", Status: store.StatusDone,
	}, "human"); err != nil {
		t.Fatalf("CreateTask done: %v", err)
	}

	var listed struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.callOK("list_tasks", map[string]any{"project": "api"}, &listed)
	if len(listed.Tasks) != 1 || listed.Tasks[0].Title != "open" {
		t.Fatalf("list_tasks default = %+v, want only open task", listed.Tasks)
	}
	listed.Tasks = nil
	env.callOK("list_tasks", map[string]any{"project": "api", "filter": "status:all"}, &listed)
	if len(listed.Tasks) != 2 {
		t.Fatalf("list_tasks status:all = %+v, want 2 tasks", listed.Tasks)
	}

	hidden := []string{"tags"}
	if _, err := env.svc.SetSettings(ctx, service.SettingsPatch{HiddenProperties: &hidden}, "human"); err != nil {
		t.Fatalf("SetSettings: %v", err)
	}
	listed.Tasks = nil
	env.callOK("list_tasks", map[string]any{"project": "api", "filter": "tag:bug"}, &listed)
	if len(listed.Tasks) != 0 {
		t.Fatalf("hidden tag filter leaked tasks: %+v", listed.Tasks)
	}
	listed.Tasks = nil
	env.callOK("list_tasks", map[string]any{"project": "api"}, &listed)
	if len(listed.Tasks) != 1 || len(listed.Tasks[0].Tags) != 0 {
		t.Fatalf("hidden tags not omitted from TaskOut: %+v", listed.Tasks)
	}
}

func TestNextTaskNoEligibleReturnsNullTask(t *testing.T) {
	env := newTestEnv(t, "claude-code")
	env.createProject("API")
	text := env.callOK("next_task", map[string]any{"project": "api"}, nil)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		t.Fatalf("next_task result %q not JSON: %v", text, err)
	}
	v, ok := raw["task"]
	if !ok || strings.TrimSpace(string(v)) != "null" {
		t.Fatalf("next_task = %s, want {task:null}", text)
	}
}

func TestUpdateTaskRefusalsAreAtomicToolErrors(t *testing.T) {
	env := newTestEnv(t, "claude-code")
	env.createProject("API")
	var added service.TaskOut
	env.callOK("add_task", map[string]any{"project": "api", "title": "Task"}, &added)

	oversize := strings.Repeat("x", 16385)
	msg := env.callErr("update_task", map[string]any{
		"ref": added.Ref, "status": "review", "comment": oversize,
	})
	if !strings.Contains(msg, "comment exceeds 16384 bytes") {
		t.Fatalf("oversize error = %q, want service sentinel message", msg)
	}
	msg = env.callErr("update_task", map[string]any{"ref": added.Ref})
	if !strings.Contains(msg, "empty update") {
		t.Fatalf("empty update error = %q, want service validation message", msg)
	}
	msg = env.callErr("update_task", map[string]any{"ref": added.Ref, "comment": ""})
	if !strings.Contains(msg, "empty comment") {
		t.Fatalf("empty comment error = %q, want service validation message", msg)
	}

	var detail struct {
		Task     service.TaskOut      `json:"task"`
		Comments []service.CommentOut `json:"comments"`
	}
	env.callOK("get_task", map[string]any{"ref": added.Ref}, &detail)
	if detail.Task.Status != store.StatusTodo || detail.Task.Escalated {
		t.Fatalf("task mutated by refused update: %+v", detail.Task)
	}
	if len(detail.Comments) != 0 {
		t.Fatalf("comments saved by refused update: %+v", detail.Comments)
	}
}

func TestHiddenTagsAddTaskReturnsToolError(t *testing.T) {
	env := newTestEnv(t, "claude-code")
	env.createProject("API")
	ctx := context.Background()
	hidden := []string{"tags"}
	if _, err := env.svc.SetSettings(ctx, service.SettingsPatch{HiddenProperties: &hidden}, "human"); err != nil {
		t.Fatalf("SetSettings: %v", err)
	}
	msg := env.callErr("add_task", map[string]any{
		"project": "api", "title": "Task", "tags": []string{"bug"},
	})
	if !strings.Contains(msg, "hidden property") || !strings.Contains(msg, "tags") {
		t.Fatalf("hidden tags error = %q, want hidden property: tags", msg)
	}
	var listed struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.callOK("list_tasks", map[string]any{"project": "api"}, &listed)
	if len(listed.Tasks) != 0 {
		t.Fatalf("hidden-tag add_task created a task: %+v", listed.Tasks)
	}
}

func TestNextTaskClientNameFallback(t *testing.T) {
	env := newTestEnv(t, "")
	env.createProject("API")
	var added service.TaskOut
	env.callOK("add_task", map[string]any{"project": "api", "title": "Task"}, &added)
	var next struct {
		Task *service.TaskOut `json:"task"`
	}
	env.callOK("next_task", map[string]any{"project": "api"}, &next)
	if next.Task == nil || next.Task.TakenBy != "agent" {
		t.Fatalf("next_task fallback taken_by = %+v, want agent", next.Task)
	}
}

func TestDueDateAddUpdateAndFilterViaMCP(t *testing.T) {
	env := newTestEnv(t, "claude-code")
	env.createProject("API")

	var added service.TaskOut
	env.callOK("add_task", map[string]any{
		"project": "api", "title": "Dated", "due_date": "2027-03-04",
	}, &added)
	if added.DueDate != "2027-03-04" {
		t.Fatalf("add_task due_date = %q, want 2027-03-04", added.DueDate)
	}
	// Invalid due_date is a tool error and saves nothing.
	if msg := env.callErr("update_task", map[string]any{
		"ref": added.Ref, "due_date": "2027-13-40",
	}); !strings.Contains(msg, "due_date") {
		t.Fatalf("invalid due_date error = %q, want mention of due_date", msg)
	}
	var updated service.TaskOut
	env.callOK("update_task", map[string]any{
		"ref": added.Ref, "due_date": "2027-03-01",
	}, &updated)
	if updated.DueDate != "2027-03-01" {
		t.Fatalf("update_task due_date = %q, want 2027-03-01", updated.DueDate)
	}
	var listed struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.callOK("list_tasks", map[string]any{
		"project": "api", "filter": "due:<=2027-03-01",
	}, &listed)
	if len(listed.Tasks) != 1 || listed.Tasks[0].DueDate != "2027-03-01" {
		t.Fatalf("list_tasks due filter = %+v", listed.Tasks)
	}
	var cleared service.TaskOut
	env.callOK("update_task", map[string]any{
		"ref": added.Ref, "due_date": "",
	}, &cleared)
	if cleared.DueDate != "" {
		t.Fatalf("cleared due_date = %q, want empty", cleared.DueDate)
	}
}

func TestTaskArchiveViaMCP(t *testing.T) {
	env := newTestEnv(t, "claude-code")
	env.createProject("API")
	var added service.TaskOut
	env.callOK("add_task", map[string]any{"project": "api", "title": "Archivable"}, &added)

	var archived service.TaskOut
	env.callOK("update_task", map[string]any{"ref": added.Ref, "archived": true}, &archived)
	if archived.ArchivedAt == nil {
		t.Fatalf("update_task archived missing archived_at: %+v", archived)
	}
	var listed struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.callOK("list_tasks", map[string]any{"project": "api"}, &listed)
	if len(listed.Tasks) != 0 {
		t.Fatalf("default list_tasks included archived task: %+v", listed.Tasks)
	}
	env.callOK("list_tasks", map[string]any{"project": "api", "filter": "is:archived"}, &listed)
	if len(listed.Tasks) != 1 || listed.Tasks[0].Ref != added.Ref {
		t.Fatalf("list_tasks is:archived = %+v, want %s", listed.Tasks, added.Ref)
	}
	var detail struct {
		Task service.TaskOut `json:"task"`
	}
	env.callOK("get_task", map[string]any{"ref": added.Ref}, &detail)
	if detail.Task.ArchivedAt == nil {
		t.Fatalf("get_task archived task missing archived_at: %+v", detail.Task)
	}
	var restored service.TaskOut
	env.callOK("update_task", map[string]any{"ref": added.Ref, "archived": false}, &restored)
	if restored.ArchivedAt != nil {
		t.Fatalf("restored task still has archived_at: %+v", restored)
	}
}

func TestClaimsViaMCP(t *testing.T) {
	env := newTestEnv(t, "claude-code")
	env.createProject("API")
	var first, second service.TaskOut
	env.callOK("add_task", map[string]any{"project": "api", "title": "First"}, &first)
	env.callOK("add_task", map[string]any{"project": "api", "title": "Second"}, &second)

	// next_task returns a claim key; mutating update without it is refused.
	var next struct {
		Task  *service.TaskOut `json:"task"`
		Claim string           `json:"claim"`
	}
	env.callOK("next_task", map[string]any{"project": "api"}, &next)
	if next.Task == nil || next.Claim == "" || !next.Task.Claimed {
		t.Fatalf("next_task claim = %+v key=%q", next.Task, next.Claim)
	}
	ref := next.Task.Ref
	if msg := env.callErr("update_task", map[string]any{"ref": ref, "title": "Hijack"}); !strings.Contains(msg, "claimed") {
		t.Fatalf("locked update error = %q, want claimed message", msg)
	}
	// Comment-only update is allowed without key.
	env.callOK("update_task", map[string]any{"ref": ref, "comment": "peer note"}, nil)
	var blocked service.TaskOut
	env.callOK("update_task", map[string]any{
		"ref": ref, "claim": next.Claim, "blocked": true, "title": "First v2",
	}, &blocked)
	if !blocked.Blocked || !blocked.Claimed || blocked.Title != "First v2" {
		t.Fatalf("claimed update = %+v", blocked)
	}
	var filtered struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	env.callOK("list_tasks", map[string]any{"project": "api", "filter": "is:blocked"}, &filtered)
	if len(filtered.Tasks) != 1 || filtered.Tasks[0].Ref != ref {
		t.Fatalf("list_tasks is:blocked = %+v", filtered.Tasks)
	}
	// Releasing with the key hands it back to the queue.
	var released struct {
		Task service.TaskOut `json:"task"`
	}
	env.callOK("release_task", map[string]any{"ref": ref, "claim": next.Claim}, &released)
	if released.Task.Status != store.StatusTodo || released.Task.Claimed || released.Task.Blocked {
		t.Fatalf("released task = %+v", released.Task)
	}

	// claim_task claims a specific task; same client name without key cannot claim again.
	var claimed struct {
		Task  service.TaskOut `json:"task"`
		Claim string          `json:"claim"`
	}
	env.callOK("claim_task", map[string]any{"ref": second.Ref}, &claimed)
	if claimed.Claim == "" || !claimed.Task.Claimed || claimed.Task.Status != store.StatusDoing {
		t.Fatalf("claim_task = %+v key=%q", claimed.Task, claimed.Claim)
	}
	if msg := env.callErr("claim_task", map[string]any{"ref": second.Ref}); !strings.Contains(msg, "claimed") {
		t.Fatalf("duplicate claim error = %q, want claimed", msg)
	}
	var forced struct {
		Task  service.TaskOut `json:"task"`
		Claim string          `json:"claim"`
	}
	env.callOK("claim_task", map[string]any{"ref": second.Ref, "force": true}, &forced)
	if forced.Claim == "" || forced.Claim == claimed.Claim {
		t.Fatalf("force claim key = %q, want new key different from %q", forced.Claim, claimed.Claim)
	}
	if msg := env.callErr("update_task", map[string]any{"ref": second.Ref, "title": "Stale", "claim": claimed.Claim}); !strings.Contains(msg, "claimed") {
		t.Fatalf("stale key update error = %q, want claimed", msg)
	}
}
