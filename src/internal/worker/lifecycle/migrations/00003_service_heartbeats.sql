-- +goose Up
-- Each running service records its liveness here. The column is deliberately
-- minimal: status is derived from how recently updated_at was written, so a
-- crashed process needs no cleanup and a restarted process overwrites its row.
CREATE TABLE service_heartbeats (
    service    text        PRIMARY KEY,
    updated_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE service_heartbeats;
