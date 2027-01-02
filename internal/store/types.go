package store

import (
	"errors"
	"fmt"
	"time"
)

// TaskStatus is a column in the fixed board order.
type TaskStatus string

const (
	StatusBacklog TaskStatus = "backlog"
	StatusTodo    TaskStatus = "todo"
	StatusDoing   TaskStatus = "doing"
	StatusReview  TaskStatus = "review"
	StatusDone    TaskStatus = "done"
	StatusClosed  TaskStatus = "closed"
)

// AllStatuses lists every status in enum order.
var AllStatuses = []TaskStatus{
	StatusBacklog,
	StatusTodo,
	StatusDoing,
	StatusReview,
	StatusDone,
	StatusClosed,
}

// ColumnOrder is the fixed left-to-right column order (same as the enum order).
var ColumnOrder = []TaskStatus{
	StatusBacklog,
	StatusTodo,
	StatusDoing,
	StatusReview,
	StatusDone,
	StatusClosed,
}

// ErrNotFound is returned when a project, task, comment, or image does not exist.
var ErrNotFound = errors.New("store: not found")

type Project struct {
	ID        int64
	Slug      string
	Name      string
	Archived  bool
	Position  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Task struct {
	ID          int64
	ProjectID   int64
	Number      int
	Title       string
	Description string
	DueDate     string
	URL         string
	TakenBy     string
	ClaimKey    string
	Blocked     bool
	Status      TaskStatus
	Tags        []string
	Human       bool
	Escalated   bool
	Priority    *string
	Position    int
	WaitsOn     []int64
	ArchivedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time

	// ProjectSlug is denormalised from the owning project on read paths so
	// Ref can produce the public slug#number form.
	ProjectSlug string
}

// Ref returns the public task reference "<project-slug>#<number>".
func (t Task) Ref() string {
	return fmt.Sprintf("%s#%d", t.ProjectSlug, t.Number)
}

// StageEntry records when a task entered a status.
type StageEntry struct {
	Status    TaskStatus
	EnteredAt time.Time
}

// WaitTarget is the status/archival snapshot of a task that another task
// waits on, used to project the resolved waiting_on list.
type WaitTarget struct {
	ID       int64
	Ref      string
	Status   TaskStatus
	Archived bool
}

// TaskView is a task with its project slug and comment/image counts.
type TaskView struct {
	Task
	ProjectSlug    string
	CommentCount   int
	ImageCount     int
	WaitsOnRefs    []string
	WaitsOnTargets []WaitTarget
	StageHistory   []StageEntry
}

// Ref returns the public task reference using the view's project slug.
func (v TaskView) Ref() string {
	return fmt.Sprintf("%s#%d", v.ProjectSlug, v.Number)
}

type Comment struct {
	ID        int64
	TaskID    int64
	Body      string
	Author    string
	CreatedAt time.Time
}

type Image struct {
	ID        int64
	TaskID    int64
	Filename  string
	CreatedAt time.Time
}

type EventKind string

const (
	EventTaskCreated      EventKind = "task.created"
	EventTaskMoved        EventKind = "task.moved"
	EventTaskUpdated      EventKind = "task.updated"
	EventTaskDeleted      EventKind = "task.deleted"
	EventCommentAdded     EventKind = "comment.added"
	EventProjectCreated   EventKind = "project.created"
	EventProjectUpdated   EventKind = "project.updated"
	EventProjectArchived  EventKind = "project.archived"
	EventProjectRestored  EventKind = "project.restored"
	EventProjectReordered EventKind = "project.reordered"
	EventSettingsUpdated  EventKind = "settings.updated"
)

type Event struct {
	Seq         int64
	Cursor      string
	Kind        EventKind
	TaskRef     string
	ProjectSlug string
	From        string
	To          string
	Author      string
	FromProject string
	ToProject   string
	TaskID      int64
	ProjectID   int64
	At          time.Time
}

type Settings struct {
	BacklogEnabled   bool
	ClosedEnabled    bool
	PriorityEnabled  bool
	HiddenProperties []string
	Theme            string
	Language         string
	EventsRetention  int
}

// DefaultSettings returns the frozen initial board settings.
func DefaultSettings() Settings {
	return Settings{
		BacklogEnabled:   false,
		ClosedEnabled:    false,
		PriorityEnabled:  true,
		HiddenProperties: []string{},
		Theme:            "system",
		Language:         "en",
		EventsRetention:  1000,
	}
}
