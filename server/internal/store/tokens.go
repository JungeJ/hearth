package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

func (s *Store) CreateRefreshToken(ctx context.Context, t *RefreshToken) error {
	var rotated *string
	rotated = t.RotatedFrom
	_, err := s.DB.ExecContext(ctx, `INSERT INTO refresh_tokens (id, user_id, token_hash, expires_at, rotated_from, revoked, created_at)
		VALUES (?,?,?,?,?,?,?)`, t.ID, t.UserID, t.TokenHash, t.ExpiresAt, rotated, boolInt(t.Revoked), t.CreatedAt)
	return err
}

func (s *Store) GetRefreshTokenByHash(ctx context.Context, hash string) (*RefreshToken, error) {
	return scanRefreshToken(s.DB.QueryRowContext(ctx, `SELECT `+refreshCols+` FROM refresh_tokens WHERE token_hash = ?`, hash))
}

const refreshCols = `id, user_id, token_hash, expires_at, rotated_from, revoked, created_at, replaced_by, rotated_at`

func scanRefreshToken(row interface{ Scan(...any) error }) (*RefreshToken, error) {
	var t RefreshToken
	var rotated, replaced sql.NullString
	var rotatedAt sql.NullInt64
	var revoked int
	err := row.Scan(&t.ID, &t.UserID, &t.TokenHash, &t.ExpiresAt, &rotated, &revoked, &t.CreatedAt, &replaced, &rotatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.RotatedFrom = nullString(rotated)
	t.ReplacedBy = nullString(replaced)
	t.RotatedAt = scanNullInt(rotatedAt)
	t.Revoked = revoked != 0
	return &t, nil
}

// RotateResult is the outcome of RotateRefreshToken.
type RotateResult int

const (
	RotateOK      RotateResult = iota // old token revoked, successor stored
	RotateGrace                       // old token was rotated < grace ago: a fresh sibling was stored, nothing else revoked
	RotateInvalid                     // unknown, expired, or revoked by logout / password reset
	RotateReuse                       // rotated earlier than the grace window ago: probable theft
)

// RotateRefreshToken atomically exchanges the refresh token with hash oldHash for next (a new,
// unsaved token). The check-and-revoke is a single UPDATE ... WHERE revoked = 0 and the successor
// insert is in the same transaction, so a failure leaves the old token usable and two concurrent
// requests cannot both rotate it. A token that was rotated within the last graceSec seconds yields a
// fresh sibling successor (so two tabs, or a lost response, don't log the user out).
func (s *Store) RotateRefreshToken(ctx context.Context, oldHash string, next *RefreshToken, now, graceSec int64) (RotateResult, *RefreshToken, error) {
	ctx, cancel := context.WithTimeout(ctx, TxTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return RotateInvalid, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE refresh_tokens SET revoked = 1, replaced_by = ?, rotated_at = ?
		WHERE token_hash = ? AND revoked = 0 AND expires_at >= ?`, next.ID, now, oldHash, now)
	if err != nil {
		return RotateInvalid, nil, err
	}
	n, _ := res.RowsAffected()
	old, err := scanRefreshToken(tx.QueryRowContext(ctx, `SELECT `+refreshCols+` FROM refresh_tokens WHERE token_hash = ?`, oldHash))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return RotateInvalid, nil, nil
		}
		return RotateInvalid, nil, err
	}
	result := RotateOK
	if n == 0 {
		switch {
		case !old.Revoked: // not revoked, so it must be expired
			return RotateInvalid, old, nil
		case old.ReplacedBy == nil || old.RotatedAt == nil:
			return RotateInvalid, old, nil
		case now-*old.RotatedAt > graceSec:
			return RotateReuse, old, nil
		case old.ExpiresAt < now:
			return RotateInvalid, old, nil
		}
		result = RotateGrace
	}
	next.UserID = old.UserID
	next.RotatedFrom = &old.ID
	if _, err := tx.ExecContext(ctx, `INSERT INTO refresh_tokens (id, user_id, token_hash, expires_at, rotated_from, revoked, created_at)
		VALUES (?,?,?,?,?,0,?)`, next.ID, next.UserID, next.TokenHash, next.ExpiresAt, next.RotatedFrom, next.CreatedAt); err != nil {
		return RotateInvalid, nil, err
	}
	if err := tx.Commit(); err != nil {
		return RotateInvalid, nil, err
	}
	return result, old, nil
}

func (s *Store) RevokeToken(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE refresh_tokens SET revoked = 1, replaced_by = NULL WHERE id = ?`, id)
	return err
}

func (s *Store) RevokeAllForUser(ctx context.Context, userID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE refresh_tokens SET revoked = 1, replaced_by = NULL WHERE user_id = ?`, userID)
	return err
}

func (s *Store) DeleteExpiredTokens(ctx context.Context, now int64) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM refresh_tokens WHERE expires_at < ?`, now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Prune batching: one huge DELETE holds SQLite's single write lock past busy_timeout and makes
// ingest fail, so each table is trimmed pruneBatch rows at a time with a short pause in between.
var (
	pruneBatch = 5000
	prunePause = 25 * time.Millisecond
	pruneHook  func(table string) // tests: called once per DELETE statement
)

// deleteBatched runs `DELETE FROM table WHERE rowid IN (SELECT rowid FROM table WHERE <cond> LIMIT n)`
// until nothing is left to delete; returns the total number of rows removed.
func (s *Store) deleteBatched(ctx context.Context, table, cond string, args ...any) (int64, error) {
	// #nosec G202 -- table and cond are compile-time constants of Prune, never user input
	q := `DELETE FROM ` + table + ` WHERE rowid IN (SELECT rowid FROM ` + table + ` WHERE ` + cond + ` LIMIT ?)`
	args = append(args, pruneBatch)
	var total int64
	for {
		res, err := s.DB.ExecContext(ctx, q, args...)
		if err != nil {
			return total, err
		}
		if pruneHook != nil {
			pruneHook(table)
		}
		n, _ := res.RowsAffected()
		total += n
		if n < int64(pruneBatch) {
			return total, nil
		}
		select {
		case <-ctx.Done():
			return total, ctx.Err()
		case <-time.After(prunePause):
		}
	}
}

// Prune applies retention: locations and place events per user (shortest non-zero family retention,
// 0 = keep), notifications per family, then pings and expired tokens. Returns counts per table.
func (s *Store) Prune(ctx context.Context, now int64, defaultDays int) (map[string]int64, error) {
	out := map[string]int64{}

	// Per-user retention: the shortest non-zero family retention wins; 0 means "keep everything".
	// A member whose families are all 0 is never pruned; a user in no family uses defaultDays.
	var def any
	if defaultDays > 0 {
		def = defaultDays
	}
	var err error

	out["locations"], err = s.deleteBatched(ctx, "locations",
		`recorded_at < ? - (COALESCE((SELECT MIN(f.retention_days) FROM memberships m
			JOIN families f ON f.id = m.family_id WHERE m.user_id = locations.user_id AND f.retention_days > 0),
			CASE WHEN EXISTS (SELECT 1 FROM memberships m2 WHERE m2.user_id = locations.user_id) THEN NULL ELSE ? END)) * 86400`, now, def)
	if err != nil {
		return nil, err
	}

	out["place_events"], err = s.deleteBatched(ctx, "place_events",
		`occurred_at < ? - (COALESCE((SELECT MIN(f.retention_days) FROM memberships m
			JOIN families f ON f.id = m.family_id WHERE m.user_id = place_events.user_id AND f.retention_days > 0),
			CASE WHEN EXISTS (SELECT 1 FROM memberships m2 WHERE m2.user_id = place_events.user_id) THEN NULL ELSE ? END)) * 86400`, now, def)
	if err != nil {
		return nil, err
	}

	// Feed: each family's own retention (0 = keep).
	out["notifications"], err = s.deleteBatched(ctx, "notifications",
		`family_id IN (SELECT id FROM families WHERE retention_days > 0 AND notifications.created_at < ? - retention_days * 86400)`, now)
	if err != nil {
		return nil, err
	}

	if out["ping_requests"], err = s.deleteBatched(ctx, "ping_requests", `expires_at < ?`, now); err != nil {
		return nil, err
	}
	if out["wifi_sightings"], err = s.deleteBatched(ctx, "wifi_sightings", `seen_at < ?`, now-WifiSightingDays*86400); err != nil {
		return nil, err
	}
	if out["refresh_tokens"], err = s.deleteBatched(ctx, "refresh_tokens", `expires_at < ?`, now); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) Stats(ctx context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	for name, q := range map[string]string{
		"users":         `SELECT COUNT(1) FROM users`,
		"families":      `SELECT COUNT(1) FROM families`,
		"locations":     `SELECT COUNT(1) FROM locations`,
		"places":        `SELECT COUNT(1) FROM places`,
		"events":        `SELECT COUNT(1) FROM place_events`,
		"notifications": `SELECT COUNT(1) FROM notifications`,
	} {
		var n int64
		if err := s.DB.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return nil, err
		}
		out[name] = n
	}
	return out, nil
}
