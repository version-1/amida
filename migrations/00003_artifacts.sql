-- +goose Up
CREATE TABLE artifacts (
    instance_id TEXT NOT NULL,
    id TEXT NOT NULL PRIMARY KEY,
    run_id TEXT NOT NULL,
    node_run_id TEXT NOT NULL,
    name TEXT NOT NULL,
    media_type TEXT NOT NULL,
    size INTEGER NOT NULL CHECK(size >= 0),
    UNIQUE(instance_id, id),
    FOREIGN KEY(instance_id, run_id) REFERENCES runs(instance_id, id)
) STRICT;

CREATE TABLE artifact_inputs (
    instance_id TEXT NOT NULL,
    artifact_id TEXT NOT NULL,
    ordinal INTEGER NOT NULL,
    input_id TEXT NOT NULL CHECK(input_id <> artifact_id),
    PRIMARY KEY(instance_id, artifact_id, ordinal),
    FOREIGN KEY(instance_id, artifact_id) REFERENCES artifacts(instance_id, id),
    FOREIGN KEY(instance_id, input_id) REFERENCES artifacts(instance_id, id)
) STRICT;

-- +goose Down
DROP TABLE artifact_inputs;
DROP TABLE artifacts;
