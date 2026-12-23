-- GPS while moving: where the running session/chain started and the farthest GPS fix from there, so
-- a "chain" that only saw indoor GPS drift (jumps of tens of metres while standing still) counts as
-- a false start (back-off) instead of a trip.
ALTER TABLE devices ADD COLUMN session_start_lat REAL;
ALTER TABLE devices ADD COLUMN session_start_lon REAL;
ALTER TABLE devices ADD COLUMN session_far_m REAL NOT NULL DEFAULT 0;
