package telegram

import (
	"context"
	"fmt"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

// fakeServer answers requests with prepared objects, through real encoding.
type fakeServer func(req bin.Encoder) (bin.Encoder, error)

func (f fakeServer) Invoke(_ context.Context, in bin.Encoder, out bin.Decoder) error {
	var b bin.Buffer
	if err := in.Encode(&b); err != nil {
		return fmt.Errorf("invalid request: %w", err)
	}
	res, err := f(in)
	if err != nil {
		return err
	}
	b.Reset()
	if err := res.Encode(&b); err != nil {
		return fmt.Errorf("invalid answer: %w", err)
	}
	return out.Decode(&b)
}

func client(f fakeServer) *Client {
	c := New(1, "x", "unused", nil)
	c.api = tg.NewClient(f)
	c.selfID = 1
	return c
}

func TestChatsAndHistory(t *testing.T) {
	peer := &tg.PeerChannel{ChannelID: 7}
	users := []tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Hana\x1b[2J"}}
	chats := []tg.ChatClass{&tg.Channel{ID: 7, AccessHash: 77, Title: "Nerds", Megagroup: true, Photo: &tg.ChatPhotoEmpty{}}}
	msg := &tg.Message{ID: 30, PeerID: peer, FromID: &tg.PeerUser{UserID: 5}, Date: 1000, Message: "hi"}
	older := &tg.MessageService{ID: 29, PeerID: peer, FromID: &tg.PeerUser{UserID: 5}, Date: 900, Action: &tg.MessageActionChatJoinedByLink{}}

	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.MessagesGetDialogsRequest:
			return &tg.MessagesDialogs{
				Dialogs: []tg.DialogClass{
					&tg.DialogFolder{Folder: tg.Folder{ID: 1, Title: "Archive"}, Peer: peer},
					&tg.Dialog{Peer: peer, TopMessage: 30, UnreadCount: 2, ReadOutboxMaxID: 9},
				},
				Messages: []tg.MessageClass{msg}, Users: users, Chats: chats,
			}, nil
		case *tg.MessagesGetHistoryRequest:
			in, ok := r.Peer.(*tg.InputPeerChannel)
			if !ok || in.AccessHash != 77 || r.OffsetID != 31 {
				return nil, fmt.Errorf("bad request %v", r)
			}
			return &tg.MessagesChannelMessages{Messages: []tg.MessageClass{msg, older}, Users: users, Chats: chats}, nil
		}
		return nil, fmt.Errorf("unexpected %T", req)
	})

	list, err := c.Chats(t.Context(), false, 300)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	got := list[0]
	if got.ID != chat.ChannelID(7) || got.Kind != chat.Group || !got.CanSend || got.Unread != 2 || got.Preview != "Hana: hi" {
		t.Errorf("%+v", got)
	}
	h, err := c.History(t.Context(), chat.HistoryQuery{Chat: got.ID, Before: 31, Limit: 50})
	if err != nil || len(h) != 2 {
		t.Fatal(h, err)
	}
	if h[0].Text != "Hana joined the group" || h[1].Sender != "Hana" {
		t.Errorf("%+v", h)
	}
}

func TestSend(t *testing.T) {
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		r := req.(*tg.MessagesSendMessageRequest)
		if r.RandomID == 0 || r.ReplyTo.(*tg.InputReplyToMessage).ReplyToMsgID != 3 {
			return nil, fmt.Errorf("bad request %v", r)
		}
		return &tg.UpdateShortSentMessage{Out: true, ID: 44, Date: 1000}, nil
	})
	if _, err := c.Send(t.Context(), chat.Target{Chat: 5, ReplyTo: 3}, "hi", nil); err == nil {
		t.Error("sent to an unknown chat")
	}
	c.remember(tg.EntitiesFrom([]tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Hana"}}, nil))
	m, err := c.Send(t.Context(), chat.Target{Chat: 5, ReplyTo: 3}, "hi", nil)
	if err != nil || m.ID != 44 || m.Text != "hi" || !m.Out || m.ChatID != 5 {
		t.Errorf("%+v %v", m, err)
	}
}

func TestWhoCanWrite(t *testing.T) {
	for name, tt := range map[string]struct {
		ch   tg.Channel
		want bool
	}{
		"subscriber": {tg.Channel{Broadcast: true}, false},
		"poster":     {tg.Channel{Broadcast: true, AdminRights: tg.ChatAdminRights{PostMessages: true}}, true},
		"member":     {tg.Channel{Megagroup: true}, true},
		"muted":      {tg.Channel{Megagroup: true, BannedRights: tg.ChatBannedRights{SendMessages: true}}, false},
		"read-only":  {tg.Channel{Megagroup: true, DefaultBannedRights: tg.ChatBannedRights{SendMessages: true}}, false},
	} {
		tt.ch.SetFlags()
		if got := channelPeer(&tt.ch).canSend; got != tt.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestPartialRecordsKeepTheAccessHash(t *testing.T) {
	c := client(nil)
	c.remember(tg.EntitiesFrom([]tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Hana"}}, nil))
	c.remember(tg.EntitiesFrom([]tg.UserClass{&tg.User{ID: 5, Min: true, AccessHash: 1, FirstName: "Hana"}}, nil))
	if p, _ := c.peer(5); p.input == nil || p.input.(*tg.InputPeerUser).AccessHash != 55 {
		t.Errorf("%+v", p)
	}
}

func TestReplyToAPart(t *testing.T) {
	q := &chat.Excerpt{Text: "bold code", At: 4, Entities: []chat.Entity{{Style: chat.Bold, From: 0, To: 4}, {Style: chat.Code, From: 5, To: 9}}}
	r := (&Client{}).replyTo(chat.Target{ReplyTo: 3, Quote: q}).(*tg.InputReplyToMessage)
	if r.ReplyToMsgID != 3 || r.QuoteText != "bold code" || r.QuoteOffset != 4 || len(r.QuoteEntities) != 1 {
		t.Errorf("%+v", r)
	}
	var b bin.Buffer
	var back tg.InputReplyToMessage
	if err := r.Encode(&b); err != nil {
		t.Fatal(err)
	}
	if err := back.Decode(&b); err != nil || back.QuoteText != "bold code" || back.QuoteOffset != 4 || len(back.QuoteEntities) != 1 {
		t.Errorf("%+v %v", back, err)
	}
}
