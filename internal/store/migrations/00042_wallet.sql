-- +goose Up
CREATE TABLE wallet_items (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  parent_id TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  subtitle TEXT NOT NULL DEFAULT '',
  app TEXT NOT NULL DEFAULT '',
  color TEXT NOT NULL DEFAULT '',
  number TEXT NOT NULL DEFAULT '',
  code_format TEXT NOT NULL DEFAULT 'none',
  balance TEXT NOT NULL DEFAULT '',
  unit TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'active',
  deadline INTEGER NOT NULL DEFAULT 0,
  action TEXT NOT NULL DEFAULT '',
  action_ref TEXT NOT NULL DEFAULT '',
  stash_slug TEXT NOT NULL DEFAULT '',
  data TEXT NOT NULL DEFAULT '{}',
  by_kind TEXT NOT NULL,
  by_name TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX wallet_items_kind ON wallet_items (kind, created_at DESC, id DESC);
CREATE INDEX wallet_items_deadline ON wallet_items (status, deadline);

CREATE TABLE wallet_tx (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  item_id TEXT NOT NULL REFERENCES wallet_items (id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  kind TEXT NOT NULL DEFAULT '',
  what TEXT NOT NULL,
  amount TEXT NOT NULL DEFAULT ''
);
CREATE INDEX wallet_tx_item ON wallet_tx (item_id, at DESC, id DESC);

-- +goose Down
DROP TABLE wallet_tx;
DROP TABLE wallet_items;
