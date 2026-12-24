package store

import "context"

// SilentPhone is an Android phone whose OwnTracks has not posted for a while.
type SilentPhone struct {
	DeviceID, UserID, FamilyID string
	TZ                         string // the member's time zone
	LastAt                     int64  // latest post of any kind
}

// ListSilentAndroidPhones returns Android phones whose latest OwnTracks post is older than before and
// whose member was not told about this silence yet (nor got the Move-mode lost-contact alert for it).
// Phones without a valid token, or that never posted with it, and members who paused sharing are left
// out. The token's last use counts, not devices.last_seen_at, which the web app also updates.
func (s *Store) ListSilentAndroidPhones(ctx context.Context, before int64) ([]SilentPhone, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT d.id, d.user_id, MIN(m.family_id), u.tz, MAX(t.last_used_at) AS last_at
		FROM devices d
		JOIN users u ON u.id = d.user_id
		JOIN memberships m ON m.user_id = d.user_id
		JOIN device_tokens t ON t.device_id = d.id AND t.revoked_at IS NULL
		WHERE d.platform = 'owntracks-android'
		GROUP BY d.id
		HAVING MAX(m.sharing_paused) = 0 AND last_at < ? AND last_at > d.silent_alert_for
		AND last_at > COALESCE(d.chain_move_alert_at, 0)`, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SilentPhone
	for rows.Next() {
		var p SilentPhone
		if err := rows.Scan(&p.DeviceID, &p.UserID, &p.FamilyID, &p.TZ, &p.LastAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// MarkSilentAlert records that the member was told about the silence after lastAt. false when that
// was already done.
func (s *Store) MarkSilentAlert(ctx context.Context, deviceID string, lastAt int64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE devices SET silent_alert_for = ? WHERE id = ? AND silent_alert_for < ?`,
		lastAt, deviceID, lastAt)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
