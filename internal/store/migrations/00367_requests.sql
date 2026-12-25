-- +goose Up
ALTER TABLE inbox_items ADD COLUMN answered_in TEXT NOT NULL DEFAULT '';
ALTER TABLE inbox_items ADD COLUMN result TEXT NOT NULL DEFAULT '';
ALTER TABLE signin_requests ADD COLUMN by_owner INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE signin_requests DROP COLUMN by_owner;
ALTER TABLE inbox_items DROP COLUMN result;
ALTER TABLE inbox_items DROP COLUMN answered_in;
