package store

import "database/sql"

func migrate(db *sql.DB) error {
	_, err := db.Exec(schema)
	return err
}

const schema = `
PRAGMA journal_mode=WAL;
PRAGMA synchronous=NORMAL;
PRAGMA foreign_keys=ON;

CREATE TABLE IF NOT EXISTS sessions (
  id             TEXT PRIMARY KEY,
  agent          TEXT NOT NULL,
  cwd            TEXT NOT NULL DEFAULT '',
  repo_root      TEXT NOT NULL DEFAULT '',
  prompt_summary TEXT NOT NULL DEFAULT '',
  started_at     INTEGER NOT NULL,
  finished_at    INTEGER,
  status         TEXT NOT NULL DEFAULT 'live',
  files_changed  INTEGER NOT NULL DEFAULT 0,
  commands_run   INTEGER NOT NULL DEFAULT 0,
  tests_passed   INTEGER NOT NULL DEFAULT 0,
  tests_failed   INTEGER NOT NULL DEFAULT 0,
  risk_count     INTEGER NOT NULL DEFAULT 0,
  max_severity   TEXT
);

CREATE TABLE IF NOT EXISTS events (
  seq         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id  TEXT NOT NULL REFERENCES sessions(id),
  session_seq INTEGER NOT NULL,
  ts          INTEGER NOT NULL,
  ingested_at INTEGER NOT NULL,
  agent       TEXT NOT NULL,
  type        TEXT NOT NULL,
  turn_id     TEXT,
  tool_use_id TEXT,
  payload     TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS idx_events_session ON events(session_id, session_seq);
CREATE INDEX IF NOT EXISTS idx_events_type    ON events(session_id, type);

CREATE TABLE IF NOT EXISTS blobs (
  hash       TEXT PRIMARY KEY,
  content    BLOB NOT NULL,
  size       INTEGER NOT NULL,
  redacted   INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS file_changes (
  session_id  TEXT NOT NULL,
  event_seq   INTEGER NOT NULL REFERENCES events(seq),
  path        TEXT NOT NULL,
  change_type TEXT NOT NULL,
  before_hash TEXT REFERENCES blobs(hash),
  after_hash  TEXT REFERENCES blobs(hash),
  PRIMARY KEY (session_id, event_seq, path)
);
CREATE INDEX IF NOT EXISTS idx_filechanges_path ON file_changes(session_id, path);

CREATE TABLE IF NOT EXISTS command_runs (
  session_id  TEXT NOT NULL,
  event_seq   INTEGER NOT NULL REFERENCES events(seq),
  command     TEXT NOT NULL,
  exit_code   INTEGER,
  duration_ms INTEGER,
  stdout_hash TEXT REFERENCES blobs(hash),
  stderr_hash TEXT REFERENCES blobs(hash),
  test_result TEXT,
  PRIMARY KEY (session_id, event_seq)
);

CREATE TABLE IF NOT EXISTS risk_findings (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL,
  event_seq  INTEGER,
  rule_id    TEXT NOT NULL,
  severity   TEXT NOT NULL,
  ref        TEXT,
  message    TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_risk_session ON risk_findings(session_id);
`
