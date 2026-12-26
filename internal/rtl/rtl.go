// Package rtl puts text written from right to left, like Arabic, Persian and
// Hebrew, into the order in which it's shown. Many terminals draw every
// character to the right of the last one, which shows it backwards.
//
// Only what is drawn should go through it: the result is no longer the text.
package rtl

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/unicode/bidi"
)

// Mode is what a terminal leaves to do.
type Mode int

const (
	// Off is for terminals which do it all, or nothing we know of.
	Off Mode = iota
	// Words is for terminals which draw each word the right way around, with
	// its letters joined, but the words from left to right.
	Words
	// Full is for terminals which do nothing: it also joins the letters.
	Full
)

// Dir is where a paragraph starts.
type Dir int

const (
	Auto Dir = iota // the side of its first letter
	// Left is for code, which also keeps the look of its background.
	Left
)

// Slot is where a character ended up, in cells.
type Slot struct{ X, W int }

// Line is a line as it's drawn. It's as wide as it was.
type Line struct {
	Text string
	// Slots are the places of its characters, in the order of the text. They
	// are nil if nothing moved.
	Slots []Slot
	// FromRight is set if the line is read from the right.
	FromRight bool
}

// Has reports whether something in a text is written from right to left.
func Has(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0xD6 { // nothing below U+0590 is
			return strings.ContainsFunc(s[i:], fromRight)
		}
	}
	return false
}

func fromRight(r rune) bool {
	if r < 0x590 {
		return false
	}
	p, _ := bidi.LookupRune(r)
	c := p.Class()
	return c == bidi.R || c == bidi.AL || c == bidi.AN
}

// String is Lines for a single line, without the places.
func String(mode Mode, s string) string {
	if mode == Off || !Has(s) {
		return s
	}
	return Lines(mode, []string{s}, Auto)[0].Text
}

// letter is a character with the marks on it.
type letter struct {
	text  string
	w     int
	pen   int // which of the styles it has
	class bidi.Class
	level int
	first rune
}

// Lines orders the lines which one paragraph was wrapped into. They may have
// styles, which stay with their letters.
func Lines(mode Mode, lines []string, dir Dir) []Line {
	out := make([]Line, len(lines))
	for i, l := range lines {
		out[i].Text = l
	}
	if mode == Off || !slices.ContainsFunc(lines, Has) {
		return out
	}
	// The direction of a sign depends on what is around it, so all lines are
	// looked at together.
	var all []letter
	from := make([]int, len(lines)+1)
	pens := make([][]pen, len(lines))
	for i, l := range lines {
		var letters []letter
		letters, pens[i] = split(l)
		all = append(append(all, letters...), letter{text: " ", first: ' ', class: bidi.WS})
		from[i+1] = len(all)
	}
	base := 0
	if dir == Auto {
		base = start(all)
	}
	resolve(all, base)
	for i := range lines {
		out[i] = draw(mode, all[from[i]:from[i+1]-1], pens[i], base, dir == Left)
	}
	return out
}

// pen is a style, as the sequences which turn it on.
type pen struct{ style, link string }

// font is what of a style changes the font: bold (1) and italic (3).
func (p pen) font() (font string) {
	params := strings.FieldsFunc(p.style, func(r rune) bool { return !unicode.IsDigit(r) })
	for i := 0; i < len(params); i++ {
		switch params[i] {
		case "38", "48", "58": // a color, whose numbers mean something else
			if i+1 < len(params) && params[i+1] == "2" {
				i += 4
			} else {
				i += 2
			}
		case "1", "3":
			font += params[i]
		}
	}
	return font
}

// split takes a line with styles apart.
func split(s string) (out []letter, pens []pen) {
	pens = []pen{{}}
	var text strings.Builder
	var at []int // the pen of each byte
	now := pen{}
	for len(s) > 0 {
		if s[0] != 0x1B {
			n := strings.IndexByte(s, 0x1B)
			if n < 0 {
				n = len(s)
			}
			if pens[len(pens)-1] != now {
				pens = append(pens, now)
			}
			for range n {
				at = append(at, len(pens)-1)
			}
			text.WriteString(s[:n])
			s = s[n:]
			continue
		}
		seq, _, n, _ := ansi.DecodeSequence(s, ansi.NormalState, nil)
		switch {
		case strings.HasPrefix(seq, "\x1b]8;"):
			now.link = seq
			if rest := strings.TrimRight(seq, "\x07\x1b\\"); strings.HasSuffix(rest, ";") {
				now.link = "" // the end of one
			}
		case seq == "\x1b[m" || seq == "\x1b[0m":
			now.style = ""
		case strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m"):
			now.style += seq
		}
		s = s[max(1, n):]
	}
	rest, i := text.String(), 0
	for rest != "" {
		c, w := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if c == "" {
			c = rest
		}
		first, _ := utf8.DecodeRuneInString(c)
		p, _ := bidi.LookupRune(first)
		out = append(out, letter{text: c, w: w, pen: at[i], first: first, class: p.Class()})
		rest, i = rest[len(c):], i+len(c)
	}
	return out, pens
}

// draw puts the letters of a line in order.
func draw(mode Mode, line []letter, pens []pen, base int, fill bool) Line {
	n := len(line)
	for n > 0 && line[n-1].class == bidi.WS { // these stay on the right
		n--
	}
	order := visual(line[:n])
	for i := n; i < len(line); i++ {
		order = append(order, i)
	}

	text := make([]string, len(line))
	joined := make([]bool, len(line)) // drawn together with the one before
	for i, l := range line {
		text[i] = l.text
		if l.level%2 == 1 {
			text[i] = mirrored(l)
		}
	}
	if mode == Full {
		shape(line, text, joined)
	}
	say := make([]string, len(order)) // from left to right
	for at, i := range order {
		say[at] = text[i]
	}
	if mode == Words {
		unturn(line, pens, order, say)
	}

	out := Line{Slots: make([]Slot, len(line)), FromRight: base == 1}
	var b strings.Builder
	x, total, now := 0, 0, pen{}
	use := func(p pen) {
		if now.link != "" && now.link != p.link {
			b.WriteString("\x1b]8;;\x07")
		}
		if now.style != p.style {
			if now.style != "" {
				b.WriteString("\x1b[m")
			}
			b.WriteString(p.style)
		}
		if p.link != "" && p.link != now.link {
			b.WriteString(p.link)
		}
		now = p
	}
	for at, i := range order {
		total += line[i].w
		if joined[i] {
			continue
		}
		use(pens[line[i].pen])
		b.WriteString(say[at])
		out.Slots[i] = Slot{x, line[i].w}
		x += line[i].w
	}
	for i := range line {
		if joined[i] {
			out.Slots[i] = out.Slots[i-1]
		}
	}
	if !fill {
		use(pen{})
	}
	b.WriteString(strings.Repeat(" ", total-x)) // joined letters take less space
	use(pen{})
	out.Text = b.String()
	return out
}

// unturn turns words back for a terminal which turns them itself. It does so
// with every group of letters of the same font. Styles stay where they are, as
// the terminal doesn't move those.
func unturn(line []letter, pens []pen, order []int, say []string) {
	group := func(at int) string {
		l := line[order[at]]
		if s := script(l.first); s != "" && l.w == 1 {
			return s + pens[l.pen].font()
		}
		return ""
	}
	for from := 0; from < len(order); {
		to, g := from+1, group(from)
		for g != "" && to < len(order) && group(to) == g {
			to++
		}
		// Signs alone don't belong to a script, so they aren't turned.
		if g != "" && slices.ContainsFunc(order[from:to], func(i int) bool { return unicode.In(line[i].first, unicode.Arabic, unicode.Hebrew) }) {
			slices.Reverse(say[from:to])
		}
		from = to
	}
}

// script is which font a character comes from, for those which get turned.
func script(r rune) string {
	switch {
	case r >= 0x600 && r <= 0x6FF, r >= 0x750 && r <= 0x77F, r >= 0x870 && r <= 0x8FF, r >= 0xFB50 && r <= 0xFDFF, r >= 0xFE70 && r <= 0xFEFE:
		return "arabic"
	case r >= 0x590 && r <= 0x5FF, r >= 0xFB1D && r <= 0xFB4F:
		return "hebrew"
	}
	return ""
}
