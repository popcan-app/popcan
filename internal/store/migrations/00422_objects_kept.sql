-- +goose Up
ALTER TABLE calendar_events ADD COLUMN etag TEXT NOT NULL DEFAULT '';
-- Every time of it is in calendar_times, the first one too.
ALTER TABLE calendar_events ADD COLUMN listed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE calendar_events ADD COLUMN odd INTEGER NOT NULL DEFAULT 0;
ALTER TABLE contacts ADD COLUMN etag TEXT NOT NULL DEFAULT '';

-- What somebody wrote, apart from the rows that are listed.
CREATE TABLE calendar_objects (
  event_id TEXT PRIMARY KEY REFERENCES calendar_events (id) ON DELETE CASCADE,
  raw BLOB NOT NULL
) STRICT;

CREATE TABLE contact_objects (
  contact_id TEXT PRIMARY KEY REFERENCES contacts (id) ON DELETE CASCADE,
  raw BLOB NOT NULL
) STRICT;

-- The times of a series that its rule does not give. at is when one would have been.
CREATE TABLE calendar_times (
  event_id TEXT NOT NULL REFERENCES calendar_events (id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  title TEXT NOT NULL,
  location TEXT NOT NULL,
  note TEXT NOT NULL,
  starts_at INTEGER NOT NULL,
  ends_at INTEGER NOT NULL,
  all_day INTEGER NOT NULL,
  free INTEGER NOT NULL,
  changed INTEGER NOT NULL,
  PRIMARY KEY (event_id, at)
) STRICT, WITHOUT ROWID;
CREATE INDEX calendar_times_range ON calendar_times (starts_at, ends_at);

CREATE TABLE collection_counter (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  n INTEGER NOT NULL
) STRICT;
INSERT INTO collection_counter (id, n) VALUES (1, 0);

-- since is the oldest state from which all changes are still known.
CREATE TABLE collections (
  name TEXT PRIMARY KEY,
  rev INTEGER NOT NULL,
  since INTEGER NOT NULL
) STRICT;

CREATE TABLE collection_objects (
  collection TEXT NOT NULL,
  object TEXT NOT NULL,
  rev INTEGER NOT NULL,
  gone INTEGER NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (collection, object)
) STRICT, WITHOUT ROWID;
CREATE INDEX collection_objects_rev ON collection_objects (collection, rev);
CREATE INDEX collection_objects_gone ON collection_objects (rev) WHERE gone = 1;

CREATE VIEW collection_notes AS SELECT collection, object, gone FROM collection_objects;

-- +goose StatementBegin
CREATE TRIGGER collection_noted INSTEAD OF INSERT ON collection_notes BEGIN
  UPDATE collection_counter SET n = n + 1;
  INSERT INTO collections (name, rev, since) SELECT NEW.collection, n, n - 1 FROM collection_counter WHERE true
    ON CONFLICT (name) DO UPDATE SET rev = excluded.rev;
  INSERT INTO collection_objects (collection, object, rev, gone, at) SELECT NEW.collection, NEW.object, n, NEW.gone, unixepoch() FROM collection_counter WHERE true
    ON CONFLICT (collection, object) DO UPDATE SET rev = excluded.rev, gone = excluded.gone, at = excluded.at;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER calendar_event_added AFTER INSERT ON calendar_events BEGIN
  INSERT INTO collection_notes (collection, object, gone) VALUES ('calendar:' || NEW.source || ':' || NEW.calendar, NEW.id, 0);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER calendar_event_moved AFTER UPDATE ON calendar_events WHEN OLD.calendar != NEW.calendar BEGIN
  INSERT INTO collection_notes (collection, object, gone) VALUES ('calendar:' || OLD.source || ':' || OLD.calendar, OLD.id, 1);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER calendar_event_changed AFTER UPDATE ON calendar_events WHEN OLD.etag != NEW.etag OR OLD.calendar != NEW.calendar BEGIN
  INSERT INTO collection_notes (collection, object, gone) VALUES ('calendar:' || NEW.source || ':' || NEW.calendar, NEW.id, 0);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER calendar_event_gone AFTER DELETE ON calendar_events BEGIN
  INSERT INTO collection_notes (collection, object, gone) VALUES ('calendar:' || OLD.source || ':' || OLD.calendar, OLD.id, 1);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER contact_added AFTER INSERT ON contacts BEGIN
  INSERT INTO collection_notes (collection, object, gone) VALUES ('contacts', NEW.id, 0);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER contact_changed AFTER UPDATE ON contacts WHEN OLD.etag != NEW.etag BEGIN
  INSERT INTO collection_notes (collection, object, gone) VALUES ('contacts', NEW.id, 0);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER contact_gone AFTER DELETE ON contacts BEGIN
  INSERT INTO collection_notes (collection, object, gone) VALUES ('contacts', OLD.id, 1);
END;
-- +goose StatementEnd

INSERT INTO collection_notes (collection, object, gone) SELECT 'calendar:' || source || ':' || calendar, id, 0 FROM calendar_events;
INSERT INTO collection_notes (collection, object, gone) SELECT 'contacts', id, 0 FROM contacts;
