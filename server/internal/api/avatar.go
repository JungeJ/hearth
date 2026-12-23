package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // avatars may be JPEG
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/JungeJ/hearth/server/internal/store"
)

// Avatar limits. The 512 KB upload cap alone does not bound the memory a decode needs: a PNG
// can declare 30000×30000 pixels in a few KB. The header is read first and the decode is refused
// beyond these bounds.
const (
	avatarMaxDim    = 4096
	avatarMaxPixels = 16 << 20
	avatarSize      = 256
	// avatarSuffix marks a stored file that went through normalizeAvatar (256×256 PNG, no metadata).
	avatarSuffix = ".256.png"
)

var errAvatarImage = errors.New("avatar must be a PNG or JPEG of at most 4096×4096 pixels")

// checkImageBounds reads only the header of the image in r and rejects unsupported formats and
// sizes beyond the limits, without decoding any pixels. r is left at an undefined position.
func checkImageBounds(r io.Reader) error {
	cfg, format, err := image.DecodeConfig(r)
	if err != nil || (format != "png" && format != "jpeg") {
		return errAvatarImage
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > avatarMaxDim || cfg.Height > avatarMaxDim ||
		int64(cfg.Width)*int64(cfg.Height) > avatarMaxPixels {
		return errAvatarImage
	}
	return nil
}

// decodeBounded decodes a PNG/JPEG after checking its declared size.
func decodeBounded(data []byte) (image.Image, error) {
	if err := checkImageBounds(bytes.NewReader(data)); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errAvatarImage
	}
	return img, nil
}

// normalizeAvatar returns a center-cropped 256×256 PNG of the image. Re-encoding drops every
// metadata block (EXIF GPS, comments, ICC) of the original.
func normalizeAvatar(data []byte) ([]byte, error) {
	img, err := decodeBounded(data)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, squareDownscale(img, avatarSize)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// avatarMu serialises avatar file swaps (upload, delete, lazy migration of old files).
var avatarMu sync.Mutex

func (s *Server) avatarDir() string { return filepath.Join(s.cfg.DataDir, "avatars") }

// storeAvatar writes png as the user's new avatar (a fresh versioned file) and removes the old one.
func (s *Server) storeAvatar(ctx context.Context, uid, oldPath string, pngBytes []byte) error {
	dir := s.avatarDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir) // confines every file operation to the avatars folder
	if err != nil {
		return err
	}
	defer root.Close()
	tmp := "tmp-" + newID() + ".png"
	if err := root.WriteFile(tmp, pngBytes, 0o600); err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmp) }()
	version, err := s.store.UpdateUserAvatar(ctx, uid, "")
	if err != nil {
		return err
	}
	final := fmt.Sprintf("%s_%d%s", uid, version, avatarSuffix)
	if err := root.Rename(tmp, final); err != nil {
		return err
	}
	if _, err := s.store.DB.ExecContext(ctx, `UPDATE users SET avatar_path = ? WHERE id = ?`, final, uid); err != nil {
		return err
	}
	if oldPath != "" && oldPath != final {
		_ = root.Remove(filepath.Base(oldPath))
	}
	return nil
}

// migrateAvatar re-encodes an avatar stored before the limits above (any size, may carry EXIF) in place. A file
// that fails the bounds check or cannot be decoded is deleted. Reports whether the user still has
// an avatar afterwards.
func (s *Server) migrateAvatar(ctx context.Context, u *store.User) bool {
	if u.AvatarPath == "" {
		return false
	}
	if strings.HasSuffix(u.AvatarPath, avatarSuffix) {
		return true
	}
	avatarMu.Lock()
	defer avatarMu.Unlock()
	cur, err := s.store.GetUser(ctx, u.ID)
	if err != nil || cur.AvatarPath == "" {
		return false
	}
	if strings.HasSuffix(cur.AvatarPath, avatarSuffix) {
		u.AvatarPath, u.AvatarVersion = cur.AvatarPath, cur.AvatarVersion
		return true
	}
	path := filepath.Join(s.avatarDir(), filepath.Base(cur.AvatarPath))
	var out []byte
	if fi, err := os.Stat(path); err == nil && fi.Size() <= int64(avatarMaxBytes) {
		if raw, err := os.ReadFile(path); err == nil { // #nosec G304 -- Base() of a server-set name inside the avatars dir
			out, err = normalizeAvatar(raw)
			if err != nil {
				out = nil
			}
		}
	}
	if out == nil {
		s.log.Warn("avatar removed: unreadable or too large", "user", u.ID)
		_, _ = s.store.UpdateUserAvatar(ctx, u.ID, "")
		_ = os.Remove(path)
		u.AvatarPath = ""
		return false
	}
	if err := s.storeAvatar(ctx, u.ID, cur.AvatarPath, out); err != nil {
		s.log.Warn("avatar migration failed", "user", u.ID, "err", err)
		return false
	}
	if n, err := s.store.GetUser(ctx, u.ID); err == nil {
		u.AvatarPath, u.AvatarVersion = n.AvatarPath, n.AvatarVersion
	}
	return true
}

// NormalizeAvatars re-encodes every avatar stored before the 256×256 rule (one-time pass at start-up;
// it is a no-op afterwards). Returns how many avatars it kept and removed.
func (s *Server) NormalizeAvatars(ctx context.Context) (kept, removed int) {
	users, err := s.store.ListAllUsers(ctx)
	if err != nil {
		s.log.Warn("avatar migration: list users", "err", err)
		return 0, 0
	}
	for _, u := range users {
		if u.AvatarPath == "" || strings.HasSuffix(u.AvatarPath, avatarSuffix) {
			continue
		}
		if s.migrateAvatar(ctx, u) {
			kept++
		} else {
			removed++
		}
	}
	return kept, removed
}
