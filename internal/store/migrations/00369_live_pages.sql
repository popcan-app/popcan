-- +goose Up
ALTER TABLE published_pages ADD COLUMN bookings TEXT NOT NULL DEFAULT '{}';
ALTER TABLE published_pages ADD COLUMN ask INTEGER NOT NULL DEFAULT 0;
ALTER TABLE published_pages ADD COLUMN asked TEXT NOT NULL DEFAULT '' CHECK (asked IN ('', 'update', 'rights'));
ALTER TABLE published_pages ADD COLUMN asked_item TEXT NOT NULL DEFAULT '';
ALTER TABLE public_pages ADD COLUMN secret_fields INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mcp_services ADD COLUMN check_class TEXT NOT NULL DEFAULT '';
ALTER TABLE mcp_service_keys ADD COLUMN warned INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE mcp_service_keys DROP COLUMN warned;
ALTER TABLE mcp_services DROP COLUMN check_class;
ALTER TABLE public_pages DROP COLUMN secret_fields;
ALTER TABLE published_pages DROP COLUMN asked_item;
ALTER TABLE published_pages DROP COLUMN asked;
ALTER TABLE published_pages DROP COLUMN ask;
ALTER TABLE published_pages DROP COLUMN bookings;
