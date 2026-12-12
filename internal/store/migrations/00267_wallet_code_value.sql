-- +goose Up
ALTER TABLE wallet_items ADD COLUMN code_value TEXT NOT NULL DEFAULT '';
ALTER TABLE wallet_items ADD COLUMN balance_value TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE wallet_items DROP COLUMN balance_value;
ALTER TABLE wallet_items DROP COLUMN code_value;
