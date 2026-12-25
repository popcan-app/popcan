-- +goose Up
ALTER TABLE devices ADD COLUMN data_id TEXT NOT NULL DEFAULT '';
