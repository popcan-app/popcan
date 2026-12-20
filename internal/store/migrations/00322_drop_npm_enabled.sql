-- +goose Up
DELETE FROM settings WHERE key = 'npm.enabled';

-- +goose Down
SELECT 1;
