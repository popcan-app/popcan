-- +goose Up
ALTER TABLE wallet_items ADD COLUMN look TEXT NOT NULL DEFAULT '';
ALTER TABLE wallet_items ADD COLUMN look_at INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE wallet_items DROP COLUMN look_at;
ALTER TABLE wallet_items DROP COLUMN look;
