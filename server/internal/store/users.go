package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var ErrNotFound = errors.New("not found")

const userCols = `id, username, password_hash, display_name, avatar_color, avatar_path, avatar_version, tz, is_admin, created_at`

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	var admin int
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.AvatarColor,
		&u.AvatarPath, &u.AvatarVersion, &u.TZ, &admin, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.IsAdmin = admin != 0
	return &u, nil
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(ctx context.Context, u *User) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO users
		(id, username, password_hash, display_name, avatar_color, avatar_path, avatar_version, tz, is_admin, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`,
		u.ID, u.Username, u.PasswordHash, u.DisplayName, u.AvatarColor, u.AvatarPath, u.AvatarVersion, u.TZ, boolInt(u.IsAdmin), u.CreatedAt)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrConflict
	}
	return err
}

var ErrConflict = errors.New("conflict")

func (s *Store) GetUser(ctx context.Context, id string) (*User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username = ?`, username))
}

func (s *Store) UpdateUserProfile(ctx context.Context, id, displayName string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET display_name = ? WHERE id = ?`, displayName, id)
	return err
}

func (s *Store) UpdateUserTZ(ctx context.Context, id, tz string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET tz = ? WHERE id = ?`, tz, id)
	return err
}

func (s *Store) UpdateUserAvatar(ctx context.Context, id, path string) (int64, error) {
	if _, err := s.DB.ExecContext(ctx, `UPDATE users SET avatar_path = ?, avatar_version = avatar_version + 1 WHERE id = ?`, path, id); err != nil {
		return 0, err
	}
	var v int64
	err := s.DB.QueryRowContext(ctx, `SELECT avatar_version FROM users WHERE id = ?`, id).Scan(&v)
	return v, err
}

func (s *Store) UserExists(ctx context.Context, id string) (bool, error) {
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM users WHERE id = ?`, id).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) DeleteUser(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	return err
}

func (s *Store) UpdateUserPassword(ctx context.Context, id, hash string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id)
	return err
}

func (s *Store) ListAllUsers(ctx context.Context) ([]*User, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SharedFamilies returns family IDs both users belong to.
func (s *Store) SharedFamilies(ctx context.Context, a, b string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT ma.family_id FROM memberships ma
		JOIN memberships mb ON ma.family_id = mb.family_id
		WHERE ma.user_id = ? AND mb.user_id = ?`, a, b)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func fmtErr(what string, err error) error { return fmt.Errorf("%s: %w", what, err) }
