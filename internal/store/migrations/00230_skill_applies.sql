-- +goose Up
CREATE TABLE skill_applies (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL,
    actor TEXT NOT NULL,
    caller TEXT NOT NULL,
    kind TEXT NOT NULL,
    status TEXT NOT NULL,
    from_tree TEXT NOT NULL DEFAULT '',
    to_tree TEXT NOT NULL,
    approvals TEXT NOT NULL DEFAULT '[]',
    reasons TEXT NOT NULL DEFAULT '[]',
    note TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    resolved_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX skill_applies_slug ON skill_applies (slug, created_at);

-- +goose Down
DROP TABLE skill_applies;
