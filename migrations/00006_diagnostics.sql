-- +goose Up
CREATE TABLE attempt_history (
    attempt_id TEXT PRIMARY KEY REFERENCES codex_attempts(attempt_id),
    instance_id TEXT NOT NULL,
    run_id TEXT NOT NULL,
    graph_run_id TEXT NOT NULL,
    node_run_id TEXT NOT NULL,
    started_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    finished_at TEXT,
    status TEXT NOT NULL DEFAULT 'running',
    failure TEXT NOT NULL DEFAULT '',
    usage TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(usage)),
    FOREIGN KEY (instance_id,run_id) REFERENCES runs(instance_id,id)
) STRICT;
CREATE INDEX attempt_run ON attempt_history(instance_id,run_id);
CREATE TABLE attempt_lines (
    position INTEGER PRIMARY KEY,
    attempt_id TEXT NOT NULL REFERENCES attempt_history(attempt_id),
    line TEXT NOT NULL CHECK(json_valid(line))
) STRICT;
CREATE INDEX attempt_log ON attempt_lines(attempt_id,position);

-- +goose Down
DROP TABLE attempt_lines;
DROP TABLE attempt_history;
