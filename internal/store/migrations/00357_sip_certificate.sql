-- +goose Up
ALTER TABLE call_trunks ADD COLUMN certificate TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE call_trunks DROP COLUMN certificate;
