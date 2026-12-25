package telegram

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
)

func TestJumpToMentions(t *testing.T) {
	var asked *tg.MessagesGetUnreadMentionsRequest
	var read []string
	group := &tg.PeerChannel{ChannelID: 7}
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.MessagesGetUnreadMentionsRequest:
			asked = r
			var list []tg.MessageClass
			for _, id := range []int{40, 30, 20} {
				list = append(list, &tg.Message{ID: id, PeerID: group, Message: "@me", Mentioned: true, MediaUnread: true})
			}
			return &tg.MessagesMessages{Messages: list}, nil
		case *tg.ChannelsReadMessageContentsRequest:
			read = append(read, fmt.Sprint("channel ", r.ID))
			return &tg.BoolTrue{}, nil
		case *tg.MessagesReadMessageContentsRequest:
			read = append(read, fmt.Sprint("other ", r.ID))
			return &tg.MessagesAffectedMessages{}, nil
		}
		return nil, fmt.Errorf("unexpected %T", req)
	})
	c.remember(tg.EntitiesFrom([]tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Hana"}},
		[]tg.ChatClass{&tg.Channel{ID: 7, AccessHash: 77, Title: "Nerds", Megagroup: true, Photo: &tg.ChatPhotoEmpty{}}}))
	for after, want := range map[int]int{0: 20, 20: 30, 35: 40, 40: 0} {
		m, ok, err := c.NextMention(t.Context(), chat.ChannelID(7), after)
		if err != nil || ok != (want != 0) || m.ID != want || ok && !m.Mention || asked.OffsetID != after+1 || asked.AddOffset != -asked.Limit {
			t.Errorf("after %d: %+v %v %v", after, m, ok, err)
		}
	}
	if err := c.ReadMentions(t.Context(), chat.ChannelID(7), []int{20}); err != nil {
		t.Error(err)
	}
	if err := c.ReadMentions(t.Context(), 5, []int{3}); err != nil {
		t.Error(err)
	}
	if got := strings.Join(read, ", "); got != "channel [20], other [3]" {
		t.Error(got)
	}
	for _, raw := range []*tg.Message{{Mentioned: true}, {MediaUnread: true}, {Mentioned: true, MediaUnread: true, Out: true}} {
		raw.PeerID = group
		if m, _ := c.message(raw); m.Mention {
			t.Errorf("%+v isn't one to see", raw)
		}
	}
}

func TestReaders(t *testing.T) {
	var problem string
	members := 0
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		if problem != "" {
			return nil, tgerr.New(400, problem)
		}
		switch req.(type) {
		case *tg.MessagesGetOutboxReadDateRequest:
			return &tg.OutboxReadDate{Date: 99}, nil
		case *tg.MessagesGetMessageReadParticipantsRequest:
			return &tg.ReadParticipantDateVector{Elems: []tg.ReadParticipantDate{{UserID: 5, Date: 10}, {UserID: 1, Date: 15}, {UserID: 6, Date: 20}}}, nil
		case *tg.ChannelsGetParticipantsRequest:
			members++
			return &tg.ChannelsChannelParticipants{Users: []tg.UserClass{&tg.User{ID: 6, AccessHash: 66, FirstName: "Li\x1b[2Ja"}}}, nil
		}
		return nil, fmt.Errorf("unexpected %T", req)
	})
	c.remember(tg.EntitiesFrom([]tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Hana"}, &tg.User{ID: 1, AccessHash: 11, Self: true}},
		[]tg.ChatClass{&tg.Channel{ID: 7, AccessHash: 77, Title: "Nerds", Megagroup: true, Photo: &tg.ChatPhotoEmpty{}}}))
	for range 2 {
		list, err := c.Readers(t.Context(), chat.ChannelID(7), 3)
		if err != nil || len(list) != 2 || list[0].Name != "Lia" || list[1].Name != "Hana" || list[1].When.Unix() != 10 {
			t.Errorf("%+v %v", list, err)
		}
	}
	if members == 0 || members > 2 {
		t.Error("members are only for unknown names:", members)
	}
	if list, err := c.Readers(t.Context(), 5, 3); err != nil || len(list) != 1 || list[0].Name != "Hana" || list[0].When.Unix() != 99 {
		t.Errorf("%+v %v", list, err)
	}
	problem = "MESSAGE_NOT_READ_YET"
	if list, err := c.Readers(t.Context(), 5, 3); err != nil || len(list) != 0 {
		t.Error("not read isn't an error", list, err)
	}
	for _, problem = range []string{"CHAT_TOO_BIG", "MSG_TOO_OLD", "MESSAGE_TOO_OLD", "YOUR_PRIVACY_RESTRICTED"} {
		if _, err := c.Readers(t.Context(), chat.ChannelID(7), 3); err == nil || strings.Contains(err.Error(), problem) {
			t.Error("say it in words:", err)
		}
	}
}
