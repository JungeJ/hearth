-- iPhone GPS bursts (docs/owntracks-notes.md §7b). OwnTracks on iOS has no GPS in its normal
-- (significant-changes) mode; the server switches it to Move mode for a few seconds when the phone
-- has moved or a ping is waiting, and back as soon as a GPS-grade fix arrives. Per-device state:
ALTER TABLE devices ADD COLUMN burst_started_at INTEGER;                 -- Move requested at; NULL = none
ALTER TABLE devices ADD COLUMN burst_reason TEXT;                        -- 'move' | 'ping'
ALTER TABLE devices ADD COLUMN burst_next_at INTEGER NOT NULL DEFAULT 0; -- back-off: no weak-evidence burst before
ALTER TABLE devices ADD COLUMN burst_still INTEGER NOT NULL DEFAULT 0;   -- bursts in a row that found no movement
ALTER TABLE devices ADD COLUMN burst_ignored INTEGER NOT NULL DEFAULT 0; -- bursts in a row the phone never switched for
ALTER TABLE devices ADD COLUMN burst_day INTEGER NOT NULL DEFAULT 0;     -- UTC day number of the two counters below
ALTER TABLE devices ADD COLUMN burst_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN burst_gps_secs INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN burst_last_result TEXT;                   -- 'moved' | 'still' | 'no_fix' | 'ignored'
ALTER TABLE devices ADD COLUMN burst_last_at INTEGER;
ALTER TABLE devices ADD COLUMN burst_last_secs INTEGER;
ALTER TABLE devices ADD COLUMN last_mode INTEGER;                        -- OwnTracks "m" of the latest post
-- locations.coarse is now 0 shown, 1 hidden (too coarse, or replaced by a GPS fix), 2 waiting for a
-- burst's GPS fix (hidden; shown again if the burst finds none or the phone goes quiet).
CREATE INDEX locations_pending ON locations(server_at) WHERE coarse = 2;
