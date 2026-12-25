-- +goose Up
CREATE TABLE owner (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  name TEXT NOT NULL,
  password_hash TEXT,
  webauthn_id BLOB NOT NULL,
  created_at INTEGER NOT NULL,
  password_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE passkeys (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  credential TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  last_used_at INTEGER
);

CREATE TABLE sessions (
  token_hash TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  user_agent TEXT NOT NULL DEFAULT ''
);

CREATE TABLE setup_tokens (
  token_hash TEXT PRIMARY KEY,
  purpose TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  used_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE api_tokens (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  scopes TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  last_used_at INTEGER,
  revoked_at INTEGER,
  expires_at INTEGER,
  autonomous INTEGER NOT NULL DEFAULT 0,
  cards INTEGER NOT NULL DEFAULT 0,
  mode TEXT NOT NULL DEFAULT 'dev' CHECK (mode IN ('lite', 'dev')),
  chat_rights TEXT NOT NULL DEFAULT 'token' CHECK (chat_rights IN ('token', 'agent')),
  widget TEXT REFERENCES widgets (id) ON DELETE CASCADE,
  idle_seconds INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX api_tokens_widget ON api_tokens (widget) WHERE widget IS NOT NULL;

CREATE TABLE settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE audit (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  at INTEGER NOT NULL,
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  target TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX audit_at ON audit (at);
CREATE INDEX audit_target ON audit (target, at, id) WHERE target != '';

CREATE TABLE devices (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  state TEXT NOT NULL DEFAULT 'stopped',
  cpu_millis INTEGER NOT NULL DEFAULT 0,
  memory_mib INTEGER NOT NULL DEFAULT 0,
  identity TEXT NOT NULL DEFAULT '{}',
  sidecar_token TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  peer_uid INTEGER,
  maintenance TEXT NOT NULL DEFAULT '',
  off_at INTEGER NOT NULL DEFAULT 0,
  off_reminded_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE agentdata_policies (
  owner TEXT PRIMARY KEY,
  owner_writes INTEGER NOT NULL DEFAULT 1,
  owner_schema INTEGER NOT NULL DEFAULT 1,
  updated_at INTEGER NOT NULL
);

CREATE TABLE widgets (
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  title TEXT NOT NULL,
  icon TEXT NOT NULL DEFAULT '',
  accent TEXT NOT NULL DEFAULT 'primary',
  blocks TEXT NOT NULL DEFAULT '[]',
  size TEXT NOT NULL DEFAULT 's',
  tone TEXT NOT NULL DEFAULT 'plain',
  position INTEGER NOT NULL DEFAULT 0,
  hidden INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  hide_header INTEGER NOT NULL DEFAULT 0,
  flush INTEGER NOT NULL DEFAULT 0,
  mono INTEGER NOT NULL DEFAULT 0,
  face TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT '',
  rev INTEGER NOT NULL DEFAULT 0,
  sizes TEXT NOT NULL DEFAULT '',
  view_error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX widgets_owner ON widgets (owner);

CREATE TABLE skills (
  slug TEXT PRIMARY KEY,
  tree_hash TEXT NOT NULL,
  commit_hash TEXT NOT NULL,
  meta TEXT NOT NULL DEFAULT '{}',
  updated_at INTEGER NOT NULL,
  databases TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE skill_functions (
  slug TEXT NOT NULL REFERENCES skills (slug) ON DELETE CASCADE,
  name TEXT NOT NULL,
  spec TEXT NOT NULL,
  PRIMARY KEY (slug, name)
);

CREATE TABLE skill_approvals (
  slug TEXT NOT NULL,
  name TEXT NOT NULL,
  tree_hash TEXT NOT NULL,
  needs TEXT NOT NULL DEFAULT '[]',
  hosts TEXT NOT NULL DEFAULT '[]',
  approved_at INTEGER NOT NULL,
  declared TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (slug, name)
);

CREATE TABLE skill_tests (
  slug TEXT PRIMARY KEY,
  tree_hash TEXT NOT NULL,
  results TEXT NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  ran_at INTEGER NOT NULL
);

CREATE TABLE runs (
  id TEXT PRIMARY KEY,
  ref TEXT NOT NULL,
  skill TEXT NOT NULL,
  function TEXT NOT NULL,
  caller TEXT NOT NULL,
  caller_kind TEXT NOT NULL,
  task_id TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  display INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL,
  steps TEXT NOT NULL DEFAULT '[]',
  logs TEXT NOT NULL DEFAULT '[]',
  result TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  queued_at INTEGER NOT NULL,
  started_at INTEGER NOT NULL DEFAULT 0,
  finished_at INTEGER NOT NULL DEFAULT 0,
  caller_id TEXT NOT NULL DEFAULT '',
  work_id TEXT NOT NULL DEFAULT '',
  params TEXT NOT NULL DEFAULT '',
  failure TEXT NOT NULL DEFAULT '',
  resume_of TEXT NOT NULL DEFAULT '',
  profile INTEGER NOT NULL DEFAULT 0,
  continued_as TEXT NOT NULL DEFAULT '',
  for_task TEXT NOT NULL DEFAULT '',
  event TEXT NOT NULL DEFAULT '',
  app_version TEXT NOT NULL DEFAULT '',
  draft INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX runs_queued_at ON runs (queued_at);
CREATE INDEX runs_task ON runs (task_id, queued_at);
CREATE INDEX runs_skill ON runs (skill, queued_at);
CREATE INDEX runs_caller ON runs (caller_id, queued_at);
CREATE INDEX runs_ref ON runs (ref, finished_at);

CREATE TABLE tasks (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  cron TEXT NOT NULL DEFAULT '',
  event TEXT NOT NULL DEFAULT '',
  ref TEXT NOT NULL DEFAULT '',
  params TEXT NOT NULL DEFAULT '',
  prompt TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  display INTEGER NOT NULL DEFAULT 0,
  next_at INTEGER NOT NULL DEFAULT 0,
  last_at INTEGER NOT NULL DEFAULT 0,
  last_status TEXT NOT NULL DEFAULT '',
  last_run_id TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  token_id TEXT NOT NULL DEFAULT '',
  agent TEXT NOT NULL DEFAULT '',
  agent_label TEXT NOT NULL DEFAULT '',
  agent_connection TEXT NOT NULL DEFAULT '',
  profile INTEGER NOT NULL DEFAULT 0,
  hook TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT '',
  source_key TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  rest_until INTEGER NOT NULL DEFAULT 0,
  every TEXT NOT NULL DEFAULT '',
  outside TEXT NOT NULL DEFAULT ''
);
CREATE INDEX tasks_due ON tasks (enabled, next_at);
CREATE INDEX tasks_agent ON tasks (agent) WHERE agent != '';
CREATE INDEX tasks_source ON tasks (source) WHERE source != '';

CREATE TABLE usage (
  day TEXT NOT NULL,
  kind TEXT NOT NULL,
  subject TEXT NOT NULL,
  model TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '',
  requests INTEGER NOT NULL DEFAULT 0,
  failed INTEGER NOT NULL DEFAULT 0,
  input INTEGER NOT NULL DEFAULT 0,
  output INTEGER NOT NULL DEFAULT 0,
  cached INTEGER NOT NULL DEFAULT 0,
  seconds INTEGER NOT NULL DEFAULT 0,
  written INTEGER NOT NULL DEFAULT 0,
  cost INTEGER NOT NULL DEFAULT 0,
  saved INTEGER NOT NULL DEFAULT 0,
  plan_tokens INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, kind, subject, model)
);

CREATE TABLE agent_chats (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  source TEXT NOT NULL DEFAULT 'chat',
  task_id TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'idle',
  error TEXT NOT NULL DEFAULT '',
  input_tokens INTEGER NOT NULL DEFAULT 0,
  output_tokens INTEGER NOT NULL DEFAULT 0,
  bytes INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  connection TEXT NOT NULL DEFAULT '',
  observe TEXT NOT NULL DEFAULT 'brief',
  session TEXT NOT NULL DEFAULT '',
  session_connection TEXT NOT NULL DEFAULT '',
  session_seq INTEGER NOT NULL DEFAULT 0,
  token_id TEXT NOT NULL DEFAULT '',
  client TEXT NOT NULL DEFAULT '',
  event TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT ''
);
CREATE INDEX agent_chats_updated ON agent_chats (updated_at);
CREATE INDEX agent_chats_token ON agent_chats (token_id, updated_at) WHERE token_id != '';

CREATE TABLE agent_messages (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  chat_id TEXT NOT NULL REFERENCES agent_chats (id) ON DELETE CASCADE,
  role TEXT NOT NULL,
  content TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX agent_messages_chat ON agent_messages (chat_id, seq);

CREATE TABLE inbox_items (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  source TEXT NOT NULL,
  sender TEXT NOT NULL,
  sender_key TEXT NOT NULL,
  task TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  device_id TEXT NOT NULL DEFAULT '',
  ref TEXT NOT NULL DEFAULT '',
  asker TEXT NOT NULL DEFAULT '',
  grant_key TEXT NOT NULL DEFAULT '',
  nonce TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  details TEXT NOT NULL DEFAULT '',
  options TEXT NOT NULL DEFAULT '[]',
  actions TEXT NOT NULL DEFAULT '[]',
  thread TEXT NOT NULL DEFAULT '[]',
  color TEXT NOT NULL DEFAULT '',
  reply INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'open',
  answer TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL DEFAULT 0,
  read_at INTEGER NOT NULL DEFAULT 0,
  done_at INTEGER NOT NULL DEFAULT 0,
  answered_at INTEGER NOT NULL DEFAULT 0,
  chat TEXT NOT NULL DEFAULT '',
  skill TEXT NOT NULL DEFAULT '',
  task_id TEXT NOT NULL DEFAULT '',
  stale_at INTEGER NOT NULL DEFAULT 0,
  ask TEXT NOT NULL DEFAULT '',
  answered_in TEXT NOT NULL DEFAULT '',
  result TEXT NOT NULL DEFAULT ''
);
CREATE INDEX inbox_items_created ON inbox_items (created_at DESC, id DESC);
CREATE INDEX inbox_items_status ON inbox_items (status, expires_at);
CREATE INDEX inbox_items_notification ON inbox_items (device_id, ref) WHERE kind = 'notification' AND done_at = 0;
CREATE INDEX inbox_items_chat ON inbox_items (chat, created_at) WHERE chat != '';
CREATE INDEX inbox_items_unread ON inbox_items (kind, sender_key) WHERE read_at = 0 AND done_at = 0;
CREATE INDEX inbox_items_needs ON inbox_items (status, reply, answered_at) WHERE done_at = 0 AND (status = 'pending' OR (reply = 1 AND answered_at = 0));

CREATE TABLE inbox_mutes (
  sender_key TEXT PRIMARY KEY,
  sender TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE inbox_grants (
  grant_key TEXT PRIMARY KEY,
  sender TEXT NOT NULL,
  title TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE stash_entries (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  name TEXT NOT NULL,
  slug TEXT NOT NULL UNIQUE,
  username TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  sealed BLOB NOT NULL,
  ref TEXT NOT NULL DEFAULT '',
  meta TEXT NOT NULL DEFAULT '{}',
  sites TEXT NOT NULL DEFAULT '[]',
  apps TEXT NOT NULL DEFAULT '[]',
  devices TEXT NOT NULL DEFAULT '[]',
  by_kind TEXT NOT NULL,
  by_name TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  email TEXT NOT NULL DEFAULT '',
  access TEXT NOT NULL DEFAULT 'ask',
  has_password INTEGER NOT NULL DEFAULT 0,
  has_code INTEGER NOT NULL DEFAULT 0,
  passkeys INTEGER NOT NULL DEFAULT 0,
  own INTEGER NOT NULL DEFAULT 0,
  no_clients INTEGER NOT NULL DEFAULT 0,
  deleted_at INTEGER NOT NULL DEFAULT 0,
  joined_into TEXT NOT NULL DEFAULT '',
  gave TEXT NOT NULL DEFAULT ''
);
CREATE INDEX stash_entries_name ON stash_entries (name COLLATE NOCASE, id);
CREATE INDEX stash_entries_joined ON stash_entries (joined_into) WHERE joined_into != '';

CREATE TABLE stash_history (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  entry_id TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  actor_kind TEXT NOT NULL,
  actor TEXT NOT NULL DEFAULT '',
  change TEXT NOT NULL,
  summary TEXT NOT NULL,
  used TEXT NOT NULL DEFAULT '',
  app TEXT NOT NULL DEFAULT '',
  site TEXT NOT NULL DEFAULT ''
);
CREATE INDEX stash_history_entry ON stash_history (entry_id, id DESC);

CREATE TABLE wallet_items (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  parent_id TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  subtitle TEXT NOT NULL DEFAULT '',
  app TEXT NOT NULL DEFAULT '',
  color TEXT NOT NULL DEFAULT '',
  number TEXT NOT NULL DEFAULT '',
  code_format TEXT NOT NULL DEFAULT 'none',
  balance TEXT NOT NULL DEFAULT '',
  unit TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'active',
  deadline INTEGER NOT NULL DEFAULT 0,
  action TEXT NOT NULL DEFAULT '',
  action_ref TEXT NOT NULL DEFAULT '',
  stash_slug TEXT NOT NULL DEFAULT '',
  data TEXT NOT NULL DEFAULT '{}',
  by_kind TEXT NOT NULL,
  by_name TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  actions TEXT NOT NULL DEFAULT '{}',
  package TEXT NOT NULL DEFAULT '',
  source_ref TEXT NOT NULL DEFAULT '',
  secret_id TEXT NOT NULL DEFAULT '',
  ext_owner TEXT NOT NULL DEFAULT '',
  ext_key TEXT NOT NULL DEFAULT '',
  ended_at INTEGER NOT NULL DEFAULT 0,
  code_value TEXT NOT NULL DEFAULT '',
  balance_value TEXT NOT NULL DEFAULT '',
  look TEXT NOT NULL DEFAULT '',
  look_at INTEGER NOT NULL DEFAULT 0,
  profile INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX wallet_items_kind ON wallet_items (kind, created_at DESC, id DESC);
CREATE INDEX wallet_items_deadline ON wallet_items (status, deadline);
CREATE INDEX wallet_items_source ON wallet_items (source_ref, updated_at DESC, id DESC) WHERE source_ref != '';
CREATE UNIQUE INDEX wallet_items_ext ON wallet_items (ext_owner, ext_key) WHERE ext_key != '';

CREATE TABLE wallet_tx (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  item_id TEXT NOT NULL REFERENCES wallet_items (id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  kind TEXT NOT NULL DEFAULT '',
  what TEXT NOT NULL,
  amount TEXT NOT NULL DEFAULT ''
);
CREATE INDEX wallet_tx_item ON wallet_tx (item_id, at DESC, id DESC);

CREATE TABLE backups (
  id TEXT PRIMARY KEY,
  trigger TEXT NOT NULL,
  status TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  finished_at INTEGER NOT NULL DEFAULT 0,
  size INTEGER NOT NULL DEFAULT 0,
  parts TEXT NOT NULL DEFAULT '[]',
  devices TEXT NOT NULL DEFAULT '[]',
  error TEXT NOT NULL DEFAULT '',
  pinned INTEGER NOT NULL DEFAULT 0,
  device TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '',
  key_id TEXT NOT NULL DEFAULT '',
  contents TEXT NOT NULL DEFAULT '[]'
);
CREATE INDEX backups_created ON backups (created_at DESC, id DESC);

CREATE TABLE contacts (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  sort_key TEXT NOT NULL,
  search TEXT NOT NULL DEFAULT '',
  given TEXT NOT NULL DEFAULT '',
  family TEXT NOT NULL DEFAULT '',
  org TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  birthday TEXT NOT NULL DEFAULT '',
  phones TEXT NOT NULL DEFAULT '[]',
  emails TEXT NOT NULL DEFAULT '[]',
  addresses TEXT NOT NULL DEFAULT '[]',
  favorite INTEGER NOT NULL DEFAULT 0,
  uid TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT 'local',
  device TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  labels TEXT NOT NULL DEFAULT '[]',
  version INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX contacts_sort ON contacts (sort_key, id);
CREATE UNIQUE INDEX contacts_uid ON contacts (source, device, uid) WHERE uid != '';

CREATE TABLE calendar_events (
  id TEXT PRIMARY KEY,
  calendar TEXT NOT NULL,
  title TEXT NOT NULL,
  location TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  starts_at INTEGER NOT NULL,
  ends_at INTEGER NOT NULL,
  all_day INTEGER NOT NULL DEFAULT 0,
  rrule TEXT NOT NULL DEFAULT '',
  uid TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT 'local',
  device TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  device_name TEXT NOT NULL DEFAULT '',
  local_id TEXT NOT NULL DEFAULT '',
  zone TEXT NOT NULL DEFAULT '',
  phone_calendar TEXT NOT NULL DEFAULT '',
  free INTEGER NOT NULL DEFAULT 0,
  skips TEXT NOT NULL DEFAULT '',
  over_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX calendar_events_range ON calendar_events (starts_at, ends_at);
CREATE INDEX calendar_events_rrule ON calendar_events (rrule, starts_at) WHERE rrule != '';
CREATE UNIQUE INDEX calendar_events_uid ON calendar_events (source, device, uid) WHERE uid != '';

CREATE TABLE link_documents (
  kind TEXT PRIMARY KEY,
  version INTEGER NOT NULL,
  raw BLOB NOT NULL,
  fetched_at INTEGER NOT NULL
);

CREATE TABLE link_news_read (
  id TEXT PRIMARY KEY,
  read_at INTEGER NOT NULL
);

CREATE TABLE home_layout (
  widget_id TEXT PRIMARY KEY,
  position INTEGER NOT NULL,
  size TEXT NOT NULL DEFAULT '',
  tone TEXT NOT NULL DEFAULT '',
  hidden INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE endpoint (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  seed BLOB NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE device_ca (
  device TEXT PRIMARY KEY,
  cert_pem BLOB NOT NULL,
  key_pem BLOB NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE network_config (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE vpn_exits (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  config TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  country TEXT NOT NULL DEFAULT '',
  tags TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE mail_accounts (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  address TEXT NOT NULL,
  accent TEXT NOT NULL DEFAULT 'primary',
  imap TEXT NOT NULL DEFAULT '{}',
  smtp TEXT NOT NULL DEFAULT '{}',
  secret_id TEXT NOT NULL DEFAULT '',
  smtp_secret_id TEXT NOT NULL DEFAULT '',
  display_name TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 1,
  error TEXT NOT NULL DEFAULT '',
  synced_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  junk_at INTEGER NOT NULL DEFAULT 0,
  agents TEXT NOT NULL DEFAULT 'new' CHECK (agents IN ('new', 'yes', 'no'))
);

CREATE TABLE mail_messages (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL REFERENCES mail_accounts (id) ON DELETE CASCADE,
  message_id TEXT NOT NULL DEFAULT '',
  refs TEXT NOT NULL DEFAULT '[]',
  from_name TEXT NOT NULL DEFAULT '',
  from_addr TEXT NOT NULL DEFAULT '',
  reply_to TEXT NOT NULL DEFAULT '',
  to_addrs TEXT NOT NULL DEFAULT '[]',
  cc_addrs TEXT NOT NULL DEFAULT '[]',
  subject TEXT NOT NULL DEFAULT '',
  preview TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL DEFAULT '',
  attachments INTEGER NOT NULL DEFAULT 0,
  code TEXT NOT NULL DEFAULT '',
  lure INTEGER NOT NULL DEFAULT 0,
  search TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  agent_search TEXT NOT NULL DEFAULT '',
  junk INTEGER NOT NULL DEFAULT 0,
  link TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX mail_messages_dedupe ON mail_messages (account_id, message_id) WHERE message_id != '';
CREATE INDEX mail_messages_created ON mail_messages (created_at);
CREATE INDEX mail_messages_at ON mail_messages (at DESC, id DESC);
CREATE INDEX mail_messages_account ON mail_messages (account_id, at DESC, id DESC);
CREATE INDEX mail_messages_codes ON mail_messages (created_at DESC, id DESC) WHERE code != '' AND junk = 0;

CREATE TABLE tel_accounts (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  name TEXT NOT NULL,
  account TEXT NOT NULL DEFAULT '',
  secret_id TEXT NOT NULL DEFAULT '',
  public_key TEXT NOT NULL DEFAULT '',
  hook_id TEXT NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  checked_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  balance INTEGER NOT NULL DEFAULT 0,
  balance_currency TEXT NOT NULL DEFAULT '',
  month_spend INTEGER NOT NULL DEFAULT -1,
  spend_currency TEXT NOT NULL DEFAULT '',
  balance_at INTEGER NOT NULL DEFAULT 0,
  calls_at INTEGER NOT NULL DEFAULT 0,
  hook_at INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX tel_accounts_hook ON tel_accounts (hook_id);

CREATE TABLE tel_lines (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL REFERENCES tel_accounts (id) ON DELETE CASCADE,
  number TEXT NOT NULL,
  remote_id TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL,
  accent TEXT NOT NULL DEFAULT 'primary',
  caps TEXT NOT NULL DEFAULT '[]',
  enabled INTEGER NOT NULL DEFAULT 1,
  polled_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  sms INTEGER NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX tel_lines_number ON tel_lines (account_id, number);
CREATE INDEX tel_lines_lookup ON tel_lines (number);

CREATE TABLE tel_threads (
  id TEXT PRIMARY KEY,
  line_id TEXT NOT NULL REFERENCES tel_lines (id) ON DELETE CASCADE,
  peer TEXT NOT NULL,
  last_text TEXT NOT NULL DEFAULT '',
  last_dir TEXT NOT NULL DEFAULT 'in',
  last_at INTEGER NOT NULL,
  unread INTEGER NOT NULL DEFAULT 0,
  has_code INTEGER NOT NULL DEFAULT 0,
  lure INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX tel_threads_peer ON tel_threads (line_id, peer);
CREATE INDEX tel_threads_recent ON tel_threads (last_at DESC, id DESC);
CREATE INDEX tel_threads_unread ON tel_threads (unread) WHERE unread > 0;

CREATE TABLE tel_messages (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  id TEXT NOT NULL UNIQUE,
  thread_id TEXT NOT NULL REFERENCES tel_threads (id) ON DELETE CASCADE,
  direction TEXT NOT NULL,
  text TEXT NOT NULL,
  code TEXT NOT NULL DEFAULT '',
  lure INTEGER NOT NULL DEFAULT 0,
  remote_id TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL,
  at INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  status TEXT NOT NULL DEFAULT '',
  blocked_reason TEXT NOT NULL DEFAULT '',
  folded TEXT NOT NULL DEFAULT ''
);
CREATE INDEX tel_messages_thread ON tel_messages (thread_id, at, seq);
CREATE UNIQUE INDEX tel_messages_remote ON tel_messages (thread_id, remote_id) WHERE remote_id != '';
CREATE INDEX tel_messages_blocked ON tel_messages (seq) WHERE blocked_reason != '';

CREATE TABLE tel_calls (
  id TEXT PRIMARY KEY,
  line_id TEXT NOT NULL REFERENCES tel_lines (id) ON DELETE CASCADE,
  peer TEXT NOT NULL,
  direction TEXT NOT NULL,
  status TEXT NOT NULL,
  duration INTEGER NOT NULL DEFAULT 0,
  remote_id TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  source TEXT NOT NULL DEFAULT 'provider',
  handled_by TEXT NOT NULL DEFAULT '',
  blocked_reason TEXT NOT NULL DEFAULT '',
  media TEXT NOT NULL DEFAULT '',
  media_seconds INTEGER NOT NULL DEFAULT 0,
  media_bytes INTEGER NOT NULL DEFAULT 0,
  peaks TEXT NOT NULL DEFAULT '',
  heard INTEGER NOT NULL DEFAULT 0,
  reason TEXT NOT NULL DEFAULT '',
  wait TEXT NOT NULL DEFAULT '',
  wait_answered INTEGER NOT NULL DEFAULT 0,
  notice TEXT NOT NULL DEFAULT '',
  start_missed INTEGER NOT NULL DEFAULT 0,
  media_sides INTEGER NOT NULL DEFAULT 1,
  seen INTEGER NOT NULL DEFAULT 0,
  task TEXT NOT NULL DEFAULT '',
  task_title TEXT NOT NULL DEFAULT '',
  side_peaks TEXT NOT NULL DEFAULT ''
);
CREATE INDEX tel_calls_recent ON tel_calls (at DESC, id DESC);
CREATE UNIQUE INDEX tel_calls_remote ON tel_calls (line_id, remote_id) WHERE remote_id != '';
CREATE INDEX tel_calls_media ON tel_calls (at) WHERE media != '';
CREATE INDEX tel_calls_peer ON tel_calls (peer, at DESC);
CREATE INDEX tel_calls_conversation ON tel_calls (line_id, peer, at, id, blocked_reason);
CREATE INDEX tel_calls_unseen ON tel_calls (line_id, peer) WHERE seen = 0 AND direction = 'in' AND status IN ('missed', 'voicemail') AND wait = '';

CREATE TABLE tel_blocked (
  number TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL
);

CREATE TABLE mail_folders (
  account_id TEXT NOT NULL REFERENCES mail_accounts (id) ON DELETE CASCADE,
  folder TEXT NOT NULL,
  uid_validity INTEGER NOT NULL DEFAULT 0,
  last_uid INTEGER NOT NULL DEFAULT 0,
  missing INTEGER NOT NULL DEFAULT 0,
  junk INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (account_id, folder)
);

CREATE TABLE mail_outbox (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL REFERENCES mail_accounts (id) ON DELETE CASCADE,
  draft TEXT NOT NULL,
  token_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  approval TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX mail_outbox_created ON mail_outbox (created_at);

CREATE TABLE codes (
  id TEXT PRIMARY KEY,
  code TEXT NOT NULL,
  source TEXT NOT NULL,
  ref TEXT NOT NULL,
  sender TEXT NOT NULL DEFAULT '',
  app TEXT NOT NULL DEFAULT '',
  device_id TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX codes_ref ON codes (source, ref);
CREATE INDEX codes_expires ON codes (expires_at);

CREATE TABLE tel_unlinked (
  account_id TEXT NOT NULL REFERENCES tel_accounts (id) ON DELETE CASCADE,
  number TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (account_id, number)
);

CREATE TABLE tel_pending (
  id TEXT PRIMARY KEY,
  line_id TEXT NOT NULL REFERENCES tel_lines (id) ON DELETE CASCADE,
  peer TEXT NOT NULL,
  text TEXT NOT NULL,
  token_id TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);

CREATE TABLE tel_spend (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL,
  line_id TEXT NOT NULL,
  at INTEGER NOT NULL,
  cost INTEGER NOT NULL DEFAULT 0,
  currency TEXT NOT NULL DEFAULT '',
  estimated INTEGER NOT NULL DEFAULT 1,
  remote_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX tel_spend_at ON tel_spend (at);
CREATE INDEX tel_spend_account ON tel_spend (account_id, at);

CREATE TABLE contact_sync (
  device TEXT NOT NULL,
  contact_id TEXT NOT NULL,
  local_id TEXT NOT NULL DEFAULT '',
  version INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (device, contact_id)
);
CREATE INDEX contact_sync_local ON contact_sync (device, local_id) WHERE local_id != '';
CREATE INDEX contact_sync_contact ON contact_sync (contact_id);

CREATE TABLE contact_sync_devices (
  device TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 1,
  listed INTEGER NOT NULL DEFAULT 0,
  dirty_at INTEGER NOT NULL DEFAULT 0,
  synced_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT ''
);

CREATE TABLE contact_audit (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  at INTEGER NOT NULL,
  actor_kind TEXT NOT NULL,
  actor_id TEXT NOT NULL DEFAULT '',
  action TEXT NOT NULL,
  target TEXT NOT NULL DEFAULT '',
  count INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE link_exports (
  recipient TEXT PRIMARY KEY,
  seed BLOB NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE link_identity (
  slot INTEGER PRIMARY KEY CHECK (slot = 1),
  secret_id TEXT NOT NULL,
  pop_id TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE device_net (
  device TEXT PRIMARY KEY,
  token TEXT NOT NULL,
  generation INTEGER NOT NULL DEFAULT 0,
  applied INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  warnings TEXT NOT NULL DEFAULT '[]',
  applied_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE app_exits (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  exit TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device, package)
);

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

CREATE TABLE blocklists (
  id TEXT PRIMARY KEY,
  sha256 TEXT NOT NULL DEFAULT '',
  domains INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT ''
);

CREATE TABLE recovery_codes (
  code_hash TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL
);

CREATE TABLE device_prefs (
  device_id TEXT PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
  keyboard_mode TEXT NOT NULL DEFAULT 'device',
  camera TEXT NOT NULL DEFAULT 'back',
  camera_mode TEXT NOT NULL DEFAULT 'test-card',
  updated_at INTEGER NOT NULL,
  grant_permissions TEXT NOT NULL DEFAULT 'default'
);

CREATE TABLE inbox_device_mutes (
  device_id TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL
);

CREATE TABLE app_policies (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  open_rule TEXT NOT NULL DEFAULT '' CHECK (open_rule IN ('', 'allow', 'ask', 'never')),
  send_rule TEXT NOT NULL DEFAULT '' CHECK (send_rule IN ('', 'allow', 'ask', 'never')),
  pay_rule TEXT NOT NULL DEFAULT '' CHECK (pay_rule IN ('', 'allow', 'ask', 'never')),
  delete_rule TEXT NOT NULL DEFAULT '' CHECK (delete_rule IN ('', 'allow', 'ask', 'never')),
  PRIMARY KEY (device, package)
);

CREATE TABLE app_update_sources (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  url TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL,
  checked_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT ''
);

CREATE TABLE agent_connections (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  provider TEXT NOT NULL,
  model TEXT NOT NULL,
  base_url TEXT NOT NULL DEFAULT '',
  secret_id TEXT NOT NULL DEFAULT '',
  is_default INTEGER NOT NULL DEFAULT 0,
  tested_at INTEGER NOT NULL DEFAULT 0,
  test_ok INTEGER NOT NULL DEFAULT 0,
  test_error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  kind TEXT NOT NULL DEFAULT 'model'
);

CREATE TABLE webhooks (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  host TEXT NOT NULL,
  events TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  secret_id TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE webhook_deliveries (
  id TEXT PRIMARY KEY,
  webhook_id TEXT NOT NULL REFERENCES webhooks (id) ON DELETE CASCADE,
  event TEXT NOT NULL,
  body TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending',
  attempts INTEGER NOT NULL DEFAULT 0,
  next_at INTEGER NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX webhook_deliveries_due ON webhook_deliveries (status, next_at);
CREATE INDEX webhook_deliveries_hook ON webhook_deliveries (webhook_id, created_at);

CREATE TABLE skill_artifacts (
  slug TEXT NOT NULL REFERENCES skills (slug) ON DELETE CASCADE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  content BLOB NOT NULL,
  size_bytes INTEGER NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  saved_at INTEGER NOT NULL,
  seq INTEGER NOT NULL,
  caller_id TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (slug, name)
);

CREATE TABLE skill_remote (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  url TEXT NOT NULL,
  branch TEXT NOT NULL,
  secret_id TEXT NOT NULL,
  public_key TEXT NOT NULL,
  host_key TEXT NOT NULL DEFAULT '',
  last_pushed TEXT NOT NULL DEFAULT '',
  last_pushed_at INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL
);

CREATE TABLE call_trunks (
  account_id TEXT PRIMARY KEY REFERENCES tel_accounts (id) ON DELETE CASCADE,
  line_id TEXT REFERENCES tel_lines (id) ON DELETE SET NULL,
  host TEXT NOT NULL,
  port INTEGER NOT NULL DEFAULT 0,
  transport TEXT NOT NULL DEFAULT 'udp',
  domain TEXT NOT NULL DEFAULT '',
  username TEXT NOT NULL,
  auth_user TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  srtp INTEGER NOT NULL DEFAULT 0,
  certificate TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX call_trunks_line ON call_trunks (line_id) WHERE line_id IS NOT NULL;

CREATE TABLE call_routes (
  line_id TEXT PRIMARY KEY REFERENCES tel_lines (id) ON DELETE CASCADE,
  voicemail INTEGER NOT NULL DEFAULT 1,
  updated_at INTEGER NOT NULL
);

CREATE TABLE trace_records (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  work TEXT NOT NULL,
  at INTEGER NOT NULL,
  kind TEXT NOT NULL,
  data TEXT NOT NULL,
  blob TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX trace_records_work ON trace_records (work, id);
CREATE INDEX trace_records_at ON trace_records (at);

CREATE TABLE signals (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  channel TEXT NOT NULL,
  ref TEXT NOT NULL,
  at INTEGER NOT NULL,
  sender TEXT NOT NULL,
  recipient TEXT NOT NULL,
  mailbox TEXT NOT NULL DEFAULT '',
  line TEXT NOT NULL DEFAULT '',
  app TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  code TEXT NOT NULL DEFAULT '',
  link_url TEXT NOT NULL DEFAULT '',
  link_host TEXT NOT NULL DEFAULT '',
  link_kind TEXT NOT NULL DEFAULT '',
  excerpt TEXT NOT NULL DEFAULT '',
  lure INTEGER NOT NULL DEFAULT 0,
  addresses TEXT NOT NULL DEFAULT '[]',
  hosts TEXT NOT NULL DEFAULT '[]',
  work TEXT NOT NULL DEFAULT '',
  score REAL NOT NULL DEFAULT 0,
  why TEXT NOT NULL DEFAULT '[]',
  consumed_by TEXT NOT NULL DEFAULT '',
  consumed_at INTEGER NOT NULL DEFAULT 0,
  chat TEXT NOT NULL DEFAULT '',
  link_risk TEXT NOT NULL DEFAULT '',
  opened_at INTEGER NOT NULL DEFAULT 0,
  strayed TEXT NOT NULL DEFAULT '',
  ask TEXT NOT NULL DEFAULT '',
  UNIQUE (channel, ref)
);
CREATE INDEX signals_at ON signals (at);
CREATE INDEX signals_work ON signals (work, at);

CREATE TABLE skill_applies (
  id TEXT PRIMARY KEY,
  slug TEXT NOT NULL,
  actor TEXT NOT NULL,
  caller TEXT NOT NULL,
  kind TEXT NOT NULL,
  status TEXT NOT NULL,
  from_tree TEXT NOT NULL DEFAULT '',
  to_tree TEXT NOT NULL,
  approvals TEXT NOT NULL DEFAULT '[]',
  reasons TEXT NOT NULL DEFAULT '[]',
  note TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  resolved_at INTEGER NOT NULL DEFAULT 0,
  changes TEXT NOT NULL DEFAULT ''
);
CREATE INDEX skill_applies_slug ON skill_applies (slug, created_at);

CREATE TABLE repairs (
  id TEXT PRIMARY KEY,
  skill TEXT NOT NULL,
  ref TEXT NOT NULL,
  signature TEXT NOT NULL,
  tree TEXT NOT NULL,
  run TEXT NOT NULL,
  status TEXT NOT NULL,
  chat TEXT NOT NULL DEFAULT '',
  fixed_tree TEXT NOT NULL DEFAULT '',
  resumed TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  finished_at INTEGER NOT NULL DEFAULT 0,
  verdict TEXT NOT NULL DEFAULT '',
  watch INTEGER NOT NULL DEFAULT 0,
  regressed_at INTEGER NOT NULL DEFAULT 0,
  settled INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX repairs_skill ON repairs (skill, created_at);
CREATE INDEX repairs_ref ON repairs (ref, created_at);

CREATE TABLE assets (
  id TEXT PRIMARY KEY,
  mime TEXT NOT NULL,
  size INTEGER NOT NULL,
  width INTEGER NOT NULL,
  height INTEGER NOT NULL,
  owner TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  last_used INTEGER NOT NULL
);
CREATE INDEX assets_owner ON assets (owner);
CREATE INDEX assets_last_used ON assets (last_used);

CREATE TABLE app_permission_choices (
  device_id TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  package TEXT NOT NULL,
  grp TEXT NOT NULL,
  level TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (device_id, package, grp)
);

CREATE TABLE app_access_choices (
  device_id TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  package TEXT NOT NULL,
  name TEXT NOT NULL,
  value TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (device_id, package, name)
);

CREATE TABLE notification_seen (
  device_id TEXT NOT NULL,
  key TEXT NOT NULL,
  hash BLOB NOT NULL,
  seen_at INTEGER NOT NULL,
  PRIMARY KEY (device_id, key)
);
CREATE INDEX notification_seen_at ON notification_seen (seen_at);

CREATE TABLE traffic_policies (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  mode TEXT NOT NULL CHECK (mode IN ('never', 'task', 'always')),
  consent INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device, package)
);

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
  version_code INTEGER NOT NULL DEFAULT 0,
  version_name TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (device, package)
);

CREATE TABLE skill_renames (
  old TEXT PRIMARY KEY,
  new TEXT UNIQUE,
  package TEXT NOT NULL,
  state TEXT NOT NULL DEFAULT 'planned' CHECK (state IN ('planned', 'moved', 'done', 'duplicate'))
);

CREATE TABLE signin_requests (
  id TEXT PRIMARY KEY,
  caller TEXT NOT NULL,
  who TEXT NOT NULL DEFAULT '',
  chat TEXT NOT NULL DEFAULT '',
  run TEXT NOT NULL DEFAULT '',
  app TEXT NOT NULL DEFAULT '',
  site TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '',
  signers TEXT NOT NULL DEFAULT '[]',
  reason TEXT NOT NULL DEFAULT '',
  fields TEXT NOT NULL,
  asked TEXT NOT NULL DEFAULT '[]',
  sources TEXT NOT NULL DEFAULT '{}',
  reference TEXT NOT NULL DEFAULT '',
  reader TEXT NOT NULL DEFAULT '',
  unattended INTEGER NOT NULL DEFAULT 0,
  changed INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL CHECK (status IN ('pending', 'answered', 'denied', 'expired')),
  public_key BLOB NOT NULL DEFAULT x'',
  sealed_key BLOB NOT NULL DEFAULT x'',
  nonce TEXT NOT NULL DEFAULT '',
  item TEXT NOT NULL DEFAULT '',
  told INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  closed_at INTEGER NOT NULL DEFAULT 0,
  slot TEXT NOT NULL DEFAULT '',
  by_owner INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX signin_requests_caller ON signin_requests (caller, status, created_at);
CREATE INDEX signin_requests_run ON signin_requests (run) WHERE run != '';
CREATE INDEX signin_requests_closed ON signin_requests (status, closed_at);

CREATE TABLE signin_pins (
  entry_id TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  package TEXT NOT NULL,
  signers TEXT NOT NULL,
  PRIMARY KEY (entry_id, package)
);

CREATE TABLE owner_asks (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK (kind IN ('question', 'confirm', 'pay')),
  caller TEXT NOT NULL,
  who TEXT NOT NULL DEFAULT '',
  chat TEXT NOT NULL DEFAULT '',
  run TEXT NOT NULL DEFAULT '',
  step INTEGER NOT NULL DEFAULT 0,
  bind TEXT NOT NULL,
  title TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  fields TEXT NOT NULL DEFAULT '[]',
  amount INTEGER NOT NULL DEFAULT 0,
  known INTEGER NOT NULL DEFAULT 0,
  currency TEXT NOT NULL DEFAULT '',
  recipient TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK (status IN ('pending', 'allowed', 'answered', 'denied', 'expired')),
  auto INTEGER NOT NULL DEFAULT 0,
  used INTEGER NOT NULL DEFAULT 0,
  answer TEXT NOT NULL DEFAULT '',
  unattended INTEGER NOT NULL DEFAULT 0,
  item TEXT NOT NULL DEFAULT '',
  told INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  closed_at INTEGER NOT NULL DEFAULT 0,
  send_limit TEXT NOT NULL DEFAULT '',
  app TEXT NOT NULL DEFAULT '',
  list TEXT NOT NULL DEFAULT '',
  follows TEXT NOT NULL DEFAULT ''
);
CREATE INDEX owner_asks_caller ON owner_asks (caller, status, created_at);
CREATE INDEX owner_asks_run ON owner_asks (run) WHERE run != '';
CREATE INDEX owner_asks_chat ON owner_asks (chat) WHERE chat != '';
CREATE INDEX owner_asks_closed ON owner_asks (status, closed_at);
CREATE INDEX owner_asks_app ON owner_asks (app, expires_at) WHERE app != '' AND status = 'pending';

CREATE TABLE widget_taps (
  id TEXT PRIMARY KEY,
  widget_id TEXT NOT NULL,
  key TEXT NOT NULL,
  sum TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('done', 'answered', 'started', 'waiting', 'denied', 'failed', 'lost')),
  ref TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  item TEXT NOT NULL DEFAULT '',
  params TEXT NOT NULL DEFAULT '',
  tree TEXT NOT NULL DEFAULT '',
  change TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  UNIQUE (widget_id, key)
);
CREATE INDEX widget_taps_at ON widget_taps (at);
CREATE INDEX widget_taps_run ON widget_taps (run_id) WHERE run_id != '';
CREATE INDEX widget_taps_open ON widget_taps (status) WHERE status IN ('started', 'waiting');

CREATE TABLE model_roles (
  role TEXT PRIMARY KEY,
  connection TEXT NOT NULL REFERENCES agent_connections(id) ON DELETE CASCADE,
  model TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL
);

CREATE TABLE call_transcripts (
  call_id TEXT PRIMARY KEY REFERENCES tel_calls (id) ON DELETE CASCADE,
  state TEXT NOT NULL,
  problem TEXT NOT NULL DEFAULT '',
  tries INTEGER NOT NULL DEFAULT 0,
  next_at INTEGER NOT NULL DEFAULT 0,
  planned INTEGER NOT NULL DEFAULT 0,
  told INTEGER NOT NULL DEFAULT 0,
  text TEXT NOT NULL DEFAULT '',
  folded TEXT NOT NULL DEFAULT '',
  asked_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX call_transcripts_waiting ON call_transcripts (next_at, asked_at) WHERE state = 'waiting';
CREATE INDEX call_transcripts_untold ON call_transcripts (asked_at) WHERE state = 'done' AND told = 0;

CREATE TABLE call_transcript_parts (
  call_id TEXT NOT NULL REFERENCES call_transcripts (call_id) ON DELETE CASCADE,
  idx INTEGER NOT NULL,
  side TEXT NOT NULL,
  from_ms INTEGER NOT NULL,
  to_ms INTEGER NOT NULL,
  state TEXT NOT NULL DEFAULT '',
  text TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (call_id, idx)
);

CREATE TABLE agent_sends (
  id TEXT PRIMARY KEY,
  channel TEXT NOT NULL CHECK (channel IN ('sms', 'mail')),
  n INTEGER NOT NULL CHECK (n > 0),
  task TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  back_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX agent_sends_at ON agent_sends (channel, at);
CREATE INDEX agent_sends_task ON agent_sends (task, channel, at) WHERE task != '';

CREATE TABLE task_send_limits (
  task TEXT PRIMARY KEY,
  limits TEXT NOT NULL,
  gone_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE stash_slots (
  key TEXT NOT NULL,
  profile INTEGER NOT NULL DEFAULT 0,
  kind TEXT NOT NULL CHECK (kind IN ('account', 'secret', 'card')),
  title TEXT NOT NULL,
  fields TEXT NOT NULL DEFAULT '[]',
  apps TEXT NOT NULL DEFAULT '[]',
  sites TEXT NOT NULL DEFAULT '[]',
  skills TEXT NOT NULL DEFAULT '[]',
  entry_id TEXT REFERENCES stash_entries (id) ON DELETE SET NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (key, profile)
);

CREATE TABLE task_events (
  task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
  event_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('queued', 'started', 'dropped')),
  payload TEXT NOT NULL DEFAULT '',
  chain INTEGER NOT NULL DEFAULT 0,
  at INTEGER NOT NULL,
  started_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (task_id, event_id)
);
CREATE INDEX task_events_state ON task_events (state, at);
CREATE INDEX task_events_started ON task_events (started_at) WHERE started_at > 0;

CREATE TABLE task_snapshots (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  owner TEXT NOT NULL,
  run_id TEXT NOT NULL DEFAULT '',
  data TEXT NOT NULL,
  at INTEGER NOT NULL
);
CREATE INDEX task_snapshots_owner ON task_snapshots (owner, id);

CREATE TABLE page_taps (
  id TEXT PRIMARY KEY,
  skill TEXT NOT NULL,
  page TEXT NOT NULL,
  key TEXT NOT NULL,
  action TEXT NOT NULL,
  sum TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('done', 'started', 'waiting', 'denied', 'failed', 'lost', 'asked')),
  ref TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  item TEXT NOT NULL DEFAULT '',
  chat TEXT NOT NULL DEFAULT '',
  params TEXT NOT NULL DEFAULT '',
  tree TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  query TEXT NOT NULL DEFAULT '',
  UNIQUE (skill, page, key)
);
CREATE INDEX page_taps_at ON page_taps (at);
CREATE INDEX page_taps_run ON page_taps (run_id) WHERE run_id != '';
CREATE INDEX page_taps_open ON page_taps (status) WHERE status IN ('started', 'waiting');

CREATE TABLE weather_cache (
  place TEXT PRIMARY KEY,
  body TEXT NOT NULL,
  modified TEXT NOT NULL DEFAULT '',
  fetched_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);

CREATE TABLE git_keys (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  fingerprint TEXT NOT NULL UNIQUE,
  public_key TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE git_host (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  secret_id TEXT NOT NULL,
  public_key TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE app_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  at INTEGER NOT NULL,
  until INTEGER NOT NULL,
  app TEXT NOT NULL,
  action TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('owner', 'agent', 'skill', 'client', 'popcan')),
  actor TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '',
  work TEXT NOT NULL DEFAULT '',
  task TEXT NOT NULL DEFAULT '',
  chat TEXT NOT NULL DEFAULT '',
  run TEXT NOT NULL DEFAULT '',
  code TEXT NOT NULL DEFAULT '',
  started_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX app_events_app ON app_events (app, at, id);
CREATE INDEX app_events_at ON app_events (at);
CREATE INDEX app_events_used ON app_events (app, until) WHERE action = 'used';

CREATE TABLE app_jobs (
  id TEXT PRIMARY KEY,
  app TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('install', 'update', 'file')),
  source TEXT NOT NULL DEFAULT '',
  ref TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  upload TEXT NOT NULL DEFAULT '',
  version_code INTEGER NOT NULL DEFAULT 0,
  version_name TEXT NOT NULL DEFAULT '',
  sha256 TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  signers TEXT NOT NULL DEFAULT '[]',
  permissions TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL CHECK (status IN ('queued', 'waiting', 'downloading', 'installing', 'done', 'failed', 'cancelled')),
  reason TEXT NOT NULL DEFAULT '',
  begun TEXT NOT NULL DEFAULT '' CHECK (begun IN ('', 'new', 'over')),
  auto INTEGER NOT NULL DEFAULT 0,
  kind_by TEXT NOT NULL DEFAULT 'owner',
  actor TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  finished_at INTEGER NOT NULL DEFAULT 0,
  users TEXT NOT NULL DEFAULT '[]',
  held INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX app_jobs_one ON app_jobs (app) WHERE finished_at = 0;
CREATE INDEX app_jobs_created ON app_jobs (created_at, id);

CREATE TABLE app_faces (
  app TEXT PRIMARY KEY,
  package TEXT NOT NULL,
  user INTEGER NOT NULL DEFAULT 0,
  label TEXT NOT NULL DEFAULT '',
  version_code INTEGER NOT NULL DEFAULT 0,
  version_name TEXT NOT NULL DEFAULT '',
  signers TEXT NOT NULL DEFAULT '[]',
  installer TEXT NOT NULL DEFAULT '',
  system INTEGER NOT NULL DEFAULT 0,
  enabled INTEGER NOT NULL DEFAULT 1,
  installed_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0,
  colour TEXT NOT NULL DEFAULT '',
  colour_code INTEGER NOT NULL DEFAULT -1
);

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

CREATE TABLE app_held (
  app TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL
);

CREATE TABLE play_updates (
  package TEXT PRIMARY KEY,
  installed_code INTEGER NOT NULL,
  version_code INTEGER NOT NULL,
  version_name TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  signers TEXT NOT NULL DEFAULT '[]',
  whats_new TEXT NOT NULL DEFAULT '',
  told INTEGER NOT NULL DEFAULT 0,
  found_at INTEGER NOT NULL
);

CREATE TABLE play_checks (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  checked_at INTEGER NOT NULL DEFAULT 0,
  next_at INTEGER NOT NULL DEFAULT 0,
  fails INTEGER NOT NULL DEFAULT 0,
  reason TEXT NOT NULL DEFAULT '',
  apps INTEGER NOT NULL DEFAULT 0
);
INSERT INTO play_checks (id) VALUES (1);

CREATE TABLE stash_app_certs (
  entry_id TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  target TEXT NOT NULL,
  cert TEXT NOT NULL,
  PRIMARY KEY (entry_id, target)
);

CREATE TABLE a11y_fixes (
  id TEXT PRIMARY KEY,
  package TEXT NOT NULL,
  kind TEXT NOT NULL,
  target TEXT NOT NULL,
  value TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX a11y_fixes_package ON a11y_fixes (package, created_at);

CREATE TABLE a11y_guesses (
  package TEXT NOT NULL,
  version INTEGER NOT NULL,
  target TEXT NOT NULL,
  label TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (package, version, target)
);
CREATE INDEX a11y_guesses_age ON a11y_guesses (created_at);

CREATE TABLE voice_phrases (
  id TEXT PRIMARY KEY,
  said TEXT NOT NULL,
  means TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE help_links (
  id TEXT PRIMARY KEY,
  mode TEXT NOT NULL,
  display INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  opened_at INTEGER NOT NULL DEFAULT 0,
  token_hash BLOB NOT NULL,
  helper_hash BLOB NOT NULL,
  state TEXT NOT NULL,
  ended TEXT NOT NULL DEFAULT '',
  inputs INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX help_links_created ON help_links (created_at);

CREATE TABLE caption_usage (
  day TEXT PRIMARY KEY,
  seconds REAL NOT NULL DEFAULT 0
);

CREATE TABLE mcp_servers (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  url TEXT NOT NULL,
  auth TEXT NOT NULL,
  secret_id TEXT NOT NULL DEFAULT '',
  private INTEGER NOT NULL DEFAULT 0,
  reach TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  checked_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE mcp_server_tools (
  server_id TEXT NOT NULL REFERENCES mcp_servers (id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  description TEXT NOT NULL,
  schema TEXT NOT NULL,
  hash TEXT NOT NULL,
  approved_hash TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 0,
  mutates INTEGER NOT NULL DEFAULT 1,
  ask INTEGER NOT NULL DEFAULT 1,
  title TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (server_id, name)
);

CREATE TABLE schedule_seed (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  seed TEXT NOT NULL
);
INSERT INTO schedule_seed (id, seed) VALUES (1, lower(hex(randomblob(16))));

CREATE TABLE repair_retries (
  task_id TEXT PRIMARY KEY,
  skill TEXT NOT NULL,
  ref TEXT NOT NULL,
  run TEXT NOT NULL,
  host TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL,
  first_at INTEGER NOT NULL,
  next_at INTEGER NOT NULL
);

CREATE TABLE rendered_views (
  skill TEXT NOT NULL,
  name TEXT NOT NULL,
  size TEXT NOT NULL DEFAULT '' CHECK (size IN ('', 's', 'm', 'l', 'w') OR kind = 'page' AND length(size) <= 1024),
  kind TEXT NOT NULL CHECK (kind IN ('widget', 'wallet', 'page')),
  item TEXT NOT NULL DEFAULT '',
  tree TEXT NOT NULL DEFAULT '',
  tables TEXT NOT NULL DEFAULT '',
  data_version TEXT NOT NULL DEFAULT '',
  code_version TEXT NOT NULL DEFAULT '',
  signals TEXT NOT NULL DEFAULT '',
  rendered_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  error_at INTEGER NOT NULL DEFAULT 0,
  tried TEXT NOT NULL DEFAULT '',
  seen_at INTEGER NOT NULL DEFAULT 0,
  state TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (skill, name, size)
);
CREATE INDEX rendered_views_item ON rendered_views (item) WHERE item != '';

CREATE TABLE module_sources (
  skill TEXT NOT NULL,
  source TEXT NOT NULL,
  data TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL DEFAULT 0,
  tree TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  class TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL DEFAULT 0,
  tried_at INTEGER NOT NULL DEFAULT 0,
  next_at INTEGER NOT NULL DEFAULT 0,
  ran_with TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (skill, source)
);

CREATE TABLE npm_locks (
  pins TEXT PRIMARY KEY,
  lock TEXT NOT NULL,
  bundle TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  used_at INTEGER NOT NULL
);

CREATE TABLE mcp_server_oauth (
  server_id TEXT PRIMARY KEY REFERENCES mcp_servers (id) ON DELETE CASCADE,
  state TEXT NOT NULL,
  client_kind TEXT NOT NULL DEFAULT '',
  client_id TEXT NOT NULL DEFAULT '',
  client_method TEXT NOT NULL DEFAULT '',
  client_issuer TEXT NOT NULL DEFAULT '',
  client_redirect TEXT NOT NULL DEFAULT '',
  client_expires INTEGER NOT NULL DEFAULT 0,
  issuer TEXT NOT NULL DEFAULT '',
  token_url TEXT NOT NULL DEFAULT '',
  revoke_url TEXT NOT NULL DEFAULT '',
  resource TEXT NOT NULL DEFAULT '',
  scope TEXT NOT NULL DEFAULT '',
  wanted TEXT NOT NULL DEFAULT '',
  expires_at INTEGER NOT NULL DEFAULT 0,
  left_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE call_dials (
  key TEXT PRIMARY KEY,
  at INTEGER NOT NULL
);

CREATE TABLE mcp_services (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 1,
  tools TEXT NOT NULL,
  per_minute INTEGER NOT NULL,
  per_day INTEGER NOT NULL,
  sends_per_day INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  module TEXT NOT NULL DEFAULT '',
  checked_at INTEGER NOT NULL DEFAULT 0,
  check_run TEXT NOT NULL DEFAULT '',
  check_error TEXT NOT NULL DEFAULT '',
  check_next INTEGER NOT NULL DEFAULT 0,
  check_class TEXT NOT NULL DEFAULT ''
);

CREATE TABLE mcp_service_keys (
  id TEXT PRIMARY KEY,
  service TEXT NOT NULL REFERENCES mcp_services (id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  key_hash TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL DEFAULT 0,
  last_used_at INTEGER NOT NULL DEFAULT 0,
  warned INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX mcp_service_keys_service ON mcp_service_keys (service);

CREATE TABLE list_calls (
  list TEXT NOT NULL,
  day INTEGER NOT NULL,
  calls INTEGER NOT NULL,
  PRIMARY KEY (list, day)
) WITHOUT ROWID;

CREATE TABLE public_pages (
  name TEXT PRIMARY KEY,
  version TEXT NOT NULL,
  title TEXT NOT NULL,
  description TEXT NOT NULL,
  functions TEXT NOT NULL,
  bookings TEXT NOT NULL,
  shared TEXT NOT NULL,
  browser TEXT NOT NULL,
  server TEXT NOT NULL,
  built_at INTEGER NOT NULL,
  hosts TEXT NOT NULL DEFAULT '[]',
  secret_fields INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE call_notice_choices (
  id INTEGER PRIMARY KEY,
  scope TEXT NOT NULL CHECK (scope IN ('on', 'waits', 'off')),
  version INTEGER NOT NULL,
  at INTEGER NOT NULL
);

CREATE TABLE call_notice_phrase (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  sound BLOB NOT NULL,
  at INTEGER NOT NULL
);

CREATE TABLE published_pages (
  name TEXT PRIMARY KEY REFERENCES public_pages (name) ON DELETE CASCADE,
  version TEXT NOT NULL,
  title TEXT NOT NULL,
  description TEXT NOT NULL,
  script BLOB NOT NULL,
  published_at INTEGER NOT NULL,
  server TEXT NOT NULL DEFAULT '',
  functions TEXT NOT NULL DEFAULT '[]',
  hosts TEXT NOT NULL DEFAULT '[]',
  bookings TEXT NOT NULL DEFAULT '{}',
  ask INTEGER NOT NULL DEFAULT 0,
  asked TEXT NOT NULL DEFAULT '' CHECK (asked IN ('', 'update', 'rights')),
  asked_item TEXT NOT NULL DEFAULT ''
);

CREATE TABLE page_links (
  id TEXT PRIMARY KEY,
  page TEXT NOT NULL REFERENCES published_pages (name) ON DELETE CASCADE,
  path TEXT NOT NULL DEFAULT '',
  key_hash TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL DEFAULT 0,
  CHECK ((path = '') <> (key_hash = ''))
);
CREATE INDEX page_links_page ON page_links (page);
CREATE UNIQUE INDEX page_links_path ON page_links (path) WHERE path <> '';
CREATE UNIQUE INDEX page_links_key ON page_links (key_hash) WHERE key_hash <> '';

CREATE TABLE tunnel (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  account TEXT NOT NULL,
  zone TEXT NOT NULL,
  zone_name TEXT NOT NULL,
  name TEXT NOT NULL,
  tunnel TEXT NOT NULL DEFAULT '',
  panel TEXT NOT NULL,
  pages TEXT NOT NULL DEFAULT '',
  panel_record TEXT NOT NULL DEFAULT '',
  pages_record TEXT NOT NULL DEFAULT '',
  token_secret TEXT NOT NULL,
  key_secret TEXT NOT NULL DEFAULT '',
  old_origin TEXT NOT NULL DEFAULT '',
  old_pages_origin TEXT NOT NULL DEFAULT '',
  ready INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE calendar_bookings (
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  title TEXT NOT NULL,
  name TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  zone TEXT NOT NULL,
  starts_at INTEGER NOT NULL,
  ends_at INTEGER NOT NULL,
  gap INTEGER NOT NULL DEFAULT 0,
  all_day_free INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL CHECK (status IN ('requested', 'booked', 'declined', 'cancelled')),
  event_id TEXT NOT NULL DEFAULT '',
  item_id TEXT NOT NULL DEFAULT '',
  key_hash TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  asked_again INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX calendar_bookings_time ON calendar_bookings (status, starts_at);
CREATE INDEX calendar_bookings_owner ON calendar_bookings (owner, created_at);

CREATE TABLE stash_passkeys (
  id TEXT PRIMARY KEY,
  entry_id TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  rp_id TEXT NOT NULL,
  username TEXT NOT NULL DEFAULT '',
  sealed BLOB NOT NULL,
  mark TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  last_used INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX stash_passkeys_entry ON stash_passkeys (entry_id, created_at, id);
CREATE INDEX stash_passkeys_rp ON stash_passkeys (rp_id);

CREATE TABLE stash_apart (
  a TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  b TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  PRIMARY KEY (a, b)
) WITHOUT ROWID;

CREATE TABLE stash_tidied (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  at INTEGER NOT NULL,
  joined INTEGER NOT NULL
);

CREATE TABLE phone_calendars (
  key TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  account TEXT NOT NULL,
  gap TEXT NOT NULL DEFAULT '' CHECK (gap IN ('', 'unread', 'off', 'events')),
  left_out INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE alias_service (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  service TEXT NOT NULL,
  secret TEXT NOT NULL,
  domain TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  problem TEXT NOT NULL DEFAULT '',
  problem_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE alias_sites (
  site TEXT PRIMARY KEY,
  address TEXT NOT NULL,
  service TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE agent_files (
  id TEXT PRIMARY KEY,
  chat_id TEXT REFERENCES agent_chats (id) ON DELETE CASCADE,
  uploader TEXT NOT NULL,
  name TEXT NOT NULL,
  mime TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('picture', 'text', 'other')),
  size INTEGER NOT NULL,
  picture_mime TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  picture BLOB,
  data BLOB NOT NULL
);
CREATE INDEX agent_files_chat ON agent_files (chat_id, size);
CREATE INDEX agent_files_unsent ON agent_files (uploader, created_at) WHERE chat_id IS NULL;

CREATE TABLE tel_gone (
  line_id TEXT NOT NULL REFERENCES tel_lines (id) ON DELETE CASCADE,
  remote_id TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (line_id, remote_id)
);
CREATE INDEX tel_gone_at ON tel_gone (at);

CREATE TABLE setup_steps (
  step TEXT PRIMARY KEY,
  answer TEXT NOT NULL DEFAULT '',
  done_at INTEGER NOT NULL
);

CREATE TABLE address_checks (
  kind TEXT PRIMARY KEY CHECK (kind IN ('panel', 'pages')),
  address TEXT NOT NULL,
  at INTEGER NOT NULL,
  problems TEXT NOT NULL DEFAULT '[]',
  host TEXT NOT NULL DEFAULT '',
  proxy TEXT NOT NULL DEFAULT ''
);

CREATE TABLE address_before (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  origin TEXT NOT NULL
);

CREATE TABLE tunnel_try (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  doing TEXT NOT NULL CHECK (doing IN ('connect', 'disconnect')),
  code TEXT NOT NULL,
  at INTEGER NOT NULL
);

CREATE TABLE versions (
  part TEXT PRIMARY KEY,
  version TEXT NOT NULL,
  since INTEGER NOT NULL
);
