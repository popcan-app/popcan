-- +goose Up
ALTER TABLE call_trunks ADD COLUMN srtp INTEGER NOT NULL DEFAULT 0;
UPDATE call_trunks SET port = 0 WHERE transport <> 'tls' AND EXISTS (SELECT 1 FROM settings WHERE key = 'calls.encryption' AND value = 'true');
UPDATE call_trunks SET transport = 'tls', srtp = 1 WHERE EXISTS (SELECT 1 FROM settings WHERE key = 'calls.encryption' AND value = 'true');
DELETE FROM settings WHERE key IN ('calls.encryption', 'calls.agentsAnswer', 'calls.agentsCall');

-- +goose Down
ALTER TABLE call_trunks DROP COLUMN srtp;
