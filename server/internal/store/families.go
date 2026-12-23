package store

import (
	"context"
	"database/sql"
	"errors"
)

const familyCols = `id, name, invite_code_hash, invite_expires_at, retention_days, battery_alert_pct, created_at`

func scanFamily(row interface{ Scan(...any) error }) (*Family, error) {
	var f Family
	err := row.Scan(&f.ID, &f.Name, &f.InviteCodeHash, &f.InviteExpiresAt, &f.RetentionDays, &f.BatteryAlertPct, &f.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (s *Store) CreateFamily(ctx context.Context, f *Family, ownerID string) error {
	ctx, cancel := context.WithTimeout(ctx, TxTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO families (id, name, invite_code_hash, invite_expires_at, retention_days, battery_alert_pct, created_at)
		VALUES (?,?,?,?,?,?,?)`, f.ID, f.Name, f.InviteCodeHash, f.InviteExpiresAt, f.RetentionDays, f.BatteryAlertPct, f.CreatedAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO memberships (user_id, family_id, role, joined_at) VALUES (?,?, 'owner', ?)`,
		ownerID, f.ID, f.CreatedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetFamily(ctx context.Context, id string) (*Family, error) {
	return scanFamily(s.DB.QueryRowContext(ctx, `SELECT `+familyCols+` FROM families WHERE id = ?`, id))
}

func (s *Store) UpdateFamily(ctx context.Context, id, name string, batteryAlertPct int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE families SET name = ?, battery_alert_pct = ? WHERE id = ?`, name, batteryAlertPct, id)
	return err
}

func (s *Store) SetInvite(ctx context.Context, familyID, codeHash string, expiresAt int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE families SET invite_code_hash = ?, invite_expires_at = ? WHERE id = ?`, codeHash, expiresAt, familyID)
	return err
}

func (s *Store) GetFamilyByInviteHash(ctx context.Context, hash string, now int64) (*Family, error) {
	return scanFamily(s.DB.QueryRowContext(ctx,
		`SELECT `+familyCols+` FROM families WHERE invite_code_hash = ? AND invite_code_hash != '' AND invite_expires_at > ?`, hash, now))
}

func (s *Store) ClearInvite(ctx context.Context, familyID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE families SET invite_code_hash = '', invite_expires_at = 0 WHERE id = ?`, familyID)
	return err
}

func (s *Store) GetMembership(ctx context.Context, familyID, userID string) (*Membership, error) {
	var m Membership
	var paused, pausedAt, readAt sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT user_id, family_id, role, sharing_paused, paused_at, feed_read_at, joined_at
		FROM memberships WHERE family_id = ? AND user_id = ?`, familyID, userID).
		Scan(&m.UserID, &m.FamilyID, &m.Role, &paused, &pausedAt, &readAt, &m.JoinedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.SharingPaused = paused.Int64 != 0
	m.PausedAt = scanNullInt(pausedAt)
	if readAt.Valid {
		m.FeedReadAt = readAt.Int64
	}
	return &m, nil
}

func (s *Store) ListMemberships(ctx context.Context, userID string) ([]*Membership, []*Family, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT m.user_id, m.family_id, m.role, m.sharing_paused, m.paused_at, m.feed_read_at, m.joined_at,
		f.id, f.name, f.invite_code_hash, f.invite_expires_at, f.retention_days, f.battery_alert_pct, f.created_at
		FROM memberships m JOIN families f ON f.id = m.family_id WHERE m.user_id = ? ORDER BY m.joined_at`, userID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var ms []*Membership
	var fs []*Family
	for rows.Next() {
		var m Membership
		var p, pa, ra sql.NullInt64
		var f Family
		if err := rows.Scan(&m.UserID, &m.FamilyID, &m.Role, &p, &pa, &ra, &m.JoinedAt,
			&f.ID, &f.Name, &f.InviteCodeHash, &f.InviteExpiresAt, &f.RetentionDays, &f.BatteryAlertPct, &f.CreatedAt); err != nil {
			return nil, nil, err
		}
		m.SharingPaused = p.Int64 != 0
		m.PausedAt = scanNullInt(pa)
		if ra.Valid {
			m.FeedReadAt = ra.Int64
		}
		ms = append(ms, &m)
		fs = append(fs, &f)
	}
	return ms, fs, rows.Err()
}

func (s *Store) ListMembers(ctx context.Context, familyID string) ([]*Membership, []*User, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT m.user_id, m.family_id, m.role, m.sharing_paused, m.paused_at, m.feed_read_at, m.joined_at, `+userCols+`
		FROM memberships m JOIN users u ON u.id = m.user_id WHERE m.family_id = ? ORDER BY m.joined_at`, familyID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var ms []*Membership
	var us []*User
	for rows.Next() {
		var m Membership
		var p, pa, ra sql.NullInt64
		var u User
		var admin int
		if err := rows.Scan(&m.UserID, &m.FamilyID, &m.Role, &p, &pa, &ra, &m.JoinedAt,
			&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.AvatarColor, &u.AvatarPath, &u.AvatarVersion,
			&u.TZ, &admin, &u.CreatedAt); err != nil {
			return nil, nil, err
		}
		m.SharingPaused = p.Int64 != 0
		m.PausedAt = scanNullInt(pa)
		if ra.Valid {
			m.FeedReadAt = ra.Int64
		}
		u.IsAdmin = admin != 0
		ms = append(ms, &m)
		us = append(us, &u)
	}
	return ms, us, rows.Err()
}

func (s *Store) AddMember(ctx context.Context, familyID, userID, role string, now int64) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO memberships (user_id, family_id, role, joined_at) VALUES (?,?,?,?)`,
		userID, familyID, role, now)
	if err != nil && (errors.Is(err, sql.ErrNoRows) || containsUnique(err)) {
		return ErrConflict
	}
	return err
}

func containsUnique(err error) bool {
	return err != nil && (errors.Is(err, ErrConflict) || (len(err.Error()) > 0 && (containsStr(err.Error(), "UNIQUE"))))
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func (s *Store) RemoveMember(ctx context.Context, familyID, userID string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM memberships WHERE family_id = ? AND user_id = ?`, familyID, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetSharingPaused(ctx context.Context, userID string, paused bool, now int64) error {
	var pa *int64
	if paused {
		pa = &now
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE memberships SET sharing_paused = ?, paused_at = ? WHERE user_id = ?`, boolInt(paused), pa, userID)
	return err
}

func (s *Store) SetFeedRead(ctx context.Context, familyID, userID string, at int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE memberships SET feed_read_at = ? WHERE family_id = ? AND user_id = ?`, at, familyID, userID)
	return err
}

func (s *Store) DeleteFamily(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM families WHERE id = ?`, id)
	return err
}

func (s *Store) UnreadCount(ctx context.Context, familyID, userID string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM notifications n
		JOIN memberships m ON m.family_id = n.family_id AND m.user_id = ?
		WHERE n.family_id = ? AND n.created_at > m.feed_read_at`, userID, familyID).Scan(&n)
	return n, err
}

// SetRetention sets a family's history retention in days (0 = keep everything).
func (s *Store) SetRetention(ctx context.Context, id string, days int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE families SET retention_days = ? WHERE id = ?`, days, id)
	return err
}

// CreateUserJoinFamily creates u and makes it a member of the family whose invite code hash is
// inviteHash, consuming the code, atomically (invite-only registration, A6). ErrNotFound means the
// code is unknown, expired or already used; ErrConflict a duplicate username.
func (s *Store) CreateUserJoinFamily(ctx context.Context, u *User, inviteHash string, now int64) (*Family, error) {
	ctx, cancel := context.WithTimeout(ctx, TxTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	fam, err := scanFamily(tx.QueryRowContext(ctx, `SELECT `+familyCols+` FROM families
		WHERE invite_code_hash = ? AND invite_code_hash != '' AND invite_expires_at > ?`, inviteHash, now))
	if err != nil {
		return nil, err
	}
	// The UPDATE is the atomic claim: a concurrent registration with the same code gets 0 rows.
	res, err := tx.ExecContext(ctx, `UPDATE families SET invite_code_hash = '', invite_expires_at = 0
		WHERE id = ? AND invite_code_hash = ?`, fam.ID, inviteHash)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO users
		(id, username, password_hash, display_name, avatar_color, avatar_path, avatar_version, tz, is_admin, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`,
		u.ID, u.Username, u.PasswordHash, u.DisplayName, u.AvatarColor, u.AvatarPath, u.AvatarVersion, u.TZ, boolInt(u.IsAdmin), u.CreatedAt); err != nil {
		if containsUnique(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO memberships (user_id, family_id, role, joined_at) VALUES (?,?, 'member', ?)`,
		u.ID, fam.ID, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	fam.InviteCodeHash, fam.InviteExpiresAt = "", 0
	return fam, nil
}
