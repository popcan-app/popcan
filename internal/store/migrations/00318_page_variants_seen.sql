-- +goose Up
ALTER TABLE rendered_views ADD COLUMN seen_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE page_taps ADD COLUMN query TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE page_taps DROP COLUMN query;
ALTER TABLE rendered_views DROP COLUMN seen_at;
