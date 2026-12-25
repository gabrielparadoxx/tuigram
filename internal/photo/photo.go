// Package photo prepares pictures to be sent or used as profile photos.
package photo

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	minSide   = 160 // Telegram refuses smaller ones
	maxSide   = 1280
	maxPixels = 100_000_000 // for our own files
	maxBytes  = 50 << 20
)

// load reads one of our own pictures, and what the file says about it.
func load(path string) (raw []byte, conf image.Config, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, conf, err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return nil, conf, err
	} else if !info.Mode().IsRegular() {
		return nil, conf, errors.New("that isn't a file")
	}
	raw, err = io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, conf, err
	}
	if len(raw) > maxBytes {
		return nil, conf, errors.New("the picture is too big")
	}
	conf, _, err = image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, conf, errors.New("this isn't a JPEG, PNG, WebP or GIF picture")
	}
	if conf.Width <= 0 || conf.Height <= 0 || conf.Width > maxPixels/conf.Height {
		return nil, conf, errors.New("the picture is too big")
	}
	return raw, conf, nil
}

// JPEG is an encoded picture.
type JPEG struct {
	Data []byte
	W, H int
}

// ToSend makes a picture ready to be sent without Telegram's help, with a tiny
// one to show until it's there. Like Square it keeps nothing else.
func ToSend(path string) (full, tiny JPEG, err error) {
	raw, _, err := load(path)
	if err != nil {
		return full, tiny, err
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return full, tiny, err
	}
	encode := func(src image.Image, side, quality, how int) (JPEG, *image.RGBA, error) {
		b := src.Bounds()
		w, h := b.Dx(), b.Dy()
		if long := max(w, h); long > side {
			w, h = max(1, w*side/long), max(1, h*side/long)
		}
		out := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.CatmullRom.Scale(out, out.Bounds(), src, b, draw.Over, nil)
		out = turn(out, how)
		var buf bytes.Buffer
		err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: quality})
		return JPEG{buf.Bytes(), out.Rect.Dx(), out.Rect.Dy()}, out, err
	}
	full, img, err := encode(src, maxSide, 87, orientation(raw))
	if err != nil {
		return full, tiny, err
	}
	tiny, _, err = encode(img, 90, 60, 1)
	return full, tiny, err
}

// Square returns the middle of a picture as a JPEG. Nothing else from the file
// is kept, such as the place where it was taken.
func Square(path string) ([]byte, error) {
	raw, conf, err := load(path)
	if err != nil {
		return nil, err
	}
	side := min(conf.Width, conf.Height)
	if side < minSide {
		return nil, errors.New("the picture has to be at least 160 pixels wide and high")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	corner := b.Min.Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	size := min(side, maxSide)
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src) // JPEG isn't transparent
	draw.CatmullRom.Scale(out, out.Bounds(), src, image.Rectangle{Min: corner, Max: corner.Add(image.Pt(side, side))}, draw.Over, nil)

	var buf bytes.Buffer
	err = jpeg.Encode(&buf, turn(out, orientation(raw)), &jpeg.Options{Quality: 90})
	return buf.Bytes(), err
}

// turn applies an EXIF orientation to a picture.
func turn(src *image.RGBA, how int) *image.RGBA {
	if how < 2 || how > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	out := image.NewRGBA(src.Rect)
	if how >= 5 {
		out = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			u, v := x, y // where the pixel comes from
			switch how {
			case 2:
				u = w - 1 - x
			case 3:
				u, v = w-1-x, h-1-y
			case 4:
				v = h - 1 - y
			case 5:
				u, v = y, x
			case 6:
				u, v = y, h-1-x
			case 7:
				u, v = w-1-y, h-1-x
			case 8:
				u, v = w-1-y, x
			}
			out.SetRGBA(x, y, src.RGBAAt(u, v))
		}
	}
	return out
}

// orientation reads how a phone was held from a JPEG. It returns 1, for
// upright, if that isn't known.
func orientation(raw []byte) int {
	r := bufio.NewReader(bytes.NewReader(raw))
	var head [2]byte
	if io.ReadFull(r, head[:]); head != [2]byte{0xff, 0xd8} {
		return 1
	}
	for {
		var seg [4]byte
		if _, err := io.ReadFull(r, seg[:]); err != nil || seg[0] != 0xff || seg[1] == 0xda {
			return 1
		}
		n := int(binary.BigEndian.Uint16(seg[2:])) - 2
		if n < 0 {
			return 1
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(r, data); err != nil {
			return 1
		}
		if seg[1] != 0xe1 || !bytes.HasPrefix(data, []byte("Exif\x00\x00")) {
			continue
		}
		data = data[6:]
		if len(data) < 8 {
			return 1
		}
		var order binary.ByteOrder = binary.BigEndian
		if data[0] == 'I' {
			order = binary.LittleEndian
		}
		at := int(order.Uint32(data[4:]))
		if at < 8 || at+2 > len(data) {
			return 1
		}
		for i := range int(order.Uint16(data[at:])) {
			entry := at + 2 + 12*i
			if entry+12 > len(data) {
				return 1
			}
			if order.Uint16(data[entry:]) == 0x0112 {
				return int(order.Uint16(data[entry+8:]))
			}
		}
		return 1
	}
}
