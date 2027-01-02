// Papra makes accounts only while it lets everybody make one. So it stays closed, and a second Papra that nobody
// outside can reach makes the account and ends.
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { existsSync, lstatSync, mkdirSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { DatabaseSync } from 'node:sqlite';
import { text } from 'node:stream/consumers';
import { setTimeout as wait } from 'node:timers/promises';

const inside = 'http://127.0.0.1:1222';
const begun = '/app/app-data/first-account-begun';

function ask(question) {
  const db = new DatabaseSync('/app/app-data/db/db.sqlite', { readOnly: true, timeout: 10_000 });
  try {
    return db.prepare(question).get();
  } finally {
    db.close();
  }
}

async function until(what, ready) {
  for (let i = 0; i < 300; i++) {
    if (await ready()) return;
    await wait(200);
  }
  throw new Error(`${what} took too long`);
}

async function send(path, body, cookie = '') {
  const answer = await fetch(inside + path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Origin: process.env.APP_BASE_URL, Cookie: cookie },
    body: JSON.stringify(body),
  });
  if (!answer.ok) throw new Error(`${path} answered ${answer.status}: ${await answer.text()}`);
  return answer.headers.getSetCookie().map((c) => c.split(';')[0]).join('; ');
}

async function make(login, name, papers, password, done = () => true) {
  const papra = spawn('node', ['dist/index.js'], {
    cwd: '/app',
    stdio: ['ignore', 'ignore', 'inherit'],
    env: {
      ...process.env,
      AUTH_IS_REGISTRATION_ENABLED: 'true',
      SERVER_HOSTNAME: '127.0.0.1',
      PORT: '1222',
      PROCESS_MODE: 'web',
    },
  });
  const ended = once(papra, 'exit');
  try {
    await until('the start', async () => {
      if (papra.exitCode !== null) throw new Error('Papra did not start');
      return fetch(`${inside}/api/health`).then((answer) => answer.ok, () => false);
    });
    const cookie = await send('/api/auth/sign-up/email', { email: `${login}@example.com`, name, password });
    await send('/api/organizations', { name: papers.slice(0, 50) }, cookie);
    await until('the account', done);
  } finally {
    papra.kill();
    await ended;
  }
}

// The page opens only after the first account is whole. So what a cut left behind holds no papers, and it begins anew.
function forgetHalf() {
  if (!existsSync(begun)) return;
  rmSync('/app/app-data/db', { recursive: true, force: true });
  rmSync(begun);
}

async function makeOwner() {
  if (ask('SELECT 1 FROM users')) return;
  writeFileSync(begun, '');
  await make('owner', 'Owner', 'Papers', process.env.PAPRA_PASSWORD, isAdmin);
  rmSync(begun);
}

const isAdmin = () => ask("SELECT 1 FROM user_roles WHERE role = 'admin'");

// New papers go to the first place for papers the owner has.
function leadPapers() {
  const papers = ask(`SELECT o.id FROM organizations o
    JOIN organization_members m ON m.organization_id = o.id AND m.role = 'owner'
    WHERE o.deleted_at IS NULL AND m.user_id = (SELECT id FROM users ORDER BY created_at LIMIT 1)
    ORDER BY o.created_at LIMIT 1`);
  rmSync('/app/ingestion', { recursive: true, force: true });
  mkdirSync('/app/ingestion');
  if (papers) symlinkSync('/app/consume', `/app/ingestion/${papers.id}`);
}

// Papra ends when it has to read a picture, has no file for the language and no internet. So a file it fetched is kept.
function keepLanguages() {
  mkdirSync('/app/app-data/languages', { recursive: true });
  for (const language of (process.env.DOCUMENTS_OCR_LANGUAGES || 'eng').split(',')) {
    const file = `${language.trim()}.traineddata`;
    if (!lstatSync(`/app/${file}`, { throwIfNoEntry: false })) symlinkSync(`/app/app-data/languages/${file}`, `/app/${file}`);
  }
}

const [who, login, name] = process.argv.slice(2);
if (who === 'before') {
  forgetHalf();
} else if (who === 'owner') {
  await makeOwner();
  leadPapers();
  keepLanguages();
} else {
  await make(login, name, `Papers of ${name}`, await text(process.stdin));
}
