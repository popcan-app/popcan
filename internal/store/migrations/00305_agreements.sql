-- +goose Up
CREATE TABLE agreement_acceptances (
    service TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    text TEXT NOT NULL,
    accepted_at INTEGER NOT NULL,
    audit_id INTEGER NOT NULL,
    PRIMARY KEY (service, version)
);

CREATE TABLE agreement_choices (
    service TEXT PRIMARY KEY,
    wanted INTEGER NOT NULL CHECK (wanted IN (0, 1)),
    chosen_at INTEGER NOT NULL
);

DROP TABLE device_extras;

-- +goose Down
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
DROP TABLE agreement_choices;
DROP TABLE agreement_acceptances;
