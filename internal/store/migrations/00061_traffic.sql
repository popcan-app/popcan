-- +goose Up
CREATE TABLE device_ca (
  device TEXT PRIMARY KEY,
  cert_pem BLOB NOT NULL,
  key_pem BLOB NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE traffic_policies (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  mode TEXT NOT NULL CHECK (mode IN ('task', 'always')),
  consent INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device, package)
);

-- +goose Down
DROP TABLE traffic_policies;
DROP TABLE device_ca;
