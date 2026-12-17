-- +goose Up
ALTER TABLE app_policies ADD COLUMN open_rule TEXT NOT NULL DEFAULT '' CHECK (open_rule IN ('', 'allow', 'ask', 'never'));
ALTER TABLE app_policies ADD COLUMN send_rule TEXT NOT NULL DEFAULT '' CHECK (send_rule IN ('', 'allow', 'ask', 'never'));
ALTER TABLE app_policies ADD COLUMN pay_rule TEXT NOT NULL DEFAULT '' CHECK (pay_rule IN ('', 'allow', 'ask', 'never'));
ALTER TABLE app_policies ADD COLUMN delete_rule TEXT NOT NULL DEFAULT '' CHECK (delete_rule IN ('', 'allow', 'ask', 'never'));
UPDATE app_policies SET open_rule = CASE agents_blocked WHEN 1 THEN 'never' ELSE 'allow' END;
ALTER TABLE app_policies DROP COLUMN agents_blocked;
ALTER TABLE owner_asks ADD COLUMN app TEXT NOT NULL DEFAULT '';
CREATE INDEX owner_asks_app ON owner_asks (app, expires_at) WHERE app != '' AND status = 'pending';

-- +goose Down
DROP INDEX owner_asks_app;
ALTER TABLE owner_asks DROP COLUMN app;
ALTER TABLE app_policies ADD COLUMN agents_blocked INTEGER NOT NULL DEFAULT 0;
UPDATE app_policies SET agents_blocked = 1 WHERE open_rule = 'never';
DELETE FROM app_policies WHERE open_rule NOT IN ('allow', 'never');
ALTER TABLE app_policies DROP COLUMN delete_rule;
ALTER TABLE app_policies DROP COLUMN pay_rule;
ALTER TABLE app_policies DROP COLUMN send_rule;
ALTER TABLE app_policies DROP COLUMN open_rule;
