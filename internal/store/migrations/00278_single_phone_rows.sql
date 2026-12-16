-- +goose Up
UPDATE OR IGNORE calendar_events SET device = 'phone' WHERE source = 'device' AND device <> 'phone';
DELETE FROM calendar_events WHERE source = 'device' AND device <> 'phone';
UPDATE inbox_items SET device_id = 'phone' WHERE kind = 'notification' AND device_id NOT IN ('', 'phone');

-- +goose Down
SELECT 1;
