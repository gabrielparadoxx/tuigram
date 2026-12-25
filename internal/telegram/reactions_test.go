package telegram

import (
	"fmt"
	"slices"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

func counted(e tg.ReactionClass, n int, mine bool) tg.ReactionCount {
	r := tg.ReactionCount{Reaction: e, Count: n}
	if mine {
		r.SetChosenOrder(0)
	}
	return r
}

func TestReactionsAreRead(t *testing.T) {
	c := client(nil)
	raw := &tg.Message{ID: 3, PeerID: &tg.PeerUser{UserID: 5}, Message: "hi"}
	raw.SetReactions(tg.MessageReactions{Min: true, Results: []tg.ReactionCount{counted(&tg.ReactionPaid{}, 7, false),
		counted(&tg.ReactionEmoji{Emoticon: "👍\x1b[2J"}, 2, true), counted(&tg.ReactionCustomEmoji{DocumentID: 1}, 3, false),
		counted(&tg.ReactionCustomEmoji{DocumentID: 2}, 1, true)}})
	m, _ := c.message(raw)
	want := []chat.Reaction{{Emoji: "⭐", Special: true, Count: 7}, {Emoji: "👍", Count: 2, Mine: true}, {Emoji: chat.SpecialReaction, Special: true, Count: 4, Mine: true}}
	if !slices.Equal(m.Reactions, want) || !m.PartialReactions {
		t.Errorf("%+v", m.Reactions)
	}
}

func TestReact(t *testing.T) {
	var sent *tg.MessagesSendReactionRequest
	var allowed tg.ChatReactionsClass
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.MessagesSendReactionRequest:
			sent = r
			return &tg.Updates{}, nil
		case *tg.MessagesGetAvailableReactionsRequest:
			var list []tg.AvailableReaction
			for _, e := range []string{"👍", "🔥", "🎃"} {
				doc := &tg.DocumentEmpty{}
				list = append(list, tg.AvailableReaction{Reaction: e, Title: "name of " + e, Inactive: e == "🎃", StaticIcon: doc,
					AppearAnimation: doc, SelectAnimation: doc, ActivateAnimation: doc, EffectAnimation: doc})
			}
			return &tg.MessagesAvailableReactions{Reactions: list}, nil
		case *tg.ChannelsGetFullChannelRequest:
			full := &tg.ChannelFull{ID: 7, ChatPhoto: &tg.PhotoEmpty{}}
			if allowed != nil {
				full.SetAvailableReactions(allowed)
			}
			return &tg.MessagesChatFull{FullChat: full}, nil
		}
		return nil, fmt.Errorf("unexpected %T", req)
	})
	c.remember(tg.EntitiesFrom([]tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Hana"}},
		[]tg.ChatClass{&tg.Channel{ID: 7, AccessHash: 77, Title: "Nerds", Megagroup: true, Photo: &tg.ChatPhotoEmpty{}}}))
	if err := c.React(t.Context(), 5, 3, "🔥"); err != nil || sent.MsgID != 3 || len(sent.Reaction) != 1 {
		t.Error(sent, err)
	}
	if err := c.React(t.Context(), 5, 3, ""); err != nil || len(sent.Reaction) != 0 || !sent.Flags.Has(0) {
		t.Error(sent, err)
	}
	for _, x := range []struct {
		chat    int64
		allowed tg.ChatReactionsClass
		want    int
	}{{5, nil, 2}, {chat.ChannelID(7), nil, 0}, {chat.ChannelID(7), &tg.ChatReactionsNone{}, 0}, {chat.ChannelID(7), &tg.ChatReactionsAll{}, 2},
		{chat.ChannelID(7), &tg.ChatReactionsSome{Reactions: []tg.ReactionClass{&tg.ReactionEmoji{Emoticon: "🔥"}}}, 1}} {
		allowed = x.allowed
		if list, err := c.Reactions(t.Context(), x.chat); err != nil || len(list) != x.want {
			t.Errorf("%+v: %v %v", x, list, err)
		}
	}
}
