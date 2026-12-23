package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/JungeJ/hearth/server/internal/auth"
	"github.com/JungeJ/hearth/server/internal/store"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "version":
		fmt.Println("hearthctl", version)
	case "admin":
		adminCmd(os.Args[2:])
	case "db":
		dbCmd(os.Args[2:])
	case "push":
		pushCmd(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Print(`hearthctl — Hearth administrative CLI

Usage:
  hearthctl version
  hearthctl admin reset-password --username X [--password Y] [--db /data/hearth.db]
  hearthctl admin delete-user --username X [--db /data/hearth.db]
  hearthctl db backup --db /data/hearth.db --out /data/backups/x.db
  hearthctl db prune --db /data/hearth.db [--retention 30]
  hearthctl push gen-vapid
  hearthctl db stats --db /data/hearth.db
`)
}

func openStore(dbPath string) *store.Store {
	st, err := store.Open(dbPath, filepath.Dir(dbPath))
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	return st
}

func adminCmd(args []string) {
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	switch args[0] {
	case "reset-password":
		fs := flag.NewFlagSet("reset-password", flag.ExitOnError)
		db := fs.String("db", envOr("DB_PATH", "/data/hearth.db"), "database path")
		username := fs.String("username", "", "username")
		password := fs.String("password", "", "new password (generated when empty)")
		_ = fs.Parse(args[1:])
		if *username == "" {
			log.Fatal("--username is required")
		}
		st := openStore(*db)
		defer st.Close()
		u, shown, err := resetPassword(context.Background(), st, *username, *password)
		if err != nil {
			log.Fatal(err)
		}
		if shown != "" {
			fmt.Printf("password reset for %s: %s\n", u.Username, shown)
		} else {
			fmt.Printf("password reset for %s (all sessions signed out)\n", u.Username)
		}
	case "delete-user":
		fs := flag.NewFlagSet("delete-user", flag.ExitOnError)
		db := fs.String("db", envOr("DB_PATH", "/data/hearth.db"), "database path")
		username := fs.String("username", "", "username")
		_ = fs.Parse(args[1:])
		if *username == "" {
			log.Fatal("--username is required")
		}
		st := openStore(*db)
		defer st.Close()
		u, err := deleteUser(context.Background(), st, filepath.Dir(*db), *username)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("deleted user %s\n", u.Username)
	default:
		usage()
		os.Exit(2)
	}
}

// resetPassword sets a new password and signs the user out everywhere (all refresh tokens revoked;
// access tokens expire within minutes). It returns the password to print: only a generated one is
// shown, a password the operator typed is never echoed.
func resetPassword(ctx context.Context, st *store.Store, username, password string) (*store.User, string, error) {
	u, err := st.GetUserByUsername(ctx, username)
	if err != nil {
		return nil, "", fmt.Errorf("user not found: %w", err)
	}
	pw, shown := password, ""
	if pw == "" {
		b := make([]byte, 12)
		_, _ = rand.Read(b)
		pw = base64.RawURLEncoding.EncodeToString(b)
		shown = pw
	}
	if len(pw) < 10 {
		return nil, "", errors.New("password must be at least 10 characters")
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return nil, "", fmt.Errorf("hash: %w", err)
	}
	if err := st.UpdateUserPassword(ctx, u.ID, hash); err != nil {
		return nil, "", fmt.Errorf("update: %w", err)
	}
	if err := st.RevokeAllForUser(ctx, u.ID); err != nil {
		return nil, "", fmt.Errorf("revoke sessions: %w", err)
	}
	return u, shown, nil
}

// deleteUser removes an account like DELETE /me does: sessions revoked, avatar file removed
// (dataDir/avatars), then the user's rows.
func deleteUser(ctx context.Context, st *store.Store, dataDir, username string) (*store.User, error) {
	u, err := st.GetUserByUsername(ctx, username)
	if err != nil {
		return nil, fmt.Errorf("user not found: %w", err)
	}
	if err := st.RevokeAllForUser(ctx, u.ID); err != nil {
		return nil, fmt.Errorf("revoke sessions: %w", err)
	}
	// Same cleanup as DELETE /me: feed entries, place events, created_by/added_by, empty families,
	// ownership and admin transfer, in one transaction.
	res, err := st.DeleteUserCompletely(ctx, u.ID, time.Now().Unix())
	if err != nil {
		return nil, fmt.Errorf("delete: %w", err)
	}
	if res.AvatarPath != "" {
		if err := os.Remove(filepath.Join(dataDir, "avatars", filepath.Base(res.AvatarPath))); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("remove avatar: %w", err)
		}
	}
	return u, nil
}

func dbCmd(args []string) {
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	switch args[0] {
	case "backup":
		fs := flag.NewFlagSet("backup", flag.ExitOnError)
		db := fs.String("db", envOr("DB_PATH", "/data/hearth.db"), "database path")
		out := fs.String("out", "", "output file")
		_ = fs.Parse(args[1:])
		if *out == "" {
			log.Fatal("--out is required")
		}
		st := openStore(*db)
		defer st.Close()
		if err := st.Backup(context.Background(), *out); err != nil {
			log.Fatalf("backup: %v", err)
		}
		fmt.Println("backup written to", *out)
	case "prune":
		fs := flag.NewFlagSet("prune", flag.ExitOnError)
		db := fs.String("db", envOr("DB_PATH", "/data/hearth.db"), "database path")
		retention := fs.Int("retention", 30, "default retention days")
		_ = fs.Parse(args[1:])
		st := openStore(*db)
		defer st.Close()
		counts, err := st.Prune(context.Background(), time.Now().Unix(), *retention)
		if err != nil {
			log.Fatalf("prune: %v", err)
		}
		fmt.Println("pruned:", counts)
	case "stats":
		fs := flag.NewFlagSet("stats", flag.ExitOnError)
		db := fs.String("db", envOr("DB_PATH", "/data/hearth.db"), "database path")
		_ = fs.Parse(args[1:])
		st := openStore(*db)
		defer st.Close()
		stats, err := st.Stats(context.Background())
		if err != nil {
			log.Fatalf("stats: %v", err)
		}
		for k, v := range stats {
			fmt.Printf("%-15s %d\n", k, v)
		}
	default:
		usage()
		os.Exit(2)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func pushCmd(args []string) {
	if len(args) == 0 || args[0] != "gen-vapid" {
		usage()
		os.Exit(2)
	}
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		log.Fatalf("generate: %v", err)
	}
	fmt.Printf("VAPID_PUBLIC_KEY=%s\nVAPID_PRIVATE_KEY=%s\n", pub, priv)
}
