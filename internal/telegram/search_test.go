package telegram

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
	"tuigram/internal/secret"
)

func TestSearchFiltersReachTheServer(t *testing.T) {
	group := &tg.InputPeerChannel{ChannelID: 7, AccessHash: 77}
	since, until := time.Date(2025, 9, 1, 0, 0, 0, 0, time.Local), time.Date(2025, 10, 1, 0, 0, 0, 0, time.Local)
	at := func(id int, when time.Time) tg.MessageClass {
		return &tg.Message{ID: id, PeerID: &tg.PeerChannel{ChannelID: 7}, FromID: &tg.PeerUser{UserID: 5}, Date: int(when.Unix()), Message: "beach"}
	}
	// One more at each end, as if the dates were included.
	answer := &tg.MessagesChannelMessages{Messages: []tg.MessageClass{at(9, until), at(8, until.Add(-time.Second)), at(7, since), at(6, since.Add(-time.Second))}}
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.MessagesSearchRequest:
			from, _ := r.GetFromID()
			who, ok := from.(*tg.InputPeerUser)
			_, links := r.Filter.(*tg.InputMessagesFilterURL)
			if in, is := r.Peer.(*tg.InputPeerChannel); !is || in.AccessHash != 77 || !ok || who.AccessHash != 55 || !links || r.Q != "beach" ||
				r.TopMsgID != 3 || r.OffsetID != 10 || r.Limit != 50 || r.MinDate != int(since.Unix())-1 || r.MaxDate != int(until.Unix()) {
				return nil, fmt.Errorf("bad request %v", r)
			}
			return answer, nil
		case *tg.MessagesSearchGlobalRequest:
			if _, photos := r.Filter.(*tg.InputMessagesFilterPhotos); !photos || r.Q != "" || r.MinDate != int(since.Unix())-1 || r.MaxDate != 0 {
				return nil, fmt.Errorf("bad request %v", r)
			}
			return answer, nil
		}
		return nil, fmt.Errorf("unexpected %T", req)
	})
	c.peers[chat.ChannelID(7)] = peer{input: group, name: "Nerds", kind: chat.Group}
	c.peers[5] = peer{input: &tg.InputPeerUser{UserID: 5, AccessHash: 55}, name: "Hana"}

	got, err := c.Search(t.Context(), chat.SearchQuery{Chat: chat.ChannelID(7), Topic: 3, Text: "beach", From: 5, Kind: chat.Links, Since: since, Until: until, Before: 10, Limit: 50})
	if err != nil || len(got) != 2 || got[0].ID != 8 || got[1].ID != 7 {
		t.Errorf("%+v, %v", got, err)
	}
	got, err = c.Search(t.Context(), chat.SearchQuery{Kind: chat.Photos, Since: since, Limit: 50})
	if err != nil || len(got) != 3 {
		t.Errorf("%+v, %v", got, err)
	}
}

// The server doesn't search for only a date, or for who wrote it between two
// people, so the messages are looked through.
func TestSearchingOurselves(t *testing.T) {
	day := time.Date(2025, 9, 1, 0, 0, 0, 0, time.Local)
	const last = 1000 // one message an hour, the odd ones ours
	when := func(id int) time.Time { return day.Add(time.Duration(id-last) * time.Hour) }
	var asked []string
	list := func(before, date, limit int) *tg.MessagesMessagesSlice {
		var out []tg.MessageClass
		for id := last; id > 0 && len(out) < limit; id-- {
			if before != 0 && id >= before || date != 0 && int(when(id).Unix()) >= date {
				continue
			}
			m := &tg.Message{ID: id, PeerID: &tg.PeerUser{UserID: 5}, Date: int(when(id).Unix()), Message: "x", Out: id%2 == 1}
			out = append(out, m)
		}
		return &tg.MessagesMessagesSlice{Messages: out}
	}
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.MessagesGetHistoryRequest:
			asked = append(asked, "history")
			return list(r.OffsetID, r.OffsetDate, r.Limit), nil
		case *tg.MessagesGetRepliesRequest:
			asked = append(asked, fmt.Sprint("topic ", r.MsgID))
			return list(r.OffsetID, r.OffsetDate, r.Limit), nil
		case *tg.MessagesSearchRequest:
			if _, ok := r.GetFromID(); ok || r.Q == "" {
				return nil, fmt.Errorf("bad request %v", r)
			}
			asked = append(asked, "search")
			return list(r.OffsetID, 0, r.Limit), nil
		}
		return nil, fmt.Errorf("unexpected %T", req)
	})
	c.peers[5] = peer{input: &tg.InputPeerUser{UserID: 5, AccessHash: 55}, name: "Hana"}
	all := func(q chat.SearchQuery) (out []chat.Message) {
		t.Helper()
		q.Chat, q.Limit = 5, 50
		for range 100 {
			got, err := c.Search(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) == 0 {
				return out
			}
			out = append(out, got...)
			q.Before = got[len(got)-1].ID
		}
		t.Fatal("no end")
		return nil
	}

	got := all(chat.SearchQuery{Since: when(300), Until: when(500)})
	if len(got) != 200 || got[0].ID != 499 || got[199].ID != 300 {
		t.Errorf("%d by date", len(got))
	}
	if len(asked) > 10 {
		t.Errorf("asked %d times", len(asked))
	}
	if got = all(chat.SearchQuery{From: 1}); len(got) != last/2 || !got[0].Out {
		t.Errorf("%d of ours", len(got))
	}
	asked = nil
	if got = all(chat.SearchQuery{From: 5, Text: "x"}); len(got) != last/2 || got[0].Out || asked[0] != "search" {
		t.Errorf("%d of theirs, %v", len(got), asked)
	}
	asked = nil
	if got = all(chat.SearchQuery{Topic: 4, Until: when(20)}); len(got) != 19 || asked[0] != "topic 4" {
		t.Errorf("%d in a topic, %v", len(got), asked)
	}
}

func TestSearchingOurselvesEnds(t *testing.T) {
	asked := 0
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		r, ok := req.(*tg.MessagesGetHistoryRequest)
		if !ok {
			return nil, fmt.Errorf("unexpected %T", req)
		}
		asked++
		from := r.OffsetID
		if from == 0 {
			from = 1_000_000
		}
		return &tg.MessagesMessagesSlice{Messages: []tg.MessageClass{&tg.Message{ID: from - 1, PeerID: &tg.PeerUser{UserID: 5}, Date: 1000, Message: "x"}}}, nil
	})
	c.peers[5] = peer{input: &tg.InputPeerUser{UserID: 5, AccessHash: 55}, name: "Hana"}
	if _, err := c.Search(t.Context(), chat.SearchQuery{Chat: 5, From: 1, Limit: 50}); !errors.Is(err, errTooFarBack) || asked != lookBack {
		t.Errorf("%v after asking %d times", err, asked)
	}
}

// Secret chats are only searched here: the server would answer with an error.
func TestSecretSearchStaysHere(t *testing.T) {
	c := client(func(req bin.Encoder) (bin.Encoder, error) { return nil, fmt.Errorf("asked the server: %T", req) })
	day := time.Date(2025, 9, 1, 12, 0, 0, 0, time.Local)
	c.secret.chats[3] = &secret.Chat{ID: 3, User: 5, Name: "Hana", Messages: []secret.Message{
		{ID: 1, Date: day.Unix(), Text: "the beach"},
		{ID: 2, Date: day.AddDate(0, 0, 1).Unix(), Text: "our beach", Out: true, Media: &secret.Media{Kind: secret.Photo}},
		{ID: 3, Date: day.AddDate(0, 0, 2).Unix(), Service: secret.NoteScreenshot},
		{ID: 4, Date: day.AddDate(0, 0, 3).Unix(), Text: "https://example.com", Entities: []secret.Entity{{Kind: "url", From: 0, N: 19}}},
	}}
	for name, q := range map[string]struct {
		chat.SearchQuery
		want string
	}{
		"words":  {chat.SearchQuery{Text: "BEACH"}, "[2 1]"},
		"me":     {chat.SearchQuery{From: 1}, "[2]"},
		"them":   {chat.SearchQuery{From: 5}, "[4 1]"},
		"photo":  {chat.SearchQuery{Kind: chat.Photos}, "[2]"},
		"link":   {chat.SearchQuery{Kind: chat.Links}, "[4]"},
		"dates":  {chat.SearchQuery{Since: day.Add(-12 * time.Hour), Until: day.Add(12 * time.Hour)}, "[1]"},
		"before": {chat.SearchQuery{Before: 4}, "[2 1]"},
	} {
		q.Chat, q.Limit = chat.SecretID(3), 10
		list, err := c.Search(t.Context(), q.SearchQuery)
		var ids []int
		for _, m := range list {
			ids = append(ids, m.ID)
		}
		if err != nil || fmt.Sprint(ids) != q.want {
			t.Errorf("%s: %v, want %s (%v)", name, ids, q.want, err)
		}
	}
}
