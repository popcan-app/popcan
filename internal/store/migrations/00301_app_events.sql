-- +goose Up
CREATE TABLE app_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  at INTEGER NOT NULL,
  until INTEGER NOT NULL,
  app TEXT NOT NULL,
  action TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('owner', 'agent', 'skill', 'client', 'popcan')),
  actor TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '',
  work TEXT NOT NULL DEFAULT '',
  task TEXT NOT NULL DEFAULT '',
  chat TEXT NOT NULL DEFAULT '',
  run TEXT NOT NULL DEFAULT '',
  code TEXT NOT NULL DEFAULT ''
);
CREATE INDEX app_events_app ON app_events (app, at, id);
CREATE INDEX app_events_at ON app_events (at);
CREATE INDEX app_events_used ON app_events (app, until) WHERE action = 'used';
CREATE INDEX audit_target ON audit (target, at, id) WHERE target != '';

-- +goose Down
DROP INDEX audit_target;
DROP TABLE app_events;
