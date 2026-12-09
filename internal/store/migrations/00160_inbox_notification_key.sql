-- +goose Up
CREATE INDEX inbox_items_notification ON inbox_items (device_id, ref) WHERE kind = 'notification' AND done_at = 0;

-- +goose Down
DROP INDEX inbox_items_notification;
