package store

import (
	"context"
	"database/sql"
	"errors"
)

func (s *Store) InsertNotification(ctx context.Context, n *Notification) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO notifications (family_id, actor_user_id, kind, message, payload, created_at)
		VALUES (?,?,?,?,?,?)`, n.FamilyID, n.ActorUserID, n.Kind, n.Message, n.Payload, n.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

type FeedRow struct {
	Notification
	ActorName string
}

func (s *Store) ListNotifications(ctx context.Context, familyID string, since int64, limit int) ([]*FeedRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT n.id, n.family_id, n.actor_user_id, n.kind, n.message, n.payload, n.created_at,
		COALESCE(u.display_name, '')
		FROM notifications n LEFT JOIN users u ON u.id = n.actor_user_id
		WHERE n.family_id = ? AND n.created_at > ? ORDER BY n.created_at DESC LIMIT ?`, familyID, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*FeedRow
	for rows.Next() {
		var r FeedRow
		var actor sql.NullString
		if err := rows.Scan(&r.ID, &r.FamilyID, &actor, &r.Kind, &r.Message, &r.Payload, &r.CreatedAt, &r.ActorName); err != nil {
			return nil, err
		}
		r.ActorUserID = nullString(actor)
		out = append(out, &r)
	}
	return out, rows.Err()
}

func (s *Store) GetNotification(ctx context.Context, id int64) (*Notification, error) {
	var n Notification
	var actor sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, family_id, actor_user_id, kind, message, payload, created_at FROM notifications WHERE id = ?`, id).
		Scan(&n.ID, &n.FamilyID, &actor, &n.Kind, &n.Message, &n.Payload, &n.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	n.ActorUserID = nullString(actor)
	return &n, nil
}
