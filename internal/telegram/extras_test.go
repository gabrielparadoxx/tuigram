package telegram

import (
	"reflect"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

func TestFormattingCountsLikeTelegram(t *testing.T) {
	c, _ := group(nil)
	// 🙌 is two units for Telegram, and the escape sequence goes away.
	text, ents := formatted("🙌 \x1b[31mbold\x1b[0m ሰላም", []tg.MessageEntityClass{
		&tg.MessageEntityBold{Offset: 3, Length: 13}, &tg.MessageEntityItalic{Offset: 17, Length: 3},
		&tg.MessageEntityTextURL{Offset: 0, Length: 2, URL: "javascript:x"}, &tg.MessageEntityBold{Offset: 5, Length: 900}})
	if text != "🙌 bold ሰላም" || len(ents) != 2 || text[ents[0].From:ents[0].To] != "bold" || text[ents[1].From:ents[1].To] != "ሰላም" {
		t.Fatalf("%q %+v", text, ents)
	}
	back := c.entities(text, ents)
	want := []tg.MessageEntityClass{&tg.MessageEntityBold{Offset: 3, Length: 4}, &tg.MessageEntityItalic{Offset: 8, Length: 3}}
	if !reflect.DeepEqual(back, want) {
		t.Errorf("%v", back)
	}
}

func TestLinksToChats(t *testing.T) {
	for in, want := range map[string]link{
		"@durov": {name: "durov"}, "durov": {name: "durov"}, "t.me/durov": {name: "durov"},
		"https://t.me/durov/12": {name: "durov", message: 12}, "https://t.me/nerds/3/44?x=1": {name: "nerds", message: 44},
		"https://t.me/+AbCdEf12": {hash: "AbCdEf12"}, "https://t.me/joinchat/AbCdEf12": {hash: "AbCdEf12"},
		"tg://join?invite=AbCdEf12": {hash: "AbCdEf12"}, "tg://resolve?domain=somebot&start=hi": {name: "somebot", start: "hi"},
		"https://t.me/c/123/9": {channel: 123, message: 9}, "https://t.me/s/durov": {name: "durov"},
	} {
		if got, ok := parseLink(in); !ok || got != want {
			t.Errorf("%s: %+v %t", in, got, ok)
		}
	}
	for _, in := range []string{"", "https://example.com/durov", "https://t.me/addstickers/Cats", "t.me/", "@a b", "https://t.me.evil.com/durov", "tg://settings"} {
		if got, ok := parseLink(in); ok {
			t.Errorf("%s: %+v", in, got)
		}
	}
}

func TestSendingWithOptions(t *testing.T) {
	c, asked := group(func(req bin.Encoder) (bin.Encoder, error) {
		if _, ok := req.(*tg.MessagesSendMessageRequest); ok {
			return &tg.Updates{Updates: []tg.UpdateClass{&tg.UpdateNewScheduledMessage{Message: &tg.Message{ID: 3, PeerID: &tg.PeerUser{UserID: 5}, Message: "hi"}}}}, nil
		}
		return &tg.Updates{Updates: []tg.UpdateClass{
			&tg.UpdateNewMessage{Message: &tg.Message{ID: 8, PeerID: &tg.PeerUser{UserID: 5}, Message: "a"}},
			&tg.UpdateNewMessage{Message: &tg.Message{ID: 9, PeerID: &tg.PeerUser{UserID: 5}, Message: "b"}}}}, nil
	})
	at := time.Unix(2_000_000_000, 0)
	m, err := c.Send(t.Context(), chat.Target{Chat: 5, Silent: true, At: at}, "hi", []chat.Entity{{Style: chat.Bold, From: 0, To: 2}})
	if err != nil || m.ID != 3 {
		t.Fatal(m, err)
	}
	r := (*asked)[0].(*tg.MessagesSendMessageRequest)
	if !r.Silent || r.ScheduleDate != 2_000_000_000 || len(r.Entities) != 1 || r.ReplyTo != nil {
		t.Errorf("%+v", r)
	}
	out, err := c.Forward(t.Context(), chat.ChannelID(7), []int{1, 2}, chat.Target{Chat: 5}, true)
	f := (*asked)[1].(*tg.MessagesForwardMessagesRequest)
	if err != nil || len(out) != 2 || out[1].ID != 9 || !f.DropAuthor || len(f.RandomID) != 2 || f.RandomID[0] == f.RandomID[1] {
		t.Errorf("%v %v %+v", out, err, f)
	}
	for topic, want := range map[int]int{0: 0, 1: 0, 44: 44} {
		got := (&Client{}).replyTo(chat.Target{ReplyTo: 9, Topic: topic}).(*tg.InputReplyToMessage)
		if got.ReplyToMsgID != 9 || got.TopMsgID != want {
			t.Errorf("topic %d: %+v", topic, got)
		}
	}
	if (&Client{}).replyTo(chat.Target{Topic: 1}) != nil {
		t.Error("general needs nothing")
	}
}

func TestAlbumsAreSplitByKind(t *testing.T) {
	var files []chat.Upload
	for _, p := range []string{"a.jpg", "b.mp4", "c.PNG", "d.pdf", "e.zip", "f.mp3"} {
		files = append(files, chat.Upload{Path: p})
	}
	for range 11 {
		files = append(files, chat.Upload{Path: "x.mp3"})
	}
	var sizes []int
	for _, g := range albums(files) {
		sizes = append(sizes, len(g))
	}
	if !reflect.DeepEqual(sizes, []int{3, 2, 10, 2}) {
		t.Error(sizes)
	}
}

func TestPollsButtonsAndPlaces(t *testing.T) {
	c, asked := group(func(req bin.Encoder) (bin.Encoder, error) {
		return &tg.MessagesBotCallbackAnswer{Message: "ok\x1b[2J", Alert: true}, nil
	})
	raw := &tg.Message{ID: 4, PeerID: &tg.PeerUser{UserID: 5}, Media: &tg.MessageMediaPoll{
		Poll: tg.Poll{ID: 9, Question: tg.TextWithEntities{Text: "tea?"}, Answers: []tg.PollAnswerClass{
			&tg.PollAnswer{Text: tg.TextWithEntities{Text: "yes"}, Option: []byte("0")}, &tg.PollAnswer{Text: tg.TextWithEntities{Text: "no"}, Option: []byte("1")}}},
		Results: tg.PollResults{TotalVoters: 3, Results: []tg.PollAnswerVoters{{Option: []byte("1"), Voters: 3, Chosen: true}}}},
		ReplyMarkup: &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{
			{Text: "go", Type: &tg.InlineButtonTypeCallback{Data: []byte("x")}}, {Text: "site", Type: &tg.InlineButtonTypeURL{URL: "https://x.org"}},
			{Text: "bad", Type: &tg.InlineButtonTypeURL{URL: "file:///etc/passwd"}}}}}}}
	m, _ := c.message(raw)
	if m.Poll == nil || len(m.Poll.Options) != 2 || m.Poll.Options[1].Votes != 3 || !m.Poll.Voted() || m.Poll.Options[0].Votes != 0 {
		t.Fatalf("%+v", m.Poll)
	}
	if b := m.Buttons[0]; b[0].Kind != chat.CallbackButton || b[1].Value != "https://x.org" || b[2].Kind != chat.OtherButton {
		t.Errorf("%+v", b)
	}
	a, err := c.Press(t.Context(), 5, 4, m.Buttons[0][0])
	if err != nil || a.Text != "ok" || !a.Alert || string((*asked)[0].(*tg.MessagesGetBotCallbackAnswerRequest).Data) != "x" {
		t.Errorf("%+v %v", a, err)
	}
	// Partial updates don't know what we chose.
	p := m.Poll.Update(poll(tg.Poll{}, tg.PollResults{Min: true, TotalVoters: 4, Results: []tg.PollAnswerVoters{{Option: []byte("0"), Voters: 1}, {Option: []byte("1"), Voters: 3}}}), true)
	if p.Total != 4 || p.Options[0].Votes != 1 || !p.Options[1].Chosen || p.Options[0].Text != "yes" {
		t.Errorf("%+v", p)
	}
	m, _ = c.message(&tg.Message{ID: 5, PeerID: &tg.PeerUser{UserID: 5}, Media: &tg.MessageMediaVenue{Title: "Tomoca", Geo: &tg.GeoPoint{Lat: 9, Long: 38}}})
	if m.Place == nil || m.Place.Lat != 9 || m.Place.Title != "Tomoca" {
		t.Errorf("%+v", m.Place)
	}
}

func TestTopics(t *testing.T) {
	c, _ := group(nil)
	c.remember(tg.EntitiesFrom(nil, []tg.ChatClass{&tg.Channel{ID: 7, AccessHash: 77, Title: "Nerds", Megagroup: true, Forum: true, Photo: &tg.ChatPhotoEmpty{}}}))
	for _, x := range []struct {
		r    *tg.MessageReplyHeader
		want int
	}{{nil, 1}, {&tg.MessageReplyHeader{ForumTopic: true, ReplyToMsgID: 5}, 5}, {&tg.MessageReplyHeader{ForumTopic: true, ReplyToMsgID: 9, ReplyToTopID: 5}, 5}, {&tg.MessageReplyHeader{ReplyToMsgID: 9}, 1}} {
		raw := &tg.Message{ID: 10, PeerID: &tg.PeerChannel{ChannelID: 7}}
		if x.r != nil {
			raw.ReplyTo = x.r
		}
		if m, _ := c.message(raw); m.Topic != x.want {
			t.Errorf("%+v is in %d", x.r, m.Topic)
		}
	}
}

func TestMutedFollowsTheDefault(t *testing.T) {
	var s tg.PeerNotifySettings
	c, asked := group(func(bin.Encoder) (bin.Encoder, error) {
		var d tg.PeerNotifySettings
		d.SetMuteUntil(1<<30*2 - 1)
		return &d, nil
	})
	if !c.isMuted(t.Context(), chat.Channel, s) || !c.isMuted(t.Context(), chat.Channel, s) || len(*asked) != 1 {
		t.Error("should ask for the default once")
	}
	s.SetMuteUntil(0)
	if c.isMuted(t.Context(), chat.Channel, s) {
		t.Error("its own setting counts")
	}
}

func TestJoining(t *testing.T) {
	c, _ := group(func(req bin.Encoder) (bin.Encoder, error) {
		switch req.(type) {
		case *tg.MessagesCheckChatInviteRequest:
			return &tg.ChatInvite{Title: "Secret", Broadcast: true, Photo: &tg.PhotoEmpty{}, ParticipantsCount: 4}, nil
		}
		return &tg.MessagesChatInviteJoinResultOk{Updates: &tg.Updates{Chats: []tg.ChatClass{&tg.Channel{ID: 50, AccessHash: 1, Title: "Secret", Broadcast: true, Photo: &tg.ChatPhotoEmpty{}}}}}, nil
	})
	i, err := c.Resolve(t.Context(), "https://t.me/+AbCdEf12")
	if err != nil || i.Chat != nil || i.Name != "Secret" || i.Kind != chat.Channel || i.Joined {
		t.Fatalf("%+v %v", i, err)
	}
	got, err := c.Join(t.Context(), i)
	if err != nil || got.ID != chat.ChannelID(50) {
		t.Errorf("%+v %v", got, err)
	}
}
