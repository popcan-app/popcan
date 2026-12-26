-- +goose Up
CREATE TABLE machine_main (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  way TEXT NOT NULL CHECK (way IN ('move', 'loss')),
  was TEXT NOT NULL,
  name TEXT NOT NULL,
  since INTEGER NOT NULL,
  backup_at INTEGER NOT NULL DEFAULT 0,
  addresses TEXT NOT NULL DEFAULT '[]',
  tell_until INTEGER NOT NULL DEFAULT 0,
  told_at INTEGER NOT NULL DEFAULT 0,
  clear_at INTEGER NOT NULL DEFAULT 0
);
