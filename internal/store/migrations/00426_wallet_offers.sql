-- +goose Up
CREATE INDEX wallet_items_parent ON wallet_items (parent_id, kind) WHERE parent_id != '';
