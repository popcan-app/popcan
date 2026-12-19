-- +goose Up
CREATE TABLE a11y_fixes (
  id TEXT PRIMARY KEY,
  package TEXT NOT NULL,
  kind TEXT NOT NULL,
  target TEXT NOT NULL,
  value TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX a11y_fixes_package ON a11y_fixes (package, created_at);

CREATE TABLE a11y_guesses (
  package TEXT NOT NULL,
  version INTEGER NOT NULL,
  target TEXT NOT NULL,
  label TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (package, version, target)
);
CREATE INDEX a11y_guesses_age ON a11y_guesses (created_at);

CREATE TABLE voice_phrases (
  id TEXT PRIMARY KEY,
  said TEXT NOT NULL,
  means TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE voice_phrases;
DROP TABLE a11y_guesses;
DROP TABLE a11y_fixes;
