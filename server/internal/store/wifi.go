package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"sort"
)

// WifiSightingDays is how long network sightings (suggestions for Wi-Fi anchors) are kept.
const WifiSightingDays = 14

// PlaceWifi is one Wi-Fi network that confirms a place. Only the keyed hash of
// the BSSID is stored; Label is the SSID shown to people.
type PlaceWifi struct {
	PlaceID   string
	BSSIDHash string
	Label     string
	AddedBy   string
	CreatedAt int64
}

// WifiSuggestion is one network name (all its access points) that family phones were on while at a
// place. Key is the opaque id the API uses; Hashes are the keyed BSSID hashes seen there.
type WifiSuggestion struct {
	Key      string
	Label    string
	Hashes   []string
	Points   int64
	LastSeen int64
}

// WifiAnchorGroup is one network name anchored at a place, with every access point added for it.
type WifiAnchorGroup struct {
	Key       string
	Label     string
	Hashes    []string
	AddedBy   string
	CreatedAt int64
}

// WifiKey is the opaque id of a network at a place: a digest of the SSID, or the BSSID hash itself for
// a hidden or empty SSID (those stay one entry per access point).
func WifiKey(label, bssidHash string) string {
	if label == "" {
		return bssidHash
	}
	sum := sha256.Sum256([]byte(label))
	return "n_" + hex.EncodeToString(sum[:])[:20]
}

func emptyToNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Store) ListPlaceWifi(ctx context.Context, placeID string) ([]*PlaceWifi, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT place_id, bssid_hash, label, added_by, created_at
		FROM place_wifi WHERE place_id = ? ORDER BY created_at, bssid_hash`, placeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*PlaceWifi
	for rows.Next() {
		var w PlaceWifi
		if err := rows.Scan(&w.PlaceID, &w.BSSIDHash, &w.Label, &w.AddedBy, &w.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &w)
	}
	return out, rows.Err()
}

// AddPlaceWifi inserts (or relabels) an anchor.
func (s *Store) AddPlaceWifi(ctx context.Context, w *PlaceWifi) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO place_wifi (place_id, bssid_hash, label, added_by, created_at)
		VALUES (?,?,?,?,?) ON CONFLICT(place_id, bssid_hash) DO UPDATE SET label = excluded.label`,
		w.PlaceID, w.BSSIDHash, w.Label, w.AddedBy, w.CreatedAt)
	return err
}

func (s *Store) DeletePlaceWifi(ctx context.Context, placeID, bssidHash string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM place_wifi WHERE place_id = ? AND bssid_hash = ?`, placeID, bssidHash)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// GroupPlaceWifi folds anchor rows into one entry per network name (hidden networks stay per hash).
func GroupPlaceWifi(rows []*PlaceWifi) []*WifiAnchorGroup {
	var out []*WifiAnchorGroup
	idx := map[string]*WifiAnchorGroup{}
	for _, r := range rows {
		k := WifiKey(r.Label, r.BSSIDHash)
		g := idx[k]
		if g == nil {
			g = &WifiAnchorGroup{Key: k, Label: r.Label, AddedBy: r.AddedBy, CreatedAt: r.CreatedAt}
			idx[k] = g
			out = append(out, g)
		}
		g.Hashes = append(g.Hashes, r.BSSIDHash)
		if r.CreatedAt < g.CreatedAt {
			g.CreatedAt, g.AddedBy = r.CreatedAt, r.AddedBy
		}
	}
	return out
}

// AddPlaceWifiAll inserts (or relabels) several anchors at once.
func (s *Store) AddPlaceWifiAll(ctx context.Context, ws []*PlaceWifi) error {
	ctx, cancel := context.WithTimeout(ctx, TxTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, w := range ws {
		if _, err := tx.ExecContext(ctx, `INSERT INTO place_wifi (place_id, bssid_hash, label, added_by, created_at)
			VALUES (?,?,?,?,?) ON CONFLICT(place_id, bssid_hash) DO UPDATE SET label = excluded.label`,
			w.PlaceID, w.BSSIDHash, w.Label, w.AddedBy, w.CreatedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeletePlaceWifiAll removes every listed access point of a place; ErrNotFound when none existed.
func (s *Store) DeletePlaceWifiAll(ctx context.Context, placeID string, hashes []string) error {
	ctx, cancel := context.WithTimeout(ctx, TxTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var total int64
	for _, h := range hashes {
		res, err := tx.ExecContext(ctx, `DELETE FROM place_wifi WHERE place_id = ? AND bssid_hash = ?`, placeID, h)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	if total == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// ExtendWifiAnchor adds hash as an anchor of the place when the place already has an anchor with the
// same (non-empty) network name and the hash is not anchored there yet. Reports whether a row was added.
func (s *Store) ExtendWifiAnchor(ctx context.Context, placeID, userID, hash, ssid string, now int64) (bool, error) {
	if ssid == "" || hash == "" {
		return false, nil
	}
	res, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO place_wifi (place_id, bssid_hash, label, added_by, created_at)
		SELECT ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM place_wifi WHERE place_id = ? AND label = ?)`,
		placeID, hash, ssid, userID, now, placeID, ssid)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// FindAnchorPlace returns the id of the family place anchored to bssidHash that applies to userID
// ("" if none). A place restricted to other members never pins this member.
func (s *Store) FindAnchorPlace(ctx context.Context, familyID, userID, bssidHash string) (string, error) {
	var id string
	err := s.DB.QueryRowContext(ctx, `SELECT w.place_id FROM place_wifi w JOIN places p ON p.id = w.place_id
		WHERE p.family_id = ? AND w.bssid_hash = ?
		AND (p.audience <> 'some' OR EXISTS (SELECT 1 FROM place_members pm WHERE pm.place_id = p.id AND pm.user_id = ?))
		ORDER BY w.created_at LIMIT 1`, familyID, bssidHash, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// RecordWifiSighting notes a network seen on a point evaluated inside a place.
func (s *Store) RecordWifiSighting(ctx context.Context, placeID, userID, bssidHash, ssid string, seenAt int64) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wifi_sightings (place_id, user_id, bssid_hash, ssid, seen_at)
		VALUES (?,?,?,?,?)`, placeID, userID, bssidHash, ssid, seenAt)
	return err
}

// ListWifiSuggestions groups recent sightings at a place by network name (hidden or empty names stay
// one entry per access point), skipping access points that are already anchored.
func (s *Store) ListWifiSuggestions(ctx context.Context, placeID string, since int64) ([]*WifiSuggestion, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT bssid_hash, COALESCE(MAX(NULLIF(ssid, '')), ''), COUNT(*), MAX(seen_at)
		FROM wifi_sightings WHERE place_id = ? AND seen_at >= ?
		AND bssid_hash NOT IN (SELECT bssid_hash FROM place_wifi WHERE place_id = ?)
		GROUP BY bssid_hash ORDER BY bssid_hash`, placeID, since, placeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*WifiSuggestion
	idx := map[string]*WifiSuggestion{}
	for rows.Next() {
		var hash, label string
		var points, last int64
		if err := rows.Scan(&hash, &label, &points, &last); err != nil {
			return nil, err
		}
		k := WifiKey(label, hash)
		g := idx[k]
		if g == nil {
			g = &WifiSuggestion{Key: k, Label: label}
			idx[k] = g
			out = append(out, g)
		}
		g.Hashes = append(g.Hashes, hash)
		g.Points += points
		if last > g.LastSeen {
			g.LastSeen = last
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Points != out[j].Points {
			return out[i].Points > out[j].Points
		}
		return out[i].LastSeen > out[j].LastSeen
	})
	return out, nil
}
