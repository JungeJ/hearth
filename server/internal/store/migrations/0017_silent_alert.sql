-- "OwnTracks has stopped reporting" (Android). silent_alert_for = the time of the phone's latest post for
-- which its member was already told that nothing came after it; a newer post allows a new alert, so
-- nothing has to be reset. Phones that have been silent for over a day at the upgrade count as told.
ALTER TABLE devices ADD COLUMN silent_alert_for INTEGER NOT NULL DEFAULT 0;
UPDATE devices SET silent_alert_for = last_seen_at WHERE last_seen_at < CAST(strftime('%s', 'now') AS INTEGER) - 86400;
