package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// A small file can hold a huge picture, which must not be decoded.
func TestHugePicturesAreRefused(t *testing.T) {
	for _, c := range []struct {
		w, h int
		ok   bool
	}{{400, 300, true}, {5000, 4000, false}} {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewPaletted(image.Rect(0, 0, c.w, c.h), color.Palette{color.Black})); err != nil {
			t.Fatal(err)
		}
		if _, err := decode(b.Bytes(), 40, 30, false); (err == nil) != c.ok {
			t.Errorf("%dx%d in %d bytes: %v", c.w, c.h, b.Len(), err)
		}
	}
}
