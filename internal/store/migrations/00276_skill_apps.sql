-- +goose Up
CREATE TABLE skill_apps (
  slug TEXT PRIMARY KEY,
  package TEXT NOT NULL UNIQUE,
  signers TEXT NOT NULL DEFAULT '[]',
  state TEXT NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'paused', 'held')),
  changed_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE device_packages (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  signers TEXT NOT NULL DEFAULT '[]',
  enabled INTEGER NOT NULL DEFAULT 1,
  seen_at INTEGER NOT NULL,
  PRIMARY KEY (device, package)
);

CREATE TABLE skill_renames (
  old TEXT PRIMARY KEY,
  new TEXT UNIQUE,
  package TEXT NOT NULL,
  state TEXT NOT NULL DEFAULT 'planned' CHECK (state IN ('planned', 'moved', 'done', 'duplicate'))
);

CREATE TEMP TABLE skill_pkg AS
SELECT s.slug AS slug, s.updated_at AS updated_at, COALESCE(
  NULLIF(CASE WHEN json_valid(s.meta) THEN json_extract(s.meta, '$.app') END, ''),
  (SELECT CASE WHEN count(DISTINCT x.p) = 1 THEN max(x.p) END FROM (
    SELECT substr(n.value, instr(n.value, ':') + 1) AS p
    FROM skill_functions f, json_each(CASE WHEN json_valid(f.spec) THEN f.spec ELSE '{}' END, '$.needs') n
    WHERE f.slug = s.slug AND (n.value LIKE 'apps:%' OR n.value LIKE 'appdata:%')
    UNION ALL
    SELECT substr(n.value, instr(n.value, ':') + 1)
    FROM json_each(CASE WHEN json_valid(s.meta) THEN s.meta ELSE '{}' END, '$.needs') n
    WHERE n.value LIKE 'apps:%' OR n.value LIKE 'appdata:%'
  ) x WHERE x.p <> '*')
) AS package, CAST(NULL AS TEXT) AS target
FROM skills s;

UPDATE skill_pkg SET target = rtrim(lower(replace(replace(package, '.', '-'), '_', '-')), '-')
WHERE package IS NOT NULL;

UPDATE skill_pkg SET target = NULL WHERE length(target) > 64 OR target = '';

INSERT INTO skill_renames (old, new, package, state)
SELECT p.slug, p.target, p.package, 'planned' FROM skill_pkg p
WHERE p.target IS NOT NULL AND p.slug <> p.target
  AND NOT EXISTS (SELECT 1 FROM skills k WHERE k.slug = p.target)
  AND NOT EXISTS (SELECT 1 FROM skill_pkg q WHERE q.target = p.target AND q.slug <> p.slug
    AND (q.updated_at > p.updated_at OR (q.updated_at = p.updated_at AND q.slug > p.slug)));

INSERT INTO skill_renames (old, new, package, state)
SELECT p.slug, NULL, p.package, 'duplicate' FROM skill_pkg p
WHERE p.target IS NOT NULL AND p.slug <> p.target AND p.slug NOT IN (SELECT old FROM skill_renames);

INSERT OR IGNORE INTO skill_apps (slug, package)
SELECT p.target, p.package FROM skill_pkg p
WHERE p.target IS NOT NULL AND (p.slug = p.target OR p.slug IN (SELECT old FROM skill_renames WHERE state = 'planned'));

DROP TABLE skill_pkg;

PRAGMA defer_foreign_keys = ON;

CREATE TEMP VIEW skill_moves AS SELECT old, new FROM skill_renames WHERE state = 'planned';

UPDATE skills SET slug = (SELECT new FROM skill_moves WHERE old = skills.slug) WHERE slug IN (SELECT old FROM skill_moves);
UPDATE skill_functions SET slug = (SELECT new FROM skill_moves WHERE old = skill_functions.slug) WHERE slug IN (SELECT old FROM skill_moves);
UPDATE skill_approvals SET slug = (SELECT new FROM skill_moves WHERE old = skill_approvals.slug) WHERE slug IN (SELECT old FROM skill_moves);
UPDATE skill_tests SET slug = (SELECT new FROM skill_moves WHERE old = skill_tests.slug) WHERE slug IN (SELECT old FROM skill_moves);
UPDATE skill_applies SET slug = (SELECT new FROM skill_moves WHERE old = skill_applies.slug) WHERE slug IN (SELECT old FROM skill_moves);
UPDATE skill_artifacts SET slug = (SELECT new FROM skill_moves WHERE old = skill_artifacts.slug) WHERE slug IN (SELECT old FROM skill_moves);
UPDATE runs SET skill = (SELECT new FROM skill_moves WHERE old = runs.skill) WHERE skill IN (SELECT old FROM skill_moves);
UPDATE repairs SET skill = (SELECT new FROM skill_moves WHERE old = repairs.skill) WHERE skill IN (SELECT old FROM skill_moves);
UPDATE inbox_items SET skill = (SELECT new FROM skill_moves WHERE old = inbox_items.skill) WHERE skill IN (SELECT old FROM skill_moves);
UPDATE usage SET subject = (SELECT new FROM skill_moves WHERE old = usage.subject) WHERE kind = 'skill' AND subject IN (SELECT old FROM skill_moves);

UPDATE wallet_items SET ext_owner = 'skill:' || (SELECT new FROM skill_moves WHERE 'skill:' || old = wallet_items.ext_owner) WHERE ext_owner IN (SELECT 'skill:' || old FROM skill_moves);
UPDATE widgets SET owner = 'skill:' || (SELECT new FROM skill_moves WHERE 'skill:' || old = widgets.owner) WHERE owner IN (SELECT 'skill:' || old FROM skill_moves);
UPDATE assets SET owner = 'skill:' || (SELECT new FROM skill_moves WHERE 'skill:' || old = assets.owner) WHERE owner IN (SELECT 'skill:' || old FROM skill_moves);
UPDATE agentdata_policies SET owner = 'skill:' || (SELECT new FROM skill_moves WHERE 'skill:' || old = agentdata_policies.owner) WHERE owner IN (SELECT 'skill:' || old FROM skill_moves);

UPDATE runs SET ref = (SELECT new FROM skill_moves WHERE old = substr(runs.ref, 1, instr(runs.ref, '#') - 1)) || substr(ref, instr(ref, '#'))
WHERE instr(ref, '#') > 1 AND substr(ref, 1, instr(ref, '#') - 1) IN (SELECT old FROM skill_moves);
UPDATE repairs SET ref = (SELECT new FROM skill_moves WHERE old = substr(repairs.ref, 1, instr(repairs.ref, '#') - 1)) || substr(ref, instr(ref, '#'))
WHERE instr(ref, '#') > 1 AND substr(ref, 1, instr(ref, '#') - 1) IN (SELECT old FROM skill_moves);
UPDATE tasks SET ref = (SELECT new FROM skill_moves WHERE old = substr(tasks.ref, 1, instr(tasks.ref, '#') - 1)) || substr(ref, instr(ref, '#'))
WHERE instr(ref, '#') > 1 AND substr(ref, 1, instr(ref, '#') - 1) IN (SELECT old FROM skill_moves);
UPDATE inbox_items SET ref = (SELECT new FROM skill_moves WHERE old = substr(inbox_items.ref, 1, instr(inbox_items.ref, '#') - 1)) || substr(ref, instr(ref, '#'))
WHERE instr(ref, '#') > 1 AND substr(ref, 1, instr(ref, '#') - 1) IN (SELECT old FROM skill_moves);
UPDATE wallet_items SET action_ref = (SELECT new FROM skill_moves WHERE old = substr(wallet_items.action_ref, 1, instr(wallet_items.action_ref, '#') - 1)) || substr(action_ref, instr(action_ref, '#'))
WHERE instr(action_ref, '#') > 1 AND substr(action_ref, 1, instr(action_ref, '#') - 1) IN (SELECT old FROM skill_moves);

-- +goose StatementBegin
UPDATE wallet_items SET actions = (
  WITH RECURSIVE m AS (SELECT old, new, row_number() OVER (ORDER BY old) AS n FROM skill_moves),
  r(i, txt) AS (SELECT 0, wallet_items.actions UNION ALL SELECT r.i + 1, replace(r.txt, '"' || m.old || '#', '"' || m.new || '#') FROM r JOIN m ON m.n = r.i + 1)
  SELECT txt FROM r ORDER BY i DESC LIMIT 1)
WHERE EXISTS (SELECT 1 FROM skill_moves m WHERE instr(wallet_items.actions, '"' || m.old || '#') > 0);
-- +goose StatementEnd

-- +goose StatementBegin
UPDATE widgets SET blocks = (
  WITH RECURSIVE m AS (SELECT old, new, row_number() OVER (ORDER BY old) AS n FROM skill_moves),
  r(i, txt) AS (SELECT 0, widgets.blocks UNION ALL SELECT r.i + 1, replace(r.txt, '"' || m.old || '#', '"' || m.new || '#') FROM r JOIN m ON m.n = r.i + 1)
  SELECT txt FROM r ORDER BY i DESC LIMIT 1)
WHERE EXISTS (SELECT 1 FROM skill_moves m WHERE instr(widgets.blocks, '"' || m.old || '#') > 0);
-- +goose StatementEnd

-- +goose StatementBegin
UPDATE inbox_items SET actions = (
  WITH RECURSIVE m AS (SELECT old, new, row_number() OVER (ORDER BY old) AS n FROM skill_moves),
  r(i, txt) AS (SELECT 0, inbox_items.actions UNION ALL SELECT r.i + 1, replace(r.txt, '"' || m.old || '#', '"' || m.new || '#') FROM r JOIN m ON m.n = r.i + 1)
  SELECT txt FROM r ORDER BY i DESC LIMIT 1)
WHERE EXISTS (SELECT 1 FROM skill_moves m WHERE instr(inbox_items.actions, '"' || m.old || '#') > 0);
-- +goose StatementEnd

DROP VIEW skill_moves;

-- +goose Down
DROP TABLE skill_renames;
DROP TABLE device_packages;
DROP TABLE skill_apps;
