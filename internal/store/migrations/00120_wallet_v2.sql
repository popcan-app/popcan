-- +goose Up
ALTER TABLE wallet_items ADD COLUMN actions TEXT NOT NULL DEFAULT '{}';
ALTER TABLE wallet_items ADD COLUMN package TEXT NOT NULL DEFAULT '';
ALTER TABLE wallet_items ADD COLUMN source_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE wallet_items ADD COLUMN secret_id TEXT NOT NULL DEFAULT '';
CREATE INDEX wallet_items_source ON wallet_items (source_ref, updated_at DESC, id DESC) WHERE source_ref != '';

-- +goose Down
DROP INDEX wallet_items_source;
ALTER TABLE wallet_items DROP COLUMN secret_id;
ALTER TABLE wallet_items DROP COLUMN source_ref;
ALTER TABLE wallet_items DROP COLUMN package;
ALTER TABLE wallet_items DROP COLUMN actions;
