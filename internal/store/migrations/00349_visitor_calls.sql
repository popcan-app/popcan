-- +goose Up
ALTER TABLE public_pages ADD COLUMN hosts TEXT NOT NULL DEFAULT '[]';
ALTER TABLE published_pages ADD COLUMN server TEXT NOT NULL DEFAULT '';
ALTER TABLE published_pages ADD COLUMN functions TEXT NOT NULL DEFAULT '[]';
ALTER TABLE published_pages ADD COLUMN hosts TEXT NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE published_pages DROP COLUMN hosts;
ALTER TABLE published_pages DROP COLUMN functions;
ALTER TABLE published_pages DROP COLUMN server;
ALTER TABLE public_pages DROP COLUMN hosts;
