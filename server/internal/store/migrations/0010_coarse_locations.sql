-- Coarse points: an OwnTracks fix less accurate than the device's threshold (ignoreInaccurateLocations,
-- default 250 m) that is not pinned to a place by Wi-Fi. Stored and exported, but never used for a
-- member's position, places, history or friend cards. See docs/owntracks-notes.md.
ALTER TABLE locations ADD COLUMN coarse INTEGER NOT NULL DEFAULT 0;
-- Newest usable point per member (GetLastLocation).
CREATE INDEX locations_user_fine ON locations(user_id, recorded_at) WHERE coarse = 0;
