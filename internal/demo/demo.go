// Package demo is a fake backend for trying the interface without an account.
package demo

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"tuigram/internal/chat"
)

type Backend struct {
	mu     sync.Mutex
	chats  []chat.Chat
	msgs   map[int64][]chat.Message
	nextID int
	events chan chat.Event
	// Reply makes contacts answer after a moment.
	Reply              bool
	members            []chat.Member
	strangers, blocked map[int64]bool
	installed          map[string]bool
	me                 chat.Profile
	photos             map[int64][]chat.Message
	later              map[int64][]chat.Message // scheduled
}

func New() *Backend {
	b := &Backend{msgs: map[int64][]chat.Message{}, later: map[int64][]chat.Message{}, nextID: 1, events: make(chan chat.Event, 64), Reply: true}
	now := time.Now()
	add := func(c chat.Chat, ago time.Duration, msgs ...chat.Message) {
		for i, m := range msgs {
			m.ID, m.ChatID = b.nextID, c.ID
			b.nextID++
			m.Date = now.Add(-ago - time.Duration(len(msgs)-1-i)*time.Minute)
			if m.Out {
				m.Sender, m.SenderID = "You", 1
			}
			if m.Sender == "" {
				m.Sender, m.SenderID = c.Name, c.ID
			}
			b.msgs[c.ID] = append(b.msgs[c.ID], m)
			c.LastID, c.Last, c.Preview = m.ID, m.Date, m.Preview(c.Kind)
		}
		c.ReadOutbox = c.LastID - 1
		b.chats = append(b.chats, c)
	}
	them := func(s string) chat.Message { return chat.Message{Text: s} }
	me := func(s string) chat.Message { return chat.Message{Text: s, Out: true} }
	by := func(id int64, name, s string) chat.Message { return chat.Message{Sender: name, SenderID: id, Text: s} }

	add(chat.Chat{ID: 1, Name: "Saved Messages", Self: true, Pinned: true, CanSend: true}, 50*time.Hour, me("buy coffee ☕"))

	var long []chat.Message
	for i := range 120 {
		long = append(long, by(int64(20+i%3), []string{"Hana", "Dawit", "Lia"}[i%3], fmt.Sprintf("message number %d in a long conversation", i+1)))
	}
	long = append(long, by(20, "Hana", "who's bringing the projector?"), me("I can"), by(21, "Dawit", "legend 🙌"),
		chat.Message{Sender: "Dawit", SenderID: 21, Media: "GIF", File: gifFile("g1")})
	add(chat.Chat{ID: chat.ChannelID(7), Name: "Terminal Nerds", PhotoID: 2, Kind: chat.Group, CanSend: true, Unread: 3, Owner: true}, 2*time.Minute, long...)

	meron := []chat.Message{
		them("did you see the new build?"), me("yeah, it's so much faster now"),
		them("the sidebar feels really nice. I keep it open all day, and jumping between chats without touching the mouse is exactly what I wanted from a terminal client"),
		{Media: "photo", Text: "look at this", File: &chat.File{Kind: chat.Photo, Key: "p1", W: 800, H: 500, HasPreview: true, Name: "photo_1.jpg"}},
		me("ha, love it"),
		{Media: "voice 0:03", File: &chat.File{Kind: chat.Voice, Key: "v1", Duration: 3, Name: "voice.wav", Wave: wave()}},
		{Media: "audio 0:03", File: &chat.File{Kind: chat.Audio, Key: "a1", Duration: 3, Name: "Aster Aweke - Demo.wav"}},
		them("dinner later?"),
	}
	add(chat.Chat{ID: 10, Name: "Meron", PhotoID: 1, CanSend: true, Unread: 1}, 9*time.Minute, meron...)
	last := b.msgs[10]
	last[4].ReplyTo = last[3].ID

	add(chat.Chat{ID: chat.ChannelID(8), Name: "Go Weekly", Kind: chat.Channel, Muted: true, Unread: 42}, 3*time.Hour,
		formatted("**This week**: what's new in the [standard library](https://go.dev/doc/), a tour of `bubbletea`, and who wins is ||a secret||.\n```go\nfmt.Println(\"hi\")\n```"))
	add(chat.Chat{ID: 11, Name: "ዮናስ", PhotoID: 3, CanSend: true}, 26*time.Hour, them("ሰላም! እንዴት ነህ?"), me("ደህና ነኝ 👋"),
		chat.Message{Media: "video 0:20", File: &chat.File{Kind: chat.Video, Key: "film", Duration: 20, Name: "film.mp4",
			Container: "mp4", Size: FilmSize, W: 640, H: 360, HasPreview: true}})
	add(chat.Chat{ID: 12, Name: "BuildBot", Kind: chat.Bot, CanSend: true}, 80*time.Hour, botMessages()...)
	add(chat.Chat{ID: chat.GroupID(9), Name: "Family \U0001F636\u200D\U0001F32B\uFE0F", Kind: chat.Group, CanSend: true}, 12*24*time.Hour,
		chat.Message{Sender: "Mom", SenderID: 30, Service: true, Text: "Mom added You"}, by(30, "Mom", "call me when you're home"))
	add(chat.Chat{ID: chat.ChannelID(21), Name: "Weekend Plans", Kind: chat.Group, CanSend: true}, 30*time.Hour,
		chat.Message{Sender: "Hana", SenderID: 20, Media: "poll Which day for the meetup?", Poll: demoPoll()},
		chat.Message{Sender: "Dawit", SenderID: 21, Media: "location Tomoca", Place: &chat.Place{Lat: 9.0301, Long: 38.7507, Title: "Tomoca", Address: "Wavel St"}},
		chat.Message{Sender: "Dawit", SenderID: 21, Media: "video message 0:20", File: &chat.File{Kind: chat.Video, Key: "film", Duration: 20, Name: "round.mp4",
			Container: "mp4", Size: FilmSize, W: 384, H: 384, HasPreview: true, Round: true}})
	topic := func(n int, m chat.Message) chat.Message { m.Topic = n; return m }
	add(chat.Chat{ID: forum, Name: "Open Source Hub", Kind: chat.Group, CanSend: true, Forum: true, Unread: 2}, 5*time.Hour,
		topic(1, by(20, "Hana", "welcome everyone")), topic(901, by(22, "Lia", "anyone up for lunch?")),
		topic(900, by(21, "Dawit", "v1.2 is out")), topic(900, by(21, "Dawit", "changelog is on the site")))
	add(chat.Chat{ID: 13, Name: "Old Landlord", Archived: true, CanSend: true}, 90*24*time.Hour, them("the keys are with the neighbour"))
	b.members = people()
	b.me = chat.Profile{First: "Demo", Last: "User", Username: "demo_account", Bio: "This is you.", Birthday: "7 March", Phone: "+000 000 000"}
	b.photos = albums()
	for i := range b.chats {
		if l := b.photos[b.chats[i].ID]; len(l) > 0 {
			b.chats[i].PhotoID = photoID(l[0])
		}
	}
	b.strangers, b.blocked = map[int64]bool{}, map[int64]bool{}
	b.installed = map[string]bool{"Demo pack": true, "Buna time": true}
	return b
}

func (b *Backend) Events() <-chan chat.Event { return b.events }

func (b *Backend) Chats(_ context.Context, archived bool, limit int) ([]chat.Chat, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []chat.Chat
	for _, c := range b.chats {
		if c.Archived == archived && len(out) < limit {
			out = append(out, c)
		}
	}
	return out, nil
}

func (b *Backend) History(_ context.Context, q chat.HistoryQuery) ([]chat.Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var all []chat.Message
	for _, m := range b.msgs[q.Chat] {
		if q.Topic == 0 || m.Topic == q.Topic {
			all = append(all, m)
		}
	}
	from := func(id int) int {
		return slices.IndexFunc(append(slices.Clone(all), chat.Message{ID: 1 << 60}), func(m chat.Message) bool { return m.ID >= id })
	}
	end := len(all)
	switch {
	case q.Before != 0:
		end = from(q.Before)
	case q.After != 0:
		start := from(q.After + 1)
		return slices.Clone(all[start:min(end, start+q.Limit)]), nil
	case q.Around != 0:
		end = min(end, from(q.Around)+q.Limit/2)
	}
	return slices.Clone(all[max(0, end-q.Limit):end]), nil
}

func (b *Backend) Send(_ context.Context, to chat.Target, text string, ents []chat.Entity) (chat.Message, error) {
	m := b.put(to, chat.Message{Text: text, Entities: ents})
	id := to.Chat
	if b.Reply && id > 1 && to.At.IsZero() {
		go func() {
			time.Sleep(time.Second)
			b.events <- chat.ReadOutbox{ChatID: id, MaxID: m.ID}
			b.events <- chat.Typing{ChatID: id, Action: "typing"}
			time.Sleep(2 * time.Second)
			b.events <- chat.NewMessage{Message: b.add(chat.Message{ChatID: id, Text: "you said: " + text, Sender: b.name(id), SenderID: id})}
		}()
	}
	return m, nil
}

func (b *Backend) MarkRead(context.Context, int64, int, int) error { return nil }

func (b *Backend) name(id int64) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.chats {
		if c.ID == id {
			return c.Name
		}
	}
	return "?"
}

func (b *Backend) add(m chat.Message) chat.Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	m.ID, m.Date = b.nextID, time.Now()
	b.nextID++
	b.msgs[m.ChatID] = append(b.msgs[m.ChatID], m)
	return m
}
