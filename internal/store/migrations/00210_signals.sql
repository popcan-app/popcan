-- +goose Up
CREATE TABLE signals (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    channel TEXT NOT NULL,
    ref TEXT NOT NULL,
    at INTEGER NOT NULL,
    sender TEXT NOT NULL,
    recipient TEXT NOT NULL,
    mailbox TEXT NOT NULL DEFAULT '',
    line TEXT NOT NULL DEFAULT '',
    app TEXT NOT NULL DEFAULT '',
    device TEXT NOT NULL DEFAULT '',
    code TEXT NOT NULL DEFAULT '',
    link_url TEXT NOT NULL DEFAULT '',
    link_host TEXT NOT NULL DEFAULT '',
    link_kind TEXT NOT NULL DEFAULT '',
    excerpt TEXT NOT NULL DEFAULT '',
    lure INTEGER NOT NULL DEFAULT 0,
    addresses TEXT NOT NULL DEFAULT '[]',
    hosts TEXT NOT NULL DEFAULT '[]',
    work TEXT NOT NULL DEFAULT '',
    score REAL NOT NULL DEFAULT 0,
    why TEXT NOT NULL DEFAULT '[]',
    consumed_by TEXT NOT NULL DEFAULT '',
    consumed_at INTEGER NOT NULL DEFAULT 0,
    UNIQUE (channel, ref)
);
CREATE INDEX signals_at ON signals (at);
CREATE INDEX signals_work ON signals (work, at);

-- +goose Down
DROP INDEX signals_work;
DROP INDEX signals_at;
DROP TABLE signals;
