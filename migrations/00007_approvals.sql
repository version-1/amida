-- +goose Up
CREATE TABLE codex_request_approvals (
    id TEXT PRIMARY KEY,
    instance_id TEXT NOT NULL,
    generation INTEGER NOT NULL,
    request_id TEXT NOT NULL,
    details TEXT NOT NULL CHECK(json_valid(details)),
    deadline INTEGER NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('waiting_approval','recorded','resolved','expired','disconnected','cancelled')),
    decision TEXT NOT NULL DEFAULT '',
    UNIQUE(generation, request_id)
) STRICT;
CREATE INDEX approvals_instance ON codex_request_approvals(instance_id,status);
-- +goose Down
DROP TABLE codex_request_approvals;
