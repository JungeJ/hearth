-- v2.0: OwnTracks devices + per-device ingest tokens, Web Push subscriptions.

-- devices: widen the platform CHECK for OwnTracks phones and add OwnTracks bookkeeping.
-- SQLite cannot alter a CHECK constraint, so the table is rebuilt (nothing references it yet).
CREATE TABLE devices_v2 (
  id                    TEXT PRIMARY KEY,
  user_id               TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  platform              TEXT NOT NULL CHECK (platform IN ('ios','android','web','owntracks-ios','owntracks-android')),
  model                 TEXT NOT NULL DEFAULT '',
  app_version           TEXT NOT NULL DEFAULT '',
  engine_profile        TEXT NOT NULL DEFAULT 'battery_saver',
  last_seen_at          INTEGER NOT NULL,
  last_battery_pct      INTEGER,
  last_battery_charging INTEGER NOT NULL DEFAULT 0,
  last_trigger          TEXT,
  owntracks_cards_hash  TEXT NOT NULL DEFAULT '',
  owntracks_places_hash TEXT NOT NULL DEFAULT '',
  UNIQUE (user_id, platform)
);
INSERT INTO devices_v2 (id, user_id, platform, model, app_version, engine_profile, last_seen_at, last_battery_pct, last_battery_charging)
  SELECT id, user_id, platform, model, app_version, engine_profile, last_seen_at, last_battery_pct, last_battery_charging FROM devices;
DROP TABLE devices;
ALTER TABLE devices_v2 RENAME TO devices;

CREATE TABLE device_tokens (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  device_id    TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  token_sha256 TEXT NOT NULL UNIQUE,
  label        TEXT NOT NULL DEFAULT '',
  created_at   INTEGER NOT NULL,
  last_used_at INTEGER,
  revoked_at   INTEGER
);
CREATE INDEX idx_device_tokens_user ON device_tokens (user_id);

CREATE TABLE push_subscriptions (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  endpoint   TEXT NOT NULL UNIQUE,
  p256dh     TEXT NOT NULL,
  auth       TEXT NOT NULL,
  ua         TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  last_ok_at INTEGER
);
CREATE INDEX idx_push_user ON push_subscriptions (user_id);
