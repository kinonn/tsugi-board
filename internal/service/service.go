// Package service owns TsugiBoard's shared domain rules. Both the REST API
// and the MCP server call into this package so visibility, toggles, waits_on
// lifecycle, next_task claims, and atomic updates behave identically.
package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"tsugi-board/internal/filter"
	"tsugi-board/internal/store"
)

// Sentinel errors mapped 1:1 by the HTTP/MCP layers. Wrapped errors carry a
// human-readable property or reason after the sentinel.
var (
	ErrNoTask         = errors.New("service: no eligible task")
	ErrValidation     = errors.New("service: validation failed")
	ErrCycle          = errors.New("service: waits_on cycle")
	ErrHiddenProperty = errors.New("service: hidden property")
	ErrClaimed        = errors.New("service: task is claimed")
)

func newClaimKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func claimKeyMatches(want, got string) bool {
	if want == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

func claimedError(tv store.TaskView) error {
	holder := strings.TrimSpace(tv.TakenBy)
	if holder == "" {
		holder = "another session"
	}
	return fmt.Errorf("%w: held by %s; pass its claim key or force:true", ErrClaimed, holder)
}

const maxCommentBytes = 16384

// Service exposes board operations over a Store.
type Service struct {
	store *store.Store
}

// New constructs a Service over st.
func New(st *store.Store) *Service {
	return &Service{store: st}
}

// TaskRef is a task reference: either a global task ID ("42") or the public
// "<project-slug>#<number>" form.
type TaskRef string

// TaskOut is the stable API/MCP task JSON shape. Optional fields are omitted
// when unset, disabled (priority), or hidden by board settings (§12.2/§12.5).
type TaskOut struct {
	ID                 int64            `json:"id"`
	Project            string           `json:"project"`
	Number             int              `json:"number"`
	Ref                string           `json:"ref"`
	Title              string           `json:"title"`
	Description        string           `json:"description,omitempty"`
	DueDate            string           `json:"due_date,omitempty"`
	Status             store.TaskStatus `json:"status"`
	Tags               []string         `json:"tags,omitempty"`
	URL                string           `json:"url,omitempty"`
	Human              bool             `json:"human"`
	Comments           int              `json:"comments,omitempty"`
	Images             int              `json:"images,omitempty"`
	Priority           *string          `json:"priority,omitempty"`
	Escalated          bool             `json:"escalated,omitempty"`
	TakenBy            string           `json:"taken_by,omitempty"`
	Claimed            bool             `json:"claimed,omitempty"`
	Blocked            bool             `json:"blocked,omitempty"`
	WaitingOn          []string         `json:"waiting_on,omitempty"`
	WaitsOn            []string         `json:"waits_on,omitempty"`
	CreatedAt          time.Time        `json:"created_at"`
	UpdatedAt          time.Time        `json:"updated_at"`
	DoingStartedAt     *time.Time       `json:"doing_started_at,omitempty"`
	DoneAt             *time.Time       `json:"done_at,omitempty"`
	DoingToDoneSeconds *int64           `json:"doing_to_done_seconds,omitempty"`
	ArchivedAt         *time.Time       `json:"archived_at,omitempty"`
}

// StageEntryOut is one recorded stage entry for a task.
type StageEntryOut struct {
	Status    store.TaskStatus `json:"status"`
	EnteredAt time.Time        `json:"entered_at"`
}

// CommentOut is the API/MCP-facing comment shape.
type CommentOut struct {
	ID        int64     `json:"id"`
	TaskID    int64     `json:"task_id"`
	Body      string    `json:"body"`
	Author    string    `json:"author"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateInput describes a new task. Project is a project slug; WaitsOn values
// are task references (global id or slug#number).
type CreateInput struct {
	Project     string           `json:"project"`
	Title       string           `json:"title"`
	Description string           `json:"description,omitempty"`
	DueDate     string           `json:"due_date,omitempty"`
	Tags        []string         `json:"tags,omitempty"`
	URL         string           `json:"url,omitempty"`
	Priority    *string          `json:"priority,omitempty"`
	Status      store.TaskStatus `json:"status,omitempty"`
	Human       bool             `json:"human,omitempty"`
	Escalated   bool             `json:"escalated,omitempty"`
	WaitsOn     []string         `json:"waits_on,omitempty"`
	Position    int              `json:"position,omitempty"`
}

// Patch is a partial task update. Pointer fields distinguish absent from set.
// Priority pointing at "" clears the priority. WaitsOn replaces the full set.
type Patch struct {
	Title       *string           `json:"title,omitempty"`
	Description *string           `json:"description,omitempty"`
	DueDate     *string           `json:"due_date,omitempty"`
	Status      *store.TaskStatus `json:"status,omitempty"`
	Tags        *[]string         `json:"tags,omitempty"`
	URL         *string           `json:"url,omitempty"`
	Human       *bool             `json:"human,omitempty"`
	Priority    *string           `json:"priority,omitempty"`
	Project     *string           `json:"project,omitempty"`
	WaitsOn     *[]string         `json:"waits_on,omitempty"`
	Escalated   *bool             `json:"escalated,omitempty"`
	Archived    *bool             `json:"archived,omitempty"`
	Blocked     *bool             `json:"blocked,omitempty"`
	Position    *int              `json:"position,omitempty"`
	// Claim and Force are control fields for mutating a claimed task; they are
	// never persisted.
	Claim string `json:"claim,omitempty"`
	Force bool   `json:"force,omitempty"`
}

func taskArchived(t store.TaskView) bool {
	return !t.ArchivedAt.IsZero()
}

// filterIncludesArchived reports whether the filter explicitly opts archived
// tasks in via a non-negated is:archived term.
func filterIncludesArchived(expr filter.Expr) bool {
	for _, term := range expr.Terms {
		if term.Negated || term.Qualifier != "is" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(term.Value), "archived") {
			return true
		}
	}
	return false
}

// SettingsPatch is a partial settings update.
type SettingsPatch struct {
	BacklogEnabled   *bool     `json:"backlog_enabled,omitempty"`
	ClosedEnabled    *bool     `json:"closed_enabled,omitempty"`
	PriorityEnabled  *bool     `json:"priority_enabled,omitempty"`
	HiddenProperties *[]string `json:"hidden_properties,omitempty"`
	Theme            *string   `json:"theme,omitempty"`
	Language         *string   `json:"language,omitempty"`
	EventsRetention  *int      `json:"events_retention,omitempty"`
}

func viewSlug(t store.TaskView) string {
	if t.ProjectSlug != "" {
		return t.ProjectSlug
	}
	if t.Task.ProjectSlug != "" {
		return t.Task.ProjectSlug
	}
	return ""
}

func viewRef(t store.TaskView) string {
	return fmt.Sprintf("%s#%d", viewSlug(t), t.Number)
}

func hiddenProperty(settings store.Settings, property string) bool {
	for _, h := range settings.HiddenProperties {
		if strings.EqualFold(h, property) {
			return true
		}
	}
	return false
}

// stageTiming derives Doing-cycle timing from a task's stage history. A
// completed Doing->Done duration uses the most recent Doing entry before the
// task's Done entry; non-done tasks expose the start of their current Doing
// cycle (if any) but no completed duration.
func stageTiming(history []store.StageEntry, current store.TaskStatus) (doingStartedAt, doneAt *time.Time, doingToDoneSeconds *int64) {
	lastDone := -1
	for i, e := range history {
		if e.Status == store.StatusDone {
			lastDone = i
		}
	}
	if current == store.StatusDone && lastDone >= 0 {
		d := history[lastDone].EnteredAt
		doneAt = &d
		for j := lastDone - 1; j >= 0; j-- {
			if history[j].Status != store.StatusDoing {
				continue
			}
			s := history[j].EnteredAt
			doingStartedAt = &s
			secs := int64(d.Sub(s) / time.Second)
			if secs < 0 {
				secs = 0
			}
			doingToDoneSeconds = &secs
			break
		}
		return
	}
	for j := len(history) - 1; j > lastDone; j-- {
		if history[j].Status == store.StatusDoing {
			s := history[j].EnteredAt
			doingStartedAt = &s
			break
		}
	}
	return
}

// Project converts a task view into the stable TaskOut shape, omitting hidden
// or disabled properties.
func Project(t store.TaskView, comments []store.Comment, settings store.Settings) TaskOut {
	slug := viewSlug(t)
	out := TaskOut{
		ID:        t.ID,
		Project:   slug,
		Number:    t.Number,
		Ref:       fmt.Sprintf("%s#%d", slug, t.Number),
		Title:     t.Title,
		Status:    t.Status,
		Human:     t.Human,
		Escalated: t.Escalated,
		TakenBy:   t.TakenBy,
		Claimed:   t.ClaimKey != "",
		Blocked:   t.Blocked,
		CreatedAt: t.CreatedAt,
		UpdatedAt: t.UpdatedAt,
	}
	out.DoingStartedAt, out.DoneAt, out.DoingToDoneSeconds = stageTiming(t.StageHistory, t.Status)
	out.DueDate = t.DueDate
	if !t.ArchivedAt.IsZero() {
		at := t.ArchivedAt
		out.ArchivedAt = &at
	}
	if !hiddenProperty(settings, "description") {
		out.Description = t.Description
	}
	if !hiddenProperty(settings, "tags") && len(t.Tags) > 0 {
		out.Tags = append([]string(nil), t.Tags...)
	}
	if !hiddenProperty(settings, "url") {
		out.URL = t.URL
	}
	if !hiddenProperty(settings, "comments") {
		count := t.CommentCount
		if len(comments) > count {
			count = len(comments)
		}
		out.Comments = count
	}
	if !hiddenProperty(settings, "images") {
		out.Images = t.ImageCount
	}
	if settings.PriorityEnabled && t.Priority != nil && strings.TrimSpace(*t.Priority) != "" {
		v := *t.Priority
		out.Priority = &v
	}
	if len(t.WaitsOnRefs) > 0 {
		out.WaitsOn = append([]string(nil), t.WaitsOnRefs...)
		waiting := make([]string, 0, len(t.WaitsOnTargets))
		for _, target := range t.WaitsOnTargets {
			if target.Archived || target.Status == store.StatusDone {
				continue
			}
			if target.Status == store.StatusClosed && settings.ClosedEnabled {
				continue
			}
			waiting = append(waiting, target.Ref)
		}
		if len(waiting) > 0 {
			out.WaitingOn = waiting
		}
	}
	return out
}

func hiddenErr(property string) error {
	return fmt.Errorf("%w: %s", ErrHiddenProperty, property)
}

func normalizeStatus(in store.TaskStatus) (store.TaskStatus, error) {
	s := store.TaskStatus(strings.ToLower(strings.TrimSpace(string(in))))
	for _, valid := range store.AllStatuses {
		if s == valid {
			return s, nil
		}
	}
	return "", fmt.Errorf("%w: invalid status %q", ErrValidation, in)
}

func checkStatusEnabled(status store.TaskStatus, settings store.Settings) error {
	if status == store.StatusBacklog && !settings.BacklogEnabled {
		return fmt.Errorf("%w: backlog column is disabled", ErrValidation)
	}
	if status == store.StatusClosed && !settings.ClosedEnabled {
		return fmt.Errorf("%w: closed column is disabled", ErrValidation)
	}
	return nil
}

// normalizeDueDate validates the date-only YYYY-MM-DD format; empty clears.
func normalizeDueDate(in string) (string, error) {
	v := strings.TrimSpace(in)
	if v == "" {
		return "", nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil || t.Format("2006-01-02") != v {
		return "", fmt.Errorf("%w: invalid due_date %q (want YYYY-MM-DD)", ErrValidation, in)
	}
	return v, nil
}

// dueBefore orders dated tasks ascending with undated tasks last.
func dueBefore(a, b string) bool {
	if a == b {
		return false
	}
	if a == "" {
		return false
	}
	if b == "" {
		return true
	}
	return a < b
}

func normalizePriority(in string) (*string, error) {
	v := strings.ToUpper(strings.TrimSpace(in))
	if v == "" {
		return nil, nil
	}
	switch v {
	case "P0", "P1", "P2", "P3":
		return &v, nil
	default:
		return nil, fmt.Errorf("%w: invalid priority %q", ErrValidation, in)
	}
}

func priorityRank(p *string) int {
	if p == nil || strings.TrimSpace(*p) == "" {
		return 2
	}
	switch strings.ToUpper(strings.TrimSpace(*p)) {
	case "P0":
		return 0
	case "P1":
		return 1
	case "P2":
		return 2
	case "P3":
		return 3
	default:
		return 2
	}
}

func indexViews(views []store.TaskView) (map[int64]store.TaskView, map[string]store.TaskView) {
	byID := make(map[int64]store.TaskView, len(views))
	byRef := make(map[string]store.TaskView, len(views))
	for _, v := range views {
		byID[v.ID] = v
		byRef[refKey(viewSlug(v), v.Number)] = v
	}
	return byID, byRef
}

func refKey(slug string, number int) string {
	return fmt.Sprintf("%s#%d", strings.ToLower(strings.TrimSpace(slug)), number)
}

func resolveWaitRefs(refs []string, byID map[int64]store.TaskView, byRef map[string]store.TaskView) ([]int64, error) {
	out := make([]int64, 0, len(refs))
	seen := make(map[int64]bool, len(refs))
	for _, raw := range refs {
		ref := strings.TrimSpace(raw)
		var id int64
		if strings.Contains(ref, "#") {
			parts := strings.SplitN(ref, "#", 2)
			if parts[0] == "" || parts[1] == "" {
				return nil, fmt.Errorf("%w: invalid task ref %q", ErrValidation, raw)
			}
			num, parseErr := strconv.Atoi(parts[1])
			if parseErr != nil || num <= 0 {
				return nil, fmt.Errorf("%w: invalid task ref %q", ErrValidation, raw)
			}
			v, found := byRef[refKey(parts[0], num)]
			if !found {
				return nil, store.ErrNotFound
			}
			id = v.ID
		} else {
			parsed, parseErr := strconv.ParseInt(ref, 10, 64)
			if parseErr != nil || parsed <= 0 {
				return nil, fmt.Errorf("%w: invalid task ref %q", ErrValidation, raw)
			}
			if _, ok := byID[parsed]; !ok {
				return nil, store.ErrNotFound
			}
			id = parsed
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func (s *Service) taskTx(ctx context.Context, tx *sql.Tx, ref TaskRef) (store.TaskView, error) {
	raw := strings.TrimSpace(string(ref))
	if raw == "" {
		return store.TaskView{}, fmt.Errorf("%w: empty task ref", ErrValidation)
	}
	if strings.Contains(raw, "#") {
		parts := strings.SplitN(raw, "#", 2)
		if parts[0] == "" || parts[1] == "" {
			return store.TaskView{}, fmt.Errorf("%w: invalid task ref %q", ErrValidation, ref)
		}
		num, err := strconv.Atoi(parts[1])
		if err != nil || num <= 0 {
			return store.TaskView{}, fmt.Errorf("%w: invalid task ref %q", ErrValidation, ref)
		}
		v, err := s.store.GetTaskByRefTx(ctx, tx, parts[0], num)
		if errors.Is(err, store.ErrNotFound) && parts[0] != strings.ToLower(parts[0]) {
			v, err = s.store.GetTaskByRefTx(ctx, tx, strings.ToLower(parts[0]), num)
		}
		return v, err
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return store.TaskView{}, fmt.Errorf("%w: invalid task ref %q", ErrValidation, ref)
	}
	return s.store.GetTaskTx(ctx, tx, id)
}

func blockedByWaits(v store.TaskView, byID map[int64]store.TaskView, settings store.Settings) bool {
	for _, dep := range v.WaitsOn {
		target, ok := byID[dep]
		if !ok {
			continue
		}
		if !target.ArchivedAt.IsZero() {
			continue
		}
		if target.Status == store.StatusDone {
			continue
		}
		if target.Status == store.StatusClosed && settings.ClosedEnabled {
			continue
		}
		return true
	}
	return false
}

func unresolvedMap(views []store.TaskView, settings store.Settings) map[int64]bool {
	out := make(map[int64]bool, len(views))
	for _, v := range views {
		if !v.ArchivedAt.IsZero() || v.Status == store.StatusDone {
			out[v.ID] = false
		} else if v.Status == store.StatusClosed && settings.ClosedEnabled {
			out[v.ID] = false
		} else {
			out[v.ID] = true
		}
	}
	return out
}

func hasCycle(taskID int64, effective []int64, byID map[int64]store.TaskView) bool {
	adj := func(id int64) []int64 {
		if id == taskID {
			return effective
		}
		if v, ok := byID[id]; ok {
			return v.WaitsOn
		}
		return nil
	}
	for _, target := range effective {
		if target == taskID {
			return true
		}
		stack := []int64{target}
		seen := map[int64]bool{}
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if cur == taskID {
				return true
			}
			if seen[cur] {
				continue
			}
			seen[cur] = true
			stack = append(stack, adj(cur)...)
		}
	}
	return false
}

// CreateTask validates and creates a task plus waits_on edges and its
// task.created event in one transaction.
func (s *Service) CreateTask(ctx context.Context, in CreateInput, caller string) (TaskOut, error) {
	if strings.TrimSpace(in.Title) == "" {
		return TaskOut{}, fmt.Errorf("%w: title is required", ErrValidation)
	}
	var out TaskOut
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		project, err := s.store.GetProjectBySlugTx(ctx, tx, strings.TrimSpace(in.Project))
		if errors.Is(err, store.ErrNotFound) {
			project, err = s.store.GetProjectBySlugTx(ctx, tx, strings.ToLower(strings.TrimSpace(in.Project)))
		}
		if err != nil {
			return err
		}
		if project.Archived {
			return fmt.Errorf("%w: project is archived", ErrValidation)
		}

		dueDate, err := normalizeDueDate(in.DueDate)
		if err != nil {
			return err
		}
		status := in.Status
		if status == "" {
			status = store.StatusTodo
		}
		status, err = normalizeStatus(status)
		if err != nil {
			return err
		}
		if err := checkStatusEnabled(status, settings); err != nil {
			return err
		}

		if in.Description != "" && hiddenProperty(settings, "description") {
			return hiddenErr("description")
		}
		if len(in.Tags) > 0 && hiddenProperty(settings, "tags") {
			return hiddenErr("tags")
		}
		if in.URL != "" && hiddenProperty(settings, "url") {
			return hiddenErr("url")
		}

		var priority *string
		if in.Priority != nil && strings.TrimSpace(*in.Priority) != "" {
			if !settings.PriorityEnabled {
				return fmt.Errorf("%w: priority is disabled", ErrValidation)
			}
			priority, err = normalizePriority(*in.Priority)
			if err != nil {
				return err
			}
		}

		views, err := s.store.ListTaskViewsTx(ctx, tx)
		if err != nil {
			return err
		}
		byID, byRef := indexViews(views)
		waitIDs, err := resolveWaitRefs(in.WaitsOn, byID, byRef)
		if err != nil {
			return err
		}
		for _, dep := range waitIDs {
			target, ok := byID[dep]
			if !ok {
				return store.ErrNotFound
			}
			if target.ProjectID != project.ID {
				return fmt.Errorf("%w: waits_on target must be in the same project", ErrValidation)
			}
		}

		task := store.Task{
			ProjectID:   project.ID,
			Title:       in.Title,
			Description: in.Description,
			DueDate:     dueDate,
			URL:         in.URL,
			Status:      status,
			Tags:        append([]string{}, in.Tags...),
			Human:       in.Human,
			Escalated:   in.Escalated,
			Priority:    priority,
			Position:    in.Position,
			WaitsOn:     waitIDs,
		}
		created, err := s.store.CreateTaskTx(ctx, tx, task)
		if err != nil {
			return err
		}
		if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
			Kind:        store.EventTaskCreated,
			TaskRef:     created.Ref(),
			ProjectSlug: project.Slug,
			To:          string(created.Status),
			Author:      caller,
			TaskID:      created.ID,
			ProjectID:   project.ID,
		}); err != nil {
			return err
		}
		tv, err := s.store.GetTaskTx(ctx, tx, created.ID)
		if err != nil {
			return err
		}
		out = Project(tv, nil, settings)
		return nil
	})
	return out, err
}

// GetTask returns a task and its comments thread. Direct fetch works even when
// the task's column or any property is hidden; hidden comments are omitted.
func (s *Service) GetTask(ctx context.Context, ref TaskRef) (TaskOut, []CommentOut, error) {
	var (
		out      TaskOut
		comments []CommentOut
	)
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		tv, err := s.taskTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if hiddenProperty(settings, "comments") {
			out = Project(tv, nil, settings)
			comments = nil
			return nil
		}
		rows, err := s.store.ListCommentsTx(ctx, tx, tv.ID)
		if err != nil {
			return err
		}
		out = Project(tv, rows, settings)
		comments = make([]CommentOut, 0, len(rows))
		for _, c := range rows {
			comments = append(comments, CommentOut{
				ID: c.ID, TaskID: c.TaskID, Body: c.Body, Author: c.Author, CreatedAt: c.CreatedAt,
			})
		}
		return nil
	})
	return out, comments, err
}

// TaskDetail is a task plus its comments thread, waits_on refs, reverse
// "blocks" refs (tasks waiting on this one), and stage history. Comments is nil
// when the comments property is hidden.
type TaskDetail struct {
	Task         TaskOut
	Comments     []CommentOut
	WaitsOn      []string
	Blocks       []string
	StageHistory []StageEntryOut
}

// GetTaskDetail returns the task view payload used by GET /api/tasks/<ref>
// and MCP get_task in one consistent transaction.
func (s *Service) GetTaskDetail(ctx context.Context, ref TaskRef) (TaskDetail, error) {
	var out TaskDetail
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		tv, err := s.taskTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		detail := TaskDetail{
			WaitsOn:      append([]string{}, tv.WaitsOnRefs...),
			Blocks:       []string{},
			StageHistory: make([]StageEntryOut, 0, len(tv.StageHistory)),
		}
		if detail.WaitsOn == nil {
			detail.WaitsOn = []string{}
		}
		for _, e := range tv.StageHistory {
			detail.StageHistory = append(detail.StageHistory, StageEntryOut{Status: e.Status, EnteredAt: e.EnteredAt})
		}
		detail.Task = Project(tv, nil, settings)
		if !hiddenProperty(settings, "comments") {
			rows, err := s.store.ListCommentsTx(ctx, tx, tv.ID)
			if err != nil {
				return err
			}
			detail.Comments = make([]CommentOut, 0, len(rows))
			for _, c := range rows {
				detail.Comments = append(detail.Comments, CommentOut{
					ID: c.ID, TaskID: c.TaskID, Body: c.Body, Author: c.Author, CreatedAt: c.CreatedAt,
				})
			}
			detail.Task = Project(tv, rows, settings)
		}
		views, err := s.store.ListTaskViewsTx(ctx, tx)
		if err != nil {
			return err
		}
		for _, other := range views {
			if other.ID == tv.ID {
				continue
			}
			blocks := false
			for _, dep := range other.WaitsOn {
				if dep == tv.ID {
					blocks = true
					break
				}
			}
			if blocks {
				detail.Blocks = append(detail.Blocks, viewRef(other))
			}
		}
		out = detail
		return nil
	})
	return out, err
}

// AddImage records an uploaded image attachment for a task after enforcing
// hidden-property rules, and emits task.updated in the same transaction.
func (s *Service) AddImage(ctx context.Context, ref TaskRef, filename string, caller ...string) (store.Image, error) {
	if strings.TrimSpace(filename) == "" {
		return store.Image{}, fmt.Errorf("%w: filename is required", ErrValidation)
	}
	author := eventAuthor(caller)
	var out store.Image
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		if hiddenProperty(settings, "images") {
			return hiddenErr("images")
		}
		tv, err := s.taskTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		img, err := s.store.AddImageTx(ctx, tx, tv.ID, filename)
		if err != nil {
			return err
		}
		if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
			Kind:        store.EventTaskUpdated,
			TaskRef:     viewRef(tv),
			ProjectSlug: viewSlug(tv),
			Author:      author,
			TaskID:      tv.ID,
			ProjectID:   tv.ProjectID,
		}); err != nil {
			return err
		}
		out = img
		return nil
	})
	return out, err
}

func statusRank(status store.TaskStatus) int {
	for i, s := range store.ColumnOrder {
		if s == status {
			return i
		}
	}
	return len(store.ColumnOrder)
}

func listSortLess(a, b TaskOut, projectPos map[string]int, statusOrder map[store.TaskStatus]int) bool {
	if pa, pb := projectPos[a.Project], projectPos[b.Project]; pa != pb {
		return pa < pb
	}
	if sa, sb := statusOrder[a.Status], statusOrder[b.Status]; sa != sb {
		return sa < sb
	}
	if a.CreatedAt.Equal(b.CreatedAt) {
		return a.ID < b.ID
	}
	return a.CreatedAt.Before(b.CreatedAt)
}

// ListTasks applies the filter grammar and returns tasks in board-like order.
// Hidden columns are excluded; done/closed are excluded unless the filter
// explicitly asks for them via status:done|closed|all.
func (s *Service) ListTasks(ctx context.Context, query string, project string) ([]TaskOut, error) {
	expr, err := filter.Parse(query)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrValidation, err)
	}
	includeDone, includeClosed := false, false
	for _, term := range expr.Terms {
		if term.Qualifier != "status" || term.Negated {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(term.Value)) {
		case "done":
			includeDone = true
		case "closed":
			includeClosed = true
		case "all":
			includeDone = true
			includeClosed = true
		}
	}
	includeArchived := filterIncludesArchived(expr)
	projectSlug := strings.TrimSpace(project)
	out := []TaskOut{}
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		views, err := s.store.ListTaskViewsTx(ctx, tx)
		if err != nil {
			return err
		}
		unresolved := unresolvedMap(views, settings)
		projects, err := s.store.ListProjectsTx(ctx, tx, true)
		if err != nil {
			return err
		}
		projectPos := make(map[string]int, len(projects))
		for i, p := range projects {
			projectPos[p.Slug] = i
		}
		for _, v := range views {
			if projectSlug != "" && !strings.EqualFold(viewSlug(v), projectSlug) {
				continue
			}
			if taskArchived(v) && !includeArchived {
				continue
			}
			if v.Status == store.StatusBacklog && !settings.BacklogEnabled {
				continue
			}
			if v.Status == store.StatusClosed && !settings.ClosedEnabled {
				continue
			}
			if v.Status == store.StatusDone && !includeDone {
				continue
			}
			if v.Status == store.StatusClosed && !includeClosed {
				continue
			}
			rows, err := s.store.ListCommentsTx(ctx, tx, v.ID)
			if err != nil {
				return err
			}
			if len(expr.Terms) > 0 && !filter.Match(expr, v, rows, v.ImageCount, settings, unresolved) {
				continue
			}
			item := Project(v, rows, settings)
			out = append(out, item)
		}
		statusOrder := make(map[store.TaskStatus]int, len(store.ColumnOrder))
		for i, st := range store.ColumnOrder {
			statusOrder[st] = i
		}
		sort.SliceStable(out, func(i, j int) bool {
			// List ordering: project position, column order, then position asc.
			// Position is not in TaskOut; recover it from the indexed view.
			vi, okI := taskOutView(out[i], views)
			vj, okJ := taskOutView(out[j], views)
			if okI && okJ {
				if pa, pb := projectPos[out[i].Project], projectPos[out[j].Project]; pa != pb {
					return pa < pb
				}
				if sa, sb := statusOrder[out[i].Status], statusOrder[out[j].Status]; sa != sb {
					return sa < sb
				}
				if vi.Position != vj.Position {
					return vi.Position < vj.Position
				}
			}
			return listSortLess(out[i], out[j], projectPos, statusOrder)
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []TaskOut{}
	}
	return out, nil
}

func taskOutView(out TaskOut, views []store.TaskView) (store.TaskView, bool) {
	for _, v := range views {
		if v.ID == out.ID {
			return v, true
		}
	}
	return store.TaskView{}, false
}

// ExportTasks returns every task regardless of column toggles (backlog/closed
// included even when hidden), ordered by project sidebar position, column
// enum order, then position/created_at/id. It backs the explicit export/backup
// script read (GET /api/tasks?all=true) with direct-fetch visibility parity
// (TaskOut still omits hidden properties); board and list_tasks keep their
// §12.2 hidden-column exclusion semantics.
func (s *Service) ExportTasks(ctx context.Context, project string) ([]TaskOut, error) {
	projectSlug := strings.TrimSpace(project)
	out := []TaskOut{}
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		views, err := s.store.ListTaskViewsTx(ctx, tx)
		if err != nil {
			return err
		}
		projects, err := s.store.ListProjectsTx(ctx, tx, true)
		if err != nil {
			return err
		}
		projectPos := make(map[string]int, len(projects))
		for i, p := range projects {
			projectPos[p.Slug] = i
		}
		statusOrder := make(map[store.TaskStatus]int, len(store.ColumnOrder))
		for i, st := range store.ColumnOrder {
			statusOrder[st] = i
		}
		type exportItem struct {
			view store.TaskView
			out  TaskOut
		}
		items := make([]exportItem, 0, len(views))
		for _, v := range views {
			if projectSlug != "" && !strings.EqualFold(viewSlug(v), projectSlug) {
				continue
			}
			items = append(items, exportItem{view: v, out: Project(v, nil, settings)})
		}
		sort.SliceStable(items, func(i, j int) bool {
			a, b := items[i], items[j]
			pa, pb := projectPos[a.out.Project], projectPos[b.out.Project]
			if pa != pb {
				return pa < pb
			}
			sa, sb := statusOrder[a.out.Status], statusOrder[b.out.Status]
			if sa != sb {
				return sa < sb
			}
			if a.view.Position != b.view.Position {
				return a.view.Position < b.view.Position
			}
			if !a.view.CreatedAt.Equal(b.view.CreatedAt) {
				return a.view.CreatedAt.Before(b.view.CreatedAt)
			}
			return a.view.ID < b.view.ID
		})
		for _, item := range items {
			out = append(out, item.out)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []TaskOut{}
	}
	return out, nil
}

// Board returns enabled columns in board order. Hidden columns are absent.
// Done/closed columns are capped to the newest 50 unless doneAll is true.
func (s *Service) Board(ctx context.Context, project, query string, doneAll ...bool) (map[store.TaskStatus][]TaskOut, error) {
	expr, err := filter.Parse(query)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrValidation, err)
	}
	includeAllDone := len(doneAll) > 0 && doneAll[0]
	includeArchived := filterIncludesArchived(expr)
	projectSlug := strings.TrimSpace(project)
	var board map[store.TaskStatus][]TaskOut
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		board = make(map[store.TaskStatus][]TaskOut)
		for _, st := range store.ColumnOrder {
			if st == store.StatusBacklog && !settings.BacklogEnabled {
				continue
			}
			if st == store.StatusClosed && !settings.ClosedEnabled {
				continue
			}
			board[st] = []TaskOut{}
		}
		views, err := s.store.ListTaskViewsTx(ctx, tx)
		if err != nil {
			return err
		}
		_, _ = indexViews(views)
		unresolved := unresolvedMap(views, settings)
		for _, v := range views {
			if projectSlug != "" && !strings.EqualFold(viewSlug(v), projectSlug) {
				continue
			}
			if taskArchived(v) && !includeArchived {
				continue
			}
			if _, ok := board[v.Status]; !ok {
				continue
			}
			rows, err := s.store.ListCommentsTx(ctx, tx, v.ID)
			if err != nil {
				return err
			}
			if len(expr.Terms) > 0 && !filter.Match(expr, v, rows, v.ImageCount, settings, unresolved) {
				continue
			}
			board[v.Status] = append(board[v.Status], Project(v, rows, settings))
		}
		// Board column order is position asc, created_at, id. Rebuild each
		// column using the matching view positions for stable ordering.
		viewsByID := make(map[int64]store.TaskView, len(views))
		for _, v := range views {
			viewsByID[v.ID] = v
		}
		for status, items := range board {
			sort.SliceStable(items, func(i, j int) bool {
				vi, vj := viewsByID[items[i].ID], viewsByID[items[j].ID]
				if vi.Position != vj.Position {
					return vi.Position < vj.Position
				}
				if !vi.CreatedAt.Equal(vj.CreatedAt) {
					return vi.CreatedAt.Before(vj.CreatedAt)
				}
				return vi.ID < vj.ID
			})
			if (status == store.StatusDone || status == store.StatusClosed) && !includeAllDone && len(items) > 50 {
				sort.SliceStable(items, func(i, j int) bool {
					if !items[i].UpdatedAt.Equal(items[j].UpdatedAt) {
						return items[i].UpdatedAt.After(items[j].UpdatedAt)
					}
					return items[i].ID > items[j].ID
				})
				items = items[:50]
				sort.SliceStable(items, func(i, j int) bool {
					vi, vj := viewsByID[items[i].ID], viewsByID[items[j].ID]
					if vi.Position != vj.Position {
						return vi.Position < vj.Position
					}
					if !vi.CreatedAt.Equal(vj.CreatedAt) {
						return vi.CreatedAt.Before(vj.CreatedAt)
					}
					return vi.ID < vj.ID
				})
			}
			board[status] = items
		}
		return nil
	})
	return board, err
}

// NextTask atomically selects and claims the highest-priority eligible todo
// task and returns it. The claim key is returned by NextTaskClaim.
func (s *Service) NextTask(ctx context.Context, project string, caller string) (*TaskOut, error) {
	out, _, err := s.NextTaskClaim(ctx, project, caller)
	return out, err
}

// NextTaskClaim atomically selects and claims the highest-priority eligible
// todo task (non-human, not waiting, not archived, project not archived) by
// moving it to doing, setting taken_by, and minting a claim key. Two
// concurrent callers can never receive the same task.
func (s *Service) NextTaskClaim(ctx context.Context, project string, caller string) (*TaskOut, string, error) {
	var out *TaskOut
	var claim string
	projectSlug := strings.TrimSpace(project)
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		views, err := s.store.ListTaskViewsTx(ctx, tx)
		if err != nil {
			return err
		}
		byID, _ := indexViews(views)
		projects, err := s.store.ListProjectsTx(ctx, tx, true)
		if err != nil {
			return err
		}
		archived := make(map[int64]bool, len(projects))
		for _, p := range projects {
			archived[p.ID] = p.Archived
		}
		candidates := make([]store.TaskView, 0)
		for _, v := range views {
			if v.Status != store.StatusTodo || v.Human || taskArchived(v) {
				continue
			}
			if archived[v.ProjectID] {
				continue
			}
			if projectSlug != "" && !strings.EqualFold(viewSlug(v), projectSlug) {
				continue
			}
			if blockedByWaits(v, byID, settings) {
				continue
			}
			candidates = append(candidates, v)
		}
		sort.SliceStable(candidates, func(i, j int) bool {
			a, b := candidates[i], candidates[j]
			if settings.PriorityEnabled {
				if ra, rb := priorityRank(a.Priority), priorityRank(b.Priority); ra != rb {
					return ra < rb
				}
			}
			if a.DueDate != b.DueDate {
				return dueBefore(a.DueDate, b.DueDate)
			}
			if a.Position != b.Position {
				return a.Position < b.Position
			}
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.Before(b.CreatedAt)
			}
			return a.ID < b.ID
		})

		takenBy := caller
		if takenBy == "" {
			takenBy = "agent"
		}
		eventAuthor := caller
		if eventAuthor == "" {
			eventAuthor = takenBy
		}
		for _, cand := range candidates {
			now := time.Now().UTC()
			key, err := newClaimKey()
			if err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx,
				`UPDATE tasks SET status = ?, taken_by = ?, claim_key = ?, blocked = 0, updated_at = ?
				 WHERE id = ? AND status = ? AND human = 0 AND archived_at = ''`,
				string(store.StatusDoing), takenBy, key, now.UTC().Format(time.RFC3339Nano),
				cand.ID, string(store.StatusTodo),
			)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if n == 0 {
				continue
			}
			if err := s.store.AppendStageHistoryTx(ctx, tx, cand.ID, store.StatusDoing, now); err != nil {
				return err
			}
			if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
				Kind:        store.EventTaskMoved,
				TaskRef:     viewRef(cand),
				ProjectSlug: viewSlug(cand),
				From:        string(store.StatusTodo),
				To:          string(store.StatusDoing),
				Author:      eventAuthor,
				TaskID:      cand.ID,
				ProjectID:   cand.ProjectID,
			}); err != nil {
				return err
			}
			fresh, err := s.store.GetTaskTx(ctx, tx, cand.ID)
			if err != nil {
				return err
			}
			item := Project(fresh, nil, settings)
			out = &item
			claim = key
			return nil
		}
		return ErrNoTask
	})
	if err != nil {
		return nil, "", err
	}
	return out, claim, nil
}

// ClaimTask claims a specific todo task for caller and returns the task plus
// its claim key. Supplying the matching key resumes a blocked claim; force
// takes over any existing claim and mints a new key.
func (s *Service) ClaimTask(ctx context.Context, ref TaskRef, caller, claimKey string, force bool) (TaskOut, string, error) {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		caller = "agent"
	}
	var out TaskOut
	var key string
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		tv, err := s.taskTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if taskArchived(tv) {
			return fmt.Errorf("%w: task is archived; restore it before claiming", ErrValidation)
		}
		project, err := s.store.GetProjectBySlugTx(ctx, tx, viewSlug(tv))
		if err != nil {
			return err
		}
		if project.Archived {
			return fmt.Errorf("%w: project is archived", ErrValidation)
		}
		now := time.Now().UTC()

		if tv.ClaimKey != "" {
			if claimKeyMatches(tv.ClaimKey, claimKey) {
				// Resuming your own claim: back to working.
				tv.Task.Blocked = false
				tv.Task.TakenBy = caller
				tv.Task.UpdatedAt = now
				if err := s.store.UpdateTaskRowTx(ctx, tx, tv.Task); err != nil {
					return err
				}
				if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
					Kind:        store.EventTaskUpdated,
					TaskRef:     viewRef(tv),
					ProjectSlug: viewSlug(tv),
					Author:      caller,
					TaskID:      tv.ID,
					ProjectID:   tv.ProjectID,
				}); err != nil {
					return err
				}
				fresh, err := s.store.GetTaskTx(ctx, tx, tv.ID)
				if err != nil {
					return err
				}
				out = Project(fresh, nil, settings)
				key = tv.ClaimKey
				return nil
			}
			if !force {
				return claimedError(tv)
			}
		}

		// New claim or force takeover.
		if tv.ClaimKey == "" {
			if tv.Human {
				return fmt.Errorf("%w: human-owned tasks cannot be claimed", ErrValidation)
			}
			if tv.Status != store.StatusTodo {
				return fmt.Errorf("%w: only todo tasks can be claimed", ErrValidation)
			}
			views, err := s.store.ListTaskViewsTx(ctx, tx)
			if err != nil {
				return err
			}
			byID, _ := indexViews(views)
			if blockedByWaits(tv, byID, settings) {
				return fmt.Errorf("%w: task is waiting on unfinished blockers", ErrValidation)
			}
		}
		newKey, err := newClaimKey()
		if err != nil {
			return err
		}
		oldStatus := tv.Status
		statusChanged := oldStatus != store.StatusDoing
		tv.Task.ClaimKey = newKey
		tv.Task.Blocked = false
		tv.Task.TakenBy = caller
		tv.Task.Status = store.StatusDoing
		tv.Task.UpdatedAt = now
		if statusChanged {
			tv.Task.Escalated = false
		}
		if err := s.store.UpdateTaskRowTx(ctx, tx, tv.Task); err != nil {
			return err
		}
		if statusChanged {
			if err := s.store.AppendStageHistoryTx(ctx, tx, tv.ID, store.StatusDoing, now); err != nil {
				return err
			}
			if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
				Kind:        store.EventTaskMoved,
				TaskRef:     viewRef(tv),
				ProjectSlug: viewSlug(tv),
				From:        string(oldStatus),
				To:          string(store.StatusDoing),
				Author:      caller,
				TaskID:      tv.ID,
				ProjectID:   tv.ProjectID,
			}); err != nil {
				return err
			}
		} else {
			if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
				Kind:        store.EventTaskUpdated,
				TaskRef:     viewRef(tv),
				ProjectSlug: viewSlug(tv),
				Author:      caller,
				TaskID:      tv.ID,
				ProjectID:   tv.ProjectID,
			}); err != nil {
				return err
			}
		}
		fresh, err := s.store.GetTaskTx(ctx, tx, tv.ID)
		if err != nil {
			return err
		}
		out = Project(fresh, nil, settings)
		key = newKey
		return nil
	})
	if err != nil {
		return TaskOut{}, "", err
	}
	return out, key, nil
}

// ReleaseTask clears a claim and returns the task to todo. A held claim needs
// its matching key unless force is true. Emits task.moved/task.updated.
func (s *Service) ReleaseTask(ctx context.Context, ref TaskRef, caller, claimKey string, force bool) (TaskOut, error) {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		caller = "human"
	}
	var out TaskOut
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		tv, err := s.taskTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if tv.ClaimKey == "" {
			return fmt.Errorf("%w: task is not claimed", ErrValidation)
		}
		if !force && !claimKeyMatches(tv.ClaimKey, claimKey) {
			return claimedError(tv)
		}
		now := time.Now().UTC()
		oldStatus := tv.Status
		tv.Task.ClaimKey = ""
		tv.Task.Blocked = false
		tv.Task.TakenBy = ""
		tv.Task.Status = store.StatusTodo
		tv.Task.UpdatedAt = now
		if err := s.store.UpdateTaskRowTx(ctx, tx, tv.Task); err != nil {
			return err
		}
		if oldStatus != store.StatusTodo {
			if err := s.store.AppendStageHistoryTx(ctx, tx, tv.ID, store.StatusTodo, now); err != nil {
				return err
			}
			if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
				Kind:        store.EventTaskMoved,
				TaskRef:     viewRef(tv),
				ProjectSlug: viewSlug(tv),
				From:        string(oldStatus),
				To:          string(store.StatusTodo),
				Author:      caller,
				TaskID:      tv.ID,
				ProjectID:   tv.ProjectID,
			}); err != nil {
				return err
			}
		} else {
			if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
				Kind:        store.EventTaskUpdated,
				TaskRef:     viewRef(tv),
				ProjectSlug: viewSlug(tv),
				Author:      caller,
				TaskID:      tv.ID,
				ProjectID:   tv.ProjectID,
			}); err != nil {
				return err
			}
		}
		fresh, err := s.store.GetTaskTx(ctx, tx, tv.ID)
		if err != nil {
			return err
		}
		out = Project(fresh, nil, settings)
		return nil
	})
	if err != nil {
		return TaskOut{}, err
	}
	return out, nil
}

// UpdateTask validates and applies a partial update, optional comment, and
// event(s) atomically. Any validation failure saves nothing.
func (s *Service) UpdateTask(ctx context.Context, ref TaskRef, patch Patch, comment *string, caller string) (TaskOut, error) {
	if comment != nil {
		if *comment == "" {
			return TaskOut{}, fmt.Errorf("%w: empty comment", ErrValidation)
		}
		if len(*comment) > maxCommentBytes {
			return TaskOut{}, fmt.Errorf("%w: comment exceeds %d bytes", ErrValidation, maxCommentBytes)
		}
	}
	hasPatch := patch.Title != nil || patch.Description != nil || patch.DueDate != nil ||
		patch.Status != nil || patch.Tags != nil || patch.URL != nil || patch.Human != nil ||
		patch.Priority != nil || patch.Project != nil || patch.WaitsOn != nil ||
		patch.Escalated != nil || patch.Archived != nil || patch.Blocked != nil ||
		patch.Position != nil
	if !hasPatch && comment == nil {
		return TaskOut{}, fmt.Errorf("%w: empty update", ErrValidation)
	}
	if patch.Title != nil && strings.TrimSpace(*patch.Title) == "" {
		return TaskOut{}, fmt.Errorf("%w: title is required", ErrValidation)
	}
	if patch.Position != nil && *patch.Position < 0 {
		return TaskOut{}, fmt.Errorf("%w: position must be non-negative", ErrValidation)
	}

	var out TaskOut
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		tv, err := s.taskTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		old := tv.Task
		oldSlug := viewSlug(tv)
		if hasPatch && old.ClaimKey != "" && !patch.Force && !claimKeyMatches(old.ClaimKey, patch.Claim) {
			return claimedError(tv)
		}

		if patch.Description != nil && hiddenProperty(settings, "description") {
			return hiddenErr("description")
		}
		if patch.Tags != nil && hiddenProperty(settings, "tags") {
			return hiddenErr("tags")
		}
		if patch.URL != nil && hiddenProperty(settings, "url") {
			return hiddenErr("url")
		}
		if comment != nil && hiddenProperty(settings, "comments") {
			return hiddenErr("comments")
		}

		newTask := old
		newTask.Tags = append([]string{}, old.Tags...)
		if patch.Title != nil {
			newTask.Title = *patch.Title
		}
		if patch.Description != nil {
			newTask.Description = *patch.Description
		}
		if patch.DueDate != nil {
			dueDate, err := normalizeDueDate(*patch.DueDate)
			if err != nil {
				return err
			}
			newTask.DueDate = dueDate
		}
		if patch.URL != nil {
			newTask.URL = *patch.URL
		}
		if patch.Position != nil {
			newTask.Position = *patch.Position
		}
		if patch.Tags != nil {
			newTask.Tags = append([]string{}, (*patch.Tags)...)
		}
		if patch.Human != nil {
			newTask.Human = *patch.Human
		}
		if patch.Priority != nil {
			if !settings.PriorityEnabled {
				return fmt.Errorf("%w: priority is disabled", ErrValidation)
			}
			norm, err := normalizePriority(*patch.Priority)
			if err != nil {
				return err
			}
			newTask.Priority = norm
		}
		if patch.Blocked != nil {
			if old.ClaimKey == "" {
				return fmt.Errorf("%w: blocked requires an active claim", ErrValidation)
			}
			newTask.Blocked = *patch.Blocked
		}

		statusChanged := false
		if patch.Status != nil {
			st, err := normalizeStatus(*patch.Status)
			if err != nil {
				return err
			}
			if err := checkStatusEnabled(st, settings); err != nil {
				return err
			}
			statusChanged = st != old.Status
			newTask.Status = st
		}

		targetProjectID := old.ProjectID
		targetSlug := oldSlug
		projectChanged := false
		if patch.Project != nil {
			slug := strings.TrimSpace(*patch.Project)
			if slug == "" {
				return fmt.Errorf("%w: project is required", ErrValidation)
			}
			if !strings.EqualFold(slug, oldSlug) {
				target, err := s.store.GetProjectBySlugTx(ctx, tx, slug)
				if errors.Is(err, store.ErrNotFound) {
					target, err = s.store.GetProjectBySlugTx(ctx, tx, strings.ToLower(slug))
				}
				if err != nil {
					return err
				}
				if target.Archived {
					return fmt.Errorf("%w: target project is archived", ErrValidation)
				}
				projectChanged = true
				targetProjectID = target.ID
				targetSlug = target.Slug
			}
		}

		views, err := s.store.ListTaskViewsTx(ctx, tx)
		if err != nil {
			return err
		}
		byID, byRef := indexViews(views)

		var effectiveWaits []int64
		if patch.WaitsOn != nil {
			waits, err := resolveWaitRefs(*patch.WaitsOn, byID, byRef)
			if err != nil {
				return err
			}
			for _, id := range waits {
				if id == old.ID {
					return ErrCycle
				}
				target, ok := byID[id]
				if !ok {
					return store.ErrNotFound
				}
				if target.ProjectID != targetProjectID {
					return fmt.Errorf("%w: waits_on target must be in the same project", ErrValidation)
				}
			}
			effectiveWaits = waits
		} else {
			for _, id := range old.WaitsOn {
				target, ok := byID[id]
				if !ok {
					continue
				}
				if target.ProjectID == targetProjectID {
					effectiveWaits = append(effectiveWaits, id)
				}
			}
		}
		if hasCycle(old.ID, effectiveWaits, byID) {
			return ErrCycle
		}

		if projectChanged {
			collision := false
			for _, v := range views {
				if v.ID != old.ID && v.ProjectID == targetProjectID && v.Number == old.Number {
					collision = true
					break
				}
			}
			if collision {
				n, err := s.store.NextProjectNumberTx(ctx, tx, targetProjectID)
				if err != nil {
					return err
				}
				newTask.Number = n
			} else {
				if err := s.store.BumpProjectCounterTx(ctx, tx, targetProjectID, newTask.Number); err != nil {
					return err
				}
			}
			newTask.ProjectID = targetProjectID
			newTask.ProjectSlug = targetSlug
		}

		if statusChanged {
			newTask.Escalated = false
		}
		if patch.Escalated != nil {
			newTask.Escalated = *patch.Escalated
		}
		if old.Status == store.StatusDoing && newTask.Status != store.StatusDoing {
			newTask.TakenBy = ""
			newTask.ClaimKey = ""
			newTask.Blocked = false
		} else if old.Status != store.StatusDoing && newTask.Status == store.StatusDoing {
			if caller != "" {
				newTask.TakenBy = caller
			} else {
				newTask.TakenBy = "human"
			}
		}
		if patch.Archived != nil {
			if *patch.Archived && old.ArchivedAt.IsZero() {
				newTask.ArchivedAt = time.Now().UTC()
				newTask.TakenBy = ""
				newTask.ClaimKey = ""
				newTask.Blocked = false
			} else if !*patch.Archived && !old.ArchivedAt.IsZero() {
				newTask.ArchivedAt = time.Time{}
			}
		}
		if patch.Blocked != nil && newTask.ClaimKey == "" {
			return fmt.Errorf("%w: blocked requires an active claim", ErrValidation)
		}

		newTask.WaitsOn = effectiveWaits
		newTask.UpdatedAt = time.Now().UTC()
		if err := s.store.UpdateTaskRowTx(ctx, tx, newTask); err != nil {
			return err
		}
		if statusChanged {
			if err := s.store.AppendStageHistoryTx(ctx, tx, newTask.ID, newTask.Status, newTask.UpdatedAt); err != nil {
				return err
			}
		}
		if projectChanged {
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM waits_on
				 WHERE waits_on_task_id = ?
				   AND task_id IN (SELECT id FROM tasks WHERE project_id <> ?)`,
				newTask.ID, targetProjectID,
			); err != nil {
				return err
			}
		}
		if comment != nil {
			author := caller
			if author == "" {
				author = "human"
			}
			if _, err := s.store.AddCommentTx(ctx, tx, newTask.ID, *comment, author); err != nil {
				return err
			}
		}

		newRef := fmt.Sprintf("%s#%d", targetSlug, newTask.Number)
		switch {
		case projectChanged:
			if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
				Kind:        store.EventTaskMoved,
				TaskRef:     newRef,
				ProjectSlug: oldSlug,
				From:        string(old.Status),
				To:          string(newTask.Status),
				Author:      caller,
				FromProject: oldSlug,
				ToProject:   targetSlug,
				TaskID:      newTask.ID,
				ProjectID:   old.ProjectID,
			}); err != nil {
				return err
			}
			if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
				Kind:        store.EventTaskMoved,
				TaskRef:     newRef,
				ProjectSlug: targetSlug,
				From:        string(old.Status),
				To:          string(newTask.Status),
				Author:      caller,
				FromProject: oldSlug,
				ToProject:   targetSlug,
				TaskID:      newTask.ID,
				ProjectID:   targetProjectID,
			}); err != nil {
				return err
			}
		case statusChanged:
			if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
				Kind:        store.EventTaskMoved,
				TaskRef:     newRef,
				ProjectSlug: targetSlug,
				From:        string(old.Status),
				To:          string(newTask.Status),
				Author:      caller,
				TaskID:      newTask.ID,
				ProjectID:   targetProjectID,
			}); err != nil {
				return err
			}
		default:
			if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
				Kind:        store.EventTaskUpdated,
				TaskRef:     newRef,
				ProjectSlug: targetSlug,
				Author:      caller,
				TaskID:      newTask.ID,
				ProjectID:   targetProjectID,
			}); err != nil {
				return err
			}
		}

		fresh, err := s.store.GetTaskTx(ctx, tx, newTask.ID)
		if err != nil {
			return err
		}
		out = Project(fresh, nil, settings)
		return nil
	})
	return out, err
}

// AddComment appends a comment and emits comment.added atomically.
func (s *Service) AddComment(ctx context.Context, ref TaskRef, body, author string) (CommentOut, error) {
	if body == "" {
		return CommentOut{}, fmt.Errorf("%w: empty comment", ErrValidation)
	}
	if len(body) > maxCommentBytes {
		return CommentOut{}, fmt.Errorf("%w: comment exceeds %d bytes", ErrValidation, maxCommentBytes)
	}
	if author == "" {
		author = "human"
	}
	var out CommentOut
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		tv, err := s.taskTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if hiddenProperty(settings, "comments") {
			return hiddenErr("comments")
		}
		created, err := s.store.AddCommentTx(ctx, tx, tv.ID, body, author)
		if err != nil {
			return err
		}
		if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
			Kind:        store.EventCommentAdded,
			TaskRef:     viewRef(tv),
			ProjectSlug: viewSlug(tv),
			Author:      author,
			TaskID:      tv.ID,
			ProjectID:   tv.ProjectID,
		}); err != nil {
			return err
		}
		out = CommentOut{
			ID: created.ID, TaskID: created.TaskID, Body: created.Body,
			Author: created.Author, CreatedAt: created.CreatedAt,
		}
		return nil
	})
	return out, err
}

// DeleteTask deletes a task permissively (removing waits_on references to it)
// and emits task.deleted in the same transaction.
func (s *Service) DeleteTask(ctx context.Context, ref TaskRef, caller ...string) error {
	author := "human"
	if len(caller) > 0 && caller[0] != "" {
		author = caller[0]
	}
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		tv, err := s.taskTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if err := s.store.DeleteTaskTx(ctx, tx, tv.ID); err != nil {
			return err
		}
		if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
			Kind:        store.EventTaskDeleted,
			TaskRef:     viewRef(tv),
			ProjectSlug: viewSlug(tv),
			From:        string(tv.Status),
			Author:      author,
			TaskID:      tv.ID,
			ProjectID:   tv.ProjectID,
		}); err != nil {
			return err
		}
		return nil
	})
}

func normalizeHiddenProperties(props []string) ([]string, error) {
	allowed := map[string]bool{
		"description": true,
		"tags":        true,
		"url":         true,
		"comments":    true,
		"images":      true,
	}
	out := make([]string, 0, len(props))
	seen := map[string]bool{}
	for _, raw := range props {
		name := strings.ToLower(strings.TrimSpace(raw))
		if !allowed[name] {
			return nil, fmt.Errorf("%w: unknown hidden property %q", ErrValidation, raw)
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out, nil
}

// GetSettings returns the persisted board settings.
func (s *Service) GetSettings(ctx context.Context) (store.Settings, error) {
	return s.store.GetSettings(ctx)
}

// SetSettings applies board settings, hides/unhides in place (never mutating
// task rows), emits settings.updated, and trims events when retention is set.
func (s *Service) SetSettings(ctx context.Context, patch SettingsPatch, caller ...string) (store.Settings, error) {
	author := "human"
	if len(caller) > 0 && caller[0] != "" {
		author = caller[0]
	}
	var out store.Settings
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		if patch.BacklogEnabled != nil {
			settings.BacklogEnabled = *patch.BacklogEnabled
		}
		if patch.ClosedEnabled != nil {
			settings.ClosedEnabled = *patch.ClosedEnabled
		}
		if patch.PriorityEnabled != nil {
			settings.PriorityEnabled = *patch.PriorityEnabled
		}
		if patch.HiddenProperties != nil {
			props, err := normalizeHiddenProperties(*patch.HiddenProperties)
			if err != nil {
				return err
			}
			settings.HiddenProperties = props
		}
		if patch.Theme != nil {
			theme := strings.ToLower(strings.TrimSpace(*patch.Theme))
			switch theme {
			case "system", "light", "dark":
				settings.Theme = theme
			default:
				return fmt.Errorf("%w: invalid theme %q", ErrValidation, *patch.Theme)
			}
		}
		if patch.Language != nil {
			lang := strings.ToLower(strings.TrimSpace(*patch.Language))
			switch lang {
			case "en", "zh":
				settings.Language = lang
			default:
				return fmt.Errorf("%w: invalid language %q", ErrValidation, *patch.Language)
			}
		}
		if patch.EventsRetention != nil {
			if *patch.EventsRetention < 1 {
				return fmt.Errorf("%w: events_retention must be positive", ErrValidation)
			}
			settings.EventsRetention = *patch.EventsRetention
		}
		if err := s.store.SaveSettingsTx(ctx, tx, settings); err != nil {
			return err
		}
		if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
			Kind:   store.EventSettingsUpdated,
			Author: author,
		}); err != nil {
			return err
		}
		if patch.EventsRetention != nil {
			if _, err := s.store.TrimEventsTx(ctx, tx, settings.EventsRetention); err != nil {
				return err
			}
		}
		out = settings
		return nil
	})
	return out, err
}

// Reorder changes a task's position without emitting an event (pure reorder).
// A claimed task needs its matching claim key unless force is true.
func (s *Service) Reorder(ctx context.Context, ref TaskRef, position int, claim string, force bool) (TaskOut, error) {
	if position < 0 {
		return TaskOut{}, fmt.Errorf("%w: position must be non-negative", ErrValidation)
	}
	var out TaskOut
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		settings, err := s.store.GetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		tv, err := s.taskTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if tv.ClaimKey != "" && !force && !claimKeyMatches(tv.ClaimKey, claim) {
			return claimedError(tv)
		}
		updated := tv.Task
		updated.Tags = append([]string{}, tv.Tags...)
		updated.Position = position
		if err := s.store.UpdateTaskRowTx(ctx, tx, updated); err != nil {
			return err
		}
		fresh, err := s.store.GetTaskTx(ctx, tx, tv.ID)
		if err != nil {
			return err
		}
		out = Project(fresh, nil, settings)
		return nil
	})
	return out, err
}

// ListProjects passes through to the store.
func (s *Service) ListProjects(ctx context.Context, includeArchivedWithNoOpen bool) ([]store.Project, error) {
	return s.store.ListProjects(ctx, includeArchivedWithNoOpen)
}

// ProjectSummary is the MCP-facing project shape. OpenCount counts tasks whose
// status is not done or closed.
type ProjectSummary struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	Archived  bool   `json:"archived"`
	OpenCount int    `json:"open_count"`
}

// ListProjectsSummary returns projects in sidebar order (excluding archived
// projects with no open tasks) with their open task counts.
func (s *Service) ListProjectsSummary(ctx context.Context) ([]ProjectSummary, error) {
	out := []ProjectSummary{}
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		projects, err := s.store.ListProjectsTx(ctx, tx, false)
		if err != nil {
			return err
		}
		views, err := s.store.ListTaskViewsTx(ctx, tx)
		if err != nil {
			return err
		}
		open := make(map[int64]int, len(projects))
		for _, v := range views {
			if v.ArchivedAt.IsZero() && v.Status != store.StatusDone && v.Status != store.StatusClosed {
				open[v.ProjectID]++
			}
		}
		out = make([]ProjectSummary, 0, len(projects))
		for _, p := range projects {
			out = append(out, ProjectSummary{
				Slug:      p.Slug,
				Name:      p.Name,
				Archived:  p.Archived,
				OpenCount: open[p.ID],
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func eventAuthor(caller []string) string {
	if len(caller) > 0 && caller[0] != "" {
		return caller[0]
	}
	return "human"
}

// CreateProject creates a project and emits project.created atomically.
func (s *Service) CreateProject(ctx context.Context, name string, caller ...string) (store.Project, error) {
	author := eventAuthor(caller)
	var out store.Project
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		p, err := s.store.CreateProjectTx(ctx, tx, name)
		if err != nil {
			return err
		}
		if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
			Kind:        store.EventProjectCreated,
			ProjectSlug: p.Slug,
			Author:      author,
			ProjectID:   p.ID,
		}); err != nil {
			return err
		}
		out = p
		return nil
	})
	return out, err
}

// RenameProject changes display name only and emits project.updated.
func (s *Service) RenameProject(ctx context.Context, slug, name string, caller ...string) (store.Project, error) {
	author := eventAuthor(caller)
	var out store.Project
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		p, err := s.store.RenameProjectTx(ctx, tx, slug, name)
		if err != nil {
			return err
		}
		if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
			Kind:        store.EventProjectUpdated,
			ProjectSlug: p.Slug,
			Author:      author,
			ProjectID:   p.ID,
		}); err != nil {
			return err
		}
		out = p
		return nil
	})
	return out, err
}

// ArchiveProject archives and emits project.archived.
func (s *Service) ArchiveProject(ctx context.Context, slug string, caller ...string) (store.Project, error) {
	return s.setProjectArchived(ctx, slug, true, eventAuthor(caller))
}

// RestoreProject restores and emits project.restored.
func (s *Service) RestoreProject(ctx context.Context, slug string, caller ...string) (store.Project, error) {
	return s.setProjectArchived(ctx, slug, false, eventAuthor(caller))
}

func (s *Service) setProjectArchived(ctx context.Context, slug string, archived bool, author string) (store.Project, error) {
	kind := store.EventProjectArchived
	if !archived {
		kind = store.EventProjectRestored
	}
	var out store.Project
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		p, err := s.store.SetProjectArchivedTx(ctx, tx, slug, archived)
		if err != nil {
			return err
		}
		if _, err := s.store.AppendEventTx(ctx, tx, store.Event{
			Kind:        kind,
			ProjectSlug: p.Slug,
			Author:      author,
			ProjectID:   p.ID,
		}); err != nil {
			return err
		}
		out = p
		return nil
	})
	return out, err
}

// ReorderProjects reorders by project IDs and emits project.reordered.
func (s *Service) ReorderProjects(ctx context.Context, ids []int64, caller ...string) error {
	author := eventAuthor(caller)
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		if err := s.store.ReorderProjectsTx(ctx, tx, ids); err != nil {
			return err
		}
		_, err := s.store.AppendEventTx(ctx, tx, store.Event{
			Kind:   store.EventProjectReordered,
			Author: author,
		})
		return err
	})
}

// ReorderProjectsBySlugs resolves slugs to IDs and reorders with an event.
func (s *Service) ReorderProjectsBySlugs(ctx context.Context, slugs []string, caller ...string) error {
	author := eventAuthor(caller)
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		ids := make([]int64, 0, len(slugs))
		for _, slug := range slugs {
			p, err := s.store.GetProjectBySlugTx(ctx, tx, slug)
			if err != nil {
				return err
			}
			ids = append(ids, p.ID)
		}
		if err := s.store.ReorderProjectsTx(ctx, tx, ids); err != nil {
			return err
		}
		_, err := s.store.AppendEventTx(ctx, tx, store.Event{
			Kind:   store.EventProjectReordered,
			Author: author,
		})
		return err
	})
}
