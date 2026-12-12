-- +goose Up
CREATE TABLE traffic_policies_new (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  mode TEXT NOT NULL CHECK (mode IN ('never', 'task', 'always')),
  consent INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device, package)
);
INSERT INTO traffic_policies_new (device, package, mode, consent, updated_at)
  SELECT device, package, mode, consent, updated_at FROM traffic_policies;
DROP TABLE traffic_policies;
ALTER TABLE traffic_policies_new RENAME TO traffic_policies;

-- +goose Down
DELETE FROM traffic_policies WHERE mode = 'never';
CREATE TABLE traffic_policies_old (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  mode TEXT NOT NULL CHECK (mode IN ('task', 'always')),
  consent INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device, package)
);
INSERT INTO traffic_policies_old (device, package, mode, consent, updated_at)
  SELECT device, package, mode, consent, updated_at FROM traffic_policies;
DROP TABLE traffic_policies;
ALTER TABLE traffic_policies_old RENAME TO traffic_policies;
