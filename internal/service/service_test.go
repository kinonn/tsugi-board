package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"tsugi-board/internal/service"
	"tsugi-board/internal/store"
)

func ptr[T any](v T) *T { return &v }

func openService(t *testing.T) (*service.Service, *store.Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tsugi.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("store.Close: %v", err)
		}
	})
	return service.New(st), st
}

func mustProject(t *testing.T, svc *service.Service, name string) store.Project {
	t.Helper()
	p, err := svc.CreateProject(context.Background(), name)
	if err != nil {
		t.Fatalf("CreateProject(%q): %v", name, err)
	}
	return p
}

func mustCreate(t *testing.T, svc *service.Service, in service.CreateInput, caller string) service.TaskOut {
	t.Helper()
	if caller == "" {
		caller = "human"
	}
	out, err := svc.CreateTask(context.Background(), in, caller)
	if err != nil {
		t.Fatalf("CreateTask(%+v): %v", in, err)
	}
	return out
}

func mustGet(t *testing.T, svc *service.Service, ref string) (service.TaskOut, []service.CommentOut) {
	t.Helper()
	out, comments, err := svc.GetTask(context.Background(), service.TaskRef(ref))
	if err != nil {
		t.Fatalf("GetTask(%q): %v", ref, err)
	}
	return out, comments
}

func setSettings(t *testing.T, svc *service.Service, patch service.SettingsPatch) store.Settings {
	t.Helper()
	settings, err := svc.SetSettings(context.Background(), patch)
	if err != nil {
		t.Fatalf("SetSettings(%+v): %v", patch, err)
	}
	return settings
}

func lastSeq(t *testing.T, st *store.Store) int64 {
	t.Helper()
	events, err := st.ListEventsSince(context.Background(), 0, "", 1000)
	if err != nil {
		t.Fatalf("ListEventsSince: %v", err)
	}
	if len(events) == 0 {
		return 0
	}
	return events[len(events)-1].Seq
}

func eventsAfter(t *testing.T, st *store.Store, seq int64) []store.Event {
	t.Helper()
	events, err := st.ListEventsSince(context.Background(), seq, "", 1000)
	if err != nil {
		t.Fatalf("ListEventsSince(%d): %v", seq, err)
	}
	return events
}

func jsonMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	return m
}

// (a) next_task skips human, waiting, backlog, closed, archived; priority
// ordering with unset = P2, then position, created_at, id.
func TestNextTaskSkipsHumanWaitingBacklogClosed(t *testing.T) {
	ctx := context.Background()

	t.Run("skips ineligible and honors priority and position", func(t *testing.T) {
		svc, st := openService(t)
		p := mustProject(t, svc, "API")
		setSettings(t, svc, service.SettingsPatch{
			BacklogEnabled: ptr(true),
			ClosedEnabled:  ptr(true),
		})

		blocker := mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "blocker", Status: store.StatusReview,
		}, "human")

		// Ineligible tasks, all carrying higher priority than the eligible one.
		mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "human task", Status: store.StatusTodo,
			Priority: ptr("P0"), Human: true,
		}, "human")
		mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "waiting task", Status: store.StatusTodo,
			Priority: ptr("P0"), WaitsOn: []string{blocker.Ref},
		}, "human")
		mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "backlog task", Status: store.StatusBacklog,
			Priority: ptr("P0"),
		}, "human")
		mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "closed task", Status: store.StatusClosed,
			Priority: ptr("P0"),
		}, "human")
		mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "done task", Status: store.StatusDone,
			Priority: ptr("P0"),
		}, "human")
		mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "review task", Status: store.StatusReview,
			Priority: ptr("P0"),
		}, "human")
		mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "doing task", Status: store.StatusDoing,
			Priority: ptr("P0"),
		}, "human")

		// Archived project tasks must never be selected.
		archived := mustProject(t, svc, "Old")
		mustCreate(t, svc, service.CreateInput{
			Project: archived.Slug, Title: "archived task", Status: store.StatusTodo,
			Priority: ptr("P0"),
		}, "human")
		if _, err := svc.ArchiveProject(ctx, archived.Slug); err != nil {
			t.Fatalf("ArchiveProject: %v", err)
		}

		p0b := mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "P0 pos 2", Status: store.StatusTodo,
			Priority: ptr("P0"), Position: 2,
		}, "human")
		p0a := mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "P0 pos 1", Status: store.StatusTodo,
			Priority: ptr("P0"), Position: 1,
		}, "human")
		p1 := mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "P1 pos 0", Status: store.StatusTodo,
			Priority: ptr("P1"), Position: 0,
		}, "human")
		unset := mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "unset=P2 pos 0", Status: store.StatusTodo,
			Position: 0,
		}, "human")

		seqBefore := lastSeq(t, st)
		got, err := svc.NextTask(ctx, "", "agent-a")
		if err != nil {
			t.Fatalf("NextTask: %v", err)
		}
		if got == nil || got.ID != p0a.ID {
			t.Fatalf("first NextTask = %+v, want %q (P0 position 1)", got, p0a.Ref)
		}
		if got.Status != store.StatusDoing || got.TakenBy != "agent-a" {
			t.Errorf("claimed task status/taken_by = %q/%q, want doing/agent-a", got.Status, got.TakenBy)
		}
		events := eventsAfter(t, st, seqBefore)
		if len(events) != 1 || events[0].Kind != store.EventTaskMoved ||
			events[0].From != string(store.StatusTodo) || events[0].To != string(store.StatusDoing) {
			t.Errorf("claim events = %+v, want one task.moved todo->doing", events)
		}

		got, err = svc.NextTask(ctx, p.Slug, "agent-a")
		if err != nil || got == nil || got.ID != p0b.ID {
			t.Fatalf("second NextTask = %+v, %v, want %q", got, err, p0b.Ref)
		}
		got, err = svc.NextTask(ctx, p.Slug, "agent-a")
		if err != nil || got == nil || got.ID != p1.ID {
			t.Fatalf("third NextTask = %+v, %v, want %q", got, err, p1.Ref)
		}
		got, err = svc.NextTask(ctx, p.Slug, "agent-a")
		if err != nil || got == nil || got.ID != unset.ID {
			t.Fatalf("fourth NextTask = %+v, %v, want %q", got, err, unset.Ref)
		}
		if _, err := svc.NextTask(ctx, "", "agent-a"); !errors.Is(err, service.ErrNoTask) {
			t.Fatalf("NextTask when empty error = %v, want ErrNoTask", err)
		}
		if _, err := svc.NextTask(ctx, archived.Slug, "agent-a"); !errors.Is(err, service.ErrNoTask) {
			t.Fatalf("NextTask on archived project error = %v, want ErrNoTask", err)
		}
	})

	t.Run("priority disabled orders by position", func(t *testing.T) {
		svc, _ := openService(t)
		p := mustProject(t, svc, "NoPrio")

		mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "P0 but later position", Status: store.StatusTodo,
			Priority: ptr("P0"), Position: 2,
		}, "human")
		posFirst := mustCreate(t, svc, service.CreateInput{
			Project: p.Slug, Title: "unset but first position", Status: store.StatusTodo,
			Position: 1,
		}, "human")
		setSettings(t, svc, service.SettingsPatch{PriorityEnabled: ptr(false)})

		got, err := svc.NextTask(ctx, p.Slug, "agent")
		if err != nil || got == nil || got.ID != posFirst.ID {
			t.Fatalf("NextTask with priority disabled = %+v, %v, want %q", got, err, posFirst.Ref)
		}
		if got.Priority != nil {
			t.Errorf("priority disabled output priority = %q, want omitted/nil", *got.Priority)
		}
	})
}

// (b) concurrent next_task claims hand out distinct tasks, never the same one.
func TestNextTaskConcurrentClaim(t *testing.T) {
	svc, st := openService(t)
	p := mustProject(t, svc, "API")
	ctx := context.Background()

	tasks := make([]service.TaskOut, 0, 2)
	for i := 0; i < 2; i++ {
		tasks = append(tasks, mustCreate(t, svc, service.CreateInput{
			Project:  p.Slug,
			Title:    fmt.Sprintf("task %d", i),
			Status:   store.StatusTodo,
			Priority: ptr("P0"),
			Position: i,
		}, "human"))
	}

	type result struct {
		out *service.TaskOut
		err error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			out, err := svc.NextTask(ctx, p.Slug, fmt.Sprintf("agent-%d", i))
			results <- result{out: out, err: err}
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)

	got := map[int64]bool{}
	for r := range results {
		if r.err != nil {
			t.Fatalf("concurrent NextTask error: %v", r.err)
		}
		if r.out == nil {
			t.Fatal("concurrent NextTask returned nil task without error")
		}
		if got[r.out.ID] {
			t.Fatalf("task %d handed out twice", r.out.ID)
		}
		got[r.out.ID] = true
	}
	if len(got) != len(tasks) {
		t.Fatalf("distinct claimed tasks = %d, want %d", len(got), len(tasks))
	}
	for _, task := range tasks {
		if !got[task.ID] {
			t.Errorf("task %q was not claimed", task.Ref)
		}
		v, err := st.GetTaskByID(ctx, task.ID)
		if err != nil {
			t.Fatalf("GetTaskByID: %v", err)
		}
		if v.Status != store.StatusDoing || v.TakenBy == "" {
			t.Errorf("persisted claimed task = status %q taken_by %q, want doing and set taken_by", v.Status, v.TakenBy)
		}
	}
}

// (c) UpdateTask refuses oversize/empty comment atomically: task and events unchanged.
func TestUpdateAtomicRefusal(t *testing.T) {
	svc, st := openService(t)
	p := mustProject(t, svc, "API")
	ctx := context.Background()
	task := mustCreate(t, svc, service.CreateInput{
		Project: p.Slug, Title: "original", Status: store.StatusTodo,
	}, "human")

	seqBefore := lastSeq(t, st)
	before, _ := mustGet(t, svc, task.Ref)

	oversize := strings.Repeat("x", 16385)
	_, err := svc.UpdateTask(ctx, service.TaskRef(task.Ref), service.Patch{
		Status: ptr(store.StatusDoing),
	}, &oversize, "agent-a")
	if !errors.Is(err, service.ErrValidation) {
		t.Fatalf("oversize comment error = %v, want ErrValidation", err)
	}

	empty := ""
	_, err = svc.UpdateTask(ctx, service.TaskRef(task.Ref), service.Patch{
		Status: ptr(store.StatusDoing),
	}, &empty, "agent-a")
	if !errors.Is(err, service.ErrValidation) {
		t.Fatalf("empty comment error = %v, want ErrValidation", err)
	}

	_, err = svc.UpdateTask(ctx, service.TaskRef(task.Ref), service.Patch{}, nil, "agent-a")
	if !errors.Is(err, service.ErrValidation) {
		t.Fatalf("empty update error = %v, want ErrValidation", err)
	}

	if seq := lastSeq(t, st); seq != seqBefore {
		t.Errorf("event sequence after refused updates = %d, want unchanged %d", seq, seqBefore)
	}
	after, comments := mustGet(t, svc, task.Ref)
	if len(comments) != 0 {
		t.Errorf("comments after refused update = %+v, want none", comments)
	}
	if after.Status != store.StatusTodo || after.TakenBy != "" || after.Title != "original" {
		t.Errorf("task after refused update = %+v, want unchanged todo/original", after)
	}
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("UpdatedAt after refused update = %v, want %v", after.UpdatedAt, before.UpdatedAt)
	}
	v, err := st.GetTaskByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTaskByID: %v", err)
	}
	if v.Status != store.StatusTodo {
		t.Errorf("persisted status = %q, want todo", v.Status)
	}
}

// (d) escalated clears only on status change, not on field edits or cross-project moves.
func TestEscalatedClearsOnlyOnStatusChange(t *testing.T) {
	svc, _ := openService(t)
	p := mustProject(t, svc, "API")
	other := mustProject(t, svc, "Other")
	ctx := context.Background()

	task := mustCreate(t, svc, service.CreateInput{
		Project: p.Slug, Title: "esc", Status: store.StatusTodo,
	}, "human")
	ref := service.TaskRef(task.Ref)

	out, err := svc.UpdateTask(ctx, ref, service.Patch{Escalated: ptr(true)}, nil, "agent")
	if err != nil || !out.Escalated {
		t.Fatalf("set escalated = %+v, %v, want escalated true", out, err)
	}

	out, err = svc.UpdateTask(ctx, ref, service.Patch{Title: ptr("renamed")}, nil, "agent")
	if err != nil || !out.Escalated {
		t.Errorf("escalated after title update = %v (err %v), want still true", out.Escalated, err)
	}

	out, err = svc.UpdateTask(ctx, ref, service.Patch{}, ptr("comment only"), "agent")
	if err != nil || !out.Escalated {
		t.Errorf("escalated after comment-only update = %v (err %v), want still true", out.Escalated, err)
	}

	out, err = svc.UpdateTask(ctx, ref, service.Patch{Project: ptr(other.Slug)}, nil, "agent")
	if err != nil {
		t.Fatalf("cross-project move: %v", err)
	}
	if !out.Escalated {
		t.Errorf("escalated after cross-project move without status change = false, want true")
	}
	ref = service.TaskRef(out.Ref)

	out, err = svc.UpdateTask(ctx, ref, service.Patch{Status: ptr(store.StatusReview)}, nil, "agent")
	if err != nil {
		t.Fatalf("status change to review: %v", err)
	}
	if out.Escalated {
		t.Errorf("escalated after status change = true, want cleared")
	}

	// Explicit escalated=true on a status change is the handoff convention and wins.
	out, err = svc.UpdateTask(ctx, ref, service.Patch{
		Status:    ptr(store.StatusTodo),
		Escalated: ptr(true),
	}, nil, "agent")
	if err != nil {
		t.Fatalf("handoff status+escalated: %v", err)
	}
	if !out.Escalated {
		t.Errorf("escalated with explicit true on status change = false, want true")
	}

	out, err = svc.UpdateTask(ctx, ref, service.Patch{Status: ptr(store.StatusDoing)}, nil, "agent")
	if err != nil {
		t.Fatalf("status change to doing: %v", err)
	}
	if out.Escalated {
		t.Errorf("escalated after subsequent status change = true, want cleared")
	}
}

// (e) waits_on cycles and self-references are rejected; delete removes references
// and unblocks dependents; closed unblocks only when the column is enabled.
func TestWaitsOnCycleRejected(t *testing.T) {
	ctx := context.Background()
	svc, _ := openService(t)
	p := mustProject(t, svc, "API")

	a := mustCreate(t, svc, service.CreateInput{Project: p.Slug, Title: "A", Status: store.StatusTodo}, "human")
	b := mustCreate(t, svc, service.CreateInput{Project: p.Slug, Title: "B", Status: store.StatusTodo}, "human")

	_, err := svc.UpdateTask(ctx, service.TaskRef(a.Ref), service.Patch{
		WaitsOn: &[]string{b.Ref},
	}, nil, "agent")
	if err != nil {
		t.Fatalf("A waits_on B: %v", err)
	}
	a, _ = mustGet(t, svc, a.Ref)
	if len(a.WaitsOn) != 1 || a.WaitsOn[0] != b.Ref {
		t.Fatalf("A waits_on = %v, want [%s]", a.WaitsOn, b.Ref)
	}

	// B waits_on A would form A -> B -> A.
	_, err = svc.UpdateTask(ctx, service.TaskRef(b.Ref), service.Patch{
		WaitsOn: &[]string{a.Ref},
	}, nil, "agent")
	if !errors.Is(err, service.ErrCycle) {
		t.Fatalf("cycle error = %v, want ErrCycle", err)
	}
	bAfter, _ := mustGet(t, svc, b.Ref)
	if len(bAfter.WaitsOn) != 0 {
		t.Errorf("B waits_on after rejected cycle = %v, want unchanged empty", bAfter.WaitsOn)
	}

	// Self-reference is rejected and leaves existing edges unchanged.
	_, err = svc.UpdateTask(ctx, service.TaskRef(a.Ref), service.Patch{
		WaitsOn: &[]string{a.Ref},
	}, nil, "agent")
	if !errors.Is(err, service.ErrCycle) {
		t.Fatalf("self waits_on error = %v, want ErrCycle", err)
	}
	aAfter, _ := mustGet(t, svc, a.Ref)
	if len(aAfter.WaitsOn) != 1 || aAfter.WaitsOn[0] != b.Ref {
		t.Errorf("A waits_on after rejected self-ref = %v, want unchanged [%s]", aAfter.WaitsOn, b.Ref)
	}

	// Delete is permissive: deleting the blocker removes waits_on references and
	// makes the dependent immediately claimable.
	svc2, st2 := openService(t)
	p2 := mustProject(t, svc2, "API")
	blocker := mustCreate(t, svc2, service.CreateInput{
		Project: p2.Slug, Title: "blocker", Status: store.StatusReview,
	}, "human")
	dependent := mustCreate(t, svc2, service.CreateInput{
		Project: p2.Slug, Title: "dependent", Status: store.StatusTodo,
		Priority: ptr("P0"), WaitsOn: []string{blocker.Ref},
	}, "human")
	if _, err := svc2.NextTask(ctx, p2.Slug, "agent"); !errors.Is(err, service.ErrNoTask) {
		t.Fatalf("NextTask while blocker unfinished error = %v, want ErrNoTask", err)
	}
	if err := svc2.DeleteTask(ctx, service.TaskRef(blocker.Ref), "human"); err != nil {
		t.Fatalf("DeleteTask blocker: %v", err)
	}
	dAfter, _ := mustGet(t, svc2, dependent.Ref)
	if len(dAfter.WaitsOn) != 0 {
		t.Errorf("dependent waits_on after blocker delete = %v, want empty", dAfter.WaitsOn)
	}
	if _, _, err := svc2.GetTask(ctx, service.TaskRef(blocker.Ref)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("GetTask deleted blocker error = %v, want store.ErrNotFound", err)
	}
	claimed, err := svc2.NextTask(ctx, p2.Slug, "agent")
	if err != nil || claimed == nil || claimed.ID != dependent.ID {
		t.Fatalf("NextTask after unblock = %+v, %v, want dependent %q", claimed, err, dependent.Ref)
	}
	events, err := st2.ListEventsSince(ctx, 0, "", 1000)
	if err != nil {
		t.Fatalf("ListEventsSince: %v", err)
	}
	foundDeleted := false
	for _, ev := range events {
		if ev.Kind == store.EventTaskDeleted && ev.TaskRef == blocker.Ref {
			foundDeleted = true
		}
	}
	if !foundDeleted {
		t.Errorf("events = %+v, want task.deleted for %s", events, blocker.Ref)
	}

	// Closed unblocks dependents only while the Closed column is enabled.
	svc3, _ := openService(t)
	p3 := mustProject(t, svc3, "API")
	setSettings(t, svc3, service.SettingsPatch{ClosedEnabled: ptr(true)})
	closedBlocker := mustCreate(t, svc3, service.CreateInput{
		Project: p3.Slug, Title: "closed blocker", Status: store.StatusClosed,
	}, "human")
	dep := mustCreate(t, svc3, service.CreateInput{
		Project: p3.Slug, Title: "dep", Status: store.StatusTodo,
		WaitsOn: []string{closedBlocker.Ref},
	}, "human")
	got, err := svc3.NextTask(ctx, p3.Slug, "agent")
	if err != nil || got == nil || got.ID != dep.ID {
		t.Fatalf("closed blocker with Closed enabled: NextTask = %+v, %v, want eligible %q", got, err, dep.Ref)
	}

	svc4, _ := openService(t)
	p4 := mustProject(t, svc4, "API")
	setSettings(t, svc4, service.SettingsPatch{ClosedEnabled: ptr(true)})
	closedBlocker2 := mustCreate(t, svc4, service.CreateInput{
		Project: p4.Slug, Title: "closed blocker 2", Status: store.StatusClosed,
	}, "human")
	mustCreate(t, svc4, service.CreateInput{
		Project: p4.Slug, Title: "dep 2", Status: store.StatusTodo,
		WaitsOn: []string{closedBlocker2.Ref},
	}, "human")
	setSettings(t, svc4, service.SettingsPatch{ClosedEnabled: ptr(false)})
	if _, err := svc4.NextTask(ctx, p4.Slug, "agent"); !errors.Is(err, service.ErrNoTask) {
		t.Fatalf("closed blocker with Closed disabled: NextTask error = %v, want ErrNoTask", err)
	}
}

// (f) cross-project move collision renumbers via target counter, drops crossing
// waits_on edges on both sides, and emits two task.moved events.
func TestCrossProjectMoveCollisionRenumberAndEdgeDrop(t *testing.T) {
	ctx := context.Background()
	svc, st := openService(t)
	api := mustProject(t, svc, "API")
	web := mustProject(t, svc, "Web")

	blockerA := mustCreate(t, svc, service.CreateInput{
		Project: api.Slug, Title: "blocker A", Status: store.StatusReview,
	}, "human")
	mover := mustCreate(t, svc, service.CreateInput{
		Project: api.Slug, Title: "mover", Status: store.StatusTodo,
		WaitsOn: []string{blockerA.Ref},
	}, "human")
	follower := mustCreate(t, svc, service.CreateInput{
		Project: api.Slug, Title: "follower", Status: store.StatusTodo,
		WaitsOn: []string{mover.Ref},
	}, "human")
	if mover.Number != 2 || blockerA.Number != 1 || follower.Number != 3 {
		t.Fatalf("api numbers = %d,%d,%d, want 1,2,3", blockerA.Number, mover.Number, follower.Number)
	}

	// Target project already uses number 2; its counter's next value is 3.
	web1 := mustCreate(t, svc, service.CreateInput{Project: web.Slug, Title: "web 1", Status: store.StatusTodo}, "human")
	web2 := mustCreate(t, svc, service.CreateInput{Project: web.Slug, Title: "web 2", Status: store.StatusTodo}, "human")
	if web1.Number != 1 || web2.Number != 2 {
		t.Fatalf("web numbers = %d,%d, want 1,2", web1.Number, web2.Number)
	}

	seqBefore := lastSeq(t, st)
	moved, err := svc.UpdateTask(ctx, service.TaskRef(mover.Ref), service.Patch{
		Project: ptr(web.Slug),
	}, nil, "agent")
	if err != nil {
		t.Fatalf("cross-project move: %v", err)
	}
	if moved.Project != web.Slug || moved.Number != 3 || moved.Ref != "web#3" {
		t.Errorf("moved = project %q number %d ref %q, want web/3/web#3", moved.Project, moved.Number, moved.Ref)
	}
	if moved.Status != store.StatusTodo {
		t.Errorf("moved status = %q, want unchanged todo", moved.Status)
	}
	if len(moved.WaitsOn) != 0 {
		t.Errorf("moved waits_on = %v, want outgoing cross-project edge dropped", moved.WaitsOn)
	}
	if _, _, err := svc.GetTask(ctx, service.TaskRef(mover.Ref)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("old ref %s lookup error = %v, want store.ErrNotFound", mover.Ref, err)
	}
	followerAfter, _ := mustGet(t, svc, follower.Ref)
	if len(followerAfter.WaitsOn) != 0 {
		t.Errorf("follower waits_on = %v, want incoming cross-project edge dropped", followerAfter.WaitsOn)
	}
	movedAfter, _ := mustGet(t, svc, moved.Ref)
	if len(movedAfter.WaitsOn) != 0 {
		t.Errorf("moved persisted waits_on = %v, want empty", movedAfter.WaitsOn)
	}

	events := eventsAfter(t, st, seqBefore)
	if len(events) != 2 {
		t.Fatalf("cross-project move events = %+v, want exactly 2", events)
	}
	slugs := map[string]int{}
	for _, ev := range events {
		if ev.Kind != store.EventTaskMoved {
			t.Errorf("event kind = %q, want task.moved", ev.Kind)
		}
		if ev.FromProject != api.Slug || ev.ToProject != web.Slug {
			t.Errorf("event projects from/to = %q/%q, want %q/%q", ev.FromProject, ev.ToProject, api.Slug, web.Slug)
		}
		if ev.TaskRef != moved.Ref {
			t.Errorf("event task_ref = %q, want %q", ev.TaskRef, moved.Ref)
		}
		slugs[ev.ProjectSlug]++
	}
	if slugs[api.Slug] != 1 || slugs[web.Slug] != 1 {
		t.Errorf("event project slugs = %v, want one api and one web event", slugs)
	}

	// No collision keeps the number and advances the target counter past it.
	docs := mustProject(t, svc, "Docs")
	keep := mustCreate(t, svc, service.CreateInput{
		Project: api.Slug, Title: "keep number", Status: store.StatusTodo,
	}, "human")
	kept, err := svc.UpdateTask(ctx, service.TaskRef(keep.Ref), service.Patch{
		Project: ptr(docs.Slug),
	}, nil, "agent")
	if err != nil {
		t.Fatalf("no-collision move: %v", err)
	}
	if kept.Project != docs.Slug || kept.Number != keep.Number || kept.Ref != fmt.Sprintf("%s#%d", docs.Slug, keep.Number) {
		t.Errorf("no-collision move = project %q number %d ref %q, want %s#%d", kept.Project, kept.Number, kept.Ref, docs.Slug, keep.Number)
	}
	next := mustCreate(t, svc, service.CreateInput{
		Project: docs.Slug, Title: "next docs", Status: store.StatusTodo,
	}, "human")
	if next.Number != keep.Number+1 {
		t.Errorf("next docs number = %d, want %d (counter advanced past moved number)", next.Number, keep.Number+1)
	}
}

// (g) toggling columns/priority hides in place without mutating stored data,
// emits settings.updated, and restores exactly on re-enable.
func TestToggleHidesInPlace(t *testing.T) {
	ctx := context.Background()
	svc, st := openService(t)
	p := mustProject(t, svc, "API")
	setSettings(t, svc, service.SettingsPatch{
		BacklogEnabled: ptr(true),
		ClosedEnabled:  ptr(true),
	})

	backlog := mustCreate(t, svc, service.CreateInput{
		Project: p.Slug, Title: "backlog item", Description: "keep description",
		Status: store.StatusBacklog, Tags: []string{"keep"}, Priority: ptr("P1"),
		Position: 7,
	}, "human")
	closed := mustCreate(t, svc, service.CreateInput{
		Project: p.Slug, Title: "closed item", Status: store.StatusClosed,
		Priority: ptr("P3"), Position: 9,
	}, "human")
	todo := mustCreate(t, svc, service.CreateInput{
		Project: p.Slug, Title: "todo item", Status: store.StatusTodo,
	}, "human")

	seqBefore := lastSeq(t, st)
	setSettings(t, svc, service.SettingsPatch{BacklogEnabled: ptr(false)})
	events := eventsAfter(t, st, seqBefore)
	if len(events) != 1 || events[0].Kind != store.EventSettingsUpdated {
		t.Errorf("toggle event = %+v, want one settings.updated", events)
	}

	listed, err := svc.ListTasks(ctx, "", p.Slug)
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	for _, out := range listed {
		if out.ID == backlog.ID {
			t.Errorf("ListTasks with Backlog off included backlog task %s", out.Ref)
		}
	}
	board, err := svc.Board(ctx, p.Slug, "")
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	if _, ok := board[store.StatusBacklog]; ok {
		t.Errorf("Board with Backlog off contains backlog column key")
	}
	if len(board[store.StatusTodo]) == 0 || board[store.StatusTodo][0].ID != todo.ID {
		t.Errorf("Board todo column = %+v, want todo item", board[store.StatusTodo])
	}
	// Direct fetch still works while hidden.
	fetched, _ := mustGet(t, svc, backlog.Ref)
	if fetched.Status != store.StatusBacklog || fetched.Priority == nil || *fetched.Priority != "P1" {
		t.Errorf("hidden backlog direct fetch = %+v, want real status backlog and priority P1", fetched)
	}
	stored, err := st.GetTaskByID(ctx, backlog.ID)
	if err != nil {
		t.Fatalf("GetTaskByID: %v", err)
	}
	if stored.Status != store.StatusBacklog || stored.Position != 7 || stored.Priority == nil || *stored.Priority != "P1" || stored.Description != "keep description" {
		t.Errorf("stored task mutated while hidden = %+v", stored.Task)
	}

	// Re-enable restores exact status/position/priority.
	setSettings(t, svc, service.SettingsPatch{BacklogEnabled: ptr(true)})
	listed, err = svc.ListTasks(ctx, "", p.Slug)
	if err != nil {
		t.Fatalf("ListTasks re-enabled: %v", err)
	}
	found := false
	for _, out := range listed {
		if out.ID == backlog.ID {
			found = true
			if out.Status != store.StatusBacklog || out.Priority == nil || *out.Priority != "P1" {
				t.Errorf("restored backlog output = %+v", out)
			}
		}
	}
	if !found {
		t.Errorf("ListTasks after Backlog re-enable did not include backlog task")
	}
	board, err = svc.Board(ctx, p.Slug, "")
	if err != nil {
		t.Fatalf("Board re-enabled: %v", err)
	}
	if col := board[store.StatusBacklog]; len(col) != 1 || col[0].ID != backlog.ID {
		t.Errorf("Board backpack column after restore = %+v, want backlog task", col)
	}
	stored, _ = st.GetTaskByID(ctx, backlog.ID)
	if stored.Position != 7 || stored.Priority == nil || *stored.Priority != "P1" || stored.Description != "keep description" {
		t.Errorf("stored task after restore = %+v, want exact original", stored.Task)
	}

	// Closed column toggles the same way.
	setSettings(t, svc, service.SettingsPatch{ClosedEnabled: ptr(false)})
	board, _ = svc.Board(ctx, p.Slug, "")
	if _, ok := board[store.StatusClosed]; ok {
		t.Errorf("Board with Closed off contains closed column key")
	}
	listed, _ = svc.ListTasks(ctx, "", p.Slug)
	for _, out := range listed {
		if out.ID == closed.ID {
			t.Errorf("ListTasks with Closed off included closed task")
		}
	}
	fetchedClosed, _ := mustGet(t, svc, closed.Ref)
	if fetchedClosed.Status != store.StatusClosed {
		t.Errorf("hidden closed direct fetch status = %q, want closed", fetchedClosed.Status)
	}
	setSettings(t, svc, service.SettingsPatch{ClosedEnabled: ptr(true)})
	board, _ = svc.Board(ctx, p.Slug, "")
	if col := board[store.StatusClosed]; len(col) != 1 || col[0].ID != closed.ID {
		t.Errorf("restored closed column = %+v, want closed task", col)
	}

	// Priority off hides the priority field but preserves stored values.
	setSettings(t, svc, service.SettingsPatch{PriorityEnabled: ptr(false)})
	prioHidden, _ := mustGet(t, svc, backlog.Ref)
	if prioHidden.Priority != nil {
		t.Errorf("priority with Priority off = %q, want omitted/nil", *prioHidden.Priority)
	}
	if _, ok := jsonMap(t, prioHidden)["priority"]; ok {
		t.Errorf("priority field present in JSON while Priority off")
	}
	stored, _ = st.GetTaskByID(ctx, backlog.ID)
	if stored.Priority == nil || *stored.Priority != "P1" {
		t.Errorf("stored priority mutated while Priority off = %v", stored.Priority)
	}
	setSettings(t, svc, service.SettingsPatch{PriorityEnabled: ptr(true)})
	prioBack, _ := mustGet(t, svc, backlog.Ref)
	if prioBack.Priority == nil || *prioBack.Priority != "P1" {
		t.Errorf("restored priority = %v, want P1", prioBack.Priority)
	}
}

// (h) hidden properties are omitted from all read shapes, rejected on write,
// hide filter matches, and restore exactly when unhidden.
func TestHiddenPropertyOmittedAndWriteRejected(t *testing.T) {
	ctx := context.Background()
	svc, st := openService(t)
	p := mustProject(t, svc, "API")
	task := mustCreate(t, svc, service.CreateInput{
		Project:     p.Slug,
		Title:       "visible title",
		Description: "original description",
		Tags:        []string{"bug"},
		URL:         "https://example.test/1",
		Priority:    ptr("P1"),
		Status:      store.StatusTodo,
	}, "human")
	if _, err := svc.AddComment(ctx, service.TaskRef(task.Ref), "original comment", "human"); err != nil {
		t.Fatalf("AddComment: %v", err)
	}
	if _, err := st.AddImage(ctx, task.ID, "pic.png"); err != nil {
		t.Fatalf("AddImage: %v", err)
	}

	before, comments := mustGet(t, svc, task.Ref)
	if before.Description != "original description" || before.URL != "https://example.test/1" ||
		len(before.Tags) != 1 || before.Comments != 1 || before.Images != 1 ||
		before.Priority == nil || *before.Priority != "P1" {
		t.Fatalf("visible projection = %+v comments=%+v", before, comments)
	}
	if len(comments) != 1 || comments[0].Body != "original comment" || comments[0].Author != "human" {
		t.Fatalf("visible comments = %+v", comments)
	}

	setSettings(t, svc, service.SettingsPatch{
		HiddenProperties: ptr([]string{"description", "tags", "url", "comments", "images"}),
		PriorityEnabled:  ptr(false),
	})

	hiddenOut, hiddenComments := mustGet(t, svc, task.Ref)
	if hiddenOut.Description != "" || len(hiddenOut.Tags) != 0 || hiddenOut.URL != "" ||
		hiddenOut.Comments != 0 || hiddenOut.Images != 0 || hiddenOut.Priority != nil {
		t.Errorf("hidden projection leaked field values: %+v", hiddenOut)
	}
	if len(hiddenComments) != 0 {
		t.Errorf("hidden comments leaked bodies: %+v", hiddenComments)
	}
	hiddenJSON := jsonMap(t, hiddenOut)
	for _, key := range []string{"description", "tags", "url", "comments", "images", "priority"} {
		if _, ok := hiddenJSON[key]; ok {
			t.Errorf("hidden property %q present in JSON", key)
		}
	}

	// Hidden filters match nothing.
	if got, err := svc.ListTasks(ctx, "tag:bug", p.Slug); err != nil || len(got) != 0 {
		t.Errorf("ListTasks tag:bug while tags hidden = %d tasks, err %v, want 0", len(got), err)
	}
	if got, err := svc.ListTasks(ctx, "has:description", p.Slug); err != nil || len(got) != 0 {
		t.Errorf("ListTasks has:description while hidden = %d tasks, err %v, want 0", len(got), err)
	}

	// Writes to each hidden property are rejected with ErrHiddenProperty naming it.
	writeCases := []struct {
		prop  string
		patch service.Patch
	}{
		{"description", service.Patch{Description: ptr("changed")}},
		{"tags", service.Patch{Tags: &[]string{"changed"}}},
		{"url", service.Patch{URL: ptr("https://changed.test")}},
		{"comments", service.Patch{}},
	}
	for _, tc := range writeCases {
		var comment *string
		if tc.prop == "comments" {
			comment = ptr("new comment")
		}
		_, err := svc.UpdateTask(ctx, service.TaskRef(task.Ref), tc.patch, comment, "agent")
		if !errors.Is(err, service.ErrHiddenProperty) {
			t.Errorf("write hidden %s error = %v, want ErrHiddenProperty", tc.prop, err)
		}
		if err != nil && !strings.Contains(err.Error(), tc.prop) {
			t.Errorf("write hidden %s error %q does not name property", tc.prop, err.Error())
		}
	}
	if _, err := svc.AddComment(ctx, service.TaskRef(task.Ref), "new comment", "human"); !errors.Is(err, service.ErrHiddenProperty) {
		t.Errorf("AddComment while comments hidden error = %v, want ErrHiddenProperty", err)
	}
	// Disabled priority writes are rejected and store unchanged.
	if _, err := svc.UpdateTask(ctx, service.TaskRef(task.Ref), service.Patch{
		Priority: ptr("P0"),
	}, nil, "agent"); err == nil || !strings.Contains(err.Error(), "priority") {
		t.Errorf("priority write while Priority off error = %v, want error naming priority", err)
	}
	// Hidden create attempts are rejected too.
	createCases := []service.CreateInput{
		{Project: p.Slug, Title: "bad desc", Description: "x"},
		{Project: p.Slug, Title: "bad tags", Tags: []string{"x"}},
		{Project: p.Slug, Title: "bad url", URL: "https://bad.test"},
	}
	for _, in := range createCases {
		if _, err := svc.CreateTask(ctx, in, "agent"); !errors.Is(err, service.ErrHiddenProperty) {
			t.Errorf("CreateTask hidden write %+v error = %v, want ErrHiddenProperty", in, err)
		}
	}

	stored, err := st.GetTaskByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTaskByID: %v", err)
	}
	if stored.Description != "original description" || stored.URL != "https://example.test/1" ||
		len(stored.Tags) != 1 || stored.Tags[0] != "bug" ||
		stored.Priority == nil || *stored.Priority != "P1" {
		t.Errorf("stored task changed by rejected hidden writes: %+v", stored.Task)
	}
	storedComments, err := st.ListComments(ctx, task.ID)
	if err != nil {
		t.Fatalf("ListComments: %v", err)
	}
	if len(storedComments) != 1 || storedComments[0].Body != "original comment" {
		t.Errorf("stored comments changed by rejected hidden writes: %+v", storedComments)
	}

	// Unhide restores everything exactly.
	setSettings(t, svc, service.SettingsPatch{
		HiddenProperties: ptr([]string{}),
		PriorityEnabled:  ptr(true),
	})
	restored, restoredComments := mustGet(t, svc, task.Ref)
	if restored.Description != "original description" || restored.URL != "https://example.test/1" ||
		len(restored.Tags) != 1 || restored.Tags[0] != "bug" || restored.Comments != 1 ||
		restored.Images != 1 || restored.Priority == nil || *restored.Priority != "P1" {
		t.Errorf("restored projection = %+v", restored)
	}
	if len(restoredComments) != 1 || restoredComments[0].Body != "original comment" {
		t.Errorf("restored comments = %+v", restoredComments)
	}
	if got, err := svc.ListTasks(ctx, "tag:bug", p.Slug); err != nil || len(got) != 1 || got[0].ID != task.ID {
		t.Errorf("ListTasks tag:bug after unhide = %+v, err %v, want task", got, err)
	}
}

// (i) taken_by set on entering doing, kept while doing, cleared on leaving doing.
func TestTakenByLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, _ := openService(t)
	p := mustProject(t, svc, "API")
	mustCreate(t, svc, service.CreateInput{
		Project: p.Slug, Title: "claimed", Status: store.StatusTodo,
	}, "human")

	claimed, claimKey, err := svc.NextTaskClaim(ctx, p.Slug, "agent-a")
	if err != nil {
		t.Fatalf("NextTaskClaim: %v", err)
	}
	if claimed.TakenBy != "agent-a" || claimed.Status != store.StatusDoing {
		t.Fatalf("after next_task = status %q taken_by %q, want doing/agent-a", claimed.Status, claimed.TakenBy)
	}
	ref := service.TaskRef(claimed.Ref)

	out, err := svc.UpdateTask(ctx, ref, service.Patch{Title: ptr("renamed"), Claim: claimKey}, nil, "agent-a")
	if err != nil || out.TakenBy != "agent-a" {
		t.Errorf("taken_by after title edit while doing = %q (err %v), want agent-a", out.TakenBy, err)
	}

	out, err = svc.UpdateTask(ctx, ref, service.Patch{Status: ptr(store.StatusReview), Claim: claimKey}, nil, "agent-a")
	if err != nil || out.TakenBy != "" {
		t.Errorf("taken_by after leaving doing to review = %q (err %v), want cleared", out.TakenBy, err)
	}
	if _, ok := jsonMap(t, out)["taken_by"]; ok {
		t.Errorf("taken_by still present in JSON after clearing")
	}

	out, err = svc.UpdateTask(ctx, ref, service.Patch{Status: ptr(store.StatusDoing)}, nil, "human")
	if err != nil || out.TakenBy != "human" {
		t.Errorf("taken_by entering doing as human = %q (err %v), want human", out.TakenBy, err)
	}

	// Staying in doing does not overwrite the owner.
	out, err = svc.UpdateTask(ctx, ref, service.Patch{Status: ptr(store.StatusDoing)}, nil, "other-agent")
	if err != nil || out.TakenBy != "human" {
		t.Errorf("taken_by after status doing -> doing = %q (err %v), want human kept", out.TakenBy, err)
	}
	out, err = svc.UpdateTask(ctx, ref, service.Patch{}, ptr("still doing"), "other-agent")
	if err != nil || out.TakenBy != "human" {
		t.Errorf("taken_by after comment while doing = %q (err %v), want human kept", out.TakenBy, err)
	}

	out, err = svc.UpdateTask(ctx, ref, service.Patch{Status: ptr(store.StatusTodo)}, nil, "human")
	if err != nil || out.TakenBy != "" {
		t.Errorf("taken_by leaving doing to todo = %q (err %v), want cleared", out.TakenBy, err)
	}

	out, err = svc.UpdateTask(ctx, ref, service.Patch{Status: ptr(store.StatusDoing)}, nil, "agent-b")
	if err != nil || out.TakenBy != "agent-b" {
		t.Errorf("taken_by re-entering doing = %q (err %v), want agent-b", out.TakenBy, err)
	}

	out, err = svc.UpdateTask(ctx, ref, service.Patch{Status: ptr(store.StatusDone)}, nil, "agent-b")
	if err != nil || out.TakenBy != "" {
		t.Errorf("taken_by leaving doing to done = %q (err %v), want cleared", out.TakenBy, err)
	}
}

func TestSetSettingsRetentionTrim(t *testing.T) {
	svc, st := openService(t)
	p := mustProject(t, svc, "API")
	mustCreate(t, svc, service.CreateInput{
		Project: p.Slug, Title: "one", Status: store.StatusTodo,
	}, "human")
	mustCreate(t, svc, service.CreateInput{
		Project: p.Slug, Title: "two", Status: store.StatusTodo,
	}, "human")
	before, err := st.ListEventsSince(context.Background(), 0, "", 1000)
	if err != nil {
		t.Fatalf("ListEventsSince: %v", err)
	}
	if len(before) < 3 {
		t.Fatalf("expected at least 3 events before trim, got %d", len(before))
	}

	setSettings(t, svc, service.SettingsPatch{EventsRetention: ptr(2)})
	after, err := st.ListEventsSince(context.Background(), 0, "", 1000)
	if err != nil {
		t.Fatalf("ListEventsSince after trim: %v", err)
	}
	if len(after) != 2 {
		t.Fatalf("events after retention trim = %d, want 2", len(after))
	}
	if after[len(after)-1].Kind != store.EventSettingsUpdated {
		t.Errorf("newest event after trim = %q, want settings.updated", after[len(after)-1].Kind)
	}
	if after[0].Seq >= after[1].Seq || after[1].Seq != before[len(before)-1].Seq+1 {
		t.Errorf("trimmed event seqs = %d,%d; want newest two including new settings.updated", after[0].Seq, after[1].Seq)
	}
}

// ExportTasks (GET /api/tasks?all=true backup read) includes every status even
// when backlog/closed columns are hidden in place; Board and ListTasks keep
// §12.2 hidden-column exclusion semantics.
func TestExportTasksIncludesHiddenColumns(t *testing.T) {
	ctx := context.Background()
	svc, _ := openService(t)
	p := mustProject(t, svc, "API")
	setSettings(t, svc, service.SettingsPatch{
		BacklogEnabled: ptr(true),
		ClosedEnabled:  ptr(true),
	})

	backlog := mustCreate(t, svc, service.CreateInput{
		Project: p.Slug, Title: "backlog hidden", Status: store.StatusBacklog,
		Priority: ptr("P0"), Position: 2,
	}, "human")
	todo := mustCreate(t, svc, service.CreateInput{
		Project: p.Slug, Title: "todo visible", Status: store.StatusTodo,
		Position: 1,
	}, "human")
	closed := mustCreate(t, svc, service.CreateInput{
		Project: p.Slug, Title: "closed hidden", Status: store.StatusClosed,
		Priority: ptr("P1"), Position: 3,
	}, "human")

	setSettings(t, svc, service.SettingsPatch{
		BacklogEnabled: ptr(false),
		ClosedEnabled:  ptr(false),
	})

	board, err := svc.Board(ctx, p.Slug, "", true)
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	if _, ok := board[store.StatusBacklog]; ok {
		t.Errorf("hidden backlog column present in board map")
	}
	if _, ok := board[store.StatusClosed]; ok {
		t.Errorf("hidden closed column present in board map")
	}
	if got := board[store.StatusTodo]; len(got) != 1 || got[0].Ref != todo.Ref {
		t.Errorf("board todo = %+v, want only %s", got, todo.Ref)
	}

	listed, err := svc.ListTasks(ctx, "", p.Slug)
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(listed) != 1 || listed[0].Ref != todo.Ref {
		t.Errorf("ListTasks = %+v, want only %s", listed, todo.Ref)
	}

	exported, err := svc.ExportTasks(ctx, p.Slug)
	if err != nil {
		t.Fatalf("ExportTasks: %v", err)
	}
	wantOrder := []struct {
		ref    string
		status store.TaskStatus
		prio   string
	}{
		{backlog.Ref, store.StatusBacklog, "P0"},
		{todo.Ref, store.StatusTodo, ""},
		{closed.Ref, store.StatusClosed, "P1"},
	}
	if len(exported) != len(wantOrder) {
		t.Fatalf("ExportTasks len = %d, want %d: %+v", len(exported), len(wantOrder), exported)
	}
	for i, want := range wantOrder {
		got := exported[i]
		if got.Ref != want.ref || got.Status != want.status {
			t.Errorf("ExportTasks[%d] = ref %q status %q, want %q %q",
				i, got.Ref, got.Status, want.ref, want.status)
		}
		if want.prio == "" {
			if got.Priority != nil {
				t.Errorf("ExportTasks[%d] priority = %v, want unset", i, *got.Priority)
			}
		} else if got.Priority == nil || *got.Priority != want.prio {
			t.Errorf("ExportTasks[%d] priority = %v, want %s", i, got.Priority, want.prio)
		}
	}

	empty, err := svc.ExportTasks(ctx, "missing-project")
	if err != nil || empty == nil || len(empty) != 0 {
		t.Errorf("ExportTasks unknown project = %#v err=%v, want empty non-nil slice", empty, err)
	}
}

func TestStageHistoryAndDoingToDoneDuration(t *testing.T) {
	svc, _ := openService(t)
	ctx := context.Background()
	mustProject(t, svc, "Timed")
	task := mustCreate(t, svc, service.CreateInput{Project: "timed", Title: "Track me"}, "human")

	detail, err := svc.GetTaskDetail(ctx, service.TaskRef(task.Ref))
	if err != nil {
		t.Fatalf("GetTaskDetail: %v", err)
	}
	if len(detail.StageHistory) != 1 || detail.StageHistory[0].Status != store.StatusTodo {
		t.Fatalf("initial stage_history = %+v, want one todo entry", detail.StageHistory)
	}
	if detail.Task.DoingStartedAt != nil || detail.Task.DoneAt != nil || detail.Task.DoingToDoneSeconds != nil {
		t.Errorf("new task timing = %+v, want nil timing", detail.Task)
	}

	move := func(status store.TaskStatus) service.TaskOut {
		t.Helper()
		out, err := svc.UpdateTask(ctx, service.TaskRef(task.Ref), service.Patch{Status: &status}, nil, "human")
		if err != nil {
			t.Fatalf("UpdateTask(%s): %v", status, err)
		}
		return out
	}
	doing := move(store.StatusDoing)
	if doing.DoingStartedAt == nil || doing.DoneAt != nil || doing.DoingToDoneSeconds != nil {
		t.Errorf("doing timing = %+v, want DoingStartedAt only", doing)
	}
	done := move(store.StatusDone)
	if done.DoingStartedAt == nil || done.DoneAt == nil || done.DoingToDoneSeconds == nil {
		t.Errorf("done timing missing: %+v", done)
	} else if *done.DoingToDoneSeconds < 0 {
		t.Errorf("doing_to_done_seconds = %d, want >= 0", *done.DoingToDoneSeconds)
	}

	detail, err = svc.GetTaskDetail(ctx, service.TaskRef(task.Ref))
	if err != nil {
		t.Fatalf("GetTaskDetail after done: %v", err)
	}
	want := []store.TaskStatus{store.StatusTodo, store.StatusDoing, store.StatusDone}
	if len(detail.StageHistory) != len(want) {
		t.Fatalf("stage_history len = %d, want %d: %+v", len(detail.StageHistory), len(want), detail.StageHistory)
	}
	for i, st := range want {
		if detail.StageHistory[i].Status != st {
			t.Errorf("stage_history[%d] = %s, want %s", i, detail.StageHistory[i].Status, st)
		}
	}

	// next_task claims must also record the Doing entry.
	mustCreate(t, svc, service.CreateInput{Project: "timed", Title: "Claim me"}, "human")
	claimed, err := svc.NextTask(ctx, "timed", "agent")
	if err != nil || claimed == nil {
		t.Fatalf("NextTask: task=%v err=%v", claimed, err)
	}
	if claimed.DoingStartedAt == nil {
		t.Errorf("claimed task missing DoingStartedAt: %+v", claimed)
	}
	claimDetail, err := svc.GetTaskDetail(ctx, service.TaskRef(claimed.Ref))
	if err != nil {
		t.Fatalf("GetTaskDetail claimed: %v", err)
	}
	if len(claimDetail.StageHistory) != 2 || claimDetail.StageHistory[1].Status != store.StatusDoing {
		t.Errorf("claimed stage_history = %+v, want todo, doing", claimDetail.StageHistory)
	}
}

func TestDueDatesLifecycleFilterAndNextTaskOrdering(t *testing.T) {
	ctx := context.Background()
	svc, _ := openService(t)
	mustProject(t, svc, "Plan")

	// Invalid dates are rejected on create and update.
	if _, err := svc.CreateTask(ctx, service.CreateInput{
		Project: "plan", Title: "bad date", DueDate: "2027-02-30",
	}, "human"); err == nil {
		t.Fatal("CreateTask accepted invalid due_date 2027-02-30")
	}
	if _, err := svc.CreateTask(ctx, service.CreateInput{
		Project: "plan", Title: "bad format", DueDate: "2027-2-3",
	}, "human"); err == nil {
		t.Fatal("CreateTask accepted non-YYYY-MM-DD due_date")
	}

	late := mustCreate(t, svc, service.CreateInput{
		Project: "plan", Title: "late", DueDate: "2027-02-10", Position: 1,
	}, "human")
	early := mustCreate(t, svc, service.CreateInput{
		Project: "plan", Title: "early", DueDate: "2027-01-05", Position: 2,
	}, "human")
	undated := mustCreate(t, svc, service.CreateInput{
		Project: "plan", Title: "undated", Position: 0,
	}, "human")
	if late.DueDate != "2027-02-10" || early.DueDate != "2027-01-05" || undated.DueDate != "" {
		t.Fatalf("due_date projection late=%q early=%q undated=%q", late.DueDate, early.DueDate, undated.DueDate)
	}

	// Update sets, validates, and clears due_date.
	raw := jsonMap(t, early)
	if raw["due_date"] != "2027-01-05" {
		t.Errorf("TaskOut due_date JSON = %v, want 2027-01-05", raw["due_date"])
	}
	noDue := jsonMap(t, undated)
	if _, ok := noDue["due_date"]; ok {
		t.Errorf("unset due_date must be omitted from TaskOut JSON: %v", noDue)
	}
	if _, err := svc.UpdateTask(ctx, service.TaskRef(late.Ref), service.Patch{DueDate: ptr("nope")}, nil, "human"); err == nil {
		t.Fatal("UpdateTask accepted invalid due_date")
	}
	updated, err := svc.UpdateTask(ctx, service.TaskRef(late.Ref), service.Patch{DueDate: ptr("2027-02-01")}, nil, "human")
	if err != nil || updated.DueDate != "2027-02-01" {
		t.Fatalf("UpdateTask due_date = %q err=%v, want 2027-02-01", updated.DueDate, err)
	}

	// Filter due: comparison and has/no.
	filtered, err := svc.ListTasks(ctx, "due:<2027-02-01", "")
	if err != nil {
		t.Fatalf("ListTasks due filter: %v", err)
	}
	if len(filtered) != 1 || filtered[0].Ref != early.Ref {
		t.Fatalf("ListTasks due:<2027-02-01 = %+v, want only %s", filtered, early.Ref)
	}
	missing, err := svc.ListTasks(ctx, "no:due", "")
	if err != nil {
		t.Fatalf("ListTasks no:due: %v", err)
	}
	if len(missing) != 1 || missing[0].Ref != undated.Ref {
		t.Fatalf("ListTasks no:due = %+v, want only %s", missing, undated.Ref)
	}

	// next_task ordering: priority, then earliest due date (undated last), then position.
	first, err := svc.NextTask(ctx, "plan", "agent")
	if err != nil || first == nil {
		t.Fatalf("NextTask 1: task=%v err=%v", first, err)
	}
	if first.Ref != early.Ref {
		t.Fatalf("NextTask 1 = %s, want earliest due %s", first.Ref, early.Ref)
	}
	second, err := svc.NextTask(ctx, "plan", "agent")
	if err != nil || second == nil {
		t.Fatalf("NextTask 2: task=%v err=%v", second, err)
	}
	if second.Ref != late.Ref {
		t.Fatalf("NextTask 2 = %s, want dated %s before undated", second.Ref, late.Ref)
	}
	third, err := svc.NextTask(ctx, "plan", "agent")
	if err != nil || third == nil {
		t.Fatalf("NextTask 3: task=%v err=%v", third, err)
	}
	if third.Ref != undated.Ref {
		t.Fatalf("NextTask 3 = %s, want undated %s last", third.Ref, undated.Ref)
	}

	// Clearing due_date removes it from JSON.
	cleared, err := svc.UpdateTask(ctx, service.TaskRef(second.Ref), service.Patch{DueDate: ptr(""), Force: true}, nil, "agent")
	if err != nil || cleared.DueDate != "" {
		t.Fatalf("clear due_date = %q err=%v", cleared.DueDate, err)
	}
}

func TestTaskArchiveVisibilityRestoreAndClaims(t *testing.T) {
	ctx := context.Background()
	svc, _ := openService(t)
	mustProject(t, svc, "Archive")

	active := mustCreate(t, svc, service.CreateInput{
		Project: "archive", Title: "active", Position: 1,
	}, "human")
	archived := mustCreate(t, svc, service.CreateInput{
		Project: "archive", Title: "archived", Position: 0, Priority: ptr("P0"),
	}, "human")

	// Archiving sets archived_at and clears taken_by.
	doing, err := svc.UpdateTask(ctx, service.TaskRef(archived.Ref), service.Patch{Status: ptr(store.StatusDoing)}, nil, "alice")
	if err != nil || doing.TakenBy != "alice" {
		t.Fatalf("move to doing = %+v err=%v", doing, err)
	}
	out, err := svc.UpdateTask(ctx, service.TaskRef(archived.Ref), service.Patch{Archived: ptr(true)}, nil, "human")
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if out.ArchivedAt == nil {
		t.Fatalf("archived task missing archived_at: %+v", out)
	}
	if out.TakenBy != "" {
		t.Fatalf("archiving left taken_by = %q, want empty", out.TakenBy)
	}

	// Direct fetch still works.
	got, _, err := svc.GetTask(ctx, service.TaskRef(archived.Ref))
	if err != nil || got.ArchivedAt == nil {
		t.Fatalf("GetTask archived = %+v err=%v", got, err)
	}

	// Default board/list/next_task exclude archived tasks.
	board, err := svc.Board(ctx, "archive", "", true)
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	for _, items := range board {
		for _, item := range items {
			if item.Ref == archived.Ref {
				t.Fatalf("default board included archived task: %+v", item)
			}
		}
	}
	listed, err := svc.ListTasks(ctx, "", "archive")
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(listed) != 1 || listed[0].Ref != active.Ref {
		t.Fatalf("default ListTasks = %+v, want only %s", listed, active.Ref)
	}

	// Explicit is:archived filter opts archived tasks in for list and board.
	listedArchived, err := svc.ListTasks(ctx, "is:archived", "archive")
	if err != nil {
		t.Fatalf("ListTasks is:archived: %v", err)
	}
	if len(listedArchived) != 1 || listedArchived[0].Ref != archived.Ref {
		t.Fatalf("ListTasks is:archived = %+v, want only %s", listedArchived, archived.Ref)
	}
	boardArchived, err := svc.Board(ctx, "archive", "is:archived", true)
	if err != nil {
		t.Fatalf("Board is:archived: %v", err)
	}
	found := false
	for _, items := range boardArchived {
		for _, item := range items {
			if item.Ref == archived.Ref {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("Board is:archived did not include %s", archived.Ref)
	}

	// next_task skips archived tasks (even a P0 one at position 0).
	next, err := svc.NextTask(ctx, "archive", "agent")
	if err != nil || next == nil || next.Ref != active.Ref {
		t.Fatalf("NextTask = %+v err=%v, want %s", next, err, active.Ref)
	}
	if _, err := svc.NextTask(ctx, "archive", "agent"); !errors.Is(err, service.ErrNoTask) {
		t.Fatalf("NextTask with only archived left err = %v, want ErrNoTask", err)
	}

	// Restore clears archived_at and makes the task visible again.
	restored, err := svc.UpdateTask(ctx, service.TaskRef(archived.Ref), service.Patch{Archived: ptr(false)}, nil, "human")
	if err != nil || restored.ArchivedAt != nil {
		t.Fatalf("restore = %+v err=%v", restored, err)
	}
	listed, err = svc.ListTasks(ctx, "", "archive")
	if err != nil {
		t.Fatalf("ListTasks after restore: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("ListTasks after restore len = %d, want 2", len(listed))
	}
}

func TestArchivedBlockerResolvesWaits(t *testing.T) {
	ctx := context.Background()
	svc, _ := openService(t)
	mustProject(t, svc, "Wait")

	blocker := mustCreate(t, svc, service.CreateInput{
		Project: "wait", Title: "blocker", Human: true,
	}, "human")
	dependent := mustCreate(t, svc, service.CreateInput{
		Project: "wait", Title: "dependent", WaitsOn: []string{blocker.Ref},
	}, "human")

	waiting, err := svc.ListTasks(ctx, "is:waiting", "wait")
	if err != nil || len(waiting) != 1 || waiting[0].Ref != dependent.Ref {
		t.Fatalf("is:waiting before archive = %+v err=%v", waiting, err)
	}
	beforeArchive, _, err := svc.GetTask(ctx, service.TaskRef(dependent.Ref))
	if err != nil {
		t.Fatalf("GetTask dependent before archive: %v", err)
	}
	if len(beforeArchive.WaitsOn) != 1 || len(beforeArchive.WaitingOn) != 1 || beforeArchive.WaitingOn[0] != blocker.Ref {
		t.Fatalf("waiting_on before archive = %v / %v, want unresolved %s", beforeArchive.WaitingOn, beforeArchive.WaitsOn, blocker.Ref)
	}
	if _, err := svc.UpdateTask(ctx, service.TaskRef(blocker.Ref), service.Patch{Archived: ptr(true)}, nil, "human"); err != nil {
		t.Fatalf("archive blocker: %v", err)
	}
	afterArchive, _, err := svc.GetTask(ctx, service.TaskRef(dependent.Ref))
	if err != nil {
		t.Fatalf("GetTask dependent after archive: %v", err)
	}
	if len(afterArchive.WaitsOn) != 1 || len(afterArchive.WaitingOn) != 0 {
		t.Fatalf("archived blocker: waits_on=%v waiting_on=%v, want raw edge kept and no unresolved blockers", afterArchive.WaitsOn, afterArchive.WaitingOn)
	}
	waiting, err = svc.ListTasks(ctx, "is:waiting", "wait")
	if err != nil || len(waiting) != 0 {
		t.Fatalf("is:waiting after archiving blocker = %+v err=%v, want empty", waiting, err)
	}
	next, err := svc.NextTask(ctx, "wait", "agent")
	if err != nil || next == nil || next.Ref != dependent.Ref {
		t.Fatalf("NextTask after archiving blocker = %+v err=%v, want %s", next, err, dependent.Ref)
	}
	// Restoring the blocker re-blocks the dependent (edge preserved).
	if _, err := svc.UpdateTask(ctx, service.TaskRef(blocker.Ref), service.Patch{Archived: ptr(false)}, nil, "human"); err != nil {
		t.Fatalf("restore blocker: %v", err)
	}
	if _, err := svc.UpdateTask(ctx, service.TaskRef(dependent.Ref), service.Patch{Status: ptr(store.StatusTodo), Force: true}, nil, "human"); err != nil {
		t.Fatalf("reset dependent: %v", err)
	}
	waiting, err = svc.ListTasks(ctx, "is:waiting", "wait")
	if err != nil || len(waiting) != 1 || waiting[0].Ref != dependent.Ref {
		t.Fatalf("is:waiting after restore = %+v err=%v, want %s", waiting, err, dependent.Ref)
	}
	if _, err := svc.NextTask(ctx, "wait", "agent"); !errors.Is(err, service.ErrNoTask) {
		t.Fatalf("NextTask with restored blocker err = %v, want ErrNoTask", err)
	}
}

func TestArchiveOpenCountsAndProjectSummary(t *testing.T) {
	ctx := context.Background()
	svc, _ := openService(t)
	mustProject(t, svc, "Counts")
	hidden := mustProject(t, svc, "Gone")
	task := mustCreate(t, svc, service.CreateInput{Project: "counts", Title: "archived"}, "human")
	if _, err := svc.UpdateTask(ctx, service.TaskRef(task.Ref), service.Patch{Archived: ptr(true)}, nil, "human"); err != nil {
		t.Fatalf("archive task: %v", err)
	}
	goneTask := mustCreate(t, svc, service.CreateInput{Project: "gone", Title: "archived"}, "human")
	if _, err := svc.UpdateTask(ctx, service.TaskRef(goneTask.Ref), service.Patch{Archived: ptr(true)}, nil, "human"); err != nil {
		t.Fatalf("archive gone task: %v", err)
	}
	if _, err := svc.ArchiveProject(ctx, hidden.Slug); err != nil {
		t.Fatalf("ArchiveProject: %v", err)
	}
	summaries, err := svc.ListProjectsSummary(ctx)
	if err != nil {
		t.Fatalf("ListProjectsSummary: %v", err)
	}
	foundCounts := false
	for _, s := range summaries {
		if s.Slug == "gone" {
			t.Fatalf("archived project with only archived tasks still listed: %+v", summaries)
		}
		if s.Slug == "counts" {
			foundCounts = true
			if s.OpenCount != 0 {
				t.Fatalf("open_count = %d, want 0 for archived task", s.OpenCount)
			}
		}
	}
	if !foundCounts {
		t.Fatalf("active project missing from summaries: %+v", summaries)
	}
}

func TestEnforcedClaimsLifecycleAndLocking(t *testing.T) {
	ctx := context.Background()
	svc, _ := openService(t)
	mustProject(t, svc, "Claims")

	queued := mustCreate(t, svc, service.CreateInput{
		Project: "claims", Title: "queued",
	}, "human")
	next, key, err := svc.NextTaskClaim(ctx, "claims", "claude")
	if err != nil || next == nil {
		t.Fatalf("NextTaskClaim: task=%v err=%v", next, err)
	}
	if next.Ref != queued.Ref || !next.Claimed || key == "" {
		t.Fatalf("NextTaskClaim task=%+v key=%q", next, key)
	}
	if next.TakenBy != "claude" {
		t.Fatalf("taken_by = %q, want claude", next.TakenBy)
	}
	// The claim key is never exposed through TaskOut JSON or detail/list.
	for _, m := range []map[string]any{jsonMap(t, next)} {
		for _, secretField := range []string{"claim_key", "claim", "force"} {
			if _, ok := m[secretField]; ok {
				t.Fatalf("TaskOut JSON exposes %q: %v", secretField, m)
			}
		}
	}
	listed, err := svc.ListTasks(ctx, "is:claimed", "claims")
	if err != nil || len(listed) != 1 || listed[0].Ref != queued.Ref {
		t.Fatalf("ListTasks is:claimed = %+v err=%v", listed, err)
	}
	rawList, _ := json.Marshal(listed)
	if strings.Contains(string(rawList), key) {
		t.Fatalf("claim key leaked in list_tasks JSON: %s", rawList)
	}

	// Comment-only updates stay allowed without the key.
	if _, err := svc.UpdateTask(ctx, service.TaskRef(queued.Ref), service.Patch{}, ptr("peer note"), "codex"); err != nil {
		t.Fatalf("comment-only update on claimed task: %v", err)
	}
	// Mutating updates without or with a wrong key are refused.
	if _, err := svc.UpdateTask(ctx, service.TaskRef(queued.Ref), service.Patch{Title: ptr("hijack")}, nil, "codex"); !errors.Is(err, service.ErrClaimed) {
		t.Fatalf("update without claim err = %v, want ErrClaimed", err)
	}
	if _, err := svc.UpdateTask(ctx, service.TaskRef(queued.Ref), service.Patch{Title: ptr("hijack"), Claim: "wrong"}, nil, "codex"); !errors.Is(err, service.ErrClaimed) {
		t.Fatalf("update with wrong claim err = %v, want ErrClaimed", err)
	}
	// The holder with the key can mutate and mark blocked.
	blocked, err := svc.UpdateTask(ctx, service.TaskRef(queued.Ref), service.Patch{
		Blocked: ptr(true), Claim: key, Title: ptr("queued v2"),
	}, nil, "claude")
	if err != nil {
		t.Fatalf("holder update: %v", err)
	}
	if !blocked.Blocked || !blocked.Claimed || blocked.Title != "queued v2" {
		t.Fatalf("holder update = %+v", blocked)
	}
	blockedList, err := svc.ListTasks(ctx, "is:blocked", "claims")
	if err != nil || len(blockedList) != 1 || blockedList[0].Ref != queued.Ref {
		t.Fatalf("ListTasks is:blocked = %+v err=%v", blockedList, err)
	}
	// Force overrides the lock.
	forced, err := svc.UpdateTask(ctx, service.TaskRef(queued.Ref), service.Patch{
		Title: ptr("forced"), Force: true,
	}, nil, "human")
	if err != nil || forced.Title != "forced" || !forced.Claimed {
		t.Fatalf("forced update = %+v err=%v", forced, err)
	}

	// Release requires the matching key (or force), clears claim/blocked and returns to todo.
	if _, err := svc.ReleaseTask(ctx, service.TaskRef(queued.Ref), "claude", "wrong", false); !errors.Is(err, service.ErrClaimed) {
		t.Fatalf("release wrong key err = %v, want ErrClaimed", err)
	}
	released, err := svc.ReleaseTask(ctx, service.TaskRef(queued.Ref), "claude", key, false)
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	if released.Status != store.StatusTodo || released.Claimed || released.Blocked || released.TakenBy != "" {
		t.Fatalf("released task = %+v", released)
	}

	// claim_task on a specific todo task, same-name sessions are kept apart.
	specific := mustCreate(t, svc, service.CreateInput{Project: "claims", Title: "specific"}, "human")
	claimed, key2, err := svc.ClaimTask(ctx, service.TaskRef(specific.Ref), "codex", "", false)
	if err != nil || !claimed.Claimed || claimed.Status != store.StatusDoing || key2 == "" {
		t.Fatalf("ClaimTask specific = %+v key=%q err=%v", claimed, key2, err)
	}
	if _, _, err := svc.ClaimTask(ctx, service.TaskRef(specific.Ref), "codex", "", false); !errors.Is(err, service.ErrClaimed) {
		t.Fatalf("same-name second claim err = %v, want ErrClaimed", err)
	}
	if _, err := svc.UpdateTask(ctx, service.TaskRef(specific.Ref), service.Patch{Title: ptr("nope"), Claim: key}, nil, "codex"); !errors.Is(err, service.ErrClaimed) {
		t.Fatalf("old key after takeover should fail, err = %v", err)
	}
	// force takeover gives a new key; old key stops working.
	taken, key3, err := svc.ClaimTask(ctx, service.TaskRef(specific.Ref), "claude", "", true)
	if err != nil || key3 == "" || key3 == key2 || taken.TakenBy != "claude" {
		t.Fatalf("force claim = %+v key=%q err=%v", taken, key3, err)
	}
	if _, err := svc.UpdateTask(ctx, service.TaskRef(specific.Ref), service.Patch{Title: ptr("stale"), Claim: key2}, nil, "codex"); !errors.Is(err, service.ErrClaimed) {
		t.Fatalf("old claim key update err = %v, want ErrClaimed", err)
	}

	// Block then resume with the same key.
	blocked2, err := svc.UpdateTask(ctx, service.TaskRef(specific.Ref), service.Patch{Blocked: ptr(true), Claim: key3}, nil, "claude")
	if err != nil || !blocked2.Blocked {
		t.Fatalf("block specific: %+v err=%v", blocked2, err)
	}
	resumed, key3b, err := svc.ClaimTask(ctx, service.TaskRef(specific.Ref), "claude", key3, false)
	if err != nil || resumed.Blocked || !resumed.Claimed || key3b != key3 {
		t.Fatalf("resume claim = %+v key=%q err=%v", resumed, key3b, err)
	}

	// Leaving doing ends the claim and clears blocked/taken_by.
	left, err := svc.UpdateTask(ctx, service.TaskRef(specific.Ref), service.Patch{Status: ptr(store.StatusReview), Claim: key3}, nil, "claude")
	if err != nil || left.Claimed || left.Blocked || left.TakenBy != "" {
		t.Fatalf("leave doing = %+v err=%v", left, err)
	}

	// Archiving clears the claim; archived tasks cannot be claimed.
	third := mustCreate(t, svc, service.CreateInput{Project: "claims", Title: "third"}, "human")
	_, key4, err := svc.ClaimTask(ctx, service.TaskRef(third.Ref), "agent", "", false)
	if err != nil {
		t.Fatalf("claim third: %v", err)
	}
	archived, err := svc.UpdateTask(ctx, service.TaskRef(third.Ref), service.Patch{Archived: ptr(true), Claim: key4}, nil, "agent")
	if err != nil || archived.Claimed || archived.Blocked || archived.TakenBy != "" {
		t.Fatalf("archive claimed = %+v err=%v", archived, err)
	}
	if _, _, err := svc.ClaimTask(ctx, service.TaskRef(third.Ref), "agent", "", true); err == nil {
		t.Fatal("claiming an archived task succeeded")
	}

	// Human-owned and waiting tasks cannot be claimed.
	humanTask := mustCreate(t, svc, service.CreateInput{Project: "claims", Title: "human", Human: true}, "human")
	if _, _, err := svc.ClaimTask(ctx, service.TaskRef(humanTask.Ref), "agent", "", false); err == nil {
		t.Fatal("claiming a human task succeeded")
	}
	blocker := mustCreate(t, svc, service.CreateInput{Project: "claims", Title: "blocker", Human: true}, "human")
	waitingTask := mustCreate(t, svc, service.CreateInput{Project: "claims", Title: "waiting", WaitsOn: []string{blocker.Ref}}, "human")
	if _, _, err := svc.ClaimTask(ctx, service.TaskRef(waitingTask.Ref), "agent", "", false); err == nil {
		t.Fatal("claiming a waiting task succeeded")
	}
}

func TestConcurrentClaimTask(t *testing.T) {
	ctx := context.Background()
	svc, _ := openService(t)
	mustProject(t, svc, "Race")
	task := mustCreate(t, svc, service.CreateInput{Project: "race", Title: "only one"}, "human")

	type result struct {
		key string
		err error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for _, caller := range []string{"agent-a", "agent-b"} {
		wg.Add(1)
		go func(caller string) {
			defer wg.Done()
			<-start
			_, key, err := svc.ClaimTask(ctx, service.TaskRef(task.Ref), caller, "", false)
			results <- result{key: key, err: err}
		}(caller)
	}
	close(start)
	wg.Wait()
	close(results)
	successes, claimed := 0, 0
	for r := range results {
		if r.err == nil {
			successes++
			if r.key == "" {
				t.Error("winning claim returned empty key")
			}
		} else if errors.Is(r.err, service.ErrClaimed) {
			claimed++
		} else {
			t.Errorf("unexpected claim error: %v", r.err)
		}
	}
	if successes != 1 || claimed != 1 {
		t.Fatalf("concurrent claim successes=%d claimed-errors=%d, want 1/1", successes, claimed)
	}
}
