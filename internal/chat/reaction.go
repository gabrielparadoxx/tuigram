package chat

import "slices"

// Reaction is an emoji under a message.
type Reaction struct {
	Emoji string
	// Special ones are paid, or emojis from a pack, which have no text. They
	// are only shown, all but the paid ones as the same sign.
	Special bool
	Count   int
	Mine    bool
}

// SpecialReaction stands for emojis from packs.
const SpecialReaction = "◈"

// ReactionChoice is one we can add.
type ReactionChoice struct{ Emoji, Name string }

// Reacted returns the reactions after ours changed to an emoji, or to none.
func Reacted(list []Reaction, emoji string) []Reaction {
	var out []Reaction
	found := emoji == ""
	for _, r := range list {
		if r.Mine {
			r.Count--
			r.Mine = false
		}
		if !r.Special && r.Emoji == emoji && !found {
			r.Count++
			r.Mine, found = true, true
		}
		if r.Count > 0 {
			out = append(out, r)
		}
	}
	if !found {
		out = append(out, Reaction{Emoji: emoji, Count: 1, Mine: true})
	}
	return out
}

// KeepMine marks which of the new reactions are ours, for news which doesn't say.
func KeepMine(now, before []Reaction) []Reaction {
	now = slices.Clone(now)
	for i := range now {
		now[i].Mine = slices.ContainsFunc(before, func(r Reaction) bool {
			return r.Mine && r.Emoji == now[i].Emoji && r.Special == now[i].Special
		})
	}
	return now
}
