package service

import (
	"testing"
	"time"

	"tsugi-board/internal/store"
)

func TestStageTiming(t *testing.T) {
	base := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }
	entry := func(status store.TaskStatus, min int) store.StageEntry {
		return store.StageEntry{Status: status, EnteredAt: at(min)}
	}

	t.Run("doing to done", func(t *testing.T) {
		history := []store.StageEntry{
			entry(store.StatusTodo, 0),
			entry(store.StatusDoing, 5),
			entry(store.StatusReview, 15),
			entry(store.StatusDone, 40),
		}
		doing, done, secs := stageTiming(history, store.StatusDone)
		if doing == nil || !doing.Equal(at(5)) {
			t.Errorf("doingStartedAt = %v, want %v", doing, at(5))
		}
		if done == nil || !done.Equal(at(40)) {
			t.Errorf("doneAt = %v, want %v", done, at(40))
		}
		if secs == nil || *secs != 35*60 {
			t.Errorf("seconds = %v, want %d", secs, 35*60)
		}
	})

	t.Run("done without doing", func(t *testing.T) {
		history := []store.StageEntry{entry(store.StatusTodo, 0), entry(store.StatusDone, 4)}
		doing, done, secs := stageTiming(history, store.StatusDone)
		if doing != nil || secs != nil {
			t.Errorf("doing=%v secs=%v, want nil/nil", doing, secs)
		}
		if done == nil || !done.Equal(at(4)) {
			t.Errorf("doneAt = %v, want %v", done, at(4))
		}
	})

	t.Run("reopened and currently doing", func(t *testing.T) {
		history := []store.StageEntry{
			entry(store.StatusDoing, 5),
			entry(store.StatusDone, 10),
			entry(store.StatusDoing, 20),
		}
		doing, done, secs := stageTiming(history, store.StatusDoing)
		if doing == nil || !doing.Equal(at(20)) {
			t.Errorf("doingStartedAt = %v, want %v", doing, at(20))
		}
		if done != nil || secs != nil {
			t.Errorf("done=%v secs=%v, want nil/nil", done, secs)
		}
	})

	t.Run("second done cycle uses latest doing", func(t *testing.T) {
		history := []store.StageEntry{
			entry(store.StatusDoing, 5),
			entry(store.StatusDone, 10),
			entry(store.StatusDoing, 20),
			entry(store.StatusDone, 30),
		}
		doing, done, secs := stageTiming(history, store.StatusDone)
		if doing == nil || !doing.Equal(at(20)) {
			t.Errorf("doingStartedAt = %v, want %v", doing, at(20))
		}
		if done == nil || !done.Equal(at(30)) {
			t.Errorf("doneAt = %v, want %v", done, at(30))
		}
		if secs == nil || *secs != 10*60 {
			t.Errorf("seconds = %v, want %d", secs, 10*60)
		}
	})

	t.Run("in review after doing", func(t *testing.T) {
		history := []store.StageEntry{
			entry(store.StatusTodo, 0),
			entry(store.StatusDoing, 5),
			entry(store.StatusReview, 8),
		}
		doing, done, secs := stageTiming(history, store.StatusReview)
		if doing == nil || !doing.Equal(at(5)) {
			t.Errorf("doingStartedAt = %v, want %v", doing, at(5))
		}
		if done != nil || secs != nil {
			t.Errorf("done=%v secs=%v, want nil/nil", done, secs)
		}
	})

	t.Run("never in doing", func(t *testing.T) {
		history := []store.StageEntry{entry(store.StatusTodo, 0)}
		doing, done, secs := stageTiming(history, store.StatusTodo)
		if doing != nil || done != nil || secs != nil {
			t.Errorf("got doing=%v done=%v secs=%v, want all nil", doing, done, secs)
		}
	})
}
