package photo

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

// phone makes a picture with a red top left corner and an EXIF orientation.
func phone(t *testing.T, w, h int, how byte) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{0, 0, 255, 255}
			if x < w/2 && y < h/2 {
				c = color.RGBA{255, 0, 0, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	exif := append([]byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"), how, 0, 0, 0, 0, 0, 0)
	raw := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	path := filepath.Join(t.TempDir(), "p.jpg")
	os.WriteFile(path, append(raw, b.Bytes()[2:]...), 0o600)
	return path
}

func TestSquare(t *testing.T) {
	// Where the red corner is after turning: left/right, top/bottom.
	for how, want := range map[byte][2]int{1: {0, 0}, 2: {1, 0}, 3: {1, 1}, 4: {0, 1}, 5: {0, 0}, 6: {1, 0}, 7: {1, 1}, 8: {0, 1}} {
		raw, err := Square(phone(t, 600, 400, how))
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil || img.Bounds() != image.Rect(0, 0, 400, 400) {
			t.Fatal(img.Bounds(), err)
		}
		for y := range 2 {
			for x := range 2 {
				r, _, _, _ := img.At(50+300*x, 50+300*y).RGBA()
				if red := r > 0x8000; red != (want == [2]int{x, y}) {
					t.Errorf("orientation %d: wrong at %d %d", how, x, y)
				}
			}
		}
		if bytes.Contains(raw, []byte("Exif")) {
			t.Error("details of the photo are passed on")
		}
	}
}

func TestBadPicturesAreRefused(t *testing.T) {
	dir := t.TempDir()
	text := filepath.Join(dir, "x.jpg")
	os.WriteFile(text, []byte("hello"), 0o600)
	for _, path := range []string{text, dir, filepath.Join(dir, "missing"), phone(t, 100, 900, 1)} {
		if _, err := Square(path); err == nil {
			t.Error("accepted", path)
		}
	}
}
