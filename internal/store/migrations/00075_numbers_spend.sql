-- +goose Up
CREATE TABLE tel_spend (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL,
  line_id TEXT NOT NULL,
  at INTEGER NOT NULL,
  cost INTEGER NOT NULL DEFAULT 0,
  currency TEXT NOT NULL DEFAULT '',
  estimated INTEGER NOT NULL DEFAULT 1,
  remote_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX tel_spend_at ON tel_spend (at);
CREATE INDEX tel_spend_account ON tel_spend (account_id, at);

INSERT INTO tel_spend (id, account_id, line_id, at, cost, currency, estimated, remote_id)
SELECT 'tx_' || m.id, l.account_id, t.line_id, m.at, 0, '', 1, m.remote_id
FROM tel_messages m
JOIN tel_threads t ON t.id = m.thread_id
JOIN tel_lines l ON l.id = t.line_id
WHERE m.source = 'sent' AND m.direction = 'out';

-- +goose Down
DROP TABLE tel_spend;
