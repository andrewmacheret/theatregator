// Package posters makes small JPEG copies of the shows' pictures.
package posters

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	thumbHeight = 88 // twice the size of a row's picture, for sharp screens
	largeWidth  = 400
	maxPixels   = 50_000_000
)

// Name is the file name for a picture, without the size and extension.
func Name(url string) string {
	h := sha256.Sum256([]byte(url))
	return hex.EncodeToString(h[:8])
}

// Resize returns the thumbnail and the larger copy.
func Resize(b []byte) (thumb, large []byte, err error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, nil, err
	}
	if cfg.Width < 40 || cfg.Height < 40 {
		return nil, nil, fmt.Errorf("too small: %d by %d", cfg.Width, cfg.Height)
	}
	if cfg.Width*cfg.Height > maxPixels {
		return nil, nil, fmt.Errorf("too large: %d by %d", cfg.Width, cfg.Height)
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, nil, err
	}
	w, h := cfg.Width, cfg.Height
	lw := min(w, largeWidth)
	big := scale(src, lw, max(1, h*lw/w))
	th := min(h, thumbHeight)
	small := scale(big, max(1, w*th/h), th)
	if thumb, err = encode(small); err != nil {
		return nil, nil, err
	}
	large, err = encode(big)
	return thumb, large, err
}

// scale draws a picture at a new size, on white in case it's transparent.
func scale(src image.Image, w, h int) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	return dst
}

func encode(m image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 80})
	return b.Bytes(), err
}
