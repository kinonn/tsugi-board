package store

import (
	"context"
	"database/sql"
	"time"
)

// AddComment persists a comment on a task.
func (s *Store) AddComment(ctx context.Context, taskID int64, body, author string) (Comment, error) {
	var out Comment
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = s.AddCommentTx(ctx, tx, taskID, body, author)
		return err
	})
	return out, err
}

// AddCommentTx persists a comment inside an existing transaction.
func (s *Store) AddCommentTx(ctx context.Context, tx *sql.Tx, taskID int64, body, author string) (Comment, error) {
	now := time.Now().UTC()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO comments(task_id, body, author, created_at) VALUES(?, ?, ?, ?)`,
		taskID, body, author, dbTime(now))
	if err != nil {
		return Comment{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Comment{}, err
	}
	return Comment{ID: id, TaskID: taskID, Body: body, Author: author, CreatedAt: now}, nil
}

// ListComments returns a task's comments oldest first.
func (s *Store) ListComments(ctx context.Context, taskID int64) ([]Comment, error) {
	return listCommentsQ(ctx, s.db, taskID)
}

// ListCommentsTx lists a task's comments inside an existing transaction.
func (s *Store) ListCommentsTx(ctx context.Context, tx *sql.Tx, taskID int64) ([]Comment, error) {
	return listCommentsQ(ctx, tx, taskID)
}

func listCommentsQ(ctx context.Context, q queryer, taskID int64) ([]Comment, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, task_id, body, author, created_at
		 FROM comments WHERE task_id = ? ORDER BY id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Comment{}
	for rows.Next() {
		var (
			c          Comment
			createdStr string
		)
		if err := rows.Scan(&c.ID, &c.TaskID, &c.Body, &c.Author, &createdStr); err != nil {
			return nil, err
		}
		c.CreatedAt, err = parseDBTime(createdStr)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// AddImage records image attachment metadata for a task.
func (s *Store) AddImage(ctx context.Context, taskID int64, filename string) (Image, error) {
	var out Image
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = s.AddImageTx(ctx, tx, taskID, filename)
		return err
	})
	return out, err
}

// AddImageTx records image attachment metadata inside an existing transaction.
func (s *Store) AddImageTx(ctx context.Context, tx *sql.Tx, taskID int64, filename string) (Image, error) {
	now := time.Now().UTC()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO images(task_id, filename, created_at) VALUES(?, ?, ?)`,
		taskID, filename, dbTime(now))
	if err != nil {
		return Image{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Image{}, err
	}
	return Image{ID: id, TaskID: taskID, Filename: filename, CreatedAt: now}, nil
}

// ListImages returns image metadata for a task oldest first.
func (s *Store) ListImages(ctx context.Context, taskID int64) ([]Image, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, task_id, filename, created_at
		 FROM images WHERE task_id = ? ORDER BY id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Image{}
	for rows.Next() {
		var (
			img        Image
			createdStr string
		)
		if err := rows.Scan(&img.ID, &img.TaskID, &img.Filename, &createdStr); err != nil {
			return nil, err
		}
		img.CreatedAt, err = parseDBTime(createdStr)
		if err != nil {
			return nil, err
		}
		out = append(out, img)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
