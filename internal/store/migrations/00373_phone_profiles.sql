-- +goose Up
CREATE TABLE phone_profiles (
  user INTEGER PRIMARY KEY CHECK (user > 0)
);
