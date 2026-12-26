package rtl

import (
	"slices"

	"golang.org/x/text/unicode/bidi"
)

// The Unicode bidirectional algorithm, https://www.unicode.org/reports/tr9.
// golang.org/x/text has it too, but only says which way each part goes, which
// isn't enough to order them. The names of the rules are in brackets. The
// invisible characters which force a direction aren't followed: chat.Clean
// takes them out, because they can make a text look like another one.

// start returns the level of a paragraph: 1 if it's read from the right [P2, P3].
func start(line []letter) int {
	for _, l := range line {
		switch l.class {
		case bidi.L:
			return 0
		case bidi.R, bidi.AL:
			return 1
		}
	}
	return 0
}

// side is the direction of a level.
func side(level int) bidi.Class {
	if level%2 == 1 {
		return bidi.R
	}
	return bidi.L
}

// strong is the direction of a class for the signs around it, or ON.
func strong(c bidi.Class) bidi.Class {
	switch c {
	case bidi.L:
		return bidi.L
	case bidi.R, bidi.AL, bidi.EN, bidi.AN:
		return bidi.R
	}
	return bidi.ON
}

// resolve finds the level of each letter: odd ones are read from the right.
func resolve(line []letter, base int) {
	n := len(line)
	c := make([]bidi.Class, n)
	before := side(base)
	for i, l := range line { // [W1]
		switch c[i] = l.class; l.class {
		case bidi.L, bidi.R, bidi.AL, bidi.EN, bidi.ES, bidi.ET, bidi.AN, bidi.CS, bidi.WS:
		case bidi.NSM, bidi.BN:
			c[i] = before
		default:
			c[i] = bidi.ON
		}
		before = c[i]
	}
	last := side(base)
	for i := range c { // [W2, W3]
		switch c[i] {
		case bidi.L, bidi.R, bidi.AL:
			last = c[i]
		case bidi.EN:
			if last == bidi.AL {
				c[i] = bidi.AN
			}
		}
	}
	for i := range c {
		if c[i] == bidi.AL {
			c[i] = bidi.R
		}
	}
	for i := 1; i < n-1; i++ { // [W4]
		if a := c[i-1]; a == c[i+1] && (a == bidi.EN && (c[i] == bidi.ES || c[i] == bidi.CS) || a == bidi.AN && c[i] == bidi.CS) {
			c[i] = a
		}
	}
	for i := 0; i < n; { // [W5, W6]
		j := i
		for j < n && c[j] == bidi.ET {
			j++
		}
		to := bidi.ON
		if i > 0 && c[i-1] == bidi.EN || j < n && c[j] == bidi.EN {
			to = bidi.EN
		}
		for ; i < j; i++ {
			c[i] = to
		}
		if i < n && (c[i] == bidi.ES || c[i] == bidi.CS) {
			c[i] = bidi.ON
		}
		i++
	}
	last = side(base)
	for i := range c { // [W7]
		switch c[i] {
		case bidi.L, bidi.R:
			last = c[i]
		case bidi.EN:
			if last == bidi.L {
				c[i] = bidi.L
			}
		}
	}
	brackets(line, c, base)
	for i := 0; i < n; { // [N1, N2]
		if c[i] != bidi.ON && c[i] != bidi.WS {
			i++
			continue
		}
		j := i
		for j < n && (c[j] == bidi.ON || c[j] == bidi.WS) {
			j++
		}
		a, b := side(base), side(base)
		if i > 0 {
			a = strong(c[i-1])
		}
		if j < n {
			b = strong(c[j])
		}
		if a != b {
			a = side(base)
		}
		for ; i < j; i++ {
			c[i] = a
		}
	}
	for i := range line { // [I1, I2]
		line[i].level = base
		switch {
		case c[i] == bidi.AN, c[i] == bidi.EN:
			line[i].level = base + 2 - base%2
		case c[i] != side(base):
			line[i].level = base + 1
		}
	}
}

// brackets gives both of a pair the same direction [N0].
func brackets(line []letter, c []bidi.Class, base int) {
	type opening struct {
		at    int
		close rune
	}
	var open []opening
	var pairs [][2]int
	for i, l := range line {
		p, _ := bidi.LookupRune(l.first)
		if c[i] != bidi.ON || !p.IsBracket() {
			continue
		}
		if p.IsOpeningBracket() {
			if len(open) == 63 {
				break
			}
			open = append(open, opening{i, same(mirror(l.first))})
			continue
		}
		for j := len(open) - 1; j >= 0; j-- {
			if open[j].close == same(l.first) {
				pairs = append(pairs, [2]int{open[j].at, i})
				open = open[:j]
				break
			}
		}
	}
	slices.SortFunc(pairs, func(a, b [2]int) int { return a[0] - b[0] })
	for _, p := range pairs {
		ours, other := false, false
		for _, x := range c[p[0]+1 : p[1]] {
			switch strong(x) {
			case side(base):
				ours = true
			case bidi.ON:
			default:
				other = true
			}
		}
		if !ours && !other {
			continue
		}
		to := side(base)
		if !ours {
			before := side(base)
			for i := p[0] - 1; i >= 0; i-- {
				if s := strong(c[i]); s != bidi.ON {
					before = s
					break
				}
			}
			to = before // the other one if it goes on, else that of the text
		}
		c[p[0]], c[p[1]] = to, to
	}
}

// same is for two pairs of brackets which count as equal.
func same(r rune) rune {
	switch r {
	case 0x2329:
		return 0x3008
	case 0x232A:
		return 0x3009
	}
	return r
}

// visual returns the letters from left to right [L2].
func visual(line []letter) []int {
	order := make([]int, len(line))
	highest := 0
	for i, l := range line {
		order[i] = i
		highest = max(highest, l.level)
	}
	for level := highest; level > 0; level-- {
		for i := 0; i < len(order); {
			j := i
			for j < len(order) && line[order[j]].level >= level {
				j++
			}
			slices.Reverse(order[i:j])
			i = j + 1
		}
	}
	return order
}

// mirror turns a sign like a bracket around [L4].
func mirror(r rune) rune {
	switch r {
	case '<':
		return '>'
	case '>':
		return '<'
	case '«':
		return '»'
	case '»':
		return '«'
	case '‹':
		return '›'
	case '›':
		return '‹'
	case '≤':
		return '≥'
	case '≥':
		return '≤'
	}
	if p, _ := bidi.LookupRune(r); p.IsBracket() {
		return []rune(bidi.ReverseString(string(r)))[0]
	}
	return r
}

func mirrored(l letter) string {
	if r := mirror(l.first); r != l.first {
		return string(r) + l.text[len(string(l.first)):]
	}
	return l.text
}
