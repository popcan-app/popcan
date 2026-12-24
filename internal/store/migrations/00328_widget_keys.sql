-- +goose Up
ALTER TABLE api_tokens ADD COLUMN widget TEXT REFERENCES widgets (id) ON DELETE CASCADE;
CREATE INDEX api_tokens_widget ON api_tokens (widget) WHERE widget IS NOT NULL;

-- +goose Down
DROP INDEX api_tokens_widget;
DELETE FROM api_tokens WHERE widget IS NOT NULL;
ALTER TABLE api_tokens DROP COLUMN widget;
