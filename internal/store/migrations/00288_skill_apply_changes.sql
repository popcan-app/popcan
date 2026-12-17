-- +goose Up
ALTER TABLE skill_applies ADD COLUMN changes TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE skill_applies DROP COLUMN changes;
