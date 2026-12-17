-- +goose Up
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

-- +goose Down
DROP TABLE call_transcript_parts;
DROP TABLE call_transcripts;
