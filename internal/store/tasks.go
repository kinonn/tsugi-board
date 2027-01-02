package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const taskSelect = `
SELECT t.id, t.project_id, p.slug, t.number, t.title, t.description, t.due_date, t.url,
       t.taken_by, t.claim_key, t.blocked, t.status, t.tags, t.human, t.escalated, t.priority,
       t.position, t.archived_at, t.created_at, t.updated_at,
       (SELECT COUNT(1) FROM comments c WHERE c.task_id = t.id),
       (SELECT COUNT(1) FROM images i WHERE i.task_id = t.id)
FROM tasks t
JOIN projects p ON p.id = t.project_id`

func decodeTags(raw string) ([]string, error) {
	if raw == "" || raw == "null" {
		return []string{}, nil
	}
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return nil, err
	}
	if tags == nil {
		tags = []string{}
	}
	return tags, nil
}

func encodeTags(tags []string) string {
	if tags == nil {
		tags = []string{}
	}
	b, _ := json.Marshal(tags)
	return string(b)
}

func scanTaskView(sc rowScanner) (TaskView, error) {
	var (
		tv                     TaskView
		slug                   string
		statusStr, tagsRaw     string
		humanInt, escalatedInt int64
		blockedInt             int64
		priority               sql.NullString
		archivedStr            string
		createdStr, updStr     string
	)
	if err := sc.Scan(
		&tv.Task.ID, &tv.Task.ProjectID, &slug, &tv.Task.Number,
		&tv.Task.Title, &tv.Task.Description, &tv.Task.DueDate, &tv.Task.URL, &tv.Task.TakenBy,
		&tv.Task.ClaimKey, &blockedInt,
		&statusStr, &tagsRaw, &humanInt, &escalatedInt, &priority,
		&tv.Task.Position, &archivedStr, &createdStr, &updStr,
		&tv.CommentCount, &tv.ImageCount,
	); err != nil {
		return TaskView{}, err
	}
	tv.Task.Blocked = intToBool(blockedInt)
	tv.Task.ProjectSlug = slug
	tv.ProjectSlug = slug
	tv.Task.Status = TaskStatus(statusStr)
	tags, err := decodeTags(tagsRaw)
	if err != nil {
		return TaskView{}, fmt.Errorf("store: decode task tags: %w", err)
	}
	tv.Task.Tags = tags
	tv.Task.Human = intToBool(humanInt)
	tv.Task.Escalated = intToBool(escalatedInt)
	if priority.Valid {
		v := priority.String
		tv.Task.Priority = &v
	}
	if archivedStr != "" {
		if tv.Task.ArchivedAt, err = parseDBTime(archivedStr); err != nil {
			return TaskView{}, fmt.Errorf("store: parse task archived_at: %w", err)
		}
	}
	if tv.Task.CreatedAt, err = parseDBTime(createdStr); err != nil {
		return TaskView{}, fmt.Errorf("store: parse task created_at: %w", err)
	}
	if tv.Task.UpdatedAt, err = parseDBTime(updStr); err != nil {
		return TaskView{}, fmt.Errorf("store: parse task updated_at: %w", err)
	}
	tv.Task.WaitsOn = []int64{}
	return tv, nil
}

func loadWaitsOnQ(ctx context.Context, q queryer, taskID int64) ([]int64, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT waits_on_task_id FROM waits_on WHERE task_id = ? ORDER BY waits_on_task_id ASC`,
		taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func loadWaitTargetsQ(ctx context.Context, q queryer, taskID int64) ([]WaitTarget, []string, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT t.id, p.slug, t.number, t.status, t.archived_at
		 FROM waits_on w
		 JOIN tasks t ON t.id = w.waits_on_task_id
		 JOIN projects p ON p.id = t.project_id
		 WHERE w.task_id = ?
		 ORDER BY w.waits_on_task_id ASC`, taskID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	targets := []WaitTarget{}
	refs := []string{}
	for rows.Next() {
		var (
			target                       WaitTarget
			slug, statusStr, archivedStr string
			number                       int
		)
		if err := rows.Scan(&target.ID, &slug, &number, &statusStr, &archivedStr); err != nil {
			return nil, nil, err
		}
		target.Ref = fmt.Sprintf("%s#%d", slug, number)
		target.Status = TaskStatus(statusStr)
		target.Archived = archivedStr != ""
		targets = append(targets, target)
		refs = append(refs, target.Ref)
	}
	return targets, refs, rows.Err()
}

func (s *Store) loadWaitsOn(ctx context.Context, taskID int64) ([]int64, error) {
	return loadWaitsOnQ(ctx, s.db, taskID)
}

func attachWaitsQ(ctx context.Context, q queryer, tv *TaskView) error {
	waits, err := loadWaitsOnQ(ctx, q, tv.ID)
	if err != nil {
		return err
	}
	targets, refs, err := loadWaitTargetsQ(ctx, q, tv.ID)
	if err != nil {
		return err
	}
	tv.Task.WaitsOn = waits
	tv.WaitsOnRefs = refs
	tv.WaitsOnTargets = targets
	return nil
}

func loadStageHistoryQ(ctx context.Context, q queryer, taskID int64) ([]StageEntry, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT status, entered_at FROM task_stage_history WHERE task_id = ? ORDER BY id ASC`,
		taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StageEntry{}
	for rows.Next() {
		var statusStr, atStr string
		if err := rows.Scan(&statusStr, &atStr); err != nil {
			return nil, err
		}
		at, err := parseDBTime(atStr)
		if err != nil {
			return nil, fmt.Errorf("store: parse stage entered_at: %w", err)
		}
		out = append(out, StageEntry{Status: TaskStatus(statusStr), EnteredAt: at})
	}
	return out, rows.Err()
}

func attachStageQ(ctx context.Context, q queryer, tv *TaskView) error {
	history, err := loadStageHistoryQ(ctx, q, tv.ID)
	if err != nil {
		return err
	}
	tv.StageHistory = history
	return nil
}

// AppendStageHistoryTx records that a task entered a status at the given time.
func (s *Store) AppendStageHistoryTx(ctx context.Context, tx *sql.Tx, taskID int64, status TaskStatus, at time.Time) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO task_stage_history(task_id, status, entered_at) VALUES(?, ?, ?)`,
		taskID, string(status), dbTime(at))
	return err
}

func (s *Store) CreateTask(ctx context.Context, t Task) (Task, error) {
	var out Task
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = s.CreateTaskTx(ctx, tx, t)
		return err
	})
	if err != nil {
		return Task{}, err
	}
	if out.WaitsOn == nil {
		out.WaitsOn = []int64{}
	}
	return out, nil
}

// CreateTaskTx creates a task and its waits_on edges inside an existing tx.
func (s *Store) CreateTaskTx(ctx context.Context, tx *sql.Tx, t Task) (Task, error) {
	now := time.Now().UTC()
	if t.Status == "" {
		t.Status = StatusTodo
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	if t.UpdatedAt.IsZero() {
		t.UpdatedAt = t.CreatedAt
	}
	if t.Tags == nil {
		t.Tags = []string{}
	}

	if t.Number == 0 {
		n, err := nextProjectNumberTx(ctx, tx, t.ProjectID)
		if err != nil {
			return Task{}, err
		}
		t.Number = n
	} else if err := bumpProjectCounterTx(ctx, tx, t.ProjectID, t.Number); err != nil {
		return Task{}, err
	}

	var priority sql.NullString
	if t.Priority != nil {
		priority = sql.NullString{String: *t.Priority, Valid: true}
	}
	archivedAt := ""
	if !t.ArchivedAt.IsZero() {
		archivedAt = dbTime(t.ArchivedAt)
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO tasks(
			project_id, number, title, description, due_date, url, taken_by, claim_key, blocked, status,
			tags, human, escalated, priority, position, archived_at, created_at, updated_at
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ProjectID, t.Number, t.Title, t.Description, t.DueDate, t.URL, t.TakenBy, t.ClaimKey, boolToInt(t.Blocked),
		string(t.Status), encodeTags(t.Tags), boolToInt(t.Human), boolToInt(t.Escalated),
		priority, t.Position, archivedAt, dbTime(t.CreatedAt), dbTime(t.UpdatedAt),
	)
	if err != nil {
		return Task{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Task{}, err
	}
	t.ID = id
	if err := s.AppendStageHistoryTx(ctx, tx, t.ID, t.Status, t.CreatedAt); err != nil {
		return Task{}, err
	}
	for _, dep := range t.WaitsOn {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO waits_on(task_id, waits_on_task_id) VALUES(?, ?)`,
			t.ID, dep); err != nil {
			return Task{}, err
		}
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT slug FROM projects WHERE id = ?`, t.ProjectID).Scan(&t.ProjectSlug); err != nil {
		return Task{}, err
	}
	if t.WaitsOn == nil {
		t.WaitsOn = []int64{}
	}
	return t, nil
}

// NextProjectNumber atomically allocates and consumes the next project number.
func (s *Store) NextProjectNumber(ctx context.Context, projectID int64) (int, error) {
	var out int
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		n, err := nextProjectNumberTx(ctx, tx, projectID)
		if err != nil {
			return err
		}
		out = n
		return nil
	})
	return out, err
}

// NextProjectNumberTx allocates the next project number inside a tx.
func (s *Store) NextProjectNumberTx(ctx context.Context, tx *sql.Tx, projectID int64) (int, error) {
	return nextProjectNumberTx(ctx, tx, projectID)
}

// BumpProjectCounterTx ensures the project counter is greater than usedNumber.
func (s *Store) BumpProjectCounterTx(ctx context.Context, tx *sql.Tx, projectID int64, usedNumber int) error {
	return bumpProjectCounterTx(ctx, tx, projectID, usedNumber)
}

func nextProjectNumberTx(ctx context.Context, tx *sql.Tx, projectID int64) (int, error) {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO project_counters(project_id, next_number) VALUES(?, 1)
		 ON CONFLICT(project_id) DO NOTHING`, projectID); err != nil {
		return 0, err
	}
	var next int
	if err := tx.QueryRowContext(ctx,
		`SELECT next_number FROM project_counters WHERE project_id = ?`, projectID).Scan(&next); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE project_counters SET next_number = ? WHERE project_id = ?`, next+1, projectID); err != nil {
		return 0, err
	}
	return next, nil
}

func bumpProjectCounterTx(ctx context.Context, tx *sql.Tx, projectID int64, usedNumber int) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO project_counters(project_id, next_number) VALUES(?, 1)
		 ON CONFLICT(project_id) DO NOTHING`, projectID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx,
		`UPDATE project_counters SET next_number = ? WHERE project_id = ? AND next_number <= ?`,
		usedNumber+1, projectID, usedNumber)
	return err
}

func getTaskByIDQ(ctx context.Context, q queryer, id int64) (TaskView, error) {
	row := q.QueryRowContext(ctx, taskSelect+` WHERE t.id = ?`, id)
	tv, err := scanTaskView(row)
	if errors.Is(err, sql.ErrNoRows) {
		return TaskView{}, ErrNotFound
	}
	if err != nil {
		return TaskView{}, err
	}
	if err := attachWaitsQ(ctx, q, &tv); err != nil {
		return TaskView{}, err
	}
	if err := attachStageQ(ctx, q, &tv); err != nil {
		return TaskView{}, err
	}
	return tv, nil
}

func (s *Store) GetTaskByID(ctx context.Context, id int64) (TaskView, error) {
	return getTaskByIDQ(ctx, s.db, id)
}

// GetTaskTx reads a task by global ID inside an existing transaction.
func (s *Store) GetTaskTx(ctx context.Context, tx *sql.Tx, id int64) (TaskView, error) {
	return getTaskByIDQ(ctx, tx, id)
}

func getTaskByRefQ(ctx context.Context, q queryer, slug string, number int) (TaskView, error) {
	row := q.QueryRowContext(ctx,
		taskSelect+` WHERE p.slug = ? AND t.number = ?`, slug, number)
	tv, err := scanTaskView(row)
	if errors.Is(err, sql.ErrNoRows) {
		return TaskView{}, ErrNotFound
	}
	if err != nil {
		return TaskView{}, err
	}
	if err := attachWaitsQ(ctx, q, &tv); err != nil {
		return TaskView{}, err
	}
	if err := attachStageQ(ctx, q, &tv); err != nil {
		return TaskView{}, err
	}
	return tv, nil
}

func (s *Store) GetTaskByRef(ctx context.Context, slug string, number int) (TaskView, error) {
	return getTaskByRefQ(ctx, s.db, slug, number)
}

// GetTaskByRefTx reads a task by project slug and number inside an existing tx.
func (s *Store) GetTaskByRefTx(ctx context.Context, tx *sql.Tx, slug string, number int) (TaskView, error) {
	return getTaskByRefQ(ctx, tx, slug, number)
}

func listTaskViewsQ(ctx context.Context, q queryer, where string, args ...any) ([]TaskView, error) {
	query := taskSelect
	if where != "" {
		query += " " + where
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var views []TaskView
	for rows.Next() {
		tv, err := scanTaskView(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		views = append(views, tv)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if views == nil {
		views = []TaskView{}
	}
	for i := range views {
		if err := attachWaitsQ(ctx, q, &views[i]); err != nil {
			return nil, err
		}
		if err := attachStageQ(ctx, q, &views[i]); err != nil {
			return nil, err
		}
	}
	return views, nil
}

func (s *Store) ListTasksByProject(ctx context.Context, projectID int64) ([]TaskView, error) {
	return listTaskViewsQ(ctx, s.db, `WHERE t.project_id = ? ORDER BY t.id ASC`, projectID)
}

// ListTaskViews returns every task with waits_on data and counts.
func (s *Store) ListTaskViews(ctx context.Context) ([]TaskView, error) {
	return listTaskViewsQ(ctx, s.db, `ORDER BY t.id ASC`)
}

// ListTaskViewsTx returns every task inside an existing transaction.
func (s *Store) ListTaskViewsTx(ctx context.Context, tx *sql.Tx) ([]TaskView, error) {
	return listTaskViewsQ(ctx, tx, `ORDER BY t.id ASC`)
}

// UpdateTaskRow replaces a task row and its waits_on edges.
func (s *Store) UpdateTaskRow(ctx context.Context, t Task) error {
	return s.WithTx(ctx, func(tx *sql.Tx) error {
		return updateTaskRowTx(ctx, tx, t)
	})
}

// UpdateTaskRowTx replaces a task row and waits_on edges inside a tx.
func (s *Store) UpdateTaskRowTx(ctx context.Context, tx *sql.Tx, t Task) error {
	return updateTaskRowTx(ctx, tx, t)
}

func updateTaskRowTx(ctx context.Context, tx *sql.Tx, t Task) error {
	if t.Status == "" {
		t.Status = StatusTodo
	}
	if t.Tags == nil {
		t.Tags = []string{}
	}
	if t.UpdatedAt.IsZero() {
		t.UpdatedAt = time.Now().UTC()
	}
	var priority sql.NullString
	if t.Priority != nil {
		priority = sql.NullString{String: *t.Priority, Valid: true}
	}
	archivedAt := ""
	if !t.ArchivedAt.IsZero() {
		archivedAt = dbTime(t.ArchivedAt)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE tasks SET
			project_id = ?, number = ?, title = ?, description = ?, due_date = ?, url = ?,
			taken_by = ?, claim_key = ?, blocked = ?, status = ?, tags = ?, human = ?, escalated = ?,
			priority = ?, position = ?, archived_at = ?, updated_at = ?
		 WHERE id = ?`,
		t.ProjectID, t.Number, t.Title, t.Description, t.DueDate, t.URL, t.TakenBy, t.ClaimKey, boolToInt(t.Blocked),
		string(t.Status), encodeTags(t.Tags), boolToInt(t.Human), boolToInt(t.Escalated),
		priority, t.Position, archivedAt, dbTime(t.UpdatedAt), t.ID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM waits_on WHERE task_id = ?`, t.ID); err != nil {
		return err
	}
	for _, dep := range t.WaitsOn {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO waits_on(task_id, waits_on_task_id) VALUES(?, ?)`,
			t.ID, dep); err != nil {
			return err
		}
	}
	return nil
}

// DeleteTask deletes a task and removes every waits_on reference to it
// (permissive delete, §12.3).
func (s *Store) DeleteTask(ctx context.Context, id int64) error {
	return s.WithTx(ctx, func(tx *sql.Tx) error {
		return deleteTaskTx(ctx, tx, id)
	})
}

// DeleteTaskTx deletes a task and cleans waits_on edges inside a tx.
func (s *Store) DeleteTaskTx(ctx context.Context, tx *sql.Tx, id int64) error {
	return deleteTaskTx(ctx, tx, id)
}

func deleteTaskTx(ctx context.Context, tx *sql.Tx, id int64) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM waits_on WHERE task_id = ? OR waits_on_task_id = ?`, id, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM comments WHERE task_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM images WHERE task_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM task_stage_history WHERE task_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
