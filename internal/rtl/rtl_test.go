package rtl

import (
	"math/rand/v2"
	"os/exec"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// What FriBidi, the usual library for this, makes of random texts.
func TestLikeFriBidi(t *testing.T) {
	if _, err := exec.LookPath("fribidi"); err != nil {
		t.Skip("needs fribidi")
	}
	parts := strings.Split("سلام|دنیا|لا|إلا|پچژگک|ی|ء|مرحبا|بِسْمِ|می\u200cخواهم|שלום|עולם|hello|World|a|1|23|1.5|10,000|٣|۴۵|-|+|$|%|.|،|؟|!|?|:|, |(|)|[|]|«|»|\"|/| | | | | |_|#|@|ـ", "|")
	r := rand.New(rand.NewPCG(1, 2))
	var texts []string
	for range 20000 {
		s := ""
		for range 1 + r.IntN(12) {
			s += parts[r.IntN(len(parts))]
		}
		if s = strings.TrimSpace(s); s != "" {
			texts = append(texts, s)
		}
	}
	cmd := exec.Command("fribidi", "--nopad", "--nobreak", "--reordernsm", "--clean")
	cmd.Stdin = strings.NewReader(strings.Join(texts, "\n") + "\n")
	data, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(want) != len(texts) {
		t.Fatalf("%d lines for %d", len(want), len(texts))
	}
	bad := 0
	for i, s := range texts {
		if got := strings.TrimRight(String(Full, s), " "); got != strings.TrimRight(want[i], " ") {
			if bad++; bad < 10 {
				t.Errorf("%q\n got %+q\nwant %+q", s, got, want[i])
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d differ", bad, len(texts))
	}
}

func TestJoining(t *testing.T) {
	for in, want := range map[string]string{
		"سلام":         "\ufee1\ufefc\ufeb3",
		"پچژگکی":       "\ufbfd\ufb91\ufb94\ufb8b\ufb7d\ufb58", // the Persian letters
		"می\u200cخوا":  "\ufe8d\ufeee\ufea7\ufbfd\ufee3",       // nothing joins over it, and it isn't drawn
		"لَا":          "\ufefb\u064e",                         // the marks stay on their letter
		"مُ":           "\ufee1\u064f",
		"ه\u200d":      "\ufeeb",
		"שלום":         "םולש",
		"ab سلام cd":   "ab \ufee1\ufefc\ufeb3 cd",
		"سلام (abc)!":  "!(abc) \ufee1\ufefc\ufeb3",
		"no change 12": "no change 12",
	} {
		if got := strings.TrimRight(String(Full, in), " "); got != want {
			t.Errorf("%q: got %+q, want %+q", in, got, want)
		}
	}
}

// kitty turns "سلام" and "۱۲" itself, but not their order.
func TestWords(t *testing.T) {
	for in, want := range map[string]string{
		"سلام دنیا":     "دنیا سلام",
		"ab سلام دنیا":  "ab دنیا سلام",
		"سلام! (دنیا)":  "(دنیا) !سلام",
		"می\u200cخواهم": "می\u200cخواهم",
		"کد ۱۲":         "۲۱ کد",
		"רקם ٣٤":        "٤٣ רקם",
		"שלום ،،":       "،، שלום", // these belong to no script
		"שלום abc":      "abc שלום",
		"hello":         "hello",
	} {
		if got := String(Words, in); got != want {
			t.Errorf("%q: got %+q, want %+q", in, got, want)
		}
	}
}

func TestOffChangesNothing(t *testing.T) {
	if s := "سلام \x1b[1mدنیا\x1b[m"; String(Off, s) != s {
		t.Error("changed")
	}
}

// All lines of a paragraph start on the side the first one does.
func TestParagraphs(t *testing.T) {
	got := Lines(Full, []string{"שלום לכם,", "abc דג."}, Auto)
	if got[0].Text != ",םכל םולש" || got[1].Text != ".גד abc" || !got[1].FromRight {
		t.Errorf("%+v", got)
	}
	got = Lines(Full, []string{"x := שלום // דג"}, Left)
	if got[0].Text != "x := גד // םולש" || got[0].FromRight {
		t.Errorf("%+v", got)
	}
}

// Each letter keeps its style and its link, wherever it goes.
func TestStyles(t *testing.T) {
	const bold, link, end = "\x1b[1;38;2;1;3;5m", "\x1b]8;;https://example.com\x07", "\x1b]8;;\x07"
	in := "אב " + bold + "גד" + "\x1b[m " + link + "\x1b[4mהו\x1b[m" + end + " ab"
	want := "ab " + "\x1b[4m" + link + "וה" + end + "\x1b[m " + bold + "דג" + "\x1b[m" + " בא"
	if got := String(Full, in); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	// A terminal which turns the word doesn't turn its colors.
	if got := String(Words, "\x1b[31mאב\x1b[mגד"); got != "אב\x1b[31mגד\x1b[m" {
		t.Errorf("%+v", got)
	}
	// Bold is another font, so it's a word of its own there.
	if got := String(Words, bold+"אב\x1b[mגד"); got != "גד"+bold+"אב\x1b[m" {
		t.Errorf("%+v", got)
	}
}

func TestPlaces(t *testing.T) {
	texts := []string{"سلا دنیا ab 12", "ab שלום (12) לא, לָא", "إلا لا لا", "👍 سلام 👍🏽 é", "سلام   "}
	for _, mode := range []Mode{Words, Full} {
		for _, s := range texts {
			l := Lines(mode, []string{s}, Auto)[0]
			if a, b := ansi.StringWidth(l.Text), ansi.StringWidth(s); a != b {
				t.Errorf("%q: %d wide instead of %d", s, a, b)
			}
			i, taken := 0, map[int]int{}
			for rest := s; rest != ""; i++ {
				c, w := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
				rest = rest[len(c):]
				slot := l.Slots[i]
				taken[slot.X]++
				if slot.W != w {
					t.Errorf("%q: %q is %d wide", s, c, slot.W)
				}
				// What doesn't change its form has to be there.
				if r := []rune(c)[0]; r < 0x600 && (mode == Full || r < 0x500) && !strings.ContainsRune("()", r) {
					if got := ansi.Cut(l.Text, slot.X, slot.X+slot.W); got != c {
						t.Errorf("%q: %q at %v is %q", s, c, slot, got)
					}
				}
			}
			if i != len(l.Slots) {
				t.Errorf("%q: %d places for %d", s, len(l.Slots), i)
			}
			for x, n := range taken {
				if n > 1 && mode == Words || n > 2 {
					t.Errorf("%q: %d letters at %d", s, n, x)
				}
			}
		}
	}
}

func FuzzLines(f *testing.F) {
	f.Add("سلام \x1b[1mab\x1b[m (دنیا)", 9)
	f.Add("\x1b]8;;x\x07שלום\x1b]8;;\x07 \u200c\u0301", 0)
	f.Fuzz(func(t *testing.T, s string, at int) {
		if strings.ContainsAny(s, "\n\r") {
			t.Skip()
		}
		lines := []string{s}
		if at > 0 && at < len(s) {
			lines = []string{s[:at], s[at:]}
		}
		for _, mode := range []Mode{Words, Full} {
			Lines(mode, lines, Auto)
			Lines(mode, lines, Left)
		}
	})
}
