-- +goose Up
ALTER TABLE tel_messages ADD COLUMN cost INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tel_messages ADD COLUMN currency TEXT NOT NULL DEFAULT '';
ALTER TABLE tel_messages ADD COLUMN blocked INTEGER NOT NULL DEFAULT 0;
CREATE INDEX tel_messages_sent ON tel_messages (source, at);

ALTER TABLE tel_lines ADD COLUMN sms INTEGER NOT NULL DEFAULT 1;

ALTER TABLE tel_accounts ADD COLUMN balance INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tel_accounts ADD COLUMN balance_currency TEXT NOT NULL DEFAULT '';
ALTER TABLE tel_accounts ADD COLUMN month_spend INTEGER NOT NULL DEFAULT -1;
ALTER TABLE tel_accounts ADD COLUMN spend_currency TEXT NOT NULL DEFAULT '';
ALTER TABLE tel_accounts ADD COLUMN balance_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tel_accounts ADD COLUMN calls_at INTEGER NOT NULL DEFAULT 0;

CREATE TABLE tel_unlinked (
  account_id TEXT NOT NULL REFERENCES tel_accounts (id) ON DELETE CASCADE,
  number TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (account_id, number)
);

CREATE TABLE tel_pending (
  id TEXT PRIMARY KEY,
  line_id TEXT NOT NULL REFERENCES tel_lines (id) ON DELETE CASCADE,
  peer TEXT NOT NULL,
  text TEXT NOT NULL,
  token_id TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE tel_pending;
DROP TABLE tel_unlinked;
ALTER TABLE tel_accounts DROP COLUMN calls_at;
ALTER TABLE tel_accounts DROP COLUMN balance_at;
ALTER TABLE tel_accounts DROP COLUMN spend_currency;
ALTER TABLE tel_accounts DROP COLUMN month_spend;
ALTER TABLE tel_accounts DROP COLUMN balance_currency;
ALTER TABLE tel_accounts DROP COLUMN balance;
ALTER TABLE tel_lines DROP COLUMN sms;
DROP INDEX tel_messages_sent;
ALTER TABLE tel_messages DROP COLUMN blocked;
ALTER TABLE tel_messages DROP COLUMN currency;
ALTER TABLE tel_messages DROP COLUMN cost;
