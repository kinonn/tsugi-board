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
SELECT t.id, t.project_id, p.slug, t.number, t.title, t.description, t.url,
       t.taken_by, t.status, t.tags, t.human, t.escalated, t.priority,
       t.position, t.created_at, t.updated_at,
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
		priority               sql.NullString
		createdStr, updStr     string
	)
	if err := sc.Scan(
		&tv.Task.ID, &tv.Task.ProjectID, &slug, &tv.Task.Number,
		&tv.Task.Title, &tv.Task.Description, &tv.Task.URL, &tv.Task.TakenBy,
		&statusStr, &tagsRaw, &humanInt, &escalatedInt, &priority,
		&tv.Task.Position, &createdStr, &updStr,
		&tv.CommentCount, &tv.ImageCount,
	); err != nil {
		return TaskView{}, err
	}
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
	if tv.Task.CreatedAt, err = parseDBTime(createdStr); err != nil {
		return TaskView{}, fmt.Errorf("store: parse task created_at: %w", err)
	}
	if tv.Task.UpdatedAt, err = parseDBTime(updStr); err != nil {
		return TaskView{}, fmt.Errorf("store: parse task updated_at: %w", err)
	}
	tv.Task.WaitsOn = []int64{}
	return tv, nil
}

func (s *Store) loadWaitsOn(ctx context.Context, taskID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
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

func (s *Store) CreateTask(ctx context.Context, t Task) (Task, error) {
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

	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		if t.Number == 0 {
			n, err := nextProjectNumberTx(ctx, tx, t.ProjectID)
			if err != nil {
				return err
			}
			t.Number = n
		} else if err := bumpProjectCounterTx(ctx, tx, t.ProjectID, t.Number); err != nil {
			return err
		}

		var priority sql.NullString
		if t.Priority != nil {
			priority = sql.NullString{String: *t.Priority, Valid: true}
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO tasks(
				project_id, number, title, description, url, taken_by, status,
				tags, human, escalated, priority, position, created_at, updated_at
			) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			t.ProjectID, t.Number, t.Title, t.Description, t.URL, t.TakenBy,
			string(t.Status), encodeTags(t.Tags), boolToInt(t.Human), boolToInt(t.Escalated),
			priority, t.Position, dbTime(t.CreatedAt), dbTime(t.UpdatedAt),
		)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		t.ID = id
		for _, dep := range t.WaitsOn {
			if _, err := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO waits_on(task_id, waits_on_task_id) VALUES(?, ?)`,
				t.ID, dep); err != nil {
				return err
			}
		}
		if err := tx.QueryRowContext(ctx,
			`SELECT slug FROM projects WHERE id = ?`, t.ProjectID).Scan(&t.ProjectSlug); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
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

func (s *Store) GetTaskByID(ctx context.Context, id int64) (TaskView, error) {
	row := s.db.QueryRowContext(ctx, taskSelect+` WHERE t.id = ?`, id)
	tv, err := scanTaskView(row)
	if errors.Is(err, sql.ErrNoRows) {
		return TaskView{}, ErrNotFound
	}
	if err != nil {
		return TaskView{}, err
	}
	waits, err := s.loadWaitsOn(ctx, tv.ID)
	if err != nil {
		return TaskView{}, err
	}
	tv.Task.WaitsOn = waits
	return tv, nil
}

func (s *Store) GetTaskByRef(ctx context.Context, slug string, number int) (TaskView, error) {
	row := s.db.QueryRowContext(ctx,
		taskSelect+` WHERE p.slug = ? AND t.number = ?`, slug, number)
	tv, err := scanTaskView(row)
	if errors.Is(err, sql.ErrNoRows) {
		return TaskView{}, ErrNotFound
	}
	if err != nil {
		return TaskView{}, err
	}
	waits, err := s.loadWaitsOn(ctx, tv.ID)
	if err != nil {
		return TaskView{}, err
	}
	tv.Task.WaitsOn = waits
	return tv, nil
}

func (s *Store) ListTasksByProject(ctx context.Context, projectID int64) ([]TaskView, error) {
	rows, err := s.db.QueryContext(ctx,
		taskSelect+` WHERE t.project_id = ? ORDER BY t.id ASC`, projectID)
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
		waits, err := s.loadWaitsOn(ctx, views[i].ID)
		if err != nil {
			return nil, err
		}
		views[i].Task.WaitsOn = waits
	}
	return views, nil
}

// UpdateTaskRow replaces a task row and its waits_on edges.
func (s *Store) UpdateTaskRow(ctx context.Context, t Task) error {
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
	return s.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE tasks SET
				project_id = ?, number = ?, title = ?, description = ?, url = ?,
				taken_by = ?, status = ?, tags = ?, human = ?, escalated = ?,
				priority = ?, position = ?, updated_at = ?
			 WHERE id = ?`,
			t.ProjectID, t.Number, t.Title, t.Description, t.URL, t.TakenBy,
			string(t.Status), encodeTags(t.Tags), boolToInt(t.Human), boolToInt(t.Escalated),
			priority, t.Position, dbTime(t.UpdatedAt), t.ID,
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
	})
}

// DeleteTask deletes a task and removes every waits_on reference to it
// (permissive delete, §12.3).
func (s *Store) DeleteTask(ctx context.Context, id int64) error {
	return s.WithTx(ctx, func(tx *sql.Tx) error {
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
	})
}
