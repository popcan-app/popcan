-- +goose Up
CREATE TABLE net_daily (
  day TEXT NOT NULL,
  device TEXT NOT NULL,
  exit TEXT NOT NULL,
  bytes INTEGER NOT NULL DEFAULT 0,
  connections INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, device, exit)
);

CREATE TABLE rule_daily (
  day TEXT NOT NULL,
  rule TEXT NOT NULL,
  hits INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, rule)
);

-- +goose Down
DROP TABLE rule_daily;
DROP TABLE net_daily;
