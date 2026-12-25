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

func TestLettersHaveOneWidth(t *testing.T) {
	for _, s := range []string{"hello မင်္ဂလာပါ ခရီးဈေးရောက်နေ │", "हिन्दी नमस्ते", "น้ำ", "Meron ㅤㅤ x", "a­b", "\x1b[31mខ្មែរ\x1b[m ደህና"} {
		got := steady(s, false)
		if want := ansi.StringWidth(s); ansi.StringWidth(got) != want || ansi.StringWidthWc(got) != want {
			t.Errorf("%+q -> %+q: %d and %d, want %d", s, got, ansi.StringWidth(got), ansi.StringWidthWc(got), want)
		}
		if strings.ContainsFunc(got, odd) {
			t.Errorf("%+q", got)
		}
	}
	for _, s := range []string{"ሰላም ❤️ \U0001F44D\U0001F3FD é", "السلام عليكم"} {
		if steady(s, false) != s {
			t.Errorf("changed %q", s)
		}
	}
	if s := "हिन्दी"; steady(s, true) != s {
		t.Error("changed though the terminal joins them")
	}
}

// These came out the same width in kitty as for the renderer.
func TestKittyWidths(t *testing.T) {
	for in, want := range map[string]string{
		"a️b":              "a b",
		"✌ ✌️ ✌\U0001F3FD": "✌︎ ✌️ ✌︎",
		"⌚︎":               "⌚",
		"‍\U0001F3FD!":     "!",
		"ရောက်":            "ရေ က်",
	} {
		if got := steady(in, true); got != want {
			t.Errorf("%+q: %+q, want %+q", in, got, want)
		}
	}
}
