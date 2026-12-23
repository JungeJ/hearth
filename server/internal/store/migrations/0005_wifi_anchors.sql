-- Wi-Fi anchoring for places. Only keyed hashes of BSSIDs are stored, never raw values.
--   place_wifi      networks that confirm "this phone is at the place"
--   locations.wifi_hash   keyed hash of the BSSID the phone was on (NULL = unknown)
--   locations.raw_lat/raw_lon  the phone's own fix, kept only when the stored position was pinned to a place
--   wifi_sightings  networks seen on points evaluated inside a place (suggestions); pruned with retention
CREATE TABLE place_wifi (
  place_id   TEXT NOT NULL REFERENCES places(id) ON DELETE CASCADE,
  bssid_hash TEXT NOT NULL,
  label      TEXT NOT NULL DEFAULT '',
  added_by   TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (place_id, bssid_hash)
);
ALTER TABLE locations ADD COLUMN wifi_hash TEXT;
ALTER TABLE locations ADD COLUMN raw_lat REAL;
ALTER TABLE locations ADD COLUMN raw_lon REAL;
CREATE TABLE wifi_sightings (
  place_id   TEXT NOT NULL REFERENCES places(id) ON DELETE CASCADE,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  bssid_hash TEXT NOT NULL,
  ssid      TEXT NOT NULL DEFAULT '',
  seen_at    INTEGER NOT NULL
);
CREATE INDEX wifi_sightings_place ON wifi_sightings(place_id, seen_at);
