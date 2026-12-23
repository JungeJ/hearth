package store

import (
	"context"
	"database/sql"
)

// ExportLocation is one stored point with every column the user may want back. The Wi-Fi hash
// is deliberately absent.
type ExportLocation struct {
	Location
	RawLatV *float64
	RawLonV *float64
}

// StreamLocations calls fn for every stored point of the user, oldest first, without holding them
// all in memory. A non-nil error from fn stops the walk.
func (s *Store) StreamLocations(ctx context.Context, userID string, fn func(*ExportLocation) error) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT lat, lon, accuracy_m, speed_mps, heading_deg, altitude_m, battery_pct,
		battery_charging, recorded_at, server_at, source, stationary, raw_lat, raw_lon, coarse
		FROM locations WHERE user_id = ? ORDER BY recorded_at, id`, userID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var l ExportLocation
		var acc, spd, hdg, alt, rlat, rlon sql.NullFloat64
		var batt, chg sql.NullInt64
		var stat, coarse int
		if err := rows.Scan(&l.Lat, &l.Lon, &acc, &spd, &hdg, &alt, &batt, &chg, &l.RecordedAt, &l.ServerAt, &l.Source, &stat, &rlat, &rlon, &coarse); err != nil {
			return err
		}
		l.AccuracyM, l.SpeedMps, l.HeadingDeg, l.AltitudeM = scanNullFloat(acc), scanNullFloat(spd), scanNullFloat(hdg), scanNullFloat(alt)
		l.BatteryPct = scanNullInt(batt)
		if chg.Valid {
			b := chg.Int64 != 0
			l.BatteryCharging = &b
		}
		l.Stationary = stat != 0
		l.Coarse = coarse != 0
		l.RawLatV, l.RawLonV = scanNullFloat(rlat), scanNullFloat(rlon)
		if err := fn(&l); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ExportPlaceEvent is a place event with the place's name.
type ExportPlaceEvent struct {
	PlaceID    string
	PlaceName  string
	Kind       string
	OccurredAt int64
	Lat, Lon   float64
}

func (s *Store) ListPlaceEventsForExport(ctx context.Context, userID string) ([]ExportPlaceEvent, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT e.place_id, p.name, e.kind, e.occurred_at, e.lat, e.lon
		FROM place_events e JOIN places p ON p.id = e.place_id WHERE e.user_id = ? ORDER BY e.occurred_at, e.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExportPlaceEvent{}
	for rows.Next() {
		var e ExportPlaceEvent
		if err := rows.Scan(&e.PlaceID, &e.PlaceName, &e.Kind, &e.OccurredAt, &e.Lat, &e.Lon); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ListNotificationsByActor returns the feed entries the user caused.
func (s *Store) ListNotificationsByActor(ctx context.Context, userID string) ([]*Notification, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, family_id, actor_user_id, kind, message, payload, created_at
		FROM notifications WHERE actor_user_id = ? ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Notification{}
	for rows.Next() {
		var n Notification
		var actor sql.NullString
		if err := rows.Scan(&n.ID, &n.FamilyID, &actor, &n.Kind, &n.Message, &n.Payload, &n.CreatedAt); err != nil {
			return nil, err
		}
		n.ActorUserID = nullString(actor)
		out = append(out, &n)
	}
	return out, rows.Err()
}

// ExportDevice is a device row including its OwnTracks settings JSON.
type ExportDevice struct {
	Device
	OwnTracksSettings string
}

func (s *Store) ListDevicesForExport(ctx context.Context, userID string) ([]ExportDevice, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, platform, model, app_version, engine_profile, last_seen_at,
		last_battery_pct, last_battery_charging, owntracks_settings, last_conn, last_wifi_ssid, last_wifi_at FROM devices WHERE user_id = ? ORDER BY last_seen_at DESC, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExportDevice{}
	for rows.Next() {
		var d ExportDevice
		var batt, wifiAt sql.NullInt64
		var conn, ssid sql.NullString
		var chg int
		if err := rows.Scan(&d.ID, &d.Platform, &d.Model, &d.AppVersion, &d.EngineProfile, &d.LastSeenAt, &batt, &chg, &d.OwnTracksSettings,
			&conn, &ssid, &wifiAt); err != nil {
			return nil, err
		}
		d.LastConn, d.LastWifiSSID, d.LastWifiAt = scanNullStr(conn), scanNullStr(ssid), scanNullInt(wifiAt)
		d.UserID = userID
		d.LastBatteryPct = scanNullInt(batt)
		d.LastBatteryCharging = chg != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// ExportPush is a push subscription's metadata (keys excluded; the caller reduces the endpoint to its host).
type ExportPush struct {
	Endpoint  string
	UA        string
	CreatedAt int64
	LastOKAt  *int64
}

func (s *Store) ListPushForExport(ctx context.Context, userID string) ([]ExportPush, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT endpoint, ua, created_at, last_ok_at FROM push_subscriptions WHERE user_id = ? ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExportPush{}
	for rows.Next() {
		var p ExportPush
		var ok sql.NullInt64
		if err := rows.Scan(&p.Endpoint, &p.UA, &p.CreatedAt, &ok); err != nil {
			return nil, err
		}
		p.LastOKAt = scanNullInt(ok)
		out = append(out, p)
	}
	return out, rows.Err()
}

// ExportSighting is a Wi-Fi sighting (SSID + time, no hash).
type ExportSighting struct {
	PlaceID string
	SSID    string
	SeenAt  int64
}

func (s *Store) ListSightingsForExport(ctx context.Context, userID string) ([]ExportSighting, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT place_id, ssid, seen_at FROM wifi_sightings WHERE user_id = ? ORDER BY seen_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExportSighting{}
	for rows.Next() {
		var x ExportSighting
		if err := rows.Scan(&x.PlaceID, &x.SSID, &x.SeenAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
