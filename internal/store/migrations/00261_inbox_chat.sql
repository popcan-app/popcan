-- +goose Up
ALTER TABLE inbox_items ADD COLUMN chat TEXT NOT NULL DEFAULT '';
ALTER TABLE inbox_items ADD COLUMN skill TEXT NOT NULL DEFAULT '';
CREATE INDEX inbox_items_chat ON inbox_items (chat, created_at) WHERE chat != '';

-- +goose Down
DROP INDEX inbox_items_chat;
ALTER TABLE inbox_items DROP COLUMN skill;
ALTER TABLE inbox_items DROP COLUMN chat;
