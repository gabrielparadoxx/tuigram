package notify

import (
	"image"
	"image/color"
	"strings"
)

// plane is the logo: a paper plane made of blocks, with a cursor below.
const plane = `
..................##
...............#####
............######o#
.........#######oo##
......########oo###.
...#########oo####..
##########oo######..
#########oo######...
..######oo#######...
....###oo#######....
......oo########....
......oo#######.....
......ooo######.....
......oooo####......
......ooo.####......
......oo...###......
......o.....#.......
....................
=====...............
=====...............`

// dot goes over the corner while there is something new.
const dot = `
.***.
*****
*****
*****
.***.`

const logoSide = 20

var logoColors = map[byte]color.NRGBA{
	'#': {0x89, 0xB4, 0xFA, 255}, 'o': {0x58, 0x7C, 0xC4, 255}, '=': {0xA6, 0xE3, 0xA1, 255}, '*': {0xF3, 0x8B, 0xA8, 255},
}

// logo draws the logo with blocks of scale pixels.
func logo(scale int, unread bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, logoSide*scale, logoSide*scale))
	put := func(art string, left, top int) {
		for y, row := range strings.Split(strings.TrimPrefix(art, "\n"), "\n") {
			for x := range len(row) {
				c, ok := logoColors[row[x]]
				if !ok {
					continue
				}
				for i := range scale * scale {
					img.SetNRGBA((left+x)*scale+i%scale, (top+y)*scale+i/scale, c)
				}
			}
		}
	}
	put(plane, 0, 0)
	if unread {
		put(dot, logoSide-5, logoSide-5)
	}
	return img
}
