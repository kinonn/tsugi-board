package store_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tsugi-board/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tsugi.db")
	s, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return s
}

func mustProject(t *testing.T, s *store.Store, name string) store.Project {
	t.Helper()
	p, err := s.CreateProject(context.Background(), name)
	if err != nil {
		t.Fatalf("CreateProject(%q): %v", name, err)
	}
	return p
}

func TestSlugifyAndUniqueSlugs(t *testing.T) {
	cases := map[string]string{
		"My API!":             "my-api",
		"  Hello,   World  ":  "hello-world",
		"":                    "project",
		"!!!":                 "project",
		"FOO_bar":             "foo-bar",
		"Über Café":           "über-café",
		"日本語 ボード":             "日本語-ボード",
		"--A--B--":            "a-b",
		"Version 2.0 Release": "version-2-0-release",
	}
	for in, want := range cases {
		if got := store.Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}

	s := openTestStore(t)

	p1 := mustProject(t, s, "My API!")
	if p1.Slug != "my-api" || p1.Name != "My API!" {
		t.Fatalf("p1 = %+v, want slug my-api name My API!", p1)
	}
	p2 := mustProject(t, s, "my api")
	if p2.Slug != "my-api-2" {
		t.Errorf("p2 slug = %q, want my-api-2", p2.Slug)
	}
	p3 := mustProject(t, s, "My API!")
	if p3.Slug != "my-api-3" {
		t.Errorf("p3 slug = %q, want my-api-3", p3.Slug)
	}
	p4 := mustProject(t, s, "project")
	if p4.Slug != "project" {
		t.Errorf("p4 slug = %q, want project", p4.Slug)
	}
	p5 := mustProject(t, s, "!!!")
	if p5.Slug != "project-2" {
		t.Errorf("p5 slug = %q, want project-2", p5.Slug)
	}
	if p1.ID == 0 || p1.CreatedAt.IsZero() || p1.UpdatedAt.IsZero() {
		t.Errorf("p1 missing id/timestamps: %+v", p1)
	}
	if p1.Position != 0 || p2.Position != 1 || p3.Position != 2 {
		t.Errorf("positions = %d,%d,%d, want 0,1,2", p1.Position, p2.Position, p3.Position)
	}
}

func TestNumberingNeverReused(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "API")

	create := func(title string) store.Task {
		t.Helper()
		task, err := s.CreateTask(ctx, store.Task{
			ProjectID: p.ID,
			Title:     title,
			Status:    store.StatusTodo,
		})
		if err != nil {
			t.Fatalf("CreateTask(%q): %v", title, err)
		}
		return task
	}

	t1 := create("one")
	if t1.Number != 1 {
		t.Fatalf("t1.Number = %d, want 1", t1.Number)
	}
	t2 := create("two")
	if t2.Number != 2 {
		t.Errorf("t2.Number = %d, want 2", t2.Number)
	}
	if err := s.DeleteTask(ctx, t2.ID); err != nil {
		t.Fatalf("DeleteTask: %v", err)
	}
	t3 := create("three")
	if t3.Number != 3 {
		t.Errorf("t3.Number = %d, want 3 (numbers never reused)", t3.Number)
	}

	view, err := s.GetTaskByRef(ctx, p.Slug, 1)
	if err != nil {
		t.Fatalf("GetTaskByRef: %v", err)
	}
	if view.Ref() != "api#1" || view.Task.Ref() != "api#1" {
		t.Errorf("refs = %q / %q, want api#1", view.Ref(), view.Task.Ref())
	}
	if _, err := s.GetTaskByRef(ctx, p.Slug, 2); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("GetTaskByRef deleted = %v, want ErrNotFound", err)
	}

	next, err := s.NextProjectNumber(ctx, p.ID)
	if err != nil {
		t.Fatalf("NextProjectNumber: %v", err)
	}
	if next != 4 {
		t.Errorf("NextProjectNumber = %d, want 4", next)
	}
	t4 := create("four")
	if t4.Number != 5 {
		t.Errorf("t4.Number = %d, want 5 after consuming 4", t4.Number)
	}
}

func TestMigrationsIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tsugi.db")

	s1, err := store.Open(path)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	p, err := s1.CreateProject(ctx, "Persisted")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if _, err := s1.CreateTask(ctx, store.Task{ProjectID: p.ID, Title: "keep me"}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	for i := 0; i < 2; i++ {
		s, err := store.Open(path)
		if err != nil {
			t.Fatalf("reopen %d: %v", i+1, err)
		}
		projects, err := s.ListProjects(ctx, true)
		if err != nil {
			t.Fatalf("ListProjects: %v", err)
		}
		if len(projects) != 1 || projects[0].Slug != "persisted" {
			t.Fatalf("projects after reopen %d = %+v", i+1, projects)
		}
		tasks, err := s.ListTasksByProject(ctx, p.ID)
		if err != nil {
			t.Fatalf("ListTasksByProject: %v", err)
		}
		if len(tasks) != 1 || tasks[0].Title != "keep me" {
			t.Fatalf("tasks after reopen %d = %+v", i+1, tasks)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("Close reopen %d: %v", i+1, err)
		}
	}
}

func TestDefaultSettings(t *testing.T) {
	ds := store.DefaultSettings()
	if ds.BacklogEnabled {
		t.Error("default BacklogEnabled = true, want false")
	}
	if ds.ClosedEnabled {
		t.Error("default ClosedEnabled = true, want false")
	}
	if !ds.PriorityEnabled {
		t.Error("default PriorityEnabled = false, want true")
	}
	if ds.EventsRetention != 1000 {
		t.Errorf("default EventsRetention = %d, want 1000", ds.EventsRetention)
	}
	if len(ds.HiddenProperties) != 0 {
		t.Errorf("default HiddenProperties = %v, want empty", ds.HiddenProperties)
	}
	if ds.Theme != "system" || ds.Language != "en" {
		t.Errorf("default theme/language = %q/%q, want system/en", ds.Theme, ds.Language)
	}

	s := openTestStore(t)
	ctx := context.Background()
	got, err := s.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if !reflect.DeepEqual(got, ds) {
		t.Errorf("persisted default settings = %+v, want %+v", got, ds)
	}

	want := got
	want.BacklogEnabled = true
	want.ClosedEnabled = true
	want.PriorityEnabled = false
	want.HiddenProperties = []string{"tags", "url"}
	want.Theme = "dark"
	want.Language = "zh"
	want.EventsRetention = 42
	if err := s.SaveSettings(ctx, want); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	again, err := s.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings after save: %v", err)
	}
	if !reflect.DeepEqual(again, want) {
		t.Errorf("saved settings = %+v, want %+v", again, want)
	}
}

func TestProjectLifecycleAndOrdering(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	p1 := mustProject(t, s, "Alpha")
	p2 := mustProject(t, s, "Beta")

	renamed, err := s.RenameProject(ctx, p1.Slug, "Alpha Renamed")
	if err != nil {
		t.Fatalf("RenameProject: %v", err)
	}
	if renamed.Slug != p1.Slug || renamed.Name != "Alpha Renamed" {
		t.Errorf("renamed = %+v, want slug %q name Alpha Renamed", renamed, p1.Slug)
	}

	archived, err := s.ArchiveProject(ctx, p1.Slug)
	if err != nil {
		t.Fatalf("ArchiveProject: %v", err)
	}
	if !archived.Archived {
		t.Error("ArchiveProject did not set Archived")
	}
	listed, err := s.ListProjects(ctx, false)
	if err != nil {
		t.Fatalf("ListProjects(false): %v", err)
	}
	if len(listed) != 1 || listed[0].Slug != "beta" {
		t.Errorf("ListProjects(false) = %+v, want only beta", listed)
	}
	all, err := s.ListProjects(ctx, true)
	if err != nil {
		t.Fatalf("ListProjects(true): %v", err)
	}
	if len(all) != 2 {
		t.Errorf("ListProjects(true) len = %d, want 2", len(all))
	}

	restored, err := s.RestoreProject(ctx, p1.Slug)
	if err != nil {
		t.Fatalf("RestoreProject: %v", err)
	}
	if restored.Archived {
		t.Error("RestoreProject did not clear Archived")
	}

	if err := s.ReorderProjects(ctx, []int64{p2.ID, p1.ID}); err != nil {
		t.Fatalf("ReorderProjects: %v", err)
	}
	ordered, err := s.ListProjects(ctx, true)
	if err != nil {
		t.Fatalf("ListProjects after reorder: %v", err)
	}
	if len(ordered) != 2 || ordered[0].ID != p2.ID || ordered[1].ID != p1.ID {
		t.Errorf("order = %+v, want p2 then p1", ordered)
	}
	if ordered[0].Position != 0 || ordered[1].Position != 1 {
		t.Errorf("positions = %d,%d, want 0,1", ordered[0].Position, ordered[1].Position)
	}

	// Archived projects with open tasks are still visible in the default list.
	if _, err := s.CreateTask(ctx, store.Task{ProjectID: p2.ID, Title: "open"}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, err := s.ArchiveProject(ctx, p2.Slug); err != nil {
		t.Fatalf("ArchiveProject p2: %v", err)
	}
	listed, err = s.ListProjects(ctx, false)
	if err != nil {
		t.Fatalf("ListProjects false archived-with-open: %v", err)
	}
	if len(listed) != 2 {
		t.Errorf("ListProjects(false) = %+v, want p2 (archived with open task) and p1", listed)
	}
	foundP2 := false
	for _, project := range listed {
		if project.ID == p2.ID {
			foundP2 = true
		}
	}
	if !foundP2 {
		t.Errorf("ListProjects(false) = %+v, want archived p2 with open task included", listed)
	}
}

func TestTasksCommentsImagesAndWaitsOnPersistence(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "API")
	prio := "P1"

	blocker, err := s.CreateTask(ctx, store.Task{
		ProjectID:   p.ID,
		Title:       "Blocker",
		Description: "blocks others",
		Status:      store.StatusTodo,
		Tags:        []string{"backend"},
		URL:         "https://example.test/issue/1",
		Human:       true,
		Escalated:   true,
		Position:    3,
	})
	if err != nil {
		t.Fatalf("CreateTask blocker: %v", err)
	}
	dependent, err := s.CreateTask(ctx, store.Task{
		ProjectID: p.ID,
		Title:     "Dependent",
		Status:    store.StatusReview,
		Tags:      []string{"needs review", "billing"},
		Priority:  &prio,
		TakenBy:   "agent-x",
		WaitsOn:   []int64{blocker.ID},
	})
	if err != nil {
		t.Fatalf("CreateTask dependent: %v", err)
	}

	got, err := s.GetTaskByID(ctx, dependent.ID)
	if err != nil {
		t.Fatalf("GetTaskByID: %v", err)
	}
	if got.ProjectSlug != p.Slug || got.Task.ProjectSlug != p.Slug || got.Ref() != "api#2" {
		t.Errorf("dependent slug/ref = %q/%q/%q, want api/api/api#2", got.ProjectSlug, got.Task.ProjectSlug, got.Ref())
	}
	if got.Title != "Dependent" || got.Status != store.StatusReview || got.TakenBy != "agent-x" {
		t.Errorf("dependent fields = %+v", got.Task)
	}
	if !reflect.DeepEqual(got.Tags, []string{"needs review", "billing"}) {
		t.Errorf("Tags = %v", got.Tags)
	}
	if got.Priority == nil || *got.Priority != "P1" {
		t.Errorf("Priority = %v, want P1", got.Priority)
	}
	if !reflect.DeepEqual(got.WaitsOn, []int64{blocker.ID}) {
		t.Errorf("WaitsOn = %v, want [%d]", got.WaitsOn, blocker.ID)
	}
	if got.CommentCount != 0 || got.ImageCount != 0 {
		t.Errorf("counts = %d/%d, want 0/0", got.CommentCount, got.ImageCount)
	}

	c1, err := s.AddComment(ctx, dependent.ID, "first comment", "human")
	if err != nil {
		t.Fatalf("AddComment: %v", err)
	}
	c2, err := s.AddComment(ctx, dependent.ID, "second comment", "agent-x")
	if err != nil {
		t.Fatalf("AddComment 2: %v", err)
	}
	if c1.ID == 0 || c1.TaskID != dependent.ID || c1.Body != "first comment" || c1.Author != "human" || c1.CreatedAt.IsZero() {
		t.Errorf("c1 = %+v", c1)
	}
	comments, err := s.ListComments(ctx, dependent.ID)
	if err != nil {
		t.Fatalf("ListComments: %v", err)
	}
	if len(comments) != 2 || comments[0].ID != c1.ID || comments[1].ID != c2.ID {
		t.Errorf("comments = %+v", comments)
	}

	img, err := s.AddImage(ctx, dependent.ID, "diagram.png")
	if err != nil {
		t.Fatalf("AddImage: %v", err)
	}
	if img.ID == 0 || img.TaskID != dependent.ID || img.Filename != "diagram.png" {
		t.Errorf("img = %+v", img)
	}
	images, err := s.ListImages(ctx, dependent.ID)
	if err != nil {
		t.Fatalf("ListImages: %v", err)
	}
	if len(images) != 1 || images[0].Filename != "diagram.png" {
		t.Errorf("images = %+v", images)
	}

	got, err = s.GetTaskByID(ctx, dependent.ID)
	if err != nil {
		t.Fatalf("GetTaskByID counts: %v", err)
	}
	if got.CommentCount != 2 || got.ImageCount != 1 {
		t.Errorf("counts = %d/%d, want 2/1", got.CommentCount, got.ImageCount)
	}

	// UpdateTaskRow replaces mutable fields and waits_on edges.
	got.Title = "Dependent updated"
	got.Status = store.StatusDoing
	got.Tags = []string{"updated"}
	got.Priority = nil
	got.WaitsOn = nil
	if err := s.UpdateTaskRow(ctx, got.Task); err != nil {
		t.Fatalf("UpdateTaskRow: %v", err)
	}
	after, err := s.GetTaskByID(ctx, dependent.ID)
	if err != nil {
		t.Fatalf("GetTaskByID after update: %v", err)
	}
	if after.Title != "Dependent updated" || after.Status != store.StatusDoing || after.Priority != nil {
		t.Errorf("after update = %+v", after.Task)
	}
	if len(after.WaitsOn) != 0 {
		t.Errorf("WaitsOn after update = %v, want empty", after.WaitsOn)
	}

	// Re-add an edge, then delete the blocker: permissive delete removes refs to it.
	after.WaitsOn = []int64{blocker.ID}
	if err := s.UpdateTaskRow(ctx, after.Task); err != nil {
		t.Fatalf("UpdateTaskRow waits_on: %v", err)
	}
	if err := s.DeleteTask(ctx, blocker.ID); err != nil {
		t.Fatalf("DeleteTask blocker: %v", err)
	}
	after, err = s.GetTaskByID(ctx, dependent.ID)
	if err != nil {
		t.Fatalf("GetTaskByID after blocker delete: %v", err)
	}
	if len(after.WaitsOn) != 0 {
		t.Errorf("WaitsOn after deleting blocker = %v, want empty", after.WaitsOn)
	}
	if _, err := s.GetTaskByID(ctx, blocker.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleted blocker lookup = %v, want ErrNotFound", err)
	}

	tasks, err := s.ListTasksByProject(ctx, p.ID)
	if err != nil {
		t.Fatalf("ListTasksByProject: %v", err)
	}
	if len(tasks) != 1 || tasks[0].ID != dependent.ID {
		t.Errorf("tasks = %+v, want only dependent", tasks)
	}
}

func TestEventsPersistenceFilterCursorAndRetention(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "API")

	var e1 store.Event
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		e1, err = s.AppendEventTx(ctx, tx, store.Event{
			Kind:        store.EventTaskCreated,
			TaskRef:     "api#1",
			ProjectSlug: p.Slug,
			ProjectID:   p.ID,
			To:          "todo",
			Author:      "human",
		})
		return err
	})
	if err != nil {
		t.Fatalf("AppendEventTx: %v", err)
	}
	if e1.Seq != 1 || e1.Cursor == "" || e1.At.IsZero() {
		t.Fatalf("e1 = %+v, want seq 1 cursor and at", e1)
	}

	e2, err := s.AppendEvent(ctx, store.Event{
		Kind:        store.EventCommentAdded,
		TaskRef:     "api#1",
		ProjectSlug: p.Slug,
		ProjectID:   p.ID,
		Author:      "agent-a",
	})
	if err != nil {
		t.Fatalf("AppendEvent: %v", err)
	}
	e3, err := s.AppendEvent(ctx, store.Event{
		Kind:        store.EventTaskMoved,
		TaskRef:     "api#1",
		ProjectSlug: "new-project",
		From:        "todo",
		To:          "doing",
		FromProject: "old-project",
		ToProject:   "new-project",
	})
	if err != nil {
		t.Fatalf("AppendEvent 3: %v", err)
	}
	if e2.Seq != 2 || e3.Seq != 3 {
		t.Errorf("seqs = %d,%d, want 2,3", e2.Seq, e3.Seq)
	}

	seq, err := store.DecodeCursor(e1.Cursor)
	if err != nil || seq != 1 {
		t.Errorf("DecodeCursor(%q) = %d, %v, want 1, nil", e1.Cursor, seq, err)
	}
	if _, err := store.DecodeCursor("not-a-cursor"); err == nil {
		t.Error("DecodeCursor(not-a-cursor) succeeded, want error")
	}

	events, err := s.ListEventsSince(ctx, 0, "", 100)
	if err != nil {
		t.Fatalf("ListEventsSince all: %v", err)
	}
	if len(events) != 3 || events[0].Seq != 1 || events[2].Seq != 3 {
		t.Errorf("events = %+v, want 3 ordered", events)
	}
	if events[0].Kind != store.EventTaskCreated || events[2].Kind != store.EventTaskMoved {
		t.Errorf("event kinds = %q, %q", events[0].Kind, events[2].Kind)
	}

	after1, err := s.ListEventsSince(ctx, 1, "", 100)
	if err != nil {
		t.Fatalf("ListEventsSince after 1: %v", err)
	}
	if len(after1) != 2 || after1[0].Seq != 2 {
		t.Errorf("after1 = %+v", after1)
	}

	apiEvents, err := s.ListEventsSince(ctx, 0, "api", 100)
	if err != nil {
		t.Fatalf("ListEventsSince api: %v", err)
	}
	if len(apiEvents) != 2 {
		t.Errorf("apiEvents len = %d, want 2", len(apiEvents))
	}
	oldEvents, err := s.ListEventsSince(ctx, 0, "old-project", 100)
	if err != nil {
		t.Fatalf("ListEventsSince old-project: %v", err)
	}
	if len(oldEvents) != 1 || oldEvents[0].Seq != 3 {
		t.Errorf("oldEvents = %+v, want e3", oldEvents)
	}
	newEvents, err := s.ListEventsSince(ctx, 0, "new-project", 100)
	if err != nil {
		t.Fatalf("ListEventsSince new-project: %v", err)
	}
	if len(newEvents) != 1 || newEvents[0].Seq != 3 {
		t.Errorf("newEvents = %+v, want e3", newEvents)
	}

	limited, err := s.ListEventsSince(ctx, 0, "", 2)
	if err != nil {
		t.Fatalf("ListEventsSince limit: %v", err)
	}
	if len(limited) != 2 || limited[1].Seq != 2 {
		t.Errorf("limited = %+v, want seq 1,2", limited)
	}

	for i := 0; i < 2; i++ {
		if _, err := s.AppendEvent(ctx, store.Event{Kind: store.EventSettingsUpdated, ProjectSlug: "api"}); err != nil {
			t.Fatalf("AppendEvent extra %d: %v", i, err)
		}
	}
	if _, err := s.TrimEvents(ctx, 2); err != nil {
		t.Fatalf("TrimEvents: %v", err)
	}
	trimmed, err := s.ListEventsSince(ctx, 0, "", 100)
	if err != nil {
		t.Fatalf("ListEventsSince trimmed: %v", err)
	}
	if len(trimmed) != 2 || trimmed[0].Seq != 4 || trimmed[1].Seq != 5 {
		t.Errorf("trimmed = %+v, want seq 4,5", trimmed)
	}
}

func TestStageHistoryStoredAndDeleted(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	p := mustProject(t, s, "Stages")
	created, err := s.CreateTask(ctx, store.Task{ProjectID: p.ID, Title: "one", Status: store.StatusTodo})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	view, err := s.GetTaskByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetTaskByID: %v", err)
	}
	if len(view.StageHistory) != 1 || view.StageHistory[0].Status != store.StatusTodo ||
		!view.StageHistory[0].EnteredAt.Equal(created.CreatedAt) {
		t.Fatalf("StageHistory = %+v, want initial todo at %v", view.StageHistory, created.CreatedAt)
	}
	entered := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := s.WithTx(ctx, func(tx *sql.Tx) error {
		return s.AppendStageHistoryTx(ctx, tx, created.ID, store.StatusDoing, entered)
	}); err != nil {
		t.Fatalf("AppendStageHistoryTx: %v", err)
	}
	view, err = s.GetTaskByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetTaskByID after append: %v", err)
	}
	if len(view.StageHistory) != 2 || view.StageHistory[1].Status != store.StatusDoing ||
		!view.StageHistory[1].EnteredAt.Equal(entered) {
		t.Errorf("StageHistory = %+v, want todo then doing at %v", view.StageHistory, entered)
	}
	if err := s.DeleteTask(ctx, created.ID); err != nil {
		t.Fatalf("DeleteTask: %v", err)
	}
	if _, err := s.GetTaskByID(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("GetTaskByID after delete err = %v, want ErrNotFound", err)
	}
}
