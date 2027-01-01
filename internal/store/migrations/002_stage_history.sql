CREATE TABLE IF NOT EXISTS task_stage_history (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    status TEXT NOT NULL,
    entered_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_task_stage_history_task ON task_stage_history(task_id, id);

-- Backfill from retained lifecycle events so existing tasks keep what the log still knows.
INSERT INTO task_stage_history(task_id, status, entered_at)
SELECT task_id, to_state, at
FROM events
WHERE task_id > 0 AND to_state <> '' AND kind IN ('task.created', 'task.moved')
ORDER BY seq ASC;

-- Seed tasks whose events were already trimmed with their current stage.
INSERT INTO task_stage_history(task_id, status, entered_at)
SELECT t.id, t.status, t.updated_at
FROM tasks t
WHERE NOT EXISTS (SELECT 1 FROM task_stage_history h WHERE h.task_id = t.id);
