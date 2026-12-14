package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestPlainEmojisHaveOneWidth(t *testing.T) {
	for _, s := range []string{
		"Leyan \U0001F636‍\U0001F32B️ 2024", "a ❤️ b", "\U0001F44D\U0001F3FD!", "1️⃣ x",
		"\x1b[1;38;2;1;2;3m❤️\x1b[m ደህና 🇫🇷", "plain", "two\nlines ❤️",
	} {
		got := plainEmojis(s)
		for i, line := range strings.Split(got, "\n") {
			want := ansi.StringWidth(strings.Split(s, "\n")[i])
			if wc, gr := ansi.StringWidthWc(line), ansi.StringWidth(line); wc != want || gr != want {
				t.Errorf("%+q -> %+q: %d and %d, want %d", s, got, wc, gr, want)
			}
		}
	}
	if s := "\x1b[31mred\x1b[m ✅ é ደ"; plainEmojis(s) != s {
		t.Errorf("changed %q", plainEmojis(s))
	}
}
