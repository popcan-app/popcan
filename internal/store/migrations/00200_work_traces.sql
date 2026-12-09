-- +goose Up
CREATE TABLE trace_records (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    work TEXT NOT NULL,
    at INTEGER NOT NULL,
    kind TEXT NOT NULL,
    data TEXT NOT NULL,
    blob TEXT NOT NULL DEFAULT '',
    size INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX trace_records_work ON trace_records (work, id);
CREATE INDEX trace_records_at ON trace_records (at);
ALTER TABLE runs ADD COLUMN work_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE runs DROP COLUMN work_id;
DROP INDEX trace_records_at;
DROP INDEX trace_records_work;
DROP TABLE trace_records;
