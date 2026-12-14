package emoji

import "testing"

func TestIs(t *testing.T) {
	for s, want := range map[string]bool{"🔥": true, "❤️": true, "❤": true, "👍🏽": true, "😶‍🌫️": true, "🇪🇹": true,
		"": false, "a": false, "1": false, "🔥🔥": false, "🔥 ": true, "hi 🔥": false} {
		if Is(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
}
