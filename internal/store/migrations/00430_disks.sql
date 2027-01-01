-- +goose Up
-- The disks the owner uses, beside the one a server starts from. id is that of the file system, machine is empty for the
-- main server.
CREATE TABLE disks (
  id TEXT PRIMARY KEY,
  machine TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL,
  used_for TEXT NOT NULL DEFAULT '' CHECK (used_for IN ('', 'large', 'backups')),
  comes INTEGER NOT NULL DEFAULT 0 CHECK (comes IN (0, 1)),
  drives TEXT NOT NULL DEFAULT '[]',
  state TEXT NOT NULL DEFAULT 'here',
  state_at INTEGER NOT NULL,
  seen_at INTEGER NOT NULL,
  told TEXT NOT NULL DEFAULT '{}',
  added_at INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX disks_name ON disks (machine, name);

-- Every order root was given about a disk. It is the record of what was erased and is never tidied up. drive is what the
-- owner saw, name and used_for are for the disk an erase makes.
CREATE TABLE disk_orders (
  number INTEGER PRIMARY KEY,
  machine TEXT NOT NULL DEFAULT '',
  word TEXT NOT NULL,
  disk TEXT NOT NULL DEFAULT '',
  drive TEXT NOT NULL DEFAULT '{}',
  name TEXT NOT NULL DEFAULT '',
  used_for TEXT NOT NULL DEFAULT '',
  actor TEXT NOT NULL,
  at INTEGER NOT NULL,
  code TEXT NOT NULL DEFAULT '',
  ended_at INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX disk_orders_disk ON disk_orders (disk, number);
CREATE INDEX disk_orders_machine ON disk_orders (machine, number);

-- What a drive said of itself at first, a week ago and last. drive is a sum over its maker, model and serial number.
CREATE TABLE disk_health (
  drive TEXT PRIMARY KEY,
  first TEXT NOT NULL,
  week TEXT NOT NULL,
  week_at INTEGER NOT NULL,
  last TEXT NOT NULL,
  last_at INTEGER NOT NULL
) STRICT;
