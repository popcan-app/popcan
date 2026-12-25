-- +goose Up
ALTER TABLE stash_entries ADD COLUMN unplaced INTEGER NOT NULL DEFAULT 0;
