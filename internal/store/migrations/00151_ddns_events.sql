-- +goose Up
CREATE TABLE ddns_events (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    last_error TEXT NOT NULL DEFAULT '',
    error_at INTEGER NOT NULL DEFAULT 0,
    cert_error TEXT NOT NULL DEFAULT '',
    cert_tried_at INTEGER NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE ddns_events;
