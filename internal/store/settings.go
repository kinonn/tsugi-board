package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// GetSettings returns the persisted singleton board settings row.
func (s *Store) GetSettings(ctx context.Context) (Settings, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT backlog_enabled, closed_enabled, priority_enabled,
		        hidden_properties, theme, language, events_retention
		 FROM settings WHERE id = 1`)
	var (
		backlogInt, closedInt, priorityInt int64
		hiddenRaw                          string
		settings                           Settings
	)
	err := row.Scan(
		&backlogInt, &closedInt, &priorityInt,
		&hiddenRaw, &settings.Theme, &settings.Language, &settings.EventsRetention,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultSettings(), nil
	}
	if err != nil {
		return Settings{}, err
	}
	settings.BacklogEnabled = intToBool(backlogInt)
	settings.ClosedEnabled = intToBool(closedInt)
	settings.PriorityEnabled = intToBool(priorityInt)
	if hiddenRaw == "" || hiddenRaw == "null" {
		settings.HiddenProperties = []string{}
	} else if err := json.Unmarshal([]byte(hiddenRaw), &settings.HiddenProperties); err != nil {
		return Settings{}, err
	}
	if settings.HiddenProperties == nil {
		settings.HiddenProperties = []string{}
	}
	return settings, nil
}

// SaveSettings persists the singleton board settings row.
func (s *Store) SaveSettings(ctx context.Context, settings Settings) error {
	hidden := settings.HiddenProperties
	if hidden == nil {
		hidden = []string{}
	}
	raw, err := json.Marshal(hidden)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO settings(
			id, backlog_enabled, closed_enabled, priority_enabled,
			hidden_properties, theme, language, events_retention
		) VALUES(1, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			backlog_enabled = excluded.backlog_enabled,
			closed_enabled = excluded.closed_enabled,
			priority_enabled = excluded.priority_enabled,
			hidden_properties = excluded.hidden_properties,
			theme = excluded.theme,
			language = excluded.language,
			events_retention = excluded.events_retention`,
		boolToInt(settings.BacklogEnabled),
		boolToInt(settings.ClosedEnabled),
		boolToInt(settings.PriorityEnabled),
		string(raw), settings.Theme, settings.Language, settings.EventsRetention,
	)
	return err
}
