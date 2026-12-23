-- Hearth initial schema. Unix seconds (UTC) everywhere.

CREATE TABLE users (
  id             TEXT PRIMARY KEY,
  username       TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash  TEXT NOT NULL,
  display_name   TEXT NOT NULL,
  avatar_color   TEXT NOT NULL,
  avatar_path    TEXT NOT NULL DEFAULT '',
  avatar_version INTEGER NOT NULL DEFAULT 0,
  tz             TEXT NOT NULL DEFAULT 'UTC',
  is_admin       INTEGER NOT NULL DEFAULT 0,
  created_at     INTEGER NOT NULL
);

CREATE TABLE families (
  id                TEXT PRIMARY KEY,
  name              TEXT NOT NULL,
  invite_code_hash  TEXT NOT NULL DEFAULT '',
  invite_expires_at INTEGER NOT NULL DEFAULT 0,
  retention_days    INTEGER NOT NULL DEFAULT 30,
  battery_alert_pct INTEGER NOT NULL DEFAULT 15,
  created_at        INTEGER NOT NULL
);
CREATE INDEX idx_families_invite ON families (invite_code_hash) WHERE invite_code_hash != '';

CREATE TABLE memberships (
  user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  family_id       TEXT NOT NULL REFERENCES families(id) ON DELETE CASCADE,
  role            TEXT NOT NULL CHECK (role IN ('owner','member')),
  sharing_paused  INTEGER NOT NULL DEFAULT 0,
  paused_at       INTEGER,
  feed_read_at    INTEGER NOT NULL DEFAULT 0,
  joined_at       INTEGER NOT NULL,
  PRIMARY KEY (user_id, family_id)
);

CREATE TABLE devices (
  id                   TEXT PRIMARY KEY,
  user_id              TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  platform             TEXT NOT NULL CHECK (platform IN ('ios','android','web')),
  model                TEXT NOT NULL DEFAULT '',
  app_version          TEXT NOT NULL DEFAULT '',
  engine_profile       TEXT NOT NULL DEFAULT 'battery_saver',
  last_seen_at         INTEGER NOT NULL,
  last_battery_pct     INTEGER,
  last_battery_charging INTEGER NOT NULL DEFAULT 0,
  UNIQUE (user_id, platform)
);

CREATE TABLE locations (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id          TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  lat              REAL NOT NULL,
  lon              REAL NOT NULL,
  accuracy_m       REAL,
  speed_mps        REAL,
  heading_deg      REAL,
  altitude_m       REAL,
  battery_pct      INTEGER,
  battery_charging INTEGER,
  recorded_at      INTEGER NOT NULL,
  server_at        INTEGER NOT NULL,
  source           TEXT NOT NULL,
  stationary       INTEGER NOT NULL DEFAULT 0,
  idempotency_key  TEXT NOT NULL,
  UNIQUE (user_id, idempotency_key)
);
CREATE INDEX idx_loc_user_time ON locations (user_id, recorded_at DESC);
CREATE INDEX idx_loc_server_time ON locations (server_at);

CREATE TABLE places (
  id         TEXT PRIMARY KEY,
  family_id  TEXT NOT NULL REFERENCES families(id) ON DELETE CASCADE,
  name       TEXT NOT NULL,
  lat        REAL NOT NULL,
  lon        REAL NOT NULL,
  radius_m   INTEGER NOT NULL CHECK (radius_m BETWEEN 50 AND 1000),
  icon       TEXT NOT NULL DEFAULT 'home',
  created_by TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_places_family ON places (family_id);

CREATE TABLE member_states (
  user_id          TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  state            TEXT NOT NULL,
  current_place_id TEXT REFERENCES places(id) ON DELETE SET NULL,
  stationary_since INTEGER,
  last_location_id INTEGER,
  updated_at       INTEGER NOT NULL
);

CREATE TABLE place_events (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  place_id    TEXT NOT NULL REFERENCES places(id) ON DELETE CASCADE,
  user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind        TEXT NOT NULL CHECK (kind IN ('enter','exit')),
  occurred_at INTEGER NOT NULL,
  lat         REAL NOT NULL,
  lon         REAL NOT NULL
);
CREATE INDEX idx_pe_user_time ON place_events (user_id, occurred_at DESC);
CREATE INDEX idx_pe_time ON place_events (occurred_at DESC);

CREATE TABLE ping_requests (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  target_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  requested_by   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at     INTEGER NOT NULL,
  expires_at     INTEGER NOT NULL,
  fulfilled_at   INTEGER
);
CREATE INDEX idx_ping_target ON ping_requests (target_user_id, fulfilled_at, expires_at);

CREATE TABLE notifications (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  family_id     TEXT NOT NULL REFERENCES families(id) ON DELETE CASCADE,
  actor_user_id TEXT,
  kind          TEXT NOT NULL,
  message       TEXT NOT NULL DEFAULT '',
  payload       TEXT NOT NULL DEFAULT '{}',
  created_at    INTEGER NOT NULL
);
CREATE INDEX idx_notif_family_time ON notifications (family_id, created_at DESC);

CREATE TABLE refresh_tokens (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash   TEXT NOT NULL UNIQUE,
  expires_at   INTEGER NOT NULL,
  rotated_from TEXT,
  revoked      INTEGER NOT NULL DEFAULT 0,
  created_at   INTEGER NOT NULL
);
CREATE INDEX idx_rt_user ON refresh_tokens (user_id);
