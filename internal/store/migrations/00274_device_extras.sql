-- +goose Up
CREATE TABLE device_extras (
    device TEXT NOT NULL,
    extra TEXT NOT NULL,
    want TEXT NOT NULL DEFAULT '',
    consent INTEGER NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    updated_at INTEGER NOT NULL,
    seq INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (device, extra)
);

-- +goose Down
DROP TABLE device_extras;
