-- +goose Up
CREATE TABLE runs (
    instance_id TEXT NOT NULL REFERENCES instances(id),
    id TEXT NOT NULL,
    definition TEXT NOT NULL CHECK (json_valid(definition)),
    state TEXT NOT NULL CHECK (json_valid(state)),
    position INTEGER NOT NULL CHECK (position > 0),
    PRIMARY KEY (instance_id, id)
) STRICT;

CREATE TABLE run_events (
    instance_id TEXT NOT NULL,
    run_id TEXT NOT NULL,
    position INTEGER NOT NULL CHECK (position > 0),
    kind TEXT NOT NULL CHECK (kind <> ''),
    payload TEXT NOT NULL CHECK (json_valid(payload)),
    PRIMARY KEY (instance_id, run_id, position),
    FOREIGN KEY (instance_id, run_id) REFERENCES runs(instance_id, id)
) STRICT;

-- +goose Down
DROP TABLE run_events;
DROP TABLE runs;
