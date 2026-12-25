package photo

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"math"

	"golang.org/x/image/draw"
)

// maxRound is the limit for photos of others, which can be anything.
const maxRound = 16_000_000

// Round returns a profile photo as a circle.
func Round(raw []byte, size int) (image.Image, error) {
	conf, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if conf.Width <= 0 || conf.Height <= 0 || conf.Width > maxRound/conf.Height {
		return nil, errors.New("the picture is too big")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(out, out.Bounds(), src, src.Bounds(), draw.Src, nil)
	r := float64(size) / 2
	for y := range size {
		for x := range size {
			fade(out, x, y, circle(x, y, r, r, r))
		}
	}
	return out, nil
}

// Nobody is drawn for those without a photo. The same id always has the same
// color.
func Nobody(id int64, size int) image.Image {
	back := []color.RGBA{{0xE1, 0x70, 0x76, 255}, {0x7B, 0xC8, 0x62, 255}, {0xE5, 0xCA, 0x77, 255}, {0x65, 0xAA, 0xDD, 255},
		{0xA6, 0x95, 0xE7, 255}, {0xEE, 0x7A, 0xAE, 255}, {0x6E, 0xC9, 0xCB, 255}}[uint64(id)%7]
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	s := float64(size)
	for y := range size {
		for x := range size {
			white := max(circle(x, y, s/2, s*0.38, s*0.17), circle(x, y, s/2, s*0.92, s*0.32))
			mix := func(v uint8) uint8 { return uint8(float64(v) + (255-float64(v))*white) }
			out.SetRGBA(x, y, color.RGBA{mix(back.R), mix(back.G), mix(back.B), 255})
			fade(out, x, y, circle(x, y, s/2, s/2, s/2))
		}
	}
	return out
}

// circle is how much of a pixel is inside of one.
func circle(x, y int, cx, cy, r float64) float64 {
	return min(1, max(0, r-math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)+0.5))
}

func fade(img *image.RGBA, x, y int, by float64) {
	if by < 1 {
		c := img.RGBAAt(x, y)
		f := func(v uint8) uint8 { return uint8(float64(v) * by) }
		img.SetRGBA(x, y, color.RGBA{f(c.R), f(c.G), f(c.B), f(c.A)})
	}
}
