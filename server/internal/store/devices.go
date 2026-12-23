package store

import (
	"context"
	"database/sql"
	"errors"
)

func (s *Store) UpsertDevice(ctx context.Context, d *Device) (*Device, error) {
	battery := sql.NullInt64{}
	if d.LastBatteryPct != nil {
		battery = sql.NullInt64{Int64: *d.LastBatteryPct, Valid: true}
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO devices
		(id, user_id, platform, model, app_version, engine_profile, last_seen_at, last_battery_pct, last_battery_charging)
		VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(user_id, platform) DO UPDATE SET
			model = excluded.model, app_version = excluded.app_version, engine_profile = excluded.engine_profile,
			last_seen_at = excluded.last_seen_at, last_battery_pct = excluded.last_battery_pct,
			last_battery_charging = excluded.last_battery_charging`,
		d.ID, d.UserID, d.Platform, d.Model, d.AppVersion, d.EngineProfile, d.LastSeenAt, battery, boolInt(d.LastBatteryCharging))
	if err != nil {
		return nil, err
	}
	return s.GetDeviceByPlatform(ctx, d.UserID, d.Platform)
}

func (s *Store) GetDeviceByPlatform(ctx context.Context, userID, platform string) (*Device, error) {
	var d Device
	var batt sql.NullInt64
	var chg int
	err := s.DB.QueryRowContext(ctx, `SELECT id, user_id, platform, model, app_version, engine_profile, last_seen_at, last_battery_pct, last_battery_charging
		FROM devices WHERE user_id = ? AND platform = ?`, userID, platform).
		Scan(&d.ID, &d.UserID, &d.Platform, &d.Model, &d.AppVersion, &d.EngineProfile, &d.LastSeenAt, &batt, &chg)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.LastBatteryPct = scanNullInt(batt)
	d.LastBatteryCharging = chg != 0
	return &d, nil
}

func (s *Store) GetLatestDevice(ctx context.Context, userID string) (*Device, error) {
	var d Device
	var batt sql.NullInt64
	var chg int
	err := s.DB.QueryRowContext(ctx, `SELECT id, user_id, platform, model, app_version, engine_profile, last_seen_at, last_battery_pct, last_battery_charging
		FROM devices WHERE user_id = ? ORDER BY last_seen_at DESC LIMIT 1`, userID).
		Scan(&d.ID, &d.UserID, &d.Platform, &d.Model, &d.AppVersion, &d.EngineProfile, &d.LastSeenAt, &batt, &chg)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.LastBatteryPct = scanNullInt(batt)
	d.LastBatteryCharging = chg != 0
	return &d, nil
}

func (s *Store) UpdateDevicesHeartbeat(ctx context.Context, userID string, battery *int64, charging bool, appVersion string, now int64) error {
	if battery != nil {
		_, err := s.DB.ExecContext(ctx, `UPDATE devices SET last_seen_at = ?, last_battery_pct = ?, last_battery_charging = ?,
			app_version = CASE WHEN ? != '' THEN ? ELSE app_version END WHERE user_id = ?`,
			now, *battery, boolInt(charging), appVersion, appVersion, userID)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE devices SET last_seen_at = ?,
		app_version = CASE WHEN ? != '' THEN ? ELSE app_version END WHERE user_id = ?`, now, appVersion, appVersion, userID)
	return err
}

// SetDeviceBatteryFromPoints updates battery info from the newest accepted location point.
func (s *Store) SetDeviceBatteryFromPoints(ctx context.Context, userID string, battery *int64, charging *bool, now int64) error {
	if battery == nil {
		return nil
	}
	chg := 0
	if charging != nil && *charging {
		chg = 1
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE devices SET last_seen_at = ?, last_battery_pct = ?, last_battery_charging = ? WHERE user_id = ?`,
		now, *battery, chg, userID)
	return err
}
