-- iPhone "GPS while moving" (docs/owntracks-notes.md §7b): after a GPS burst shows the phone is
-- moving, it stays in Move mode (reporting every locatorDisplacement metres, like Android) until the
-- server sees no movement for 2 minutes. Per-device session state:
ALTER TABLE devices ADD COLUMN session_since INTEGER;                   -- running since; NULL = none
ALTER TABLE devices ADD COLUMN session_lat REAL;                        -- where movement was last confirmed
ALTER TABLE devices ADD COLUMN session_lon REAL;
ALTER TABLE devices ADD COLUMN session_acc REAL;
ALTER TABLE devices ADD COLUMN session_moving_at INTEGER NOT NULL DEFAULT 0; -- when it was last confirmed
ALTER TABLE devices ADD COLUMN session_last_at INTEGER NOT NULL DEFAULT 0;   -- latest Move-mode report
ALTER TABLE devices ADD COLUMN session_secs INTEGER NOT NULL DEFAULT 0;      -- GPS seconds that UTC day (burst_day)
ALTER TABLE devices ADD COLUMN session_count INTEGER NOT NULL DEFAULT 0;     -- sessions that day
