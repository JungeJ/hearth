package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func count(t *testing.T, st *Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := st.DB.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// deleting a user leaves no row that references them; shared family keeps working with a new owner.
func TestDeleteUserCompletelyTransfersAndScrubs(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	alice := mkUser(t, st, "alice") // first user: made admin below
	bob := mkUser(t, st, "bob")
	carol := mkUser(t, st, "carol")
	if _, err := st.DB.Exec(`UPDATE users SET is_admin = 1, created_at = 1 WHERE id = ?`, alice.ID); err != nil {
		t.Fatal(err)
	}
	st.DB.Exec(`UPDATE users SET created_at = 2 WHERE id = ?`, bob.ID)
	st.DB.Exec(`UPDATE users SET created_at = 3 WHERE id = ?`, carol.ID)
	f := &Family{ID: "fam", Name: "F", RetentionDays: 30, BatteryAlertPct: 15, CreatedAt: 10}
	if err := st.CreateFamily(ctx, f, alice.ID); err != nil {
		t.Fatal(err)
	}
	// carol joined before bob had (joined_at decides the new owner).
	if err := st.AddMember(ctx, "fam", carol.ID, "member", 20); err != nil {
		t.Fatal(err)
	}
	if err := st.AddMember(ctx, "fam", bob.ID, "member", 30); err != nil {
		t.Fatal(err)
	}
	p := &Place{ID: "pl", FamilyID: "fam", Name: "Home", Lat: 1, Lon: 1, RadiusM: 100, Icon: "home", CreatedBy: alice.ID, CreatedAt: 10}
	if err := st.CreatePlace(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := st.AddPlaceWifi(ctx, &PlaceWifi{PlaceID: "pl", BSSIDHash: "h", AddedBy: alice.ID, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	st.InsertPlaceEvent(ctx, &PlaceEvent{PlaceID: "pl", UserID: alice.ID, Kind: "enter", OccurredAt: 5})
	st.InsertNotification(ctx, &Notification{FamilyID: "fam", ActorUserID: &alice.ID, Kind: "place_enter", Message: "Alice arrived at Home", Payload: "{}", CreatedAt: 5})
	st.InsertNotification(ctx, &Notification{FamilyID: "fam", ActorUserID: &bob.ID, Kind: "ping_request", Message: "Bob asks", Payload: `{"ping_id":1,"target_user_id":"` + alice.ID + `"}`, CreatedAt: 6})
	st.InsertNotification(ctx, &Notification{FamilyID: "fam", ActorUserID: &bob.ID, Kind: "join", Message: "Bob joined", Payload: "{}", CreatedAt: 7})
	st.InsertLocations(ctx, alice.ID, []Location{{Lat: 1, Lon: 1, RecordedAt: 5, ServerAt: 5, Source: "web", IdempotencyKey: "k"}})
	st.RecordWifiSighting(ctx, "pl", alice.ID, "h", "ssid", 5)

	res, err := st.DeleteUserCompletely(ctx, alice.ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Transfers) != 1 || res.Transfers[0].NewOwnerID != carol.ID {
		t.Fatalf("longest-standing member (carol) must become owner: %+v", res.Transfers)
	}
	if res.PromotedAdminID != bob.ID {
		t.Fatalf("oldest remaining user must become admin: %+v", res)
	}
	// Nothing references alice any more.
	for _, q := range []string{
		`SELECT COUNT(1) FROM users WHERE id = ?`,
		`SELECT COUNT(1) FROM memberships WHERE user_id = ?`,
		`SELECT COUNT(1) FROM locations WHERE user_id = ?`,
		`SELECT COUNT(1) FROM place_events WHERE user_id = ?`,
		`SELECT COUNT(1) FROM notifications WHERE actor_user_id = ? OR payload LIKE '%' || ? || '%'`,
		`SELECT COUNT(1) FROM places WHERE created_by = ?`,
		`SELECT COUNT(1) FROM place_wifi WHERE added_by = ?`,
		`SELECT COUNT(1) FROM wifi_sightings WHERE user_id = ?`,
	} {
		args := make([]any, strings.Count(q, "?"))
		for i := range args {
			args[i] = alice.ID
		}
		if n := count(t, st, q, args...); n != 0 {
			t.Errorf("%d rows still reference the user: %s", n, q)
		}
	}
	m, _ := st.GetMembership(ctx, "fam", carol.ID)
	if m == nil || m.Role != "owner" {
		t.Fatalf("carol must be owner: %+v", m)
	}
	if got, _ := st.GetUser(ctx, bob.ID); !got.IsAdmin {
		t.Fatal("bob must be the admin now")
	}
	// The place stays (it belongs to the family), its creator is blank, bob's join entry stays and the
	// owner change is announced by the new owner.
	if got, _ := st.GetPlace(ctx, "pl"); got == nil || got.CreatedBy != "" {
		t.Fatalf("place: %+v", got)
	}
	if count(t, st, `SELECT COUNT(1) FROM notifications WHERE kind = 'join'`) != 1 ||
		count(t, st, `SELECT COUNT(1) FROM notifications WHERE kind = 'owner_changed' AND actor_user_id = ?`, carol.ID) != 1 {
		t.Fatal("feed after deletion is wrong")
	}
}

func TestDeleteUserCompletelyRemovesEmptyFamily(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	alice := mkUser(t, st, "alice")
	st.CreateFamily(ctx, &Family{ID: "fam", Name: "F", InviteCodeHash: "inv", InviteExpiresAt: 99, CreatedAt: 1}, alice.ID)
	st.CreatePlace(ctx, &Place{ID: "pl", FamilyID: "fam", Name: "Home", Lat: 1, Lon: 1, RadiusM: 100, Icon: "home", CreatedBy: alice.ID, CreatedAt: 1})
	st.InsertNotification(ctx, &Notification{FamilyID: "fam", Kind: "x", Payload: "{}", CreatedAt: 1})
	res, err := st.DeleteUserCompletely(ctx, alice.ID, 5)
	if err != nil || len(res.FamiliesDeleted) != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	for _, tb := range []string{"families", "places", "notifications", "memberships", "users"} {
		if n := count(t, st, "SELECT COUNT(1) FROM "+tb); n != 0 {
			t.Errorf("%s still has %d rows", tb, n)
		}
	}
	if _, err := st.DeleteUserCompletely(ctx, alice.ID, 5); err != ErrNotFound {
		t.Fatalf("unknown user: %v", err)
	}
}

func TestRemoveMemberCompletelyScrubsFamilyTraces(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	alice, bob := mkUser(t, st, "alice"), mkUser(t, st, "bob")
	st.CreateFamily(ctx, &Family{ID: "fam", Name: "F", CreatedAt: 1}, alice.ID)
	st.AddMember(ctx, "fam", bob.ID, "member", 2)
	st.CreatePlace(ctx, &Place{ID: "pl", FamilyID: "fam", Name: "Home", Lat: 1, Lon: 1, RadiusM: 100, Icon: "home", CreatedBy: bob.ID, CreatedAt: 1})
	st.InsertPlaceEvent(ctx, &PlaceEvent{PlaceID: "pl", UserID: bob.ID, Kind: "enter", OccurredAt: 5})
	st.InsertNotification(ctx, &Notification{FamilyID: "fam", ActorUserID: &bob.ID, Kind: "place_enter", Payload: "{}", CreatedAt: 5})
	// bob leaves
	if _, err := st.RemoveMemberCompletely(ctx, "fam", bob.ID, 9); err != nil {
		t.Fatal(err)
	}
	if count(t, st, `SELECT COUNT(1) FROM notifications WHERE actor_user_id = ?`, bob.ID) != 0 ||
		count(t, st, `SELECT COUNT(1) FROM place_events WHERE user_id = ?`, bob.ID) != 0 ||
		count(t, st, `SELECT COUNT(1) FROM places WHERE created_by = ?`, bob.ID) != 0 {
		t.Fatal("traces of the leaver remain in the family")
	}
	if _, err := st.RemoveMemberCompletely(ctx, "fam", bob.ID, 9); err != ErrNotFound {
		t.Fatalf("not a member: %v", err)
	}
	// the last member (owner) leaving deletes the family
	res, err := st.RemoveMemberCompletely(ctx, "fam", alice.ID, 9)
	if err != nil || len(res.FamiliesDeleted) != 1 || count(t, st, `SELECT COUNT(1) FROM families`) != 0 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// points and their effects commit together; a failing effect rolls the points back, so the
// retry is not mistaken for a duplicate.
func TestInsertLocationsWithEffectsIsAtomic(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	alice := mkUser(t, st, "alice")
	st.CreateFamily(ctx, &Family{ID: "fam", Name: "F", CreatedAt: 1}, alice.ID)
	st.CreatePlace(ctx, &Place{ID: "pl", FamilyID: "fam", Name: "Home", Lat: 1, Lon: 1, RadiusM: 100, Icon: "home", CreatedBy: alice.ID, CreatedAt: 1})
	pt := func(key string, at int64) Location {
		return Location{Lat: 1, Lon: 1, RecordedAt: at, ServerAt: at, Source: "web", IdempotencyKey: key}
	}
	bad := &PointEffects{
		PlaceEvents:   []*PlaceEvent{{PlaceID: "pl", UserID: alice.ID, Kind: "enter", OccurredAt: 10}},
		Notifications: []*Notification{{FamilyID: "no-such-family", Kind: "place_enter", Payload: "{}", CreatedAt: 10}},
		State:         &MemberState{UserID: alice.ID, State: "stationary", UpdatedAt: 10},
	}
	if _, _, _, err := st.InsertLocationsWithEffects(ctx, alice.ID, []Location{pt("a", 9), pt("b", 10)}, bad); err == nil {
		t.Fatal("a failing effect must fail the whole batch")
	}
	for _, tb := range []string{"locations", "place_events", "notifications", "member_states"} {
		if n := count(t, st, "SELECT COUNT(1) FROM "+tb); n != 0 {
			t.Fatalf("%s: %d rows survived the rollback", tb, n)
		}
	}
	good := &PointEffects{
		PlaceEvents:   []*PlaceEvent{{PlaceID: "pl", UserID: alice.ID, Kind: "enter", OccurredAt: 10}},
		Notifications: []*Notification{{FamilyID: "fam", ActorUserID: &alice.ID, Kind: "place_enter", Payload: "{}", CreatedAt: 10}},
		State:         &MemberState{UserID: alice.ID, State: "stationary", UpdatedAt: 10},
	}
	acc, ded, applied, err := st.InsertLocationsWithEffects(ctx, alice.ID, []Location{pt("a", 9), pt("b", 10)}, good)
	if err != nil || acc != 2 || ded != 0 || !applied {
		t.Fatalf("retry: %d %d %v %v", acc, ded, applied, err)
	}
	if good.Notifications[0].ID == 0 || good.State.LastLocationID == nil {
		t.Fatal("ids must be filled in")
	}
	// A duplicate replay applies nothing again (no second arrival).
	acc, ded, applied, err = st.InsertLocationsWithEffects(ctx, alice.ID, []Location{pt("a", 9), pt("b", 10)}, good)
	if err != nil || acc != 0 || ded != 2 || applied {
		t.Fatalf("replay: %d %d %v %v", acc, ded, applied, err)
	}
	if count(t, st, `SELECT COUNT(1) FROM place_events`) != 1 || count(t, st, `SELECT COUNT(1) FROM notifications`) != 1 {
		t.Fatal("effects must not be duplicated")
	}
}

// pruning deletes in small batches, not one huge statement.
func TestPruneRunsInBatches(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	alice := mkUser(t, st, "alice")
	old := time.Now().Add(-90 * 24 * time.Hour).Unix()
	tx, _ := st.DB.Begin()
	for i := 0; i < 350; i++ {
		tx.Exec(`INSERT INTO locations (user_id, lat, lon, recorded_at, server_at, source, idempotency_key) VALUES (?,1,1,?,?,?,?)`,
			alice.ID, old+int64(i), old, "web", fmt.Sprint("k", i))
	}
	tx.Commit()
	oldBatch, oldPause := pruneBatch, prunePause
	pruneBatch, prunePause = 100, 0
	t.Cleanup(func() { pruneBatch, prunePause = oldBatch, oldPause })
	var stmts int
	pruneHook = func(table string) {
		if table == "locations" {
			stmts++
		}
	}
	t.Cleanup(func() { pruneHook = nil })
	out, err := st.Prune(ctx, time.Now().Unix(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if out["locations"] != 350 || count(t, st, `SELECT COUNT(1) FROM locations`) != 0 {
		t.Fatalf("pruned %d", out["locations"])
	}
	if stmts != 4 { // 100+100+100+50
		t.Fatalf("expected 4 batched statements, got %d", stmts)
	}
}

// a replayed older post must not overwrite the device's battery.
func TestTouchOwnTracksDeviceIgnoresStaleBattery(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	alice := mkUser(t, st, "alice")
	tok, err := st.CreateOwnTracksToken(ctx, "tok", "dev", alice.ID, "android", "Pixel 8", "sha", 1)
	if err != nil {
		t.Fatal(err)
	}
	b := func(v int64) *int64 { return &v }
	batt := func() int64 {
		var v int64
		st.DB.QueryRow(`SELECT last_battery_pct FROM devices WHERE id = ?`, tok.DeviceID).Scan(&v)
		return v
	}
	st.TouchOwnTracksDevice(ctx, tok.ID, tok.DeviceID, b(50), false, "", "", 200, 1000)
	st.TouchOwnTracksDevice(ctx, tok.ID, tok.DeviceID, b(80), false, "", "", 100, 1001) // replay of an older point
	if batt() != 50 {
		t.Fatalf("stale post overwrote the battery: %d", batt())
	}
	st.TouchOwnTracksDevice(ctx, tok.ID, tok.DeviceID, b(40), false, "", "", 300, 1002)
	if batt() != 40 {
		t.Fatalf("newer post must update the battery: %d", batt())
	}
}

// history's `to` is exclusive.
func TestGetHistoryToIsExclusive(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	alice := mkUser(t, st, "alice")
	st.InsertLocations(ctx, alice.ID, []Location{
		{Lat: 1, Lon: 1, RecordedAt: 99, ServerAt: 1, Source: "web", IdempotencyKey: "a"},
		{Lat: 1, Lon: 1, RecordedAt: 100, ServerAt: 1, Source: "web", IdempotencyKey: "b"}, // exactly the next midnight
	})
	day1, _ := st.GetHistory(ctx, alice.ID, 0, 100)
	day2, _ := st.GetHistory(ctx, alice.ID, 100, 200)
	if len(day1) != 1 || len(day2) != 1 || day1[0].RecordedAt != 99 || day2[0].RecordedAt != 100 {
		t.Fatalf("the midnight point must belong to one day only: %d %d", len(day1), len(day2))
	}
}
