-- Wi-Fi diagnostics per device: whether the phone reports its network at all.
-- last_conn is OwnTracks `conn` ("w" wifi, "m" mobile, "o" offline); last_wifi_ssid/at the last network
-- name seen with a valid BSSID. The BSSID itself is never stored.
ALTER TABLE devices ADD COLUMN last_conn TEXT;
ALTER TABLE devices ADD COLUMN last_wifi_ssid TEXT;
ALTER TABLE devices ADD COLUMN last_wifi_at INTEGER;
