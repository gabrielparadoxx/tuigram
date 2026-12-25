package chat

import (
	"slices"
	"testing"
)

func TestReacted(t *testing.T) {
	list := []Reaction{{Emoji: "👍", Count: 2, Mine: true}, {Emoji: "🔥", Count: 1}, {Emoji: SpecialReaction, Special: true, Count: 4}}
	before := slices.Clone(list)
	for emoji, want := range map[string][]Reaction{
		"":  {{Emoji: "👍", Count: 1}, list[1], list[2]},
		"🔥": {{Emoji: "👍", Count: 1}, {Emoji: "🔥", Count: 2, Mine: true}, list[2]},
		"👍": list,
		"🎉": {{Emoji: "👍", Count: 1}, list[1], list[2], {Emoji: "🎉", Count: 1, Mine: true}},
	} {
		if got := Reacted(list, emoji); !slices.Equal(got, want) {
			t.Errorf("%q: %+v", emoji, got)
		}
	}
	if !slices.Equal(list, before) {
		t.Error("changed the old ones")
	}
	if got := Reacted(Reacted(nil, "👍"), ""); len(got) != 0 {
		t.Error(got)
	}
	now := KeepMine([]Reaction{{Emoji: "🔥", Count: 3}, {Emoji: "👍", Count: 9}}, list)
	if now[0].Mine || !now[1].Mine {
		t.Error(now)
	}
}
