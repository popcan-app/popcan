-- +goose Up
ALTER TABLE phone_fills ADD COLUMN sent_at INTEGER NOT NULL DEFAULT 0;
