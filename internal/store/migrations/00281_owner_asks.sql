-- +goose Up
CREATE TABLE owner_asks (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK (kind IN ('question', 'confirm', 'pay')),
  caller TEXT NOT NULL,
  who TEXT NOT NULL DEFAULT '',
  chat TEXT NOT NULL DEFAULT '',
  run TEXT NOT NULL DEFAULT '',
  step INTEGER NOT NULL DEFAULT 0,
  bind TEXT NOT NULL,
  title TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  fields TEXT NOT NULL DEFAULT '[]',
  amount INTEGER NOT NULL DEFAULT 0,
  known INTEGER NOT NULL DEFAULT 0,
  currency TEXT NOT NULL DEFAULT '',
  recipient TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK (status IN ('pending', 'allowed', 'answered', 'denied', 'expired')),
  auto INTEGER NOT NULL DEFAULT 0,
  used INTEGER NOT NULL DEFAULT 0,
  answer TEXT NOT NULL DEFAULT '',
  unattended INTEGER NOT NULL DEFAULT 0,
  item TEXT NOT NULL DEFAULT '',
  told INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  closed_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX owner_asks_caller ON owner_asks (caller, status, created_at);
CREATE INDEX owner_asks_run ON owner_asks (run) WHERE run != '';
CREATE INDEX owner_asks_chat ON owner_asks (chat) WHERE chat != '';
CREATE INDEX owner_asks_closed ON owner_asks (status, closed_at);

ALTER TABLE inbox_items ADD COLUMN ask TEXT NOT NULL DEFAULT '';
ALTER TABLE api_tokens ADD COLUMN cards INTEGER NOT NULL DEFAULT 0;

INSERT INTO settings (key, value, updated_at)
SELECT 'approvals.auto', 'false', updated_at FROM settings
WHERE (key = 'agent.askRisky' AND value IN ('inbox', 'push', 'block')) OR (key = 'agent.reviewDrafts' AND value = 'true')
LIMIT 1
ON CONFLICT (key) DO NOTHING;
INSERT INTO settings (key, value, updated_at)
SELECT 'agent.blockRisky', 'true', updated_at FROM settings WHERE key = 'agent.askRisky' AND value = 'block'
ON CONFLICT (key) DO NOTHING;
DELETE FROM settings WHERE key IN ('agent.askRisky', 'agent.reviewDrafts');

-- +goose Down
INSERT INTO settings (key, value, updated_at)
SELECT 'agent.askRisky', 'block', updated_at FROM settings WHERE key = 'agent.blockRisky' AND value = 'true'
ON CONFLICT (key) DO NOTHING;
INSERT INTO settings (key, value, updated_at)
SELECT 'agent.askRisky', 'inbox', updated_at FROM settings WHERE key = 'approvals.auto' AND value = 'false'
ON CONFLICT (key) DO NOTHING;
INSERT INTO settings (key, value, updated_at)
SELECT 'agent.reviewDrafts', 'true', updated_at FROM settings WHERE key = 'approvals.auto' AND value = 'false'
ON CONFLICT (key) DO NOTHING;
DELETE FROM settings WHERE key LIKE 'approvals.%' OR key = 'agent.blockRisky';
ALTER TABLE api_tokens DROP COLUMN cards;
ALTER TABLE inbox_items DROP COLUMN ask;
DROP TABLE owner_asks;
