-- +goose Up
ALTER TABLE api_tokens ADD COLUMN mode TEXT NOT NULL DEFAULT 'dev' CHECK (mode IN ('lite', 'dev'));
ALTER TABLE api_tokens ADD COLUMN chat_rights TEXT NOT NULL DEFAULT 'token' CHECK (chat_rights IN ('token', 'agent'));

-- +goose Down
ALTER TABLE api_tokens DROP COLUMN chat_rights;
ALTER TABLE api_tokens DROP COLUMN mode;
