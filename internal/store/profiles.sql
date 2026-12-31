-- name: RecentInstances :many
SELECT * FROM instances ORDER BY opened DESC, id DESC;

-- name: GetInstance :one
SELECT * FROM instances WHERE id = ?;

-- name: OpenInstance :one
UPDATE instances SET opened = (SELECT max(opened) + 1 FROM instances)
WHERE instances.id = ? RETURNING *;

-- name: SetTrust :one
UPDATE instances SET trusted = ? WHERE id = ? RETURNING *;

-- name: SetDefaults :one
UPDATE instances SET model = ?, effort = ? WHERE id = ? RETURNING *;
