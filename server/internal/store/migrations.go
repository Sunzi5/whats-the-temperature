package store

// Append only. Each entry is applied once, tracked via PRAGMA user_version.
var migrations = []string{
	`
CREATE TABLE devices (
  id            TEXT PRIMARY KEY,
  name          TEXT NOT NULL,
  ingest_secret TEXT NOT NULL,
  fw_version    TEXT,
  last_seen_at  INTEGER,
  public        INTEGER NOT NULL DEFAULT 0,
  created_at    INTEGER NOT NULL
);

CREATE TABLE samples (
  device_id   TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  ts          INTEGER NOT NULL,
  temperature REAL NOT NULL,
  humidity    REAL,
  rssi        INTEGER,
  PRIMARY KEY (device_id, ts)
) WITHOUT ROWID;

CREATE TABLE users (
  username      TEXT PRIMARY KEY,
  password_hash TEXT NOT NULL,
  created_at    INTEGER NOT NULL
);

CREATE TABLE sessions (
  id_hash    TEXT PRIMARY KEY,
  username   TEXT NOT NULL REFERENCES users(username) ON DELETE CASCADE,
  expires_at INTEGER NOT NULL
);
CREATE INDEX sessions_username ON sessions(username);

CREATE TABLE dashboards (
  name   TEXT PRIMARY KEY,
  public INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
`,
}
