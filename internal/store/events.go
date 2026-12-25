package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func cursorHash(seq int64) string {
	sum := sha256.Sum256([]byte("tsugi-event-cursor:" + strconv.FormatInt(seq, 10)))
	return hex.EncodeToString(sum[:4])
}

// EncodeCursor encodes an event sequence as an opaque cursor string.
func EncodeCursor(seq int64) string {
	return strconv.FormatInt(seq, 10) + "." + cursorHash(seq)
}

// DecodeCursor validates and decodes a cursor string into its sequence number.
func DecodeCursor(cursor string) (int64, error) {
	parts := strings.Split(cursor, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return 0, fmt.Errorf("store: invalid cursor %q", cursor)
	}
	seq, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || seq < 0 {
		return 0, fmt.Errorf("store: invalid cursor %q", cursor)
	}
	if cursorHash(seq) != parts[1] {
		return 0, fmt.Errorf("store: foreign cursor %q", cursor)
	}
	return seq, nil
}

// AppendEventTx appends an event inside an existing transaction.
func (s *Store) AppendEventTx(ctx context.Context, tx *sql.Tx, ev Event) (Event, error) {
	if ev.At.IsZero() {
		ev.At = time.Now().UTC()
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO events(
			kind, task_ref, project_slug, from_state, to_state, author,
			from_project, to_project, task_id, project_id, at
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(ev.Kind), ev.TaskRef, ev.ProjectSlug, ev.From, ev.To, ev.Author,
		ev.FromProject, ev.ToProject, ev.TaskID, ev.ProjectID, dbTime(ev.At),
	)
	if err != nil {
		return Event{}, err
	}
	seq, err := res.LastInsertId()
	if err != nil {
		return Event{}, err
	}
	ev.Seq = seq
	ev.Cursor = EncodeCursor(seq)
	s.markTxEvent(tx)
	return ev, nil
}

// EventBounds returns the oldest and newest event sequence numbers currently
// retained, or 0/0 when the log is empty.
func (s *Store) EventBounds(ctx context.Context) (oldest, head int64, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MIN(seq), 0), COALESCE(MAX(seq), 0) FROM events`,
	).Scan(&oldest, &head)
	return oldest, head, err
}

// AppendEvent appends an event in its own transaction.
func (s *Store) AppendEvent(ctx context.Context, ev Event) (Event, error) {
	var out Event
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = s.AppendEventTx(ctx, tx, ev)
		return err
	})
	return out, err
}

// ListEventsSince returns events with seq > afterSeq in ascending order,
// optionally filtered to a project (matching the event's project or either
// side of a cross-project move).
func (s *Store) ListEventsSince(ctx context.Context, afterSeq int64, projectSlug string, limit int) ([]Event, error) {
	if limit <= 0 {
		limit = 1000
	}
	query := `SELECT seq, kind, task_ref, project_slug, from_state, to_state,
	                 author, from_project, to_project, task_id, project_id, at
	          FROM events WHERE seq > ?`
	args := []any{afterSeq}
	if projectSlug != "" {
		query += ` AND (project_slug = ? OR from_project = ? OR to_project = ?)`
		args = append(args, projectSlug, projectSlug, projectSlug)
	}
	query += ` ORDER BY seq ASC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var (
			ev      Event
			kindStr string
			atStr   string
		)
		if err := rows.Scan(
			&ev.Seq, &kindStr, &ev.TaskRef, &ev.ProjectSlug, &ev.From, &ev.To,
			&ev.Author, &ev.FromProject, &ev.ToProject, &ev.TaskID, &ev.ProjectID, &atStr,
		); err != nil {
			return nil, err
		}
		ev.Kind = EventKind(kindStr)
		ev.At, err = parseDBTime(atStr)
		if err != nil {
			return nil, err
		}
		ev.Cursor = EncodeCursor(ev.Seq)
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// TrimEvents keeps the newest keep events and deletes older ones.
func (s *Store) TrimEvents(ctx context.Context, keep int) (int64, error) {
	var removed int64
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		removed, err = s.TrimEventsTx(ctx, tx, keep)
		return err
	})
	return removed, err
}

// TrimEventsTx trims old events inside an existing transaction.
func (s *Store) TrimEventsTx(ctx context.Context, tx *sql.Tx, keep int) (int64, error) {
	if keep < 0 {
		keep = 0
	}
	var maxSeq int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM events`).Scan(&maxSeq); err != nil {
		return 0, err
	}
	cutoff := maxSeq - int64(keep)
	if cutoff <= 0 {
		return 0, nil
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM events WHERE seq <= ?`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
