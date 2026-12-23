-- Android GPS chain, move phase: during a confirmed trip the server switches OwnTracks to Move mode
-- (continuous GPS, a fix every few seconds) and back. chain_move_since = Move mode wanted since (NULL =
-- off); chain_move_iv = moveModeLocatorInterval sent (-1 = not again this trip); chain_move_ok = a post
-- confirmed Move mode; chain_move_revert_at = Significant mode pending since (until a post confirms
-- it); chain_move_alert_at = lost-contact alert sent; chain_move_cmd_rec = recorded_at of the post
-- whose answer carried the last mode command (only newer posts confirm); chain_move_end_at = when
-- the last Move phase ended, chain_move_end_lat/lon where (a new phase in the same trip needs real
-- distance from there), chain_move_cmd_at = server time of the last mode command.
ALTER TABLE devices ADD COLUMN chain_move_since INTEGER;
ALTER TABLE devices ADD COLUMN chain_move_iv INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN chain_move_ok INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN chain_move_revert_at INTEGER;
ALTER TABLE devices ADD COLUMN chain_move_alert_at INTEGER;
ALTER TABLE devices ADD COLUMN chain_move_cmd_rec INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN chain_move_end_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN chain_move_end_lat REAL;
ALTER TABLE devices ADD COLUMN chain_move_end_lon REAL;
ALTER TABLE devices ADD COLUMN chain_move_cmd_at INTEGER NOT NULL DEFAULT 0;
