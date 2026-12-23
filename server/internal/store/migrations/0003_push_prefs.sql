-- Per-user Web Push mute toggles per notification group (1 = send, 0 = muted).
CREATE TABLE push_prefs (
  user_id  TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  arrivals INTEGER NOT NULL DEFAULT 1,
  pings    INTEGER NOT NULL DEFAULT 1,
  battery  INTEGER NOT NULL DEFAULT 1
);
