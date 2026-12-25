-- +goose Up
ALTER TABLE tel_calls ADD COLUMN wait TEXT NOT NULL DEFAULT '';
ALTER TABLE tel_calls ADD COLUMN wait_answered INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE tel_calls DROP COLUMN wait_answered;
ALTER TABLE tel_calls DROP COLUMN wait;
