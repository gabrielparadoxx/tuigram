package demo

import (
	"context"
	"errors"

	"tuigram/internal/chat"
)

func (b *Backend) Reactions(_ context.Context, chatID int64) ([]chat.ReactionChoice, error) {
	if chatID == chat.ChannelID(40) { // one where they are off
		return nil, nil
	}
	return []chat.ReactionChoice{{Emoji: "👍", Name: "Thumbs Up"}, {Emoji: "👎", Name: "Thumbs Down"}, {Emoji: "❤", Name: "Red Heart"},
		{Emoji: "🔥", Name: "Fire"}, {Emoji: "🎉", Name: "Party Popper"}, {Emoji: "😁", Name: "Beaming Face"}, {Emoji: "😢", Name: "Crying Face"},
		{Emoji: "🤔", Name: "Thinking Face"}, {Emoji: "🙏", Name: "Folded Hands"}, {Emoji: "👀", Name: "Eyes"}, {Emoji: "💯", Name: "Hundred Points"}}, nil
}

func (b *Backend) React(_ context.Context, chatID int64, id int, emoji string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.msgs[chatID] {
		if m := &b.msgs[chatID][i]; m.ID == id {
			m.Reactions = chat.Reacted(m.Reactions, emoji)
			return nil
		}
	}
	return errors.New("that message is gone")
}
