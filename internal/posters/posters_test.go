package posters

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestResize(t *testing.T) {
	for _, tt := range []struct {
		w, h         int
		thumb, large image.Point // zero when it can't be used
	}{
		{1200, 1800, image.Pt(58, 88), image.Pt(400, 600)},
		{1600, 400, image.Pt(352, 88), image.Pt(400, 100)},
		{60, 50, image.Pt(60, 50), image.Pt(60, 50)}, // never enlarged
		{1, 1, image.Point{}, image.Point{}},
	} {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, tt.w, tt.h))); err != nil {
			t.Fatal(err)
		}
		thumb, large, err := Resize(b.Bytes())
		if (err != nil) != (tt.thumb == image.Point{}) {
			t.Errorf("%dx%d: %v", tt.w, tt.h, err)
		}
		if err != nil {
			continue
		}
		for _, x := range []struct {
			got  []byte
			want image.Point
		}{{thumb, tt.thumb}, {large, tt.large}} {
			m, _, err := image.Decode(bytes.NewReader(x.got))
			if err != nil {
				t.Fatal(err)
			}
			if m.Bounds().Size() != x.want {
				t.Errorf("%dx%d became %v, want %v", tt.w, tt.h, m.Bounds().Size(), x.want)
			}
			if r, _, _, _ := m.At(0, 0).RGBA(); r < 0xf000 {
				t.Errorf("%dx%d: transparent became dark", tt.w, tt.h)
			}
		}
	}
}
