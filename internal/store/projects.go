package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Slugify turns a project display name into a URL/agent-safe slug per §12.1:
// Unicode-normalise (NFC), lowercase, map runs of non-alphanumeric characters
// to a single '-', trim leading/trailing '-', and use "project" if empty.
func Slugify(name string) string {
	s := strings.ToLower(norm.NFC.String(name))
	var b strings.Builder
	pendingDash := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if pendingDash {
				b.WriteByte('-')
				pendingDash = false
			}
			b.WriteRune(r)
			continue
		}
		if b.Len() > 0 {
			pendingDash = true
		}
	}
	out := b.String()
	if out == "" {
		return "project"
	}
	return out
}

type rowScanner interface {
	Scan(dest ...any) error
}

// queryer is implemented by both *sql.DB and *sql.Tx so persistence helpers
// can run either standalone or inside a transaction.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func scanProject(sc rowScanner) (Project, error) {
	var (
		p                  Project
		archivedInt        int64
		createdStr, updStr string
	)
	if err := sc.Scan(&p.ID, &p.Slug, &p.Name, &archivedInt, &p.Position, &createdStr, &updStr); err != nil {
		return Project{}, err
	}
	p.Archived = intToBool(archivedInt)
	var err error
	if p.CreatedAt, err = parseDBTime(createdStr); err != nil {
		return Project{}, fmt.Errorf("store: parse project created_at: %w", err)
	}
	if p.UpdatedAt, err = parseDBTime(updStr); err != nil {
		return Project{}, fmt.Errorf("store: parse project updated_at: %w", err)
	}
	return p, nil
}

// CreateProject creates a project, allocating a unique slug in creation order.
func (s *Store) CreateProject(ctx context.Context, name string) (Project, error) {
	var out Project
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = s.CreateProjectTx(ctx, tx, name)
		return err
	})
	if err != nil {
		return Project{}, err
	}
	return out, nil
}

// CreateProjectTx creates a project inside an existing transaction.
func (s *Store) CreateProjectTx(ctx context.Context, tx *sql.Tx, name string) (Project, error) {
	base := Slugify(name)
	now := time.Now().UTC()
	var out Project
	slug := ""
	for suffix := 1; ; suffix++ {
		candidate := base
		if suffix > 1 {
			candidate = fmt.Sprintf("%s-%d", base, suffix)
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM projects WHERE slug = ?`, candidate).Scan(&count); err != nil {
			return Project{}, err
		}
		if count == 0 {
			slug = candidate
			break
		}
	}
	var pos int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position) + 1, 0) FROM projects`).Scan(&pos); err != nil {
		return Project{}, err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO projects(slug, name, archived, position, created_at, updated_at)
		 VALUES(?, ?, 0, ?, ?, ?)`,
		slug, name, pos, dbTime(now), dbTime(now),
	)
	if err != nil {
		return Project{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Project{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO project_counters(project_id, next_number) VALUES(?, 1)`, id); err != nil {
		return Project{}, err
	}
	out = Project{
		ID:        id,
		Slug:      slug,
		Name:      name,
		Archived:  false,
		Position:  pos,
		CreatedAt: now,
		UpdatedAt: now,
	}
	return out, nil
}

// ListProjects lists projects in sidebar order. When includeArchivedWithNoOpen
// is false, archived projects are only included if they still have open
// (not done/closed) tasks; when true, every archived project is included.
func (s *Store) ListProjects(ctx context.Context, includeArchivedWithNoOpen bool) ([]Project, error) {
	return listProjectsQ(ctx, s.db, includeArchivedWithNoOpen)
}

// ListProjectsTx lists projects inside an existing transaction.
func (s *Store) ListProjectsTx(ctx context.Context, tx *sql.Tx, includeArchivedWithNoOpen bool) ([]Project, error) {
	return listProjectsQ(ctx, tx, includeArchivedWithNoOpen)
}

func listProjectsQ(ctx context.Context, q queryer, includeArchivedWithNoOpen bool) ([]Project, error) {
	query := `SELECT p.id, p.slug, p.name, p.archived, p.position, p.created_at, p.updated_at
		FROM projects p`
	if !includeArchivedWithNoOpen {
		query += ` WHERE p.archived = 0 OR EXISTS (
			SELECT 1 FROM tasks t
			WHERE t.project_id = p.id AND t.status NOT IN ('done', 'closed') AND t.archived_at = ''
		)`
	}
	query += ` ORDER BY p.position ASC, p.id ASC`

	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	projects := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return projects, nil
}

func (s *Store) getProjectBySlug(ctx context.Context, slug string) (Project, error) {
	return getProjectBySlugQ(ctx, s.db, slug)
}

// GetProjectBySlugTx resolves a project slug inside an existing transaction.
func (s *Store) GetProjectBySlugTx(ctx context.Context, tx *sql.Tx, slug string) (Project, error) {
	return getProjectBySlugQ(ctx, tx, slug)
}

func getProjectBySlugQ(ctx context.Context, q queryer, slug string) (Project, error) {
	row := q.QueryRowContext(ctx,
		`SELECT id, slug, name, archived, position, created_at, updated_at
		 FROM projects WHERE slug = ?`, slug)
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, err
	}
	return p, nil
}

// RenameProject changes only the display name; the slug is immutable.
func (s *Store) RenameProject(ctx context.Context, slug, name string) (Project, error) {
	return renameProjectQ(ctx, s.db, slug, name)
}

// RenameProjectTx renames a project inside an existing transaction.
func (s *Store) RenameProjectTx(ctx context.Context, tx *sql.Tx, slug, name string) (Project, error) {
	return renameProjectQ(ctx, tx, slug, name)
}

func renameProjectQ(ctx context.Context, q queryer, slug, name string) (Project, error) {
	now := time.Now().UTC()
	res, err := q.ExecContext(ctx,
		`UPDATE projects SET name = ?, updated_at = ? WHERE slug = ?`,
		name, dbTime(now), slug)
	if err != nil {
		return Project{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Project{}, err
	}
	if n == 0 {
		return Project{}, ErrNotFound
	}
	return getProjectBySlugQ(ctx, q, slug)
}

// ArchiveProject marks a project archived.
func (s *Store) ArchiveProject(ctx context.Context, slug string) (Project, error) {
	return setProjectArchivedQ(ctx, s.db, slug, true)
}

// RestoreProject unarchives a project.
func (s *Store) RestoreProject(ctx context.Context, slug string) (Project, error) {
	return setProjectArchivedQ(ctx, s.db, slug, false)
}

// SetProjectArchivedTx sets the archived flag inside an existing transaction.
func (s *Store) SetProjectArchivedTx(ctx context.Context, tx *sql.Tx, slug string, archived bool) (Project, error) {
	return setProjectArchivedQ(ctx, tx, slug, archived)
}

func setProjectArchivedQ(ctx context.Context, q queryer, slug string, archived bool) (Project, error) {
	now := time.Now().UTC()
	res, err := q.ExecContext(ctx,
		`UPDATE projects SET archived = ?, updated_at = ? WHERE slug = ?`,
		boolToInt(archived), dbTime(now), slug)
	if err != nil {
		return Project{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Project{}, err
	}
	if n == 0 {
		return Project{}, ErrNotFound
	}
	return getProjectBySlugQ(ctx, q, slug)
}

// ReorderProjects assigns positions 0..n-1 in the given ID order.
func (s *Store) ReorderProjects(ctx context.Context, ids []int64) error {
	return s.WithTx(ctx, func(tx *sql.Tx) error {
		return reorderProjectsTx(ctx, tx, ids)
	})
}

// ReorderProjectsTx reorders projects inside an existing transaction.
func (s *Store) ReorderProjectsTx(ctx context.Context, tx *sql.Tx, ids []int64) error {
	return reorderProjectsTx(ctx, tx, ids)
}

func reorderProjectsTx(ctx context.Context, tx *sql.Tx, ids []int64) error {
	now := time.Now().UTC()
	for i, id := range ids {
		res, err := tx.ExecContext(ctx,
			`UPDATE projects SET position = ?, updated_at = ? WHERE id = ?`,
			i, dbTime(now), id)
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
	}
	return nil
}
