-- +goose Up
CREATE INDEX inbox_items_unread ON inbox_items (kind, sender_key) WHERE read_at = 0 AND done_at = 0;
CREATE INDEX inbox_items_needs ON inbox_items (status, reply, answered_at) WHERE done_at = 0 AND (status = 'pending' OR (reply = 1 AND answered_at = 0));
CREATE INDEX mail_messages_unread ON mail_messages (folder, account_id) WHERE unread = 1;
CREATE INDEX mail_messages_codes ON mail_messages (folder, code) WHERE code != '';
CREATE INDEX tel_threads_unread ON tel_threads (unread) WHERE unread > 0;

-- +goose Down
DROP INDEX inbox_items_unread;
DROP INDEX inbox_items_needs;
DROP INDEX mail_messages_unread;
DROP INDEX mail_messages_codes;
DROP INDEX tel_threads_unread;
