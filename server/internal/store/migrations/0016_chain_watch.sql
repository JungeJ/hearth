-- Android departures: OwnTracks' motion sensor reports (t:"m") tell when the phone is being carried.
-- chain_motion_at = latest such report (server time); chain_watch = > 0 while the phone was sent the
-- short locatorInterval for that (counts down as the normal interval is sent back, twice, in case one
-- answer is lost); chain_ask_at = when a chain last asked for a fix (so an extra report during a chain
-- does not start a second, parallel chain of fixes).
ALTER TABLE devices ADD COLUMN chain_motion_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN chain_watch INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN chain_ask_at INTEGER NOT NULL DEFAULT 0;
