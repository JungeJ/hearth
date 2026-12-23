-- Privacy hardening.
--   devices.last_point_tst  newest OwnTracks `tst` seen from the device; a replayed (older) post must
--                           not overwrite the device's battery with stale values.
ALTER TABLE devices ADD COLUMN last_point_tst INTEGER NOT NULL DEFAULT 0;
