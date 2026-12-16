-- +goose Up
CREATE TABLE signin_requests (
  id TEXT PRIMARY KEY,
  caller TEXT NOT NULL,
  who TEXT NOT NULL DEFAULT '',
  chat TEXT NOT NULL DEFAULT '',
  run TEXT NOT NULL DEFAULT '',
  app TEXT NOT NULL DEFAULT '',
  site TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '',
  signers TEXT NOT NULL DEFAULT '[]',
  reason TEXT NOT NULL DEFAULT '',
  fields TEXT NOT NULL,
  asked TEXT NOT NULL DEFAULT '[]',
  sources TEXT NOT NULL DEFAULT '{}',
  reference TEXT NOT NULL DEFAULT '',
  reader TEXT NOT NULL DEFAULT '',
  unattended INTEGER NOT NULL DEFAULT 0,
  changed INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL CHECK (status IN ('pending', 'answered', 'denied', 'expired')),
  public_key BLOB NOT NULL DEFAULT x'',
  sealed_key BLOB NOT NULL DEFAULT x'',
  nonce TEXT NOT NULL DEFAULT '',
  item TEXT NOT NULL DEFAULT '',
  told INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  closed_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX signin_requests_caller ON signin_requests (caller, status, created_at);
CREATE INDEX signin_requests_run ON signin_requests (run) WHERE run != '';
CREATE INDEX signin_requests_closed ON signin_requests (status, closed_at);

CREATE TABLE signin_pins (
  entry_id TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  package TEXT NOT NULL,
  signers TEXT NOT NULL,
  PRIMARY KEY (entry_id, package)
);

ALTER TABLE api_tokens ADD COLUMN autonomous INTEGER NOT NULL DEFAULT 0;
ALTER TABLE runs ADD COLUMN continued_as TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE runs DROP COLUMN continued_as;
ALTER TABLE api_tokens DROP COLUMN autonomous;
DROP TABLE signin_pins;
DROP TABLE signin_requests;
