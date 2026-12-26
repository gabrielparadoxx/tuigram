package rtl

import "strings"

// Arabic letters look different at the start, in the middle and at the end of
// a word. Fonts usually choose, but a terminal which draws one cell after the
// other can't. Unicode has these forms as characters of their own.

const (
	lam     = 0x644
	tatweel = 0x640 // the line which makes words longer
	unjoin  = "\u200c"
	rejoin  = "\u200d"
)

// form is where the forms of a letter are: alone, at the end, at the start and
// in the middle. Those with less than four don't join the next letter.
type form struct {
	at rune
	n  int
}

var forms = map[rune]form{
	// Arabic
	0x622: {0xFE81, 2}, 0x623: {0xFE83, 2}, 0x624: {0xFE85, 2}, 0x625: {0xFE87, 2}, 0x626: {0xFE89, 4},
	0x627: {0xFE8D, 2}, 0x628: {0xFE8F, 4}, 0x629: {0xFE93, 2}, 0x62A: {0xFE95, 4}, 0x62B: {0xFE99, 4}, 0x62C: {0xFE9D, 4},
	0x62D: {0xFEA1, 4}, 0x62E: {0xFEA5, 4}, 0x62F: {0xFEA9, 2}, 0x630: {0xFEAB, 2}, 0x631: {0xFEAD, 2}, 0x632: {0xFEAF, 2},
	0x633: {0xFEB1, 4}, 0x634: {0xFEB5, 4}, 0x635: {0xFEB9, 4}, 0x636: {0xFEBD, 4}, 0x637: {0xFEC1, 4}, 0x638: {0xFEC5, 4},
	0x639: {0xFEC9, 4}, 0x63A: {0xFECD, 4}, 0x641: {0xFED1, 4}, 0x642: {0xFED5, 4}, 0x643: {0xFED9, 4}, 0x644: {0xFEDD, 4},
	0x645: {0xFEE1, 4}, 0x646: {0xFEE5, 4}, 0x647: {0xFEE9, 4}, 0x648: {0xFEED, 2}, 0x649: {0xFEEF, 2}, 0x64A: {0xFEF1, 4},
	// Persian: پ چ ژ ک گ ی
	0x67E: {0xFB56, 4}, 0x686: {0xFB7A, 4}, 0x698: {0xFB8A, 2}, 0x6A9: {0xFB8E, 4}, 0x6AF: {0xFB92, 4}, 0x6CC: {0xFBFC, 4},
	// Urdu, Pashto, Sindhi, Kurdish, Uyghur
	0x671: {0xFB50, 2}, 0x679: {0xFB66, 4}, 0x67A: {0xFB5E, 4}, 0x67B: {0xFB52, 4}, 0x67F: {0xFB62, 4}, 0x680: {0xFB5A, 4},
	0x683: {0xFB76, 4}, 0x684: {0xFB72, 4}, 0x687: {0xFB7E, 4}, 0x688: {0xFB88, 2}, 0x68C: {0xFB84, 2}, 0x68D: {0xFB82, 2},
	0x68E: {0xFB86, 2}, 0x691: {0xFB8C, 2}, 0x6A4: {0xFB6A, 4}, 0x6A6: {0xFB6E, 4}, 0x6AD: {0xFBD3, 4}, 0x6B1: {0xFB9A, 4},
	0x6B3: {0xFB96, 4}, 0x6BA: {0xFB9E, 2}, 0x6BB: {0xFBA0, 4}, 0x6BE: {0xFBAA, 4}, 0x6C0: {0xFBA4, 2}, 0x6C1: {0xFBA6, 4},
	0x6C5: {0xFBE0, 2}, 0x6C6: {0xFBD9, 2}, 0x6C7: {0xFBD7, 2}, 0x6C8: {0xFBDB, 2}, 0x6C9: {0xFBE2, 2}, 0x6CB: {0xFBDE, 2},
	0x6D0: {0xFBE4, 4}, 0x6D2: {0xFBAE, 2}, 0x6D3: {0xFBB0, 2},
}

// lamAlef are the forms of lam with each alef, alone and at the end. They
// always become one letter.
var lamAlef = map[rune]rune{0x622: 0xFEF5, 0x623: 0xFEF7, 0x625: 0xFEF9, 0x627: 0xFEFB}

// shape replaces letters with their forms. joined is set for those which became
// part of the one before.
func shape(line []letter, text []string, joined []bool) {
	joinsNext := func(l letter) bool {
		if strings.Contains(l.text, unjoin) {
			return false
		}
		return l.first == tatweel || forms[l.first].n == 4 || strings.Contains(l.text, rejoin)
	}
	joinsLast := func(l letter) bool { return l.first == tatweel || forms[l.first].n >= 2 }
	invisible := strings.NewReplacer(unjoin, "", rejoin, "") // they did their part
	for i, l := range line {
		f, ok := forms[l.first]
		if !ok || joined[i] {
			text[i] = invisible.Replace(text[i])
			continue
		}
		at, rest := f.at, l.text[len(string(l.first)):]
		before := i > 0 && joinsNext(line[i-1]) && joinsLast(l)
		if before {
			at++
		}
		if i+1 < len(line) && joinsNext(l) {
			next := line[i+1]
			if both, ok := lamAlef[next.first]; ok && l.first == lam {
				if at = both; before {
					at++
				}
				joined[i+1] = true
				rest += next.text[len(string(next.first)):]
			} else if joinsLast(next) {
				at += 2
			}
		} else if f.n == 4 && strings.Contains(l.text, rejoin) && !strings.Contains(l.text, unjoin) {
			at += 2
		}
		text[i] = invisible.Replace(string(at) + rest)
	}
}
