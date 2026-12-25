-- +goose Up
ALTER TABLE stash_entries ADD COLUMN email TEXT NOT NULL DEFAULT '';
ALTER TABLE stash_entries ADD COLUMN access TEXT NOT NULL DEFAULT 'ask';
ALTER TABLE stash_entries ADD COLUMN has_password INTEGER NOT NULL DEFAULT 0;
ALTER TABLE stash_entries ADD COLUMN has_code INTEGER NOT NULL DEFAULT 0;
ALTER TABLE stash_entries ADD COLUMN passkeys INTEGER NOT NULL DEFAULT 0;
ALTER TABLE stash_entries ADD COLUMN own INTEGER NOT NULL DEFAULT 0;
ALTER TABLE stash_entries ADD COLUMN no_clients INTEGER NOT NULL DEFAULT 0;

UPDATE stash_entries SET access = CASE
    WHEN json_extract(meta, '$.readers.skills') = 'never' AND json_extract(meta, '$.readers.agents') = 'never' THEN 'me'
    WHEN json_extract(meta, '$.readers.skills') IN ('bound', 'always') AND json_extract(meta, '$.readers.agents') = 'always' AND json_extract(meta, '$.readers.mcp') = 'always' THEN 'all'
    ELSE 'ask'
  END, meta = json_remove(meta, '$.readers')
WHERE json_valid(meta);

UPDATE stash_entries SET own = 1, access = 'me' WHERE id IN (
  SELECT secret_id FROM agent_connections UNION SELECT secret_id FROM link_identity UNION SELECT secret_id FROM webhooks
  UNION SELECT secret_id FROM wallet_items UNION SELECT secret_id FROM skill_remote
  UNION SELECT secret_id FROM git_host UNION SELECT secret_id FROM mcp_servers UNION SELECT secret_id FROM tel_accounts
  UNION SELECT secret_id FROM mail_accounts UNION SELECT smtp_secret_id FROM mail_accounts UNION SELECT hook_secret_id FROM mail_accounts
  UNION SELECT token_secret FROM tunnel UNION SELECT key_secret FROM tunnel
  UNION SELECT coalesce(json_extract(config, '$.secret'), '') FROM vpn_exits WHERE json_valid(config)
);

CREATE TABLE stash_passkeys (
  id TEXT PRIMARY KEY,
  entry_id TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  rp_id TEXT NOT NULL,
  username TEXT NOT NULL DEFAULT '',
  sealed BLOB NOT NULL,
  mark TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  last_used INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX stash_passkeys_entry ON stash_passkeys (entry_id, created_at, id);
CREATE INDEX stash_passkeys_rp ON stash_passkeys (rp_id);

-- +goose Down
DROP TABLE stash_passkeys;
ALTER TABLE stash_entries DROP COLUMN no_clients;
ALTER TABLE stash_entries DROP COLUMN own;
ALTER TABLE stash_entries DROP COLUMN passkeys;
ALTER TABLE stash_entries DROP COLUMN has_code;
ALTER TABLE stash_entries DROP COLUMN has_password;
ALTER TABLE stash_entries DROP COLUMN access;
ALTER TABLE stash_entries DROP COLUMN email;
