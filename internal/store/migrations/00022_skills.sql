-- +goose Up
CREATE TABLE skills (
  slug TEXT PRIMARY KEY,
  tree_hash TEXT NOT NULL,
  commit_hash TEXT NOT NULL,
  meta TEXT NOT NULL DEFAULT '{}',
  updated_at INTEGER NOT NULL
);

CREATE TABLE skill_functions (
  slug TEXT NOT NULL REFERENCES skills (slug) ON DELETE CASCADE,
  name TEXT NOT NULL,
  spec TEXT NOT NULL,
  PRIMARY KEY (slug, name)
);

CREATE TABLE skill_approvals (
  slug TEXT NOT NULL,
  name TEXT NOT NULL,
  tree_hash TEXT NOT NULL,
  needs TEXT NOT NULL DEFAULT '[]',
  hosts TEXT NOT NULL DEFAULT '[]',
  approved_at INTEGER NOT NULL,
  PRIMARY KEY (slug, name)
);

CREATE TABLE skill_tests (
  slug TEXT PRIMARY KEY,
  tree_hash TEXT NOT NULL,
  results TEXT NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  ran_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE skill_tests;
DROP TABLE skill_approvals;
DROP TABLE skill_functions;
DROP TABLE skills;
