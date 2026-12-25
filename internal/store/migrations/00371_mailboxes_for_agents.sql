-- +goose Up
ALTER TABLE mail_accounts ADD COLUMN agents TEXT NOT NULL DEFAULT 'new' CHECK (agents IN ('new', 'yes', 'no'));
UPDATE mail_accounts SET agents = CASE
  WHEN COALESCE((SELECT trim(replace(value, ' ', ''), ',') FROM settings WHERE key = 'mail.agentMailboxes'), '') = '' THEN 'yes'
  WHEN instr((SELECT ',' || replace(value, ' ', '') || ',' FROM settings WHERE key = 'mail.agentMailboxes'), ',' || id || ',') > 0 THEN 'yes'
  ELSE 'no' END;
DELETE FROM settings WHERE key = 'mail.agentMailboxes';
UPDATE stash_entries SET kind = 'note' WHERE kind = 'variable';
UPDATE stash_entries SET meta = json_remove(meta, '$.card.limit', '$.card.askFirst', '$.card.boundOnly') WHERE kind = 'card' AND json_valid(meta);
ALTER TABLE stash_history ADD COLUMN used TEXT NOT NULL DEFAULT '';
ALTER TABLE stash_history ADD COLUMN app TEXT NOT NULL DEFAULT '';
ALTER TABLE stash_history ADD COLUMN site TEXT NOT NULL DEFAULT '';
ALTER TABLE alias_service ADD COLUMN problem TEXT NOT NULL DEFAULT '';
ALTER TABLE alias_service ADD COLUMN problem_at INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE alias_service DROP COLUMN problem_at;
ALTER TABLE alias_service DROP COLUMN problem;
ALTER TABLE stash_history DROP COLUMN site;
ALTER TABLE stash_history DROP COLUMN app;
ALTER TABLE stash_history DROP COLUMN used;
UPDATE stash_entries SET kind = 'variable' WHERE kind = 'note';
INSERT INTO settings (key, value, updated_at) SELECT 'mail.agentMailboxes', COALESCE(group_concat(id), 'none'), 0 FROM mail_accounts WHERE agents = 'yes' HAVING COUNT(*) < (SELECT COUNT(*) FROM mail_accounts);
ALTER TABLE mail_accounts DROP COLUMN agents;
