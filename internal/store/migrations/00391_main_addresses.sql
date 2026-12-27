-- +goose Up
ALTER TABLE machine_self ADD COLUMN addresses TEXT NOT NULL DEFAULT '[]';
