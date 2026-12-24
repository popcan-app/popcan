-- +goose Up
ALTER TABLE rendered_views ADD COLUMN state TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE rendered_views DROP COLUMN state;
