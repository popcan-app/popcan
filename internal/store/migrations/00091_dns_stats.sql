-- +goose Up
CREATE TABLE dns_daily (
  day TEXT NOT NULL,
  device TEXT NOT NULL,
  domain TEXT NOT NULL,
  queries INTEGER NOT NULL DEFAULT 0,
  blocked INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, device, domain)
);

CREATE TABLE dns_hourly (
  day TEXT NOT NULL,
  hour INTEGER NOT NULL,
  device TEXT NOT NULL,
  queries INTEGER NOT NULL DEFAULT 0,
  blocked INTEGER NOT NULL DEFAULT 0,
  total_ms INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, hour, device)
);

-- +goose Down
DROP TABLE dns_hourly;
DROP TABLE dns_daily;
