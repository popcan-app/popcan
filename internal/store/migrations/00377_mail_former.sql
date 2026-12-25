-- +goose Up
ALTER TABLE mail_accounts ADD COLUMN former TEXT NOT NULL DEFAULT '[]';
