package telegram

import (
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
)

func TestInlineBots(t *testing.T) {
	lookups := 0
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.ContactsResolveUsernameRequest:
			lookups++
			u := &tg.User{ID: 9, AccessHash: 99, FirstName: "Pic", Username: "pic", Bot: true, BotInfoVersion: 1, BotInlinePlaceholder: "Search"}
			if r.Username == "hana" {
				u = &tg.User{ID: 8, AccessHash: 88, FirstName: "Hana", Username: "hana"}
			} else if r.Username != "pic" {
				return nil, tgerr.New(400, "USERNAME_NOT_OCCUPIED")
			}
			return &tg.ContactsResolvedPeer{Peer: &tg.PeerUser{UserID: u.ID}, Users: []tg.UserClass{u}}, nil
		case *tg.MessagesGetInlineBotResultsRequest:
			if r.Query != "cats" || r.Bot.(*tg.InputUser).AccessHash != 99 {
				t.Errorf("%+v", r)
			}
			return &tg.MessagesBotResults{Gallery: true, QueryID: 70, NextOffset: "20", Results: []tg.BotInlineResultClass{
				&tg.BotInlineResult{ID: "a", Type: "photo", Thumb: &tg.WebDocument{URL: "https://x.org/a.jpg", AccessHash: 5, MimeType: "image/jpeg",
					Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeImageSize{W: 90, H: 60}}}, SendMessage: &tg.BotInlineMessageMediaAuto{}},
				&tg.BotInlineResult{ID: "b", Type: "photo", Title: "no\x1b[2J proxy", Thumb: &tg.WebDocumentNoProxy{URL: "https://x.org/b.jpg", MimeType: "image/jpeg"},
					SendMessage: &tg.BotInlineMessageMediaAuto{}},
				&tg.BotInlineMediaResult{ID: "c", Type: "sticker", Document: sticker(1, "❤", "a"), SendMessage: &tg.BotInlineMessageMediaAuto{}},
			}}, nil
		case *tg.MessagesSendInlineBotResultRequest:
			if r.QueryID != 70 || r.ID != "a" || r.ReplyTo == nil {
				t.Errorf("%+v", r)
			}
			return &tg.Updates{Updates: []tg.UpdateClass{&tg.UpdateNewMessage{Message: &tg.Message{ID: 31, Out: true, PeerID: &tg.PeerUser{UserID: 5}, Message: "sent"}}}}, nil
		}
		t.Errorf("unexpected %T", req)
		return &tg.BoolTrue{}, nil
	})
	c.remember(tg.EntitiesFrom([]tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Meron"}}, nil))
	for _, name := range []string{"hana", "nobody", "Nobody"} {
		if got, err := c.AskInline(t.Context(), 5, name, "hi", ""); err != nil || got.Bot {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	if lookups != 2 {
		t.Errorf("%d lookups", lookups)
	}
	got, err := c.AskInline(t.Context(), 5, "Pic", "cats", "")
	if err != nil || !got.Bot || !got.Gallery || got.Next != "20" || len(got.Results) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	if f := got.Results[0].File; f == nil || f.W != 90 || f.H != 60 || !f.HasPreview {
		t.Errorf("%+v", f)
	}
	if r := got.Results[1]; r.File != nil || r.Title != "no proxy" {
		t.Errorf("%+v", r)
	}
	if f := got.Results[2].File; f == nil || f.Kind != chat.Sticker {
		t.Errorf("%+v", f)
	}
	if m, err := c.SendInline(t.Context(), chat.Target{Chat: 5, ReplyTo: 3}, got.Results[0]); err != nil || m.ID != 31 {
		t.Errorf("%+v %v", m, err)
	}
}

func TestCommandsAndMentions(t *testing.T) {
	bot := &tg.User{ID: 9, AccessHash: 99, FirstName: "Build", Username: "build_bot", Bot: true, BotInfoVersion: 1}
	hana := &tg.User{ID: 8, AccessHash: 88, FirstName: "Hana", Usernames: []tg.Username{{Username: "hana", Active: true}}}
	info := tg.BotInfo{UserID: 9, Commands: []tg.BotCommand{{Command: "start", Description: "begin"}}}
	group := &tg.Channel{ID: 7, AccessHash: 77, Title: "Nerds", Megagroup: true, Photo: &tg.ChatPhotoEmpty{}}
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.UsersGetFullUserRequest:
			full := tg.UserFull{ID: 9}
			full.SetBotInfo(info)
			return &tg.UsersUserFull{FullUser: full, Users: []tg.UserClass{bot}}, nil
		case *tg.ChannelsGetFullChannelRequest:
			return &tg.MessagesChatFull{FullChat: &tg.ChannelFull{ID: 7, ChatPhoto: &tg.PhotoEmpty{}, BotInfo: []tg.BotInfo{info}}, Users: []tg.UserClass{bot}}, nil
		case *tg.ChannelsGetParticipantsRequest:
			if f, ok := r.Filter.(*tg.ChannelParticipantsMentions); !ok || f.Q != "ha" || f.TopMsgID != 40 {
				t.Errorf("%+v", r.Filter)
			}
			return &tg.ChannelsChannelParticipants{Count: 1, Participants: []tg.ChannelParticipantClass{&tg.ChannelParticipant{UserID: 8}}, Users: []tg.UserClass{hana}}, nil
		}
		t.Errorf("unexpected %T", req)
		return &tg.BoolTrue{}, nil
	})
	c.remember(tg.EntitiesFrom([]tg.UserClass{bot}, []tg.ChatClass{group}))
	if l, err := c.Commands(t.Context(), 9); err != nil || len(l) != 1 || l[0] != (chat.Command{Name: "start", About: "begin"}) {
		t.Errorf("%+v %v", l, err)
	}
	if l, err := c.Commands(t.Context(), chat.ChannelID(7)); err != nil || len(l) != 1 || l[0].Bot != "build_bot" {
		t.Errorf("%+v %v", l, err)
	}
	l, all, err := c.Mentions(t.Context(), chat.ChannelID(7), 40, "ha")
	if err != nil || all || len(l) != 1 || l[0].Username != "hana" || l[0].Name != "Hana" {
		t.Errorf("%+v %v %v", l, all, err)
	}
}

func TestFoundChatsHaveUsernames(t *testing.T) {
	c := client(func(bin.Encoder) (bin.Encoder, error) {
		return &tg.ContactsFound{Results: []tg.PeerClass{&tg.PeerUser{UserID: 5}, &tg.PeerChannel{ChannelID: 7}},
			Users: []tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Maroon", Username: "maroon"}},
			Chats: []tg.ChatClass{&tg.Channel{ID: 7, AccessHash: 77, Title: "Maroon 5", Broadcast: true, Photo: &tg.ChatPhotoEmpty{},
				Usernames: []tg.Username{{Username: "old"}, {Username: "maroon5", Active: true}}}}}, nil
	})
	l, err := c.FindChats(t.Context(), "@maroon")
	if err != nil || len(l) != 2 || l[0].Username != "maroon" || l[1].Username != "maroon5" {
		t.Errorf("%+v %v", l, err)
	}
}
