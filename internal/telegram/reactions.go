package telegram

import (
	"context"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

func reactions(raw tg.MessageReactions) []chat.Reaction {
	var out []chat.Reaction
	special := -1 // emojis from packs look the same here, so they are counted together
	for _, r := range raw.Results {
		_, mine := r.GetChosenOrder()
		x := chat.Reaction{Count: r.Count, Mine: mine}
		switch e := r.Reaction.(type) {
		case *tg.ReactionEmoji:
			x.Emoji = chat.CleanLine(e.Emoticon)
		case *tg.ReactionPaid:
			x.Emoji, x.Special = "⭐", true
		case *tg.ReactionCustomEmoji:
			if special >= 0 {
				out[special].Count += r.Count
				out[special].Mine = out[special].Mine || mine
				continue
			}
			x.Emoji, x.Special, special = chat.SpecialReaction, true, len(out)
		}
		if x.Emoji != "" && x.Count > 0 {
			out = append(out, x)
		}
	}
	return out
}

// React changes our reaction to a message. An empty one removes it.
func (c *Client) React(ctx context.Context, chatID int64, id int, emoji string) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	req := &tg.MessagesSendReactionRequest{Peer: in, MsgID: id}
	list := []tg.ReactionClass{} // empty rather than missing
	if emoji != "" {
		list = append(list, &tg.ReactionEmoji{Emoticon: emoji})
	}
	req.SetReaction(list)
	_, err = c.api.MessagesSendReaction(ctx, req)
	return friendly(err)
}

// Reactions returns those which are allowed in a chat.
func (c *Client) Reactions(ctx context.Context, chatID int64) ([]chat.ReactionChoice, error) {
	in, err := c.input(chatID)
	if err != nil {
		return nil, err
	}
	var full *tg.MessagesChatFull
	switch in := in.(type) {
	case *tg.InputPeerChat:
		full, err = c.api.MessagesGetFullChat(ctx, in.ChatID)
	case *tg.InputPeerChannel:
		full, err = c.api.ChannelsGetFullChannel(ctx, &tg.InputChannel{ChannelID: in.ChannelID, AccessHash: in.AccessHash})
	}
	if err != nil {
		return nil, friendly(err)
	}
	var allowed map[string]bool // nil for all
	if full != nil {
		c.remember(tg.EntitiesFrom(full.Users, full.Chats))
		var raw tg.ChatReactionsClass // missing if they are off
		switch f := full.FullChat.(type) {
		case *tg.ChatFull:
			raw = f.AvailableReactions
		case *tg.ChannelFull:
			raw = f.AvailableReactions
		}
		switch x := raw.(type) {
		case nil, *tg.ChatReactionsNone:
			return nil, nil
		case *tg.ChatReactionsSome:
			allowed = map[string]bool{}
			for _, r := range x.Reactions {
				if e, ok := r.(*tg.ReactionEmoji); ok {
					allowed[e.Emoticon] = true
				}
			}
		}
	}
	res, err := c.api.MessagesGetAvailableReactions(ctx, 0)
	if err != nil {
		return nil, friendly(err)
	}
	all, ok := res.(*tg.MessagesAvailableReactions)
	if !ok {
		return nil, nil
	}
	var out []chat.ReactionChoice
	for _, r := range all.Reactions {
		// One which cleaning changes couldn't be sent back.
		if !r.Inactive && (allowed == nil || allowed[r.Reaction]) && chat.CleanLine(r.Reaction) == r.Reaction {
			out = append(out, chat.ReactionChoice{Emoji: r.Reaction, Name: chat.CleanLine(r.Title)})
		}
	}
	return out, nil
}
