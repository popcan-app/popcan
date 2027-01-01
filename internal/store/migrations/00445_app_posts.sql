-- +goose Up
-- What apps on the server wrote, a row for each recipient. person is empty for the owner and ? while nobody knows whose the
-- address is. shown_at is when the owner opened a mail that is not theirs.
CREATE TABLE app_posts (
  id TEXT PRIMARY KEY,
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('message', 'mail')),
  person TEXT NOT NULL,
  address TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL DEFAULT '',
  code TEXT NOT NULL DEFAULT '',
  link TEXT NOT NULL DEFAULT '',
  link_kind TEXT NOT NULL DEFAULT '' CHECK (link_kind IN ('', 'confirm', 'magic', 'reset', 'other')),
  risk TEXT NOT NULL DEFAULT '',
  important INTEGER NOT NULL DEFAULT 0 CHECK (important IN (0, 1)),
  times INTEGER NOT NULL DEFAULT 1,
  hash TEXT NOT NULL,
  at INTEGER NOT NULL,
  read_at INTEGER NOT NULL DEFAULT 0,
  shown_at INTEGER NOT NULL DEFAULT 0,
  CHECK (kind = 'mail' OR person != '?')
) STRICT;
CREATE INDEX app_posts_person ON app_posts (person, at DESC, id DESC);
CREATE INDEX app_posts_app ON app_posts (app, at DESC, id DESC);
CREATE INDEX app_posts_hash ON app_posts (app, hash, at);

-- Who gets the messages of an app. It counts once the app has a row in app_post_places; before that it is the owner alone.
CREATE TABLE app_post_readers (
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  person TEXT NOT NULL,
  PRIMARY KEY (app, person)
) STRICT;

-- Whose an address is in one app, as the owner said. Addresses are in lower case.
CREATE TABLE app_post_addresses (
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  address TEXT NOT NULL,
  person TEXT NOT NULL,
  PRIMARY KEY (app, address)
) STRICT;

CREATE TABLE app_post_places (
  app TEXT PRIMARY KEY REFERENCES server_apps (id) ON DELETE CASCADE,
  place TEXT NOT NULL CHECK (place IN ('phone', 'inbox', 'off'))
) STRICT;

CREATE TABLE app_post_ways (
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('message', 'mail')),
  state TEXT NOT NULL CHECK (state IN ('wanted', 'begun', 'waiting', 'working', 'failed', 'yours', 'hand')),
  why TEXT NOT NULL DEFAULT '',
  tried_at INTEGER NOT NULL DEFAULT 0,
  came_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (app, kind)
) STRICT;

-- hour is the number of hours since 1970.
CREATE TABLE app_post_counts (
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  hour INTEGER NOT NULL,
  kept INTEGER NOT NULL DEFAULT 0,
  left_out INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (app, hour)
) STRICT;

-- A person is no foreign key, since the owner and a stranger have no row there.
-- +goose StatementBegin
CREATE TRIGGER app_posts_person_gone AFTER DELETE ON people BEGIN
  DELETE FROM app_posts WHERE person = OLD.id;
  DELETE FROM app_post_readers WHERE person = OLD.id;
  DELETE FROM app_post_addresses WHERE person = OLD.id;
END;
-- +goose StatementEnd

-- What the Inbox shows of the posts a row stands for, as JSON.
ALTER TABLE inbox_items ADD COLUMN posts TEXT NOT NULL DEFAULT '';
CREATE INDEX inbox_items_posts ON inbox_items (sender_key, ref) WHERE posts != '';

-- +goose StatementBegin
CREATE TRIGGER inbox_posts_app_gone AFTER DELETE ON server_apps BEGIN
  DELETE FROM inbox_items WHERE sender_key = 'server:' || OLD.id AND posts != '';
END;
-- +goose StatementEnd
