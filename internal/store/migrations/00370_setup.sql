-- +goose Up
ALTER TABLE setup_tokens ADD COLUMN used_at INTEGER NOT NULL DEFAULT 0;

DROP TABLE ddns_events;
DROP TABLE ddns_names;
DELETE FROM settings WHERE key IN ('link.enabled', 'link.news', 'link.achievements', 'link.hosting', 'link.ddns', 'link.ddnsMode', 'link.ddnsName', 'link.ddnsListen', 'link.ddnsAddresses', 'link.ddnsAcme');

CREATE TABLE setup_steps (
    step TEXT PRIMARY KEY,
    answer TEXT NOT NULL DEFAULT '',
    done_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE setup_steps;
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
CREATE TABLE ddns_events (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    last_error TEXT NOT NULL DEFAULT '',
    error_at INTEGER NOT NULL DEFAULT 0,
    cert_error TEXT NOT NULL DEFAULT '',
    cert_tried_at INTEGER NOT NULL DEFAULT 0
);
ALTER TABLE setup_tokens DROP COLUMN used_at;
