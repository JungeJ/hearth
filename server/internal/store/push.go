package store

import (
	"context"
	"database/sql"
)

// PushSubscription is one browser Web Push endpoint.
type PushSubscription struct {
	ID       string
	UserID   string
	Endpoint string
	P256dh   string
	Auth     string
	UA       string
}

// UpsertPushSubscription stores a subscription by endpoint; an endpoint already known is
// re-assigned to userID (a browser profile can switch accounts) and its keys are refreshed.
func (s *Store) UpsertPushSubscription(ctx context.Context, p *PushSubscription, now int64) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO push_subscriptions (id, user_id, endpoint, p256dh, auth, ua, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(endpoint) DO UPDATE SET user_id = excluded.user_id, p256dh = excluded.p256dh,
			auth = excluded.auth, ua = excluded.ua`,
		p.ID, p.UserID, p.Endpoint, p.P256dh, p.Auth, p.UA, now)
	return err
}

// DeletePushSubscription removes the user's subscription for endpoint (no error when absent).
func (s *Store) DeletePushSubscription(ctx context.Context, userID, endpoint string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id = ? AND endpoint = ?`, userID, endpoint)
	return err
}

// DeletePushSubscriptionByID prunes a dead subscription (push service answered 404/410).
func (s *Store) DeletePushSubscriptionByID(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE id = ?`, id)
	return err
}

// MarkPushOK records a successful delivery.
func (s *Store) MarkPushOK(ctx context.Context, id string, now int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE push_subscriptions SET last_ok_at = ? WHERE id = ?`, now, id)
	return err
}

// ListFamilyPushSubscriptions returns the subscriptions of every member of familyID except
// excludeUserID ("" excludes nobody).
func (s *Store) ListFamilyPushSubscriptions(ctx context.Context, familyID, excludeUserID string) ([]*PushSubscription, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.id, p.user_id, p.endpoint, p.p256dh, p.auth, p.ua
		FROM push_subscriptions p JOIN memberships m ON m.user_id = p.user_id
		WHERE m.family_id = ? AND p.user_id != ?`, familyID, excludeUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*PushSubscription
	for rows.Next() {
		var p PushSubscription
		if err := rows.Scan(&p.ID, &p.UserID, &p.Endpoint, &p.P256dh, &p.Auth, &p.UA); err != nil {
			return nil, err
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

// PushPrefs are the per-kind Web Push toggles of one user (true = send).
type PushPrefs struct {
	Arrivals bool
	Pings    bool
	Battery  bool
}

// GetPushPrefs returns the user's toggles; everything is on until the user changes something.
func (s *Store) GetPushPrefs(ctx context.Context, userID string) (PushPrefs, error) {
	var a, p, b int
	err := s.DB.QueryRowContext(ctx, `SELECT arrivals, pings, battery FROM push_prefs WHERE user_id = ?`, userID).Scan(&a, &p, &b)
	if err == sql.ErrNoRows {
		return PushPrefs{true, true, true}, nil
	}
	if err != nil {
		return PushPrefs{}, err
	}
	return PushPrefs{a != 0, p != 0, b != 0}, nil
}

func b2i(v bool) int {
	if v {
		return 1
	}
	return 0
}

// SetPushPrefs stores the user's toggles.
func (s *Store) SetPushPrefs(ctx context.Context, userID string, p PushPrefs) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO push_prefs (user_id, arrivals, pings, battery) VALUES (?,?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET arrivals = excluded.arrivals, pings = excluded.pings, battery = excluded.battery`,
		userID, b2i(p.Arrivals), b2i(p.Pings), b2i(p.Battery))
	return err
}

// ListPushSubscriptionsFiltered returns subscriptions of family members (except excludeUserID,
// and only onlyUserID when set) whose owner has not muted `group` ("arrivals", "pings", "battery").
func (s *Store) ListPushSubscriptionsFiltered(ctx context.Context, familyID, excludeUserID, onlyUserID, group string) ([]*PushSubscription, error) {
	col := map[string]string{"arrivals": "arrivals", "pings": "pings", "battery": "battery"}[group]
	if col == "" {
		return nil, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT p.id, p.user_id, p.endpoint, p.p256dh, p.auth, p.ua
		FROM push_subscriptions p JOIN memberships m ON m.user_id = p.user_id
		LEFT JOIN push_prefs pp ON pp.user_id = p.user_id
		WHERE m.family_id = ? AND p.user_id != ? AND (? = '' OR p.user_id = ?) AND COALESCE(pp.`+col+`, 1) = 1`,
		familyID, excludeUserID, onlyUserID, onlyUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*PushSubscription
	for rows.Next() {
		var p PushSubscription
		if err := rows.Scan(&p.ID, &p.UserID, &p.Endpoint, &p.P256dh, &p.Auth, &p.UA); err != nil {
			return nil, err
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

// CountPushSubscriptions returns how many browsers the user has subscribed.
func (s *Store) CountPushSubscriptions(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM push_subscriptions WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

// GetPushLastOK returns last_ok_at for tests/diagnostics.
func (s *Store) GetPushLastOK(ctx context.Context, id string) (*int64, error) {
	var v sql.NullInt64
	if err := s.DB.QueryRowContext(ctx, `SELECT last_ok_at FROM push_subscriptions WHERE id = ?`, id).Scan(&v); err != nil {
		return nil, err
	}
	if !v.Valid {
		return nil, nil
	}
	return &v.Int64, nil
}
