-- +goose Up
CREATE TABLE ddns_names (
    name TEXT PRIMARY KEY,
    dns_key TEXT NOT NULL,
    generated INTEGER NOT NULL DEFAULT 0,
    seq INTEGER NOT NULL DEFAULT 0,
    sent_mode TEXT NOT NULL DEFAULT '',
    sent_at INTEGER NOT NULL DEFAULT 0,
    revision INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT '',
    updated_at INTEGER NOT NULL
);
CREATE INDEX ddns_names_key ON ddns_names (dns_key, name);

-- +goose Down
DROP INDEX ddns_names_key;
DROP TABLE ddns_names;
