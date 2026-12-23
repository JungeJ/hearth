package store

import (
	"context"
	"database/sql"
	"errors"
)

const locationCols = `id, user_id, lat, lon, accuracy_m, speed_mps, heading_deg, altitude_m, battery_pct,
	battery_charging, recorded_at, server_at, source, stationary, idempotency_key`

func scanLocation(row interface{ Scan(...any) error }) (*Location, error) {
	var l Location
	var acc, spd, hdg, alt sql.NullFloat64
	var batt, chg sql.NullInt64
	var stat int
	err := row.Scan(&l.ID, &l.UserID, &l.Lat, &l.Lon, &acc, &spd, &hdg, &alt, &batt, &chg,
		&l.RecordedAt, &l.ServerAt, &l.Source, &stat, &l.IdempotencyKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	l.AccuracyM = scanNullFloat(acc)
	l.SpeedMps = scanNullFloat(spd)
	l.HeadingDeg = scanNullFloat(hdg)
	l.AltitudeM = scanNullFloat(alt)
	l.BatteryPct = scanNullInt(batt)
	l.Stationary = stat != 0
	if chg.Valid {
		b := chg.Int64 != 0
		l.BatteryCharging = &b
	}
	return &l, nil
}

// PointEffects are the side effects of the newest point of a batch (place events, feed entries,
// member state, ping fulfilment). They commit in the same transaction as the points.
type PointEffects struct {
	PlaceEvents   []*PlaceEvent
	Notifications []*Notification // IDs are filled in on commit
	State         *MemberState    // LastLocationID is filled in on commit
	FulfilPings   bool
}

// InsertLocations inserts points idempotently. Returns (accepted, deduped).
func (s *Store) InsertLocations(ctx context.Context, userID string, points []Location) (int, int, error) {
	accepted, deduped, _, err := s.InsertLocationsWithEffects(ctx, userID, points, nil)
	return accepted, deduped, err
}

// InsertLocationsWithEffects inserts points idempotently and, in the same transaction, applies eff
// when the LAST point of the slice was newly inserted (a deduped retry applies nothing, because the
// first attempt either committed everything or nothing). Returns (accepted, deduped, applied).
func (s *Store) InsertLocationsWithEffects(ctx context.Context, userID string, points []Location, eff *PointEffects) (int, int, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, TxTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, false, err
	}
	defer func() { _ = tx.Rollback() }()
	accepted, deduped := 0, 0
	var lastID int64
	lastNew := false
	for i, p := range points {
		charging := 0
		if p.BatteryCharging != nil && *p.BatteryCharging {
			charging = 1
		}
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO locations
			(user_id, lat, lon, accuracy_m, speed_mps, heading_deg, altitude_m, battery_pct, battery_charging,
			 recorded_at, server_at, source, stationary, idempotency_key, wifi_hash, raw_lat, raw_lon, coarse)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			userID, p.Lat, p.Lon, p.AccuracyM, p.SpeedMps, p.HeadingDeg, p.AltitudeM, p.BatteryPct, charging,
			p.RecordedAt, p.ServerAt, p.Source, boolInt(p.Stationary), p.IdempotencyKey,
			emptyToNil(p.WifiHash), p.RawLat, p.RawLon, coarseValue(&p))
		if err != nil {
			return 0, 0, false, err
		}
		n, _ := res.RowsAffected()
		if n == 1 {
			accepted++
			if i == len(points)-1 {
				lastNew = true
				lastID, _ = res.LastInsertId()
			}
		} else {
			deduped++
		}
	}
	applied := false
	if eff != nil && lastNew {
		if err := applyEffects(ctx, tx, eff, lastID); err != nil {
			return 0, 0, false, err
		}
		applied = true
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, false, err
	}
	return accepted, deduped, applied, nil
}

func applyEffects(ctx context.Context, tx *sql.Tx, eff *PointEffects, locID int64) error {
	for _, e := range eff.PlaceEvents {
		if _, err := tx.ExecContext(ctx, `INSERT INTO place_events (place_id, user_id, kind, occurred_at, lat, lon)
			VALUES (?,?,?,?,?,?)`, e.PlaceID, e.UserID, e.Kind, e.OccurredAt, e.Lat, e.Lon); err != nil {
			return err
		}
	}
	for _, n := range eff.Notifications {
		res, err := tx.ExecContext(ctx, `INSERT INTO notifications (family_id, actor_user_id, kind, message, payload, created_at)
			VALUES (?,?,?,?,?,?)`, n.FamilyID, n.ActorUserID, n.Kind, n.Message, n.Payload, n.CreatedAt)
		if err != nil {
			return err
		}
		if n.ID, err = res.LastInsertId(); err != nil {
			return err
		}
	}
	if m := eff.State; m != nil {
		m.LastLocationID = &locID
		if _, err := tx.ExecContext(ctx, `INSERT INTO member_states (user_id, state, current_place_id, stationary_since, last_location_id, updated_at)
			VALUES (?,?,?,?,?,?)
			ON CONFLICT(user_id) DO UPDATE SET state=excluded.state, current_place_id=excluded.current_place_id,
				stationary_since=excluded.stationary_since, last_location_id=excluded.last_location_id, updated_at=excluded.updated_at`,
			m.UserID, m.State, m.CurrentPlaceID, m.StationarySince, m.LastLocationID, m.UpdatedAt); err != nil {
			return err
		}
		if eff.FulfilPings {
			if _, err := tx.ExecContext(ctx, `UPDATE ping_requests SET fulfilled_at = ? WHERE target_user_id = ? AND fulfilled_at IS NULL`,
				m.UpdatedAt, m.UserID); err != nil {
				return err
			}
		}
	}
	return nil
}

// GetLastLocation returns the member's newest usable point; coarse points never count.
func (s *Store) GetLastLocation(ctx context.Context, userID string) (*Location, error) {
	return scanLocation(s.DB.QueryRowContext(ctx,
		`SELECT `+locationCols+` FROM locations WHERE user_id = ? AND coarse = 0 ORDER BY recorded_at DESC LIMIT 1`, userID))
}

// GetLastBattery returns the most recent reported battery percentage (may be nil). A coarse point
// still carries a valid battery reading, so it counts here.
func (s *Store) GetLastBattery(ctx context.Context, userID string) (*int64, error) {
	var v int64
	err := s.DB.QueryRowContext(ctx,
		`SELECT battery_pct FROM locations WHERE user_id = ? AND battery_pct IS NOT NULL ORDER BY recorded_at DESC LIMIT 1`, userID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// GetHistory returns the user's usable points in [from, to) (to is exclusive, like a day's
// end). Coarse points are left out.
func (s *Store) GetHistory(ctx context.Context, userID string, from, to int64) ([]*Location, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+locationCols+` FROM locations
		WHERE user_id = ? AND coarse = 0 AND recorded_at >= ? AND recorded_at < ? ORDER BY recorded_at`, userID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Location
	for rows.Next() {
		l, err := scanLocation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) DeleteLocationsRange(ctx context.Context, userID string, from, to int64) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM locations WHERE user_id = ? AND recorded_at >= ? AND recorded_at <= ?`, userID, from, to)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---- places ----

const placeCols = `id, family_id, name, lat, lon, radius_m, icon, created_by, created_at, audience`

func scanPlace(row interface{ Scan(...any) error }) (*Place, error) {
	var p Place
	err := row.Scan(&p.ID, &p.FamilyID, &p.Name, &p.Lat, &p.Lon, &p.RadiusM, &p.Icon, &p.CreatedBy, &p.CreatedAt, &p.Audience)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.MemberIDs = []string{}
	return &p, nil
}

func normAudience(p *Place) string {
	if p.Audience == "some" {
		return "some"
	}
	return "all"
}

// writePlaceMembers replaces the place's member list ('all' keeps none).
func writePlaceMembers(ctx context.Context, tx *sql.Tx, p *Place) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM place_members WHERE place_id = ?`, p.ID); err != nil {
		return err
	}
	if normAudience(p) != "some" {
		return nil
	}
	for _, id := range p.MemberIDs {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO place_members (place_id, user_id) VALUES (?,?)`, p.ID, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CreatePlace(ctx context.Context, p *Place) error {
	ctx, cancel := context.WithTimeout(ctx, TxTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	p.Audience = normAudience(p)
	if _, err := tx.ExecContext(ctx, `INSERT INTO places (id, family_id, name, lat, lon, radius_m, icon, created_by, created_at, audience)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, p.ID, p.FamilyID, p.Name, p.Lat, p.Lon, p.RadiusM, p.Icon, p.CreatedBy, p.CreatedAt, p.Audience); err != nil {
		return err
	}
	if err := writePlaceMembers(ctx, tx, p); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetPlace(ctx context.Context, id string) (*Place, error) {
	p, err := scanPlace(s.DB.QueryRowContext(ctx, `SELECT `+placeCols+` FROM places WHERE id = ?`, id))
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id FROM place_members WHERE place_id = ? ORDER BY user_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		p.MemberIDs = append(p.MemberIDs, u)
	}
	return p, rows.Err()
}

func (s *Store) ListPlaces(ctx context.Context, familyID string) ([]*Place, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+placeCols+` FROM places WHERE family_id = ? ORDER BY name`, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Place
	byID := map[string]*Place{}
	for rows.Next() {
		p, err := scanPlace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
		byID[p.ID] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	mrows, err := s.DB.QueryContext(ctx, `SELECT pm.place_id, pm.user_id FROM place_members pm
		JOIN places p ON p.id = pm.place_id WHERE p.family_id = ? ORDER BY pm.user_id`, familyID)
	if err != nil {
		return nil, err
	}
	defer mrows.Close()
	for mrows.Next() {
		var pid, uid string
		if err := mrows.Scan(&pid, &uid); err != nil {
			return nil, err
		}
		if p := byID[pid]; p != nil {
			p.MemberIDs = append(p.MemberIDs, uid)
		}
	}
	return out, mrows.Err()
}

func (s *Store) UpdatePlace(ctx context.Context, p *Place) error {
	ctx, cancel := context.WithTimeout(ctx, TxTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	p.Audience = normAudience(p)
	if _, err := tx.ExecContext(ctx, `UPDATE places SET name = ?, lat = ?, lon = ?, radius_m = ?, icon = ?, audience = ? WHERE id = ?`,
		p.Name, p.Lat, p.Lon, p.RadiusM, p.Icon, p.Audience, p.ID); err != nil {
		return err
	}
	if err := writePlaceMembers(ctx, tx, p); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearPlaceStateForNonMembers resets member_states.current_place_id for everyone who is currently
// inside p but no longer in its audience. It writes no place event and no notification; the ids of the
// members whose state changed are returned so the caller can broadcast.
func (s *Store) ClearPlaceStateForNonMembers(ctx context.Context, p *Place, now int64) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id FROM member_states WHERE current_place_id = ?`, p.ID)
	if err != nil {
		return nil, err
	}
	var cleared []string
	var ids []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, u)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, u := range ids {
		if p.AppliesTo(u) {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE member_states SET current_place_id = NULL, updated_at = ? WHERE user_id = ?`, now, u); err != nil {
			return nil, err
		}
		cleared = append(cleared, u)
	}
	return cleared, nil
}

func (s *Store) DeletePlace(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM places WHERE id = ?`, id)
	return err
}

// ---- member state ----

func (s *Store) GetMemberState(ctx context.Context, userID string) (*MemberState, error) {
	var m MemberState
	var place *string
	var since, lastLoc sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT user_id, state, current_place_id, stationary_since, last_location_id, updated_at
		FROM member_states WHERE user_id = ?`, userID).Scan(&m.UserID, &m.State, &place, &since, &lastLoc, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.CurrentPlaceID = place
	m.StationarySince = scanNullInt(since)
	m.LastLocationID = scanNullInt(lastLoc)
	return &m, nil
}

func (s *Store) UpsertMemberState(ctx context.Context, m *MemberState) error {
	var place *string
	place = m.CurrentPlaceID
	_, err := s.DB.ExecContext(ctx, `INSERT INTO member_states (user_id, state, current_place_id, stationary_since, last_location_id, updated_at)
		VALUES (?,?,?,?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET state=excluded.state, current_place_id=excluded.current_place_id,
			stationary_since=excluded.stationary_since, last_location_id=excluded.last_location_id, updated_at=excluded.updated_at`,
		m.UserID, m.State, place, m.StationarySince, m.LastLocationID, m.UpdatedAt)
	return err
}

// ---- place events ----

func (s *Store) InsertPlaceEvent(ctx context.Context, e *PlaceEvent) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO place_events (place_id, user_id, kind, occurred_at, lat, lon)
		VALUES (?,?,?,?,?,?)`, e.PlaceID, e.UserID, e.Kind, e.OccurredAt, e.Lat, e.Lon)
	return err
}

func (s *Store) ListPlaceEventsForUser(ctx context.Context, userID string, from, to int64) ([]*PlaceEvent, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, place_id, user_id, kind, occurred_at, lat, lon
		FROM place_events WHERE user_id = ? AND occurred_at >= ? AND occurred_at <= ? ORDER BY occurred_at`, userID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*PlaceEvent
	for rows.Next() {
		var e PlaceEvent
		if err := rows.Scan(&e.ID, &e.PlaceID, &e.UserID, &e.Kind, &e.OccurredAt, &e.Lat, &e.Lon); err != nil {
			return nil, err
		}
		out = append(out, &e)
	}
	return out, rows.Err()
}

// ---- ping ----

func (s *Store) InsertPing(ctx context.Context, p *PingRequest) error {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO ping_requests (target_user_id, requested_by, created_at, expires_at)
		VALUES (?,?,?,?)`, p.TargetUserID, p.RequestedBy, p.CreatedAt, p.ExpiresAt)
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	return nil
}

// GetPing returns one ping request by id.
func (s *Store) GetPing(ctx context.Context, id int64) (*PingRequest, error) {
	var p PingRequest
	var ful sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT id, target_user_id, requested_by, created_at, expires_at, fulfilled_at
		FROM ping_requests WHERE id = ?`, id).Scan(&p.ID, &p.TargetUserID, &p.RequestedBy, &p.CreatedAt, &p.ExpiresAt, &ful)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.FulfilledAt = scanNullInt(ful)
	return &p, nil
}

func (s *Store) PendingPing(ctx context.Context, targetUserID string, now int64) (*PingRequest, error) {
	var p PingRequest
	var ful sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT id, target_user_id, requested_by, created_at, expires_at, fulfilled_at
		FROM ping_requests WHERE target_user_id = ? AND fulfilled_at IS NULL AND expires_at > ? ORDER BY created_at LIMIT 1`,
		targetUserID, now).Scan(&p.ID, &p.TargetUserID, &p.RequestedBy, &p.CreatedAt, &p.ExpiresAt, &ful)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.FulfilledAt = scanNullInt(ful)
	return &p, nil
}

func (s *Store) FulfillPings(ctx context.Context, targetUserID string, now int64) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE ping_requests SET fulfilled_at = ?
		WHERE target_user_id = ? AND fulfilled_at IS NULL`, now, targetUserID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
