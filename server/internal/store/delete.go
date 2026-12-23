package store

import (
	"context"
	"database/sql"
	"errors"
)

// FamilyTransfer records that ownership of a family moved to another member because the owner left.
type FamilyTransfer struct {
	FamilyID   string
	NewOwnerID string
}

// DeleteResult describes what DeleteUserCompletely / RemoveMemberCompletely did, so callers can
// remove files and tell the remaining members.
type DeleteResult struct {
	AvatarPath      string           // avatar file of the deleted user (account deletion only)
	FamiliesLeft    []string         // families the user was a member of (and no longer is)
	FamiliesDeleted []string         // families removed because nobody was left
	Transfers       []FamilyTransfer // ownership moved to the longest-standing remaining member
	PromotedAdminID string           // new server admin when the deleted user was the admin
}

// DeleteUserCompletely removes a user and every trace of them in ONE transaction:
//   - their feed entries (actor) and pings that name them, place events, locations, devices, tokens,
//     push subscriptions, Wi-Fi sightings and states (FK cascade from users);
//   - places.created_by / place_wifi.added_by of the family's remaining places are blanked;
//   - families left without a member are deleted (places, feed, events and invite cascade);
//   - a family whose only owner is the user passes ownership to its longest-standing member, with a
//     feed entry (actor = the new owner) so the members know;
//   - when the user was the server admin the oldest remaining user becomes admin.
//
// The caller removes the avatar file (DeleteResult.AvatarPath). ErrNotFound if the user is unknown.
func (s *Store) DeleteUserCompletely(ctx context.Context, userID string, now int64) (*DeleteResult, error) {
	ctx, cancel := context.WithTimeout(ctx, TxTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res := &DeleteResult{}
	var admin int
	err = tx.QueryRowContext(ctx, `SELECT avatar_path, is_admin FROM users WHERE id = ?`, userID).Scan(&res.AvatarPath, &admin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	fams, err := userFamilies(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	for _, f := range fams {
		if err := leaveFamilyTx(ctx, tx, f, userID, now, res); err != nil {
			return nil, err
		}
	}
	if err := scrubUserTx(ctx, tx, userID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID); err != nil {
		return nil, err
	}
	if admin != 0 {
		if res.PromotedAdminID, err = promoteAdminTx(ctx, tx); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return res, nil
}

// promoteAdminTx makes the oldest user admin when no admin is left; returns that user ("" if none).
func promoteAdminTx(ctx context.Context, tx *sql.Tx) (string, error) {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM users WHERE is_admin = 1`).Scan(&n); err != nil || n > 0 {
		return "", err
	}
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM users ORDER BY created_at, id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `UPDATE users SET is_admin = 1 WHERE id = ?`, id)
	return id, err
}

// RemoveMemberCompletely removes one member from one family (leave / owner removes) and everything
// that tied them to that family: their feed entries and place events there, Wi-Fi sightings, and
// created_by/added_by on its places. The last member leaving deletes the family; an owner leaving
// while others remain passes ownership on. ErrNotFound when they are not a member.
func (s *Store) RemoveMemberCompletely(ctx context.Context, familyID, userID string, now int64) (*DeleteResult, error) {
	ctx, cancel := context.WithTimeout(ctx, TxTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM memberships WHERE family_id = ? AND user_id = ?`, familyID, userID).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	res := &DeleteResult{}
	if err := leaveFamilyTx(ctx, tx, familyID, userID, now, res); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return res, nil
}

func userFamilies(ctx context.Context, tx *sql.Tx, userID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT family_id FROM memberships WHERE user_id = ? ORDER BY joined_at`, userID)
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

func targetLike(userID string) string { return `%"target_user_id":"` + userID + `"%` }

// leaveFamilyTx detaches userID from one family inside tx (see RemoveMemberCompletely).
func leaveFamilyTx(ctx context.Context, tx *sql.Tx, familyID, userID string, now int64, res *DeleteResult) error {
	var role string
	if err := tx.QueryRowContext(ctx, `SELECT role FROM memberships WHERE family_id = ? AND user_id = ?`, familyID, userID).Scan(&role); err != nil {
		return err
	}
	res.FamiliesLeft = append(res.FamiliesLeft, familyID)
	var others int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM memberships WHERE family_id = ? AND user_id != ?`, familyID, userID).Scan(&others); err != nil {
		return err
	}
	if others == 0 {
		// Nobody left: the family goes with its places, feed, events and invite (FK cascade).
		if _, err := tx.ExecContext(ctx, `DELETE FROM families WHERE id = ?`, familyID); err != nil {
			return err
		}
		res.FamiliesDeleted = append(res.FamiliesDeleted, familyID)
		return nil
	}
	// Traces inside the family that stays.
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM notifications WHERE family_id = ? AND (actor_user_id = ? OR payload LIKE ?)`, []any{familyID, userID, targetLike(userID)}},
		{`DELETE FROM place_events WHERE user_id = ? AND place_id IN (SELECT id FROM places WHERE family_id = ?)`, []any{userID, familyID}},
		{`DELETE FROM wifi_sightings WHERE user_id = ? AND place_id IN (SELECT id FROM places WHERE family_id = ?)`, []any{userID, familyID}},
		{`DELETE FROM place_members WHERE user_id = ? AND place_id IN (SELECT id FROM places WHERE family_id = ?)`, []any{userID, familyID}},
		{`UPDATE places SET created_by = '' WHERE family_id = ? AND created_by = ?`, []any{familyID, userID}},
		{`UPDATE place_wifi SET added_by = '' WHERE added_by = ? AND place_id IN (SELECT id FROM places WHERE family_id = ?)`, []any{userID, familyID}},
		{`DELETE FROM memberships WHERE family_id = ? AND user_id = ?`, []any{familyID, userID}},
	} {
		if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
			return err
		}
	}
	if role != "owner" {
		return nil
	}
	var owners int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM memberships WHERE family_id = ? AND role = 'owner'`, familyID).Scan(&owners); err != nil {
		return err
	}
	if owners > 0 {
		return nil
	}
	var next, name string
	if err := tx.QueryRowContext(ctx, `SELECT m.user_id, u.display_name FROM memberships m JOIN users u ON u.id = m.user_id
		WHERE m.family_id = ? ORDER BY m.joined_at, m.user_id LIMIT 1`, familyID).Scan(&next, &name); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE memberships SET role = 'owner' WHERE family_id = ? AND user_id = ?`, familyID, next); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO notifications (family_id, actor_user_id, kind, message, payload, created_at)
		VALUES (?,?,?,?,?,?)`, familyID, next, "owner_changed", name+" is now the family owner", `{}`, now); err != nil {
		return err
	}
	res.Transfers = append(res.Transfers, FamilyTransfer{FamilyID: familyID, NewOwnerID: next})
	return nil
}

// scrubUserTx removes rows that name the user without an FK to cascade from, in every family.
func scrubUserTx(ctx context.Context, tx *sql.Tx, userID string) error {
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM notifications WHERE actor_user_id = ? OR payload LIKE ?`, []any{userID, targetLike(userID)}},
		{`DELETE FROM place_events WHERE user_id = ?`, []any{userID}},
		{`UPDATE places SET created_by = '' WHERE created_by = ?`, []any{userID}},
		{`UPDATE place_wifi SET added_by = '' WHERE added_by = ?`, []any{userID}},
	} {
		if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
			return err
		}
	}
	return nil
}
