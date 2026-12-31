-- +goose Up
CREATE TABLE codex_sessions (
    instance_id TEXT NOT NULL REFERENCES instances(id),
    session_key TEXT NOT NULL,
    thread_id TEXT NOT NULL UNIQUE CHECK (thread_id <> ''),
    default_model TEXT NOT NULL,
    default_effort TEXT NOT NULL,
    PRIMARY KEY (instance_id, session_key)
) STRICT;

CREATE TABLE codex_attempts (
    attempt_id TEXT PRIMARY KEY NOT NULL,
    thread_id TEXT NOT NULL REFERENCES codex_sessions(thread_id),
    turn_id TEXT NOT NULL DEFAULT '',
    generation INTEGER NOT NULL CHECK (generation > 0),
    model TEXT NOT NULL,
    effort TEXT NOT NULL,
    cwd TEXT NOT NULL,
    active INTEGER NOT NULL DEFAULT 1
) STRICT;
CREATE UNIQUE INDEX codex_active_thread ON codex_attempts(thread_id) WHERE active = 1;
CREATE UNIQUE INDEX codex_turn ON codex_attempts(thread_id, turn_id) WHERE turn_id <> '';

-- +goose Down
DROP TABLE codex_attempts;
DROP TABLE codex_sessions;
