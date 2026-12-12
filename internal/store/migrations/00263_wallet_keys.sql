-- +goose Up
ALTER TABLE wallet_items ADD COLUMN ext_owner TEXT NOT NULL DEFAULT '';
ALTER TABLE wallet_items ADD COLUMN ext_key TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX wallet_items_ext ON wallet_items (ext_owner, ext_key) WHERE ext_key != '';
UPDATE wallet_items SET code_format = 'code128' WHERE code_format = 'barcode';

-- +goose Down
UPDATE wallet_items SET code_format = 'barcode' WHERE code_format = 'code128';
DROP INDEX wallet_items_ext;
ALTER TABLE wallet_items DROP COLUMN ext_key;
ALTER TABLE wallet_items DROP COLUMN ext_owner;
