-- name: EnsureProject :exec
INSERT INTO projects (id) VALUES (?) ON CONFLICT (id) DO NOTHING;

-- name: InsertInstance :exec
INSERT INTO instances (id, project_id, path) VALUES (?, ?, ?);

-- name: InstanceByPath :one
SELECT id, project_id, path FROM instances WHERE path = ?;

-- name: InstancePaths :many
SELECT path FROM instances;
