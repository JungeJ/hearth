package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestPlaceCRUDStore(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	u := mkUser(t, st, "p-user")
	now := time.Now().Unix()
	f := &Family{ID: "fam", Name: "F", RetentionDays: 30, BatteryAlertPct: 15, CreatedAt: now}
	if err := st.CreateFamily(ctx, f, u.ID); err != nil {
		t.Fatal(err)
	}
	p := &Place{ID: "p1", FamilyID: f.ID, Name: "Home", Lat: 1, Lon: 2, RadiusM: 100, Icon: "home", CreatedBy: u.ID, CreatedAt: now}
	if err := st.CreatePlace(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetPlace(ctx, "p1")
	if err != nil || got.Name != "Home" {
		t.Fatalf("get place: %v %v", got, err)
	}
	list, err := st.ListPlaces(ctx, f.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %d %v", len(list), err)
	}
	p.Name = "Casa"
	p.RadiusM = 200
	if err := st.UpdatePlace(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetPlace(ctx, "p1")
	if got.Name != "Casa" || got.RadiusM != 200 {
		t.Fatalf("update: %+v", got)
	}
	if err := st.DeletePlace(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPlace(ctx, "p1"); err != ErrNotFound {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestRemoveMemberAndDeleteFamily(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	owner := mkUser(t, st, "owner2")
	member := mkUser(t, st, "member2")
	now := time.Now().Unix()
	f := &Family{ID: "fam2", Name: "F", RetentionDays: 30, BatteryAlertPct: 15, CreatedAt: now}
	if err := st.CreateFamily(ctx, f, owner.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.AddMember(ctx, f.ID, member.ID, "member", now); err != nil {
		t.Fatal(err)
	}
	if err := st.AddMember(ctx, f.ID, member.ID, "member", now); err != ErrConflict {
		t.Fatalf("duplicate member: %v", err)
	}
	if err := st.RemoveMember(ctx, f.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.RemoveMember(ctx, f.ID, member.ID); err != ErrNotFound {
		t.Fatalf("remove twice: %v", err)
	}
	if err := st.DeleteFamily(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFamily(ctx, f.ID); err != ErrNotFound {
		t.Fatalf("family should be gone: %v", err)
	}
}

func TestDevicesStore(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	u := mkUser(t, st, "dev-user")
	now := time.Now().Unix()
	d, err := st.UpsertDevice(ctx, &Device{ID: "d1", UserID: u.ID, Platform: "android", Model: "Pixel", AppVersion: "1.0", EngineProfile: "battery_saver", LastSeenAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != "d1" {
		t.Fatalf("device id: %s", d.ID)
	}
	// Upsert (conflict path) updates fields, keeps row.
	b := int64(80)
	d2, err := st.UpsertDevice(ctx, &Device{ID: "ignored", UserID: u.ID, Platform: "android", Model: "Pixel 8", AppVersion: "1.1", EngineProfile: "balanced", LastSeenAt: now + 10, LastBatteryPct: &b})
	if err != nil {
		t.Fatal(err)
	}
	if d2.ID != "d1" || d2.Model != "Pixel 8" || d2.LastBatteryPct == nil || *d2.LastBatteryPct != 80 {
		t.Fatalf("upsert update: %+v", d2)
	}
	latest, err := st.GetLatestDevice(ctx, u.ID)
	if err != nil || latest.ID != "d1" {
		t.Fatalf("latest: %v %v", latest, err)
	}
	if err := st.UpdateDevicesHeartbeat(ctx, u.ID, nil, false, "1.2", now+20); err != nil {
		t.Fatal(err)
	}
	// battery from points
	bb := int64(42)
	chg := false
	if err := st.SetDeviceBatteryFromPoints(ctx, u.ID, &bb, &chg, now+30); err != nil {
		t.Fatal(err)
	}
	latest, _ = st.GetLatestDevice(ctx, u.ID)
	if latest.LastBatteryPct == nil || *latest.LastBatteryPct != 42 {
		t.Fatalf("battery: %+v", latest.LastBatteryPct)
	}
	if _, err := st.GetDeviceByPlatform(ctx, u.ID, "ios"); err != ErrNotFound {
		t.Fatalf("missing device: %v", err)
	}
}

func TestMemberStateStore(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	u := mkUser(t, st, "state-user")
	now := time.Now().Unix()
	// A member state may reference a real place (FK enforced).
	f := &Family{ID: "fam-state", Name: "F", RetentionDays: 30, BatteryAlertPct: 15, CreatedAt: now}
	if err := st.CreateFamily(ctx, f, u.ID); err != nil {
		t.Fatal(err)
	}
	p := &Place{ID: "p1", FamilyID: f.ID, Name: "Home", Lat: 1, Lon: 2, RadiusM: 100, Icon: "home", CreatedBy: u.ID, CreatedAt: now}
	if err := st.CreatePlace(ctx, p); err != nil {
		t.Fatal(err)
	}
	since := now - 100
	place := "p1"
	if err := st.UpsertMemberState(ctx, &MemberState{UserID: u.ID, State: "stationary", CurrentPlaceID: &place, StationarySince: &since, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetMemberState(ctx, u.ID)
	if err != nil || got.State != "stationary" || got.CurrentPlaceID == nil || *got.CurrentPlaceID != "p1" {
		t.Fatalf("state: %+v %v", got, err)
	}
	if err := st.UpsertMemberState(ctx, &MemberState{UserID: u.ID, State: "moving", UpdatedAt: now + 10}); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetMemberState(ctx, u.ID)
	if got.State != "moving" || got.CurrentPlaceID != nil {
		t.Fatalf("state update: %+v", got)
	}
	if _, err := st.GetMemberState(ctx, "missing"); err != ErrNotFound {
		t.Fatalf("missing state: %v", err)
	}
}

func TestTokensStore(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	u := mkUser(t, st, "tok-user")
	now := time.Now().Unix()
	tk := &RefreshToken{ID: "t1", UserID: u.ID, TokenHash: "h1", ExpiresAt: now + 100, CreatedAt: now}
	if err := st.CreateRefreshToken(ctx, tk); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetRefreshTokenByHash(ctx, "h1")
	if err != nil || got.ID != "t1" || got.Revoked {
		t.Fatalf("token: %+v %v", got, err)
	}
	if err := st.RevokeToken(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetRefreshTokenByHash(ctx, "h1")
	if !got.Revoked {
		t.Fatal("token not revoked")
	}
	// expired cleanup
	_ = st.CreateRefreshToken(ctx, &RefreshToken{ID: "t2", UserID: u.ID, TokenHash: "h2", ExpiresAt: now - 10, CreatedAt: now})
	n, err := st.DeleteExpiredTokens(ctx, now)
	if err != nil || n != 1 {
		t.Fatalf("expired cleanup: %d %v", n, err)
	}
	_ = st.RevokeAllForUser(ctx, u.ID)
	if _, err := st.GetRefreshTokenByHash(ctx, "h1"); err != nil {
		t.Fatal(err)
	}
}

func TestPingStore(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	a := mkUser(t, st, "ping-a")
	b := mkUser(t, st, "ping-b")
	now := time.Now().Unix()
	if err := st.InsertPing(ctx, &PingRequest{TargetUserID: a.ID, RequestedBy: b.ID, CreatedAt: now, ExpiresAt: now + 600}); err != nil {
		t.Fatal(err)
	}
	p, err := st.PendingPing(ctx, a.ID, now)
	if err != nil || p == nil {
		t.Fatalf("pending: %v %v", p, err)
	}
	n, err := st.FulfillPings(ctx, a.ID, now+5)
	if err != nil || n != 1 {
		t.Fatalf("fulfil: %d %v", n, err)
	}
	if _, err := st.PendingPing(ctx, a.ID, now+6); err != ErrNotFound {
		t.Fatalf("pending after fulfil: %v", err)
	}
	// expired ping is not returned
	if err := st.InsertPing(ctx, &PingRequest{TargetUserID: a.ID, RequestedBy: b.ID, CreatedAt: now, ExpiresAt: now + 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PendingPing(ctx, a.ID, now+100); err != ErrNotFound {
		t.Fatalf("expired ping: %v", err)
	}
}

func TestUsersExtraStore(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	u := mkUser(t, st, "extra-user")
	v := mkUser(t, st, "extra-user2")
	now := time.Now().Unix()
	f := &Family{ID: "fam3", Name: "F", RetentionDays: 7, BatteryAlertPct: 10, CreatedAt: now}
	if err := st.CreateFamily(ctx, f, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.AddMember(ctx, f.ID, v.ID, "member", now); err != nil {
		t.Fatal(err)
	}
	fams, err := st.SharedFamilies(ctx, u.ID, v.ID)
	if err != nil || len(fams) != 1 {
		t.Fatalf("shared: %v %v", fams, err)
	}
	if err := st.UpdateUserProfile(ctx, u.ID, "New Name"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateUserTZ(ctx, u.ID, "Europe/Amsterdam"); err != nil {
		t.Fatal(err)
	}
	v1, err := st.UpdateUserAvatar(ctx, u.ID, "a.png")
	if err != nil || v1 != 1 {
		t.Fatalf("avatar: %d %v", v1, err)
	}
	got, _ := st.GetUser(ctx, u.ID)
	if got.DisplayName != "New Name" || got.TZ != "Europe/Amsterdam" || got.AvatarPath != "a.png" {
		t.Fatalf("user update: %+v", got)
	}
	all, err := st.ListAllUsers(ctx)
	if err != nil || len(all) != 2 {
		t.Fatalf("list users: %d %v", len(all), err)
	}
	if err := st.UpdateUserPassword(ctx, u.ID, "newhash"); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetUser(ctx, u.ID)
	if got.PasswordHash != "newhash" {
		t.Fatal("password not updated")
	}
	stats, err := st.Stats(ctx)
	if err != nil || stats["users"] != 2 {
		t.Fatalf("stats: %+v %v", stats, err)
	}
	if err := st.DeleteUser(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.UserExists(ctx, v.ID); ok {
		t.Fatal("user still exists")
	}
}

func TestFeedExtraStore(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	u := mkUser(t, st, "feed-user")
	now := time.Now().Unix()
	f := &Family{ID: "fam4", Name: "F", RetentionDays: 30, BatteryAlertPct: 15, CreatedAt: now}
	if err := st.CreateFamily(ctx, f, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetNotification(ctx, 999); err != ErrNotFound {
		t.Fatalf("missing notification: %v", err)
	}
	id, err := st.InsertNotification(ctx, &Notification{FamilyID: f.ID, ActorUserID: &u.ID, Kind: "join", Message: "hi", Payload: "{}", CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	n, err := st.GetNotification(ctx, id)
	if err != nil || n.Kind != "join" || n.ActorUserID == nil {
		t.Fatalf("notification: %+v %v", n, err)
	}
	// limit clamping
	if _, err := st.ListNotifications(ctx, f.ID, 0, -5); err != nil {
		t.Fatal(err)
	}
	// delete range
	_, _, _ = st.InsertLocations(ctx, u.ID, []Location{{Lat: 1, Lon: 2, RecordedAt: now, ServerAt: now, Source: "trip", IdempotencyKey: "x"}})
	nDel, err := st.DeleteLocationsRange(ctx, u.ID, now-1, now+1)
	if err != nil || nDel != 1 {
		t.Fatalf("delete range: %d %v", nDel, err)
	}
	if b, err := st.GetLastBattery(ctx, u.ID); err != ErrNotFound || b != nil {
		t.Fatalf("battery empty: %v %v", b, err)
	}
}

func TestOpenErrors(t *testing.T) {
	if _, err := Open("/proc/definitely/not/writable/hearth.db", "/proc/definitely"); err == nil {
		t.Fatal("expected an error opening an unwritable path")
	}
}

func TestPruneNoFamiliesAndOldRecords(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	u := mkUser(t, st, "lonely")
	now := time.Now().Unix()
	old := now - 40*86400
	_, _, err := st.InsertLocations(ctx, u.ID, []Location{{Lat: 1, Lon: 2, RecordedAt: old, ServerAt: old, Source: "trip", IdempotencyKey: "orphan"}})
	if err != nil {
		t.Fatal(err)
	}
	// Old place events / notifications / pings are pruned by age.
	now2 := time.Now().Unix()
	f := &Family{ID: "fam-prune", Name: "F", RetentionDays: 30, BatteryAlertPct: 15, CreatedAt: now2}
	if err := st.CreateFamily(ctx, f, u.ID); err != nil {
		t.Fatal(err)
	}
	p := &Place{ID: "place-prune", FamilyID: f.ID, Name: "P", Lat: 1, Lon: 2, RadiusM: 100, Icon: "home", CreatedBy: u.ID, CreatedAt: now2}
	if err := st.CreatePlace(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertPlaceEvent(ctx, &PlaceEvent{PlaceID: p.ID, UserID: u.ID, Kind: "enter", OccurredAt: now - 200*86400, Lat: 1, Lon: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertNotification(ctx, &Notification{FamilyID: f.ID, Kind: "join", Message: "old", Payload: "{}", CreatedAt: now - 100*86400}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertPing(ctx, &PingRequest{TargetUserID: u.ID, RequestedBy: u.ID, CreatedAt: now - 100, ExpiresAt: now - 10}); err != nil {
		t.Fatal(err)
	}
	counts, err := st.Prune(ctx, now, 30)
	if err != nil {
		t.Fatal(err)
	}
	if counts["locations"] != 1 || counts["place_events"] != 1 || counts["notifications"] != 1 || counts["ping_requests"] != 1 {
		t.Fatalf("prune counts: %+v", counts)
	}
}

func TestOpenNoMigrateThenMigrate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nm.db")
	st, err := OpenNoMigrate(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Before migrating, a domain table does not exist.
	if _, err := st.CountUsers(context.Background()); err == nil {
		t.Fatal("expected missing table before migration")
	}
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CountUsers(context.Background()); err != nil {
		t.Fatalf("after migration: %v", err)
	}
	// Re-migrating is a no-op.
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	// Backup into an unwritable directory fails.
	if err := st.Backup(context.Background(), "/proc/nope/out.db"); err == nil {
		t.Fatal("expected backup error")
	}
}

func TestNullHelpers(t *testing.T) {
	if *nullInt64(5, true) != 5 || nullInt64(5, false) != nil {
		t.Fatal("nullInt64")
	}
	if *nullFloat64(1.5, true) != 1.5 || nullFloat64(1.5, false) != nil {
		t.Fatal("nullFloat64")
	}
	if boolInt(true) != 1 || boolInt(false) != 0 {
		t.Fatal("boolInt")
	}
	if fmtErr("x", context.Canceled) == nil {
		t.Fatal("fmtErr")
	}
	if !containsUnique(ErrConflict) {
		t.Fatal("containsUnique")
	}
	if !containsStr("hello world", "world") || containsStr("abc", "zzz") {
		t.Fatal("containsStr")
	}
}
