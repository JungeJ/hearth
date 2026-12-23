package store

import (
	"context"
	"database/sql"
	"errors"
)

// BurstState is a device's iPhone GPS-burst controller state (migration 0011,
// docs/owntracks-notes.md §7b).
type BurstState struct {
	StartedAt  *int64 // Move mode requested at; nil = no burst running
	Reason     string // "move" | "ping" while a burst runs
	NextAt     int64  // back-off: no weak-evidence burst before this
	Still      int    // bursts in a row that found the phone where it was
	Ignored    int    // bursts in a row the phone never switched to Move mode for
	Day        int64  // UTC day number of Count and GPSSecs
	Count      int    // bursts started that day
	GPSSecs    int64  // seconds spent in Move mode for bursts that day
	LastResult string // "moved" | "still" | "no_fix" | "ignored" ("" = never)
	LastAt     *int64 // when the last burst ended
	LastSecs   *int64 // how long it ran
	LastMode   *int   // OwnTracks "m" of the latest post

	// GPS while moving (migration 0012).
	SessionSince *int64  // running since; nil = none
	SessLat      float64 // where movement was last confirmed
	SessLon      float64
	SessAcc      float64
	SessMovingAt int64 // when movement was last confirmed
	SessLastAt   int64 // latest Move-mode report of the session
	SessSecs     int64 // session seconds that day (Day)
	SessCount    int   // sessions started that day
	SessDisp     int   // locatorDisplacement last sent in the session (migration 0013; 0 = none)

	// Trip check (migration 0014): where the session started and the farthest GPS fix from there.
	SessStartLat, SessStartLon float64
	SessFar                    float64

	// Android move phase (migration 0015): Move mode during a confirmed chain trip.
	MoveSince    *int64 // Move mode wanted since; nil = off
	MoveIv       int    // moveModeLocatorInterval sent; -1 = not again this trip
	MoveOK       bool   // a post confirmed Move mode
	MoveRevertAt *int64 // Significant mode pending since (until a post confirms it)
	MoveAlertAt  *int64 // lost-contact alert sent at
	MoveCmdRec   int64  // recorded_at of the post whose answer carried the last mode command
	MoveEndAt    int64  // when the last Move phase ended
	MoveEndLat   *float64
	MoveEndLon   *float64 // where it ended for a stop within a trip (nil = no restart distance needed)
	MoveCmdAt    int64    // server time of the last mode command

	// Android departures (migration 0016).
	MotionAt int64 // latest motion-sensor report (t:"m"), server time
	Watch    int   // > 0: the phone has the short locatorInterval (sends of the normal one still due)
	AskAt    int64 // when a chain last asked for a fix
}

// GetBurstState reads the controller state of a device.
func (s *Store) GetBurstState(ctx context.Context, deviceID string) (*BurstState, error) {
	var b BurstState
	var started, lastAt, lastSecs, mode sql.NullInt64
	var reason, result sql.NullString
	var since sql.NullInt64
	var slat, slon, sacc, s0lat, s0lon sql.NullFloat64
	var mvSince, mvRevert, mvAlert sql.NullInt64
	var mvEndLat, mvEndLon sql.NullFloat64
	err := s.DB.QueryRowContext(ctx, `SELECT burst_started_at, burst_reason, burst_next_at, burst_still, burst_ignored,
			burst_day, burst_count, burst_gps_secs, burst_last_result, burst_last_at, burst_last_secs, last_mode,
			session_since, session_lat, session_lon, session_acc, session_moving_at, session_last_at, session_secs, session_count, session_disp,
			session_start_lat, session_start_lon, session_far_m,
			chain_move_since, chain_move_iv, chain_move_ok, chain_move_revert_at, chain_move_alert_at, chain_move_cmd_rec, chain_move_end_at, chain_move_end_lat, chain_move_end_lon, chain_move_cmd_at,
			chain_motion_at, chain_watch, chain_ask_at
		FROM devices WHERE id = ?`, deviceID).
		Scan(&started, &reason, &b.NextAt, &b.Still, &b.Ignored, &b.Day, &b.Count, &b.GPSSecs, &result, &lastAt, &lastSecs, &mode,
			&since, &slat, &slon, &sacc, &b.SessMovingAt, &b.SessLastAt, &b.SessSecs, &b.SessCount, &b.SessDisp,
			&s0lat, &s0lon, &b.SessFar,
			&mvSince, &b.MoveIv, &b.MoveOK, &mvRevert, &mvAlert, &b.MoveCmdRec, &b.MoveEndAt, &mvEndLat, &mvEndLon, &b.MoveCmdAt,
			&b.MotionAt, &b.Watch, &b.AskAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	b.StartedAt, b.LastAt, b.LastSecs = scanNullInt(started), scanNullInt(lastAt), scanNullInt(lastSecs)
	b.SessionSince = scanNullInt(since)
	b.MoveSince, b.MoveRevertAt, b.MoveAlertAt = scanNullInt(mvSince), scanNullInt(mvRevert), scanNullInt(mvAlert)
	if mvEndLat.Valid && mvEndLon.Valid {
		b.MoveEndLat, b.MoveEndLon = &mvEndLat.Float64, &mvEndLon.Float64
	}
	b.SessLat, b.SessLon, b.SessAcc = slat.Float64, slon.Float64, sacc.Float64
	b.SessStartLat, b.SessStartLon = s0lat.Float64, s0lon.Float64
	if reason.Valid {
		b.Reason = reason.String
	}
	if result.Valid {
		b.LastResult = result.String
	}
	if mode.Valid {
		m := int(mode.Int64)
		b.LastMode = &m
	}
	return &b, nil
}

// SaveBurstState writes the controller state of a device.
func (s *Store) SaveBurstState(ctx context.Context, deviceID string, b *BurstState) error {
	var mode any
	if b.LastMode != nil {
		mode = *b.LastMode
	}
	var slat, slon, sacc, s0lat, s0lon any
	if b.SessionSince != nil {
		slat, slon, sacc = b.SessLat, b.SessLon, b.SessAcc
		s0lat, s0lon = b.SessStartLat, b.SessStartLon
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE devices SET burst_started_at = ?, burst_reason = ?, burst_next_at = ?,
			burst_still = ?, burst_ignored = ?, burst_day = ?, burst_count = ?, burst_gps_secs = ?, burst_last_result = ?,
			burst_last_at = ?, burst_last_secs = ?, last_mode = ?, session_since = ?, session_lat = ?, session_lon = ?,
			session_acc = ?, session_moving_at = ?, session_last_at = ?, session_secs = ?, session_count = ?, session_disp = ?,
			session_start_lat = ?, session_start_lon = ?, session_far_m = ?,
			chain_move_since = ?, chain_move_iv = ?, chain_move_ok = ?, chain_move_revert_at = ?, chain_move_alert_at = ?,
			chain_move_cmd_rec = ?, chain_move_end_at = ?, chain_move_end_lat = ?, chain_move_end_lon = ?,
			chain_move_cmd_at = ?, chain_motion_at = ?, chain_watch = ?, chain_ask_at = ? WHERE id = ?`,
		b.StartedAt, emptyToNil(b.Reason), b.NextAt, b.Still, b.Ignored, b.Day, b.Count, b.GPSSecs, emptyToNil(b.LastResult),
		b.LastAt, b.LastSecs, mode, b.SessionSince, slat, slon, sacc, b.SessMovingAt, b.SessLastAt, b.SessSecs, b.SessCount,
		b.SessDisp, s0lat, s0lon, b.SessFar,
		b.MoveSince, b.MoveIv, b.MoveOK, b.MoveRevertAt, b.MoveAlertAt, b.MoveCmdRec, b.MoveEndAt, b.MoveEndLat, b.MoveEndLon, b.MoveCmdAt,
		b.MotionAt, b.Watch, b.AskAt, deviceID)
	return err
}

// LostMoveDevice is an Android phone in a server-requested Move mode (or not yet confirmed out of it)
// that has not posted since.
type LostMoveDevice struct {
	DeviceID, UserID, FamilyID string
	LastAt                     int64
}

// ListLostMoveDevices returns phones in a server-requested Move mode, or not yet confirmed out of
// one, whose latest post (of any kind) is older than before, that got no lost-contact alert yet and
// still have a valid token.
func (s *Store) ListLostMoveDevices(ctx context.Context, before int64) ([]LostMoveDevice, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT d.id, d.user_id, m.family_id, d.last_seen_at
		FROM devices d JOIN memberships m ON m.user_id = d.user_id
		WHERE (d.chain_move_since IS NOT NULL OR d.chain_move_revert_at IS NOT NULL)
		AND d.chain_move_alert_at IS NULL AND d.last_seen_at < ?
		AND EXISTS (SELECT 1 FROM device_tokens t WHERE t.device_id = d.id AND t.revoked_at IS NULL)`, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LostMoveDevice
	for rows.Next() {
		var d LostMoveDevice
		if err := rows.Scan(&d.DeviceID, &d.UserID, &d.FamilyID, &d.LastAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// MarkMoveAlert records that the lost-contact alert for a device was sent (only while Move mode is
// still requested, so a phone that came back meanwhile is not marked).
func (s *Store) MarkMoveAlert(ctx context.Context, deviceID string, at int64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE devices SET chain_move_alert_at = ?
		WHERE id = ? AND (chain_move_since IS NOT NULL OR chain_move_revert_at IS NOT NULL)
		AND chain_move_alert_at IS NULL`, at, deviceID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// GetLastGoodLocation returns the member's newest shown point with an accuracy of at most maxAcc
// metres (a GPS-grade fix, or a point pinned to one). ErrNotFound when there is none.
func (s *Store) GetLastGoodLocation(ctx context.Context, userID string, maxAcc float64) (*Location, error) {
	return scanLocation(s.DB.QueryRowContext(ctx,
		`SELECT `+locationCols+` FROM locations WHERE user_id = ? AND coarse = 0 AND accuracy_m IS NOT NULL
		 AND accuracy_m <= ? ORDER BY recorded_at DESC LIMIT 1`, userID, maxAcc))
}

// ResolvePending settles the member's points that waited for a GPS burst: reveal shows them (the
// burst found no fix), otherwise they stay hidden for good (a GPS fix replaced them).
func (s *Store) ResolvePending(ctx context.Context, userID string, reveal bool) (int64, error) {
	to := 1
	if reveal {
		to = 0
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE locations SET coarse = ? WHERE user_id = ? AND coarse = 2`, to, userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RevealStalePending shows points that have waited for a burst since before the given time (the
// phone went quiet mid-burst) and returns the members concerned.
func (s *Store) RevealStalePending(ctx context.Context, before int64) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT user_id FROM locations WHERE coarse = 2 AND server_at < ?`, before)
	if err != nil {
		return nil, err
	}
	users, err := scanUserIDs(rows)
	if err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, nil
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE locations SET coarse = 0 WHERE coarse = 2 AND server_at < ?`, before); err != nil {
		return nil, err
	}
	return users, nil
}

// coarseValue is the locations.coarse value stored for a point.
func coarseValue(p *Location) int {
	switch {
	case p.Coarse:
		return 1
	case p.Pending:
		return 2
	}
	return 0
}

func scanUserIDs(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var users []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}
