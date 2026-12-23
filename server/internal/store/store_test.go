package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "test.db"), dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func mkUser(t *testing.T, st *Store, username string) *User {
	t.Helper()
	u := &User{ID: "id-" + username, Username: username, PasswordHash: "x", DisplayName: username,
		AvatarColor: "#fff", TZ: "UTC", CreatedAt: time.Now().Unix()}
	if err := st.CreateUser(context.Background(), u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u
}

func TestMigrateAndUsers(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	u := mkUser(t, st, "alice")
	got, err := st.GetUserByUsername(ctx, "ALICE") // case-insensitive
	if err != nil || got.ID != u.ID {
		t.Fatalf("get user: %v %v", got, err)
	}
	// duplicate -> conflict
	dup := &User{ID: "other", Username: "Alice", PasswordHash: "x", DisplayName: "a", AvatarColor: "#fff", CreatedAt: 1}
	if err := st.CreateUser(ctx, dup); err != ErrConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
	// migrations idempotent
	if err := st.Migrate(); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
}

func TestInviteFlowAndExpiry(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	owner := mkUser(t, st, "owner")
	now := time.Now().Unix()
	f := &Family{ID: "fam", Name: "F", RetentionDays: 30, BatteryAlertPct: 15, CreatedAt: now}
	if err := st.CreateFamily(ctx, f, owner.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.SetInvite(ctx, f.ID, "hash1", now+3600); err != nil {
		t.Fatal(err)
	}
	found, err := st.GetFamilyByInviteHash(ctx, "hash1", now)
	if err != nil || found.ID != f.ID {
		t.Fatalf("invite lookup: %v %v", found, err)
	}
	// expired
	if _, err := st.GetFamilyByInviteHash(ctx, "hash1", now+7200); err != ErrNotFound {
		t.Fatalf("expired invite should fail: %v", err)
	}
	// cleared after join
	_ = st.ClearInvite(ctx, f.ID)
	if _, err := st.GetFamilyByInviteHash(ctx, "hash1", now); err != ErrNotFound {
		t.Fatalf("cleared invite should fail: %v", err)
	}
}

func TestInsertLocationsIdempotent(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	u := mkUser(t, st, "bob")
	pts := []Location{
		{Lat: 1, Lon: 2, RecordedAt: 100, ServerAt: 100, Source: "trip", IdempotencyKey: "a"},
		{Lat: 3, Lon: 4, RecordedAt: 200, ServerAt: 200, Source: "trip", IdempotencyKey: "b"},
	}
	acc, ded, err := st.InsertLocations(ctx, u.ID, pts)
	if err != nil || acc != 2 || ded != 0 {
		t.Fatalf("insert: %d %d %v", acc, ded, err)
	}
	acc, ded, err = st.InsertLocations(ctx, u.ID, pts)
	if err != nil || acc != 0 || ded != 2 {
		t.Fatalf("replay: %d %d %v", acc, ded, err)
	}
	last, err := st.GetLastLocation(ctx, u.ID)
	if err != nil || last.Lat != 3 {
		t.Fatalf("last: %v %v", last, err)
	}
}

func TestPruneRetention(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	u := mkUser(t, st, "carol")
	now := time.Now().Unix()
	f := &Family{ID: "fam", Name: "F", RetentionDays: 30, BatteryAlertPct: 15, CreatedAt: now}
	if err := st.CreateFamily(ctx, f, u.ID); err != nil {
		t.Fatal(err)
	}
	old := now - 40*86400
	pts := []Location{
		{Lat: 1, Lon: 2, RecordedAt: old, ServerAt: old, Source: "trip", IdempotencyKey: "old"},
		{Lat: 1, Lon: 2, RecordedAt: now, ServerAt: now, Source: "trip", IdempotencyKey: "new"},
	}
	if _, _, err := st.InsertLocations(ctx, u.ID, pts); err != nil {
		t.Fatal(err)
	}
	counts, err := st.Prune(ctx, now, 30)
	if err != nil {
		t.Fatal(err)
	}
	if counts["locations"] != 1 {
		t.Fatalf("pruned %d locations, want 1", counts["locations"])
	}
	rest, _ := st.GetHistory(ctx, u.ID, 0, now+10)
	if len(rest) != 1 || rest[0].IdempotencyKey != "new" {
		t.Fatalf("remaining: %+v", rest)
	}
}

func TestBackup(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mkUser(t, st, "dave")
	out := filepath.Join(t.TempDir(), "backup.db")
	if err := st.Backup(ctx, out); err != nil {
		t.Fatalf("backup: %v", err)
	}
	st2, err := Open(out, filepath.Dir(out))
	if err != nil {
		t.Fatalf("open backup: %v", err)
	}
	defer st2.Close()
	n, err := st2.CountUsers(ctx)
	if err != nil || n != 1 {
		t.Fatalf("backup users: %d %v", n, err)
	}
}

func TestFeedUnreadAndReadCursor(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	u := mkUser(t, st, "erin")
	now := time.Now().Unix()
	f := &Family{ID: "fam", Name: "F", RetentionDays: 30, BatteryAlertPct: 15, CreatedAt: now}
	if err := st.CreateFamily(ctx, f, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertNotification(ctx, &Notification{FamilyID: f.ID, Kind: "join", Message: "hi", Payload: "{}", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.UnreadCount(ctx, f.ID, u.ID); n != 1 {
		t.Fatalf("unread=%d", n)
	}
	if err := st.SetFeedRead(ctx, f.ID, u.ID, now+1); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.UnreadCount(ctx, f.ID, u.ID); n != 0 {
		t.Fatalf("unread after read=%d", n)
	}
	rows, err := st.ListNotifications(ctx, f.ID, 0, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
}

func TestPruneRetentionZeroAndShortestWins(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	now := time.Now().Unix()
	mk := func(id string, days int64, owner string) {
		f := &Family{ID: id, Name: id, RetentionDays: days, BatteryAlertPct: 15, CreatedAt: now}
		if err := st.CreateFamily(ctx, f, owner); err != nil {
			t.Fatal(err)
		}
	}
	keeper := mkUser(t, st, "keeper")   // only family keeps everything
	multi := mkUser(t, st, "multi")     // 0-day family + 7-day family: 7 wins
	allZero := mkUser(t, st, "allzero") // two 0-day families
	mk("f-zero", 0, keeper.ID)
	mk("f-seven", 7, multi.ID)
	mk("f-zero2", 0, multi.ID)
	mk("f-zero3", 0, allZero.ID)
	mk("f-zero4", 0, allZero.ID)
	for _, u := range []*User{keeper, multi, allZero} {
		for _, d := range []int64{3, 10, 500} {
			at := now - d*86400
			if _, _, err := st.InsertLocations(ctx, u.ID, []Location{{Lat: 1, Lon: 2, RecordedAt: at, ServerAt: at, Source: "trip", IdempotencyKey: fmt.Sprintf("%s-%d", u.ID, d)}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Feed: per family, 0 keeps.
	for _, fid := range []string{"f-zero", "f-seven"} {
		if _, err := st.InsertNotification(ctx, &Notification{FamilyID: fid, Kind: "join", Message: "old", Payload: "{}", CreatedAt: now - 20*86400}); err != nil {
			t.Fatal(err)
		}
	}
	counts, err := st.Prune(ctx, now, 30)
	if err != nil {
		t.Fatal(err)
	}
	if counts["locations"] != 2 || counts["notifications"] != 1 {
		t.Fatalf("counts: %+v", counts)
	}
	for u, want := range map[*User]int{keeper: 3, multi: 1, allZero: 3} {
		h, _ := st.GetHistory(ctx, u.ID, 0, now+10)
		if len(h) != want {
			t.Fatalf("%s: %d points, want %d", u.Username, len(h), want)
		}
	}
}
