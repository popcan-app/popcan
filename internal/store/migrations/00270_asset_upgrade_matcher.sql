-- +goose Up
ALTER TABLE assets ADD COLUMN upgrade_matcher INTEGER NOT NULL DEFAULT 0;
UPDATE app_image_index SET hashes = NULL WHERE format IN ('png', 'gif', 'webp');

-- +goose Down
ALTER TABLE assets DROP COLUMN upgrade_matcher;
