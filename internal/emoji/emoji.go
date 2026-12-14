// Package emoji has the list of emojis with their names.
package emoji

import (
	_ "embed"
	"strings"
	"sync"
)

// The list comes from Unicode's emoji-test.txt, without skin tones and joined
// sequences, which many terminals draw with the wrong width.
//
//go:embed emoji.txt
var data string

type Emoji struct{ Text, Name string }

var All = sync.OnceValue(func() []Emoji {
	var out []Emoji
	for line := range strings.Lines(data) {
		if text, name, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
			out = append(out, Emoji{text, name})
		}
	}
	return out
})

// Base removes what only changes the look of an emoji: the skin tone and the
// selector between its colorful and its plain form.
func Base(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0xFE0F || (r >= 0x1F3FB && r <= 0x1F3FF) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

var known = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for _, e := range All() {
		out[Base(e.Text)] = true
	}
	return out
})

// Is reports whether a text is a single emoji.
func Is(s string) bool {
	s = Base(s)
	if s == "" || len(s) > 64 {
		return false
	}
	// Joined emojis aren't in the list, but their parts are.
	for part := range strings.SplitSeq(s, "\u200D") {
		if !known()[part] {
			return false
		}
	}
	return true
}

// Extra words people look for, which the official names lack.
var aliases = map[string]string{
	"face with tears of joy": "lol laugh haha", "rolling on the floor laughing": "lol rofl laugh",
	"red heart": "love", "thumbs up": "yes ok like +1", "thumbs down": "no dislike -1", "folded hands": "pray thanks please",
	"fire": "lit hot", "hundred points": "100 perfect", "party popper": "tada congrats celebrate", "loudly crying face": "sad sob",
	"smiling face with heart-eyes": "love", "thinking face": "hmm", "clapping hands": "bravo applause", "person shrugging": "idk",
	"skull": "dead", "eyes": "look see", "flexed biceps": "strong muscle", "check mark button": "done yes", "cross mark": "no wrong",
	"face blowing a kiss": "love", "waving hand": "hi hello bye", "rocket": "launch ship", "hot beverage": "coffee tea buna",
}

// Search finds emojis with all words in their name.
func Search(query string) []Emoji {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return All()
	}
	var first, rest []Emoji
	for _, e := range All() {
		name := strings.ToLower(e.Name)
		text := name + " " + aliases[name]
		match := true
		for _, w := range words {
			match = match && strings.Contains(text, w)
		}
		switch {
		case !match:
		case strings.HasPrefix(name, words[0]) || strings.Contains(" "+text, " "+words[0]):
			first = append(first, e)
		default:
			rest = append(rest, e)
		}
	}
	return append(first, rest...)
}
