package api

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"github.com/JungeJ/hearth/server/internal/store"
)

const (
	cardFaceSize     = 96
	cardFaceMaxBytes = 40 << 10 // Hearth's own cap; OwnTracks has none
)

// cardFace returns the user's avatar as a base64 PNG for an OwnTracks card, or "" when the user has
// no avatar or it cannot be encoded small enough.
func (s *Server) cardFace(u *store.User) string {
	if u.AvatarPath == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(s.cfg.DataDir, "avatars", filepath.Base(u.AvatarPath))) // #nosec G304 -- Base() inside the avatars dir
	if err != nil || len(raw) > avatarMaxBytes {
		return ""
	}
	src, err := decodeBounded(raw) // never decode a header-declared giant image
	if err != nil {
		return ""
	}
	for _, size := range []int{cardFaceSize, 64, 48} {
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		if err := enc.Encode(&buf, squareDownscale(src, size)); err != nil {
			return ""
		}
		if buf.Len() <= cardFaceMaxBytes {
			return base64.StdEncoding.EncodeToString(buf.Bytes())
		}
	}
	return ""
}

// squareDownscale center-crops src to a square and box-filters it to size×size.
func squareDownscale(src image.Image, size int) *image.NRGBA {
	b := src.Bounds()
	side := b.Dx()
	if b.Dy() < side {
		side = b.Dy()
	}
	x0 := b.Min.X + (b.Dx()-side)/2
	y0 := b.Min.Y + (b.Dy()-side)/2
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	for dy := 0; dy < size; dy++ {
		sy0, sy1 := y0+dy*side/size, y0+(dy+1)*side/size
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for dx := 0; dx < size; dx++ {
			sx0, sx1 := x0+dx*side/size, x0+(dx+1)*side/size
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			var r, g, bl, a, n uint64
			for y := sy0; y < sy1; y++ {
				for x := sx0; x < sx1; x++ {
					c := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
					r += uint64(c.R)
					g += uint64(c.G)
					bl += uint64(c.B)
					a += uint64(c.A)
					n++
				}
			}
			// #nosec G115 -- averages of uint8 samples are always <= 255
			dst.SetNRGBA(dx, dy, color.NRGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(bl / n), A: uint8(a / n)})
		}
	}
	return dst
}
