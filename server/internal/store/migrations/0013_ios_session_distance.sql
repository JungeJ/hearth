-- iPhone "GPS while moving": the locatorDisplacement last sent in the running session (speed band:
-- 50 m at walking/cycling speed, the preset's distance when faster). 0 = none sent.
ALTER TABLE devices ADD COLUMN session_disp INTEGER NOT NULL DEFAULT 0;
