-- +goose Up
ALTER TABLE tasks ADD COLUMN every TEXT NOT NULL DEFAULT '';
CREATE TABLE schedule_seed (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  seed TEXT NOT NULL
);
INSERT INTO schedule_seed (id, seed) VALUES (1, lower(hex(randomblob(16))));

-- +goose Down
DROP TABLE schedule_seed;
ALTER TABLE tasks DROP COLUMN every;
