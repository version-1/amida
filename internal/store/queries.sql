-- name: EnsureProject :exec
INSERT INTO projects (id) VALUES (?) ON CONFLICT (id) DO NOTHING;

-- name: InsertInstance :exec
INSERT INTO instances (id, project_id, path) VALUES (?, ?, ?);

-- name: InstanceByPath :one
SELECT id, project_id, path FROM instances WHERE path = ?;

-- name: InstancePaths :many
SELECT path FROM instances;

-- name: InsertRun :exec
INSERT INTO runs (instance_id, id, definition, state, position)
VALUES (?, ?, ?, ?, 1);

-- name: ReadRun :one
SELECT definition, state, position FROM runs WHERE instance_id = ? AND id = ?;

-- name: RunIDs :many
SELECT id FROM runs WHERE instance_id = ? ORDER BY id;

-- name: AdvanceRun :execrows
UPDATE runs SET state = ?, position = position + 1
WHERE instance_id = ? AND id = ? AND position = ?;

-- name: AppendEvent :exec
INSERT INTO run_events (instance_id, run_id, position, kind, payload)
VALUES (?, ?, ?, ?, ?);

-- name: EventsAfter :many
SELECT position, kind, payload FROM run_events
WHERE instance_id = ? AND run_id = ? AND position > ?
ORDER BY position LIMIT ?;

-- name: RunPosition :one
SELECT position FROM runs WHERE instance_id = ? AND id = ?;

-- name: InsertArtifact :exec
INSERT INTO artifacts(instance_id, id, run_id, node_run_id, name, media_type, size)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: InsertArtifactInput :exec
INSERT INTO artifact_inputs(instance_id, artifact_id, ordinal, input_id)
VALUES (?, ?, ?, ?);

-- name: ArtifactHistory :many
SELECT a.id, a.run_id, a.node_run_id, a.name, a.media_type, a.size, i.input_id
FROM artifacts a
LEFT JOIN artifact_inputs i ON i.instance_id = a.instance_id AND i.artifact_id = a.id
WHERE a.instance_id = ? AND (sqlc.narg(artifact_id) IS NULL OR a.id = sqlc.narg(artifact_id))
ORDER BY a.rowid, i.ordinal;

-- name: FindSession :one
SELECT * FROM codex_sessions WHERE instance_id = ? AND session_key = ?;

-- name: SaveSession :exec
INSERT INTO codex_sessions (instance_id, session_key, thread_id, default_model, default_effort)
VALUES (?, ?, ?, ?, ?);

-- name: ReserveTurn :exec
INSERT INTO codex_attempts (attempt_id, thread_id, generation, model, effort, cwd)
VALUES (?, ?, ?, ?, ?, ?);

-- name: BindTurn :execrows
UPDATE codex_attempts SET turn_id = ?
WHERE attempt_id = ? AND turn_id = '' AND active = 1;

-- name: FindTurn :one
SELECT * FROM codex_attempts WHERE attempt_id = ?;

-- name: FinishTurn :execrows
UPDATE codex_attempts SET active = 0 WHERE attempt_id = ? AND active = 1;
