-- Per-phone OwnTracks settings edited from the PWA.
--   owntracks_settings         JSON {"preset": "...", "settings": {...}}; '' = never changed (Balanced)
--   owntracks_settings_hash    hash of the effective settings last delivered as setConfiguration;
--                              '' = the setup defaults (nothing was ever sent)
--   owntracks_settings_sent_at when that command was delivered (NULL = never)
--   owntracks_settings_active_at first post after delivery (the phone is alive and has applied it)
--   owntracks_live_until       end of Live mode (unix s); the server reverts to Balanced afterwards
ALTER TABLE devices ADD COLUMN owntracks_settings TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN owntracks_settings_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN owntracks_settings_sent_at INTEGER;
ALTER TABLE devices ADD COLUMN owntracks_settings_active_at INTEGER;
ALTER TABLE devices ADD COLUMN owntracks_live_until INTEGER;
