-- +goose Up
ALTER TABLE devices ADD COLUMN peer_uid INTEGER;

-- +goose Down
ALTER TABLE devices DROP COLUMN peer_uid;
