package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/auth"
	"github.com/JungeJ/hearth/server/internal/store"
)

func newUser(t *testing.T, st *store.Store, avatar string) *store.User {
	t.Helper()
	h, _ := auth.HashPassword("old password 123")
	u := &store.User{ID: "u1", Username: "alice", PasswordHash: h, DisplayName: "Alice", AvatarColor: "#fff", AvatarPath: avatar, TZ: "UTC", CreatedAt: 1}
	if err := st.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateRefreshToken(context.Background(), &store.RefreshToken{ID: "t1", UserID: "u1", TokenHash: "h1", ExpiresAt: time.Now().Add(time.Hour).Unix(), CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestResetPasswordRevokesSessionsAndHidesGivenPassword(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "h.db"), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	newUser(t, st, "")
	ctx := context.Background()

	u, shown, err := resetPassword(ctx, st, "alice", "my chosen password")
	if err != nil || shown != "" {
		t.Fatalf("given password must not be echoed: %q %v", shown, err)
	}
	got, _ := st.GetUserByUsername(ctx, u.Username)
	if !auth.VerifyPassword(got.PasswordHash, "my chosen password") {
		t.Fatal("password not changed")
	}
	if tok, _ := st.GetRefreshTokenByHash(ctx, "h1"); tok == nil || !tok.Revoked {
		t.Fatal("refresh tokens not revoked")
	}
	if _, shown, err = resetPassword(ctx, st, "alice", ""); err != nil || len(shown) < 10 {
		t.Fatalf("generated password: %q %v", shown, err)
	}
	if _, _, err = resetPassword(ctx, st, "alice", "short"); err == nil {
		t.Fatal("short password accepted")
	}
	if _, _, err = resetPassword(ctx, st, "nobody", "my chosen password"); err == nil {
		t.Fatal("unknown user accepted")
	}
}

func TestDeleteUserRemovesAvatarFile(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "h.db"), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	newUser(t, st, "u1_1.png")
	av := filepath.Join(dir, "avatars", "u1_1.png")
	_ = os.MkdirAll(filepath.Dir(av), 0o750)
	if err := os.WriteFile(av, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := deleteUser(context.Background(), st, dir, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(av); !os.IsNotExist(err) {
		t.Fatal("avatar file left behind")
	}
	if ok, _ := st.UserExists(context.Background(), "u1"); ok {
		t.Fatal("user still exists")
	}
	if _, err := deleteUser(context.Background(), st, dir, "alice"); err == nil {
		t.Fatal("second delete should fail")
	}
}
