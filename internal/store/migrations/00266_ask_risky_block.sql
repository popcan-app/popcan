-- +goose Up
UPDATE settings SET value = 'block' WHERE key = 'agent.askRisky' AND value = 'never';

-- +goose Down
UPDATE settings SET value = 'never' WHERE key = 'agent.askRisky' AND value = 'block';
