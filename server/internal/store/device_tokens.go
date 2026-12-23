package store

import (
	"context"
	"database/sql"
	"errors"
)

// DeviceToken is a per-device OwnTracks ingest credential. Only the SHA-256 of the
// secret is stored.
type DeviceToken struct {
	ID         string
	UserID     string
	DeviceID   string
	Platform   string
	Label      string
	CreatedAt  int64
	LastUsedAt *int64
	RevokedAt  *int64
	// Device status (joined from devices) for the Connect-phone screen.
	LastBatteryPct *int64
	LastTrigger    *string
	LastConn       *string
	LastWifiSSID   *string
	LastWifiAt     *int64
}

// OwnTracksAuth is what a valid ingest token resolves to.
type OwnTracksAuth struct {
	TokenID  string
	UserID   string
	Username string
	DeviceID string
	Platform string
}

// CreateOwnTracksToken upserts the user's OwnTracks device for platform, revokes every earlier
// token of that device (a newly connected phone replaces the old one) and stores the new token.
func (s *Store) CreateOwnTracksToken(ctx context.Context, tokenID, newDeviceID, userID, platform, label, tokenSHA256 string, now int64) (*DeviceToken, error) {
	ctx, cancel := context.WithTimeout(ctx, TxTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO devices (id, user_id, platform, model, last_seen_at)
		VALUES (?, ?, ?, ?, 0) ON CONFLICT(user_id, platform) DO UPDATE SET model = excluded.model`,
		newDeviceID, userID, platform, label); err != nil {
		return nil, err
	}
	var deviceID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM devices WHERE user_id = ? AND platform = ?`, userID, platform).Scan(&deviceID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE device_tokens SET revoked_at = ? WHERE device_id = ? AND revoked_at IS NULL`, now, deviceID); err != nil {
		return nil, err
	}
	// A new phone must receive the current cards/places again.
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET owntracks_cards_hash = '', owntracks_places_hash = '',
		owntracks_settings_hash = '', owntracks_settings_sent_at = NULL, owntracks_settings_active_at = NULL WHERE id = ?`, deviceID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_tokens (id, user_id, device_id, token_sha256, label, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, tokenID, userID, deviceID, tokenSHA256, label, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &DeviceToken{ID: tokenID, UserID: userID, DeviceID: deviceID, Platform: platform, Label: label, CreatedAt: now}, nil
}

// ListDeviceTokens returns the user's tokens (active and revoked), newest first.
func (s *Store) ListDeviceTokens(ctx context.Context, userID string) ([]*DeviceToken, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT t.id, t.user_id, t.device_id, d.platform, t.label, t.created_at,
			t.last_used_at, t.revoked_at, d.last_battery_pct, d.last_trigger,
			d.last_conn, d.last_wifi_ssid, d.last_wifi_at
		FROM device_tokens t JOIN devices d ON d.id = t.device_id
		WHERE t.user_id = ? ORDER BY t.created_at DESC, t.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*DeviceToken{}
	for rows.Next() {
		var t DeviceToken
		var used, revoked, batt, wifiAt sql.NullInt64
		var trig, conn, ssid sql.NullString
		if err := rows.Scan(&t.ID, &t.UserID, &t.DeviceID, &t.Platform, &t.Label, &t.CreatedAt, &used, &revoked, &batt, &trig,
			&conn, &ssid, &wifiAt); err != nil {
			return nil, err
		}
		t.LastUsedAt = scanNullInt(used)
		t.RevokedAt = scanNullInt(revoked)
		t.LastBatteryPct = scanNullInt(batt)
		if trig.Valid {
			v := trig.String
			t.LastTrigger = &v
		}
		t.LastConn, t.LastWifiSSID, t.LastWifiAt = scanNullStr(conn), scanNullStr(ssid), scanNullInt(wifiAt)
		out = append(out, &t)
	}
	return out, rows.Err()
}

// RevokeDeviceToken revokes one of the user's tokens. ErrNotFound when it is not theirs.
func (s *Store) RevokeDeviceToken(ctx context.Context, userID, id string, now int64) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE device_tokens SET revoked_at = COALESCE(revoked_at, ?)
		WHERE id = ? AND user_id = ?`, now, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// LookupOwnTracksToken resolves an active token by username + SHA-256. ErrNotFound otherwise.
// The hash is a unique key, so the lookup itself is not timing-sensitive; callers still compare
// the username in constant time.
func (s *Store) LookupOwnTracksToken(ctx context.Context, tokenSHA256 string) (*OwnTracksAuth, error) {
	var a OwnTracksAuth
	err := s.DB.QueryRowContext(ctx, `SELECT t.id, t.user_id, u.username, t.device_id, d.platform
		FROM device_tokens t JOIN users u ON u.id = t.user_id JOIN devices d ON d.id = t.device_id
		WHERE t.token_sha256 = ? AND t.revoked_at IS NULL`, tokenSHA256).
		Scan(&a.TokenID, &a.UserID, &a.Username, &a.DeviceID, &a.Platform)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// TouchOwnTracksDevice records a post from the device: it is the device's heartbeat.
// tst is the OwnTracks timestamp of the post's location (0 when the post has none): the battery
// columns only change when tst is not older than the newest one seen, because the phone replays
// its offline queue with the original (older) values.
func (s *Store) TouchOwnTracksDevice(ctx context.Context, tokenID, deviceID string, battery *int64, charging bool, appVersion, trigger string, tst, now int64) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE device_tokens SET last_used_at = ? WHERE id = ?`, now, tokenID); err != nil {
		return err
	}
	var trig any
	if trigger != "" {
		trig = trigger
	}
	if battery != nil {
		_, err := s.DB.ExecContext(ctx, `UPDATE devices SET last_seen_at = ?,
			last_battery_pct = CASE WHEN ? >= last_point_tst THEN ? ELSE last_battery_pct END,
			last_battery_charging = CASE WHEN ? >= last_point_tst THEN ? ELSE last_battery_charging END,
			last_point_tst = MAX(last_point_tst, ?),
			app_version = CASE WHEN ? != '' THEN ? ELSE app_version END, last_trigger = COALESCE(?, last_trigger) WHERE id = ?`,
			now, tst, *battery, tst, boolInt(charging), tst, appVersion, appVersion, trig, deviceID)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE devices SET last_seen_at = ?, last_point_tst = MAX(last_point_tst, ?),
		app_version = CASE WHEN ? != '' THEN ? ELSE app_version END, last_trigger = COALESCE(?, last_trigger) WHERE id = ?`,
		now, tst, appVersion, appVersion, trig, deviceID)
	return err
}

// OwnTracksSyncHashes returns what was last delivered to the device (cards, places).
func (s *Store) OwnTracksSyncHashes(ctx context.Context, deviceID string) (cards, places string, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT owntracks_cards_hash, owntracks_places_hash FROM devices WHERE id = ?`, deviceID).Scan(&cards, &places)
	return
}

// SetOwnTracksSyncHashes stores what was just delivered to the device.
func (s *Store) SetOwnTracksSyncHashes(ctx context.Context, deviceID, cards, places string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE devices SET owntracks_cards_hash = ?, owntracks_places_hash = ? WHERE id = ?`, cards, places, deviceID)
	return err
}

// OwnTracksSettingsRow is a device's stored OwnTracks settings state.
type OwnTracksSettingsRow struct {
	DeviceID  string
	Platform  string // owntracks-ios | owntracks-android
	JSON      string // overrides, '' = never changed
	Hash      string // last delivered ('' = setup defaults)
	SentAt    *int64
	ActiveAt  *int64
	LiveUntil *int64
}

// GetOwnTracksSettings returns the settings state of the device behind one of the user's
// non-revoked tokens. ErrNotFound for anything else.
func (s *Store) GetOwnTracksSettings(ctx context.Context, userID, tokenID string) (*OwnTracksSettingsRow, error) {
	var deviceID string
	err := s.DB.QueryRowContext(ctx, `SELECT device_id FROM device_tokens
		WHERE id = ? AND user_id = ? AND revoked_at IS NULL`, tokenID, userID).Scan(&deviceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.GetOwnTracksSettingsByDevice(ctx, deviceID)
}

// GetOwnTracksSettingsByDevice reads the settings state of a device.
func (s *Store) GetOwnTracksSettingsByDevice(ctx context.Context, deviceID string) (*OwnTracksSettingsRow, error) {
	r := OwnTracksSettingsRow{DeviceID: deviceID}
	var sent, active, live sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT platform, owntracks_settings, owntracks_settings_hash,
			owntracks_settings_sent_at, owntracks_settings_active_at, owntracks_live_until
		FROM devices WHERE id = ?`, deviceID).Scan(&r.Platform, &r.JSON, &r.Hash, &sent, &active, &live)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.SentAt, r.ActiveAt, r.LiveUntil = scanNullInt(sent), scanNullInt(active), scanNullInt(live)
	return &r, nil
}

// SetOwnTracksSettings stores the user's overrides (JSON) and the end of Live mode (nil = none).
func (s *Store) SetOwnTracksSettings(ctx context.Context, deviceID, settingsJSON string, liveUntil *int64) error {
	var lu any
	if liveUntil != nil {
		lu = *liveUntil
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE devices SET owntracks_settings = ?, owntracks_live_until = ? WHERE id = ?`,
		settingsJSON, lu, deviceID)
	return err
}

// MarkOwnTracksSettingsSent records that setConfiguration for hash was delivered at now.
func (s *Store) MarkOwnTracksSettingsSent(ctx context.Context, deviceID, hash string, now int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE devices SET owntracks_settings_hash = ?, owntracks_settings_sent_at = ?
		WHERE id = ?`, hash, now, deviceID)
	return err
}

// MarkOwnTracksSettingsActive records the first post after a delivery (no-op otherwise).
func (s *Store) MarkOwnTracksSettingsActive(ctx context.Context, deviceID string, now int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE devices SET owntracks_settings_active_at = ?
		WHERE id = ? AND owntracks_settings_sent_at IS NOT NULL
		AND (owntracks_settings_active_at IS NULL OR owntracks_settings_active_at < owntracks_settings_sent_at)`, now, deviceID)
	return err
}

// SetOwnTracksSettingsHash records what the setup payload already carries, without a delivery.
func (s *Store) SetOwnTracksSettingsHash(ctx context.Context, deviceID, hash string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE devices SET owntracks_settings_hash = ? WHERE id = ?`, hash, deviceID)
	return err
}

func scanNullStr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

// SetDeviceWifiDiag records what the phone reports about its connection (OwnTracks `conn`, and the
// SSID when a valid BSSID came with the post). It must be called before TouchOwnTracksDevice, which
// advances last_point_tst: like the battery, it only changes when tst is not older than the newest
// post seen, because the phone replays its offline queue with the original values. Never pass a BSSID.
func (s *Store) SetDeviceWifiDiag(ctx context.Context, deviceID, conn, ssid string, haveWifi bool, tst int64) error {
	if conn == "" && !haveWifi {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE devices SET
		last_conn = CASE WHEN ? != '' AND ? >= last_point_tst THEN ? ELSE last_conn END,
		last_wifi_ssid = CASE WHEN ? AND ? >= last_point_tst THEN ? ELSE last_wifi_ssid END,
		last_wifi_at = CASE WHEN ? AND ? >= last_point_tst THEN ? ELSE last_wifi_at END
		WHERE id = ?`,
		conn, tst, conn, haveWifi, tst, ssid, haveWifi, tst, tst, deviceID)
	return err
}
