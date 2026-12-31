-- +goose Up
CREATE TABLE projects (
    id TEXT PRIMARY KEY NOT NULL
) STRICT;

CREATE TABLE instances (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT NOT NULL REFERENCES projects(id),
    path TEXT NOT NULL UNIQUE CHECK (path <> '')
) STRICT;

-- +goose Down
DROP TABLE instances;
DROP TABLE projects;
