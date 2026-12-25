-- +goose Up
ALTER TABLE tel_messages ADD COLUMN blocked_reason TEXT NOT NULL DEFAULT '';
UPDATE tel_messages SET blocked_reason = 'spam' WHERE blocked = 1;
ALTER TABLE tel_messages DROP COLUMN blocked;
ALTER TABLE tel_messages ADD COLUMN folded TEXT NOT NULL DEFAULT '';
UPDATE tel_messages SET folded = lower(text);
CREATE INDEX tel_messages_blocked ON tel_messages (seq) WHERE blocked_reason != '';

ALTER TABLE tel_calls ADD COLUMN seen INTEGER NOT NULL DEFAULT 0;
UPDATE tel_calls SET seen = CASE WHEN media = 'voicemail' THEN heard ELSE 1 END;
ALTER TABLE tel_calls ADD COLUMN task TEXT NOT NULL DEFAULT '';
ALTER TABLE tel_calls ADD COLUMN task_title TEXT NOT NULL DEFAULT '';
ALTER TABLE tel_calls ADD COLUMN side_peaks TEXT NOT NULL DEFAULT '';
CREATE INDEX tel_calls_conversation ON tel_calls (line_id, peer, at, id, blocked_reason);
CREATE INDEX tel_calls_unseen ON tel_calls (line_id, peer) WHERE seen = 0 AND direction = 'in' AND status IN ('missed', 'voicemail') AND wait = '';

ALTER TABLE tel_accounts ADD COLUMN hook_at INTEGER NOT NULL DEFAULT 0;
UPDATE tel_accounts SET hook_at = COALESCE((
  SELECT MAX(m.created_at) FROM tel_messages m
  JOIN tel_threads t ON t.id = m.thread_id JOIN tel_lines l ON l.id = t.line_id
  WHERE l.account_id = tel_accounts.id AND m.source = 'hook'), 0);

INSERT INTO call_routes (line_id, voicemail, updated_at)
SELECT l.id, 0, l.created_at FROM tel_lines l WHERE EXISTS (SELECT 1 FROM settings WHERE key = 'calls.voicemail' AND value = 'false')
ON CONFLICT (line_id) DO UPDATE SET voicemail = 0;
DELETE FROM settings WHERE key = 'calls.voicemail';

CREATE TABLE tel_gone (
  line_id TEXT NOT NULL REFERENCES tel_lines (id) ON DELETE CASCADE,
  remote_id TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (line_id, remote_id)
);
CREATE INDEX tel_gone_at ON tel_gone (at);

-- +goose Down
DROP TABLE tel_gone;
ALTER TABLE tel_accounts DROP COLUMN hook_at;
DROP INDEX tel_calls_unseen;
DROP INDEX tel_calls_conversation;
ALTER TABLE tel_calls DROP COLUMN side_peaks;
ALTER TABLE tel_calls DROP COLUMN task_title;
ALTER TABLE tel_calls DROP COLUMN task;
ALTER TABLE tel_calls DROP COLUMN seen;
DROP INDEX tel_messages_blocked;
ALTER TABLE tel_messages DROP COLUMN folded;
ALTER TABLE tel_messages ADD COLUMN blocked INTEGER NOT NULL DEFAULT 0;
UPDATE tel_messages SET blocked = 1 WHERE blocked_reason != '';
ALTER TABLE tel_messages DROP COLUMN blocked_reason;
