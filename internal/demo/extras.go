package demo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"tuigram/internal/chat"
)

// forum is a group which is split into topics.
var forum = chat.ChannelID(20)

// outside is a public channel we aren't in.
var outside = chat.Chat{ID: chat.ChannelID(30), Name: "Addis Tech News", Kind: chat.Channel, Outside: true}

// discussion has the comments on Go Weekly.
var discussion = chat.Chat{ID: chat.ChannelID(31), Name: "Go Weekly Chat", Kind: chat.Group, CanSend: true}

var demoTopics = []chat.Topic{{ID: 1, Name: "General"}, {ID: 900, Name: "Releases", Unread: 2}, {ID: 901, Name: "Off-topic"}, {ID: 902, Name: "Old rules", Closed: true}}

func formatted(s string) chat.Message {
	m := chat.Message{}
	m.Text, m.Entities = chat.ParseMarkdown(s)
	return m
}

// linkPosts have previews of links: an article with a large picture, a
// project with a small one, a video, and a page without a picture.
func linkPosts() []chat.Message {
	web := func(text string, w chat.WebPage) chat.Message {
		m := formatted(text)
		w.ID = int64(len(w.URL))
		if w.Photo != nil {
			w.Photo.Kind, w.Photo.HasPreview, w.Photo.Name = chat.Photo, true, w.Photo.Key+".jpg"
		}
		m.Web = &w
		return m
	}
	return []chat.Message{
		web("Xorg-Server 26.1.0 released\nhttps://lists.x.org/archives/xorg/2026-December/061234.html", chat.WebPage{
			URL: "https://lists.x.org/archives/xorg/2026-December/061234.html", Site: "lists.x.org",
			Title: "[ANNOUNCE] xorg-server 26.1.0",
			Text:  "This release brings fixes for input handling on setups with several monitors, a faster path for presenting windows, and several security issues reported since the last version. Thanks to everyone who tested the release candidates over the past weeks.",
			Photo: &chat.File{Key: "web1", W: 1200, H: 630}, Large: true}),
		web("A Telegram client for the terminal\nhttps://github.com/gabrielparadoxx/tuigram", chat.WebPage{
			URL: "https://github.com/gabrielparadoxx/tuigram", Site: "GitHub",
			Title: "gabrielparadoxx/tuigram",
			Text:  "A Telegram client for the terminal, written in Go. Contribute to tuigram by creating an account on GitHub.",
			Photo: &chat.File{Key: "web2", W: 600, H: 600}}),
		web("How terminals draw pictures\nhttps://www.youtube.com/watch?v=dQw4w9WgXcQ", chat.WebPage{
			URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", Site: "YouTube", Duration: 754,
			Title: "How terminals draw pictures: sixel, kitty and the rest",
			Text:  "A tour of the ways a terminal can show images, and what each one costs.",
			Photo: &chat.File{Key: "web3", W: 1280, H: 720}, Large: true}),
		web("Ask HN: What are you reading this month?\nhttps://news.ycombinator.com/item?id=42", chat.WebPage{
			URL: "https://news.ycombinator.com/item?id=42", Site: "news.ycombinator.com",
			Title: "Ask HN: What are you reading this month?"}),
	}
}

func demoPoll() *chat.Poll {
	return &chat.Poll{ID: 1, Question: "Which day for the meetup?", Total: 9, Public: true, Options: []chat.PollOption{
		{Text: "Friday", Data: []byte("0"), Votes: 5}, {Text: "Saturday", Data: []byte("1"), Votes: 3}, {Text: "Sunday", Data: []byte("2"), Votes: 1}}}
}

func botMessages() []chat.Message {
	return []chat.Message{
		{Text: "✅ build #214 passed\nDeploy it?", Buttons: [][]chat.Button{
			{{Text: "Deploy", Data: []byte("deploy")}, {Text: "Skip", Data: []byte("skip")}},
			{{Text: "View the log", Kind: chat.LinkButton, Value: "https://example.com/log/214"}, {Text: "Copy hash", Kind: chat.CopyButton, Value: "3f9c2ab"}}}},
		{Text: "What else?", Keyboard: true, Buttons: [][]chat.Button{{{Text: "Status", Value: "Status", Kind: chat.TextButton}, {Text: "Help", Value: "Help", Kind: chat.TextButton}}}},
	}
}

func (b *Backend) index(id int64) int {
	return slices.IndexFunc(b.chats, func(c chat.Chat) bool { return c.ID == id })
}

func (b *Backend) Chat(_ context.Context, id int64) (chat.Chat, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if i := b.index(id); i >= 0 {
		return b.chats[i], nil
	}
	for _, c := range append(b.strangersList(), discussion) {
		if c.ID == id {
			return c, nil
		}
	}
	return chat.Chat{}, errors.New("this chat isn't available")
}

func (b *Backend) strangersList() []chat.Chat {
	out := []chat.Chat{outside}
	for _, p := range []string{"Selam", "Yonatan", "Ruth"} {
		out = append(out, chat.Chat{ID: int64(400 + len(out)), Name: p, Username: strings.ToLower(p), PhotoID: 1, CanSend: true})
	}
	return out
}

func (b *Backend) FindChats(_ context.Context, q string) ([]chat.Chat, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []chat.Chat
	for _, c := range append(slices.Clone(b.chats), b.strangersList()...) {
		if strings.Contains(strings.ToLower(c.Name), strings.ToLower(strings.TrimPrefix(q, "@"))) && !slices.ContainsFunc(out, func(x chat.Chat) bool { return x.ID == c.ID }) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (b *Backend) Contacts(context.Context) ([]chat.Chat, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []chat.Chat
	for _, c := range append(slices.Clone(b.chats), b.strangersList()...) {
		if c.Kind == chat.User && !c.Self {
			out = append(out, c)
		}
	}
	return out, nil
}

func (b *Backend) Resolve(_ context.Context, link string) (chat.Invite, error) {
	if strings.Contains(link, "+") {
		return chat.Invite{Name: "Secret Book Club", About: "One book a month.", Kind: chat.Group, Members: 12, Ref: "x"}, nil
	}
	if strings.Contains(link, "addis") {
		c := outside
		return chat.Invite{Chat: &c, Name: c.Name, Kind: c.Kind}, nil
	}
	return chat.Invite{}, errors.New("nobody has that name")
}

func (b *Backend) create(c chat.Chat, text string) chat.Chat {
	b.mu.Lock()
	c.CanSend, c.Last = true, time.Now()
	if i := b.index(c.ID); i < 0 {
		b.chats = append(b.chats, c)
	}
	b.mu.Unlock()
	m := b.add(chat.Message{ChatID: c.ID, Service: true, Out: true, Text: text, Sender: "You", SenderID: 1})
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.index(c.ID)
	b.chats[i].LastID, b.chats[i].Preview = m.ID, m.Text
	return b.chats[i]
}

func (b *Backend) Join(_ context.Context, i chat.Invite) (*chat.Chat, error) {
	c := chat.Chat{ID: chat.ChannelID(31), Name: i.Name, Kind: i.Kind}
	if i.Chat != nil {
		c = *i.Chat
		c.Outside = false
	}
	out := b.create(c, "You joined")
	return &out, nil
}

func (b *Backend) CreateGroup(_ context.Context, name string, members []int64) (chat.Chat, []string, error) {
	return b.create(chat.Chat{ID: chat.ChannelID(int64(50 + len(b.chats))), Name: name, Kind: chat.Group, Owner: true}, "You created the group"), nil, nil
}

func (b *Backend) CreateChannel(_ context.Context, name, _ string) (chat.Chat, error) {
	return b.create(chat.Chat{ID: chat.ChannelID(int64(50 + len(b.chats))), Name: name, Kind: chat.Channel, Owner: true}, "You created the channel"), nil
}

func (b *Backend) Topics(_ context.Context, id int64) ([]chat.Topic, error) {
	if id != forum {
		return nil, nil
	}
	return slices.Clone(demoTopics), nil
}

func (b *Backend) editChat(id int64, f func(*chat.Chat)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if i := b.index(id); i >= 0 {
		f(&b.chats[i])
		return nil
	}
	return errors.New("no such chat")
}

func (b *Backend) Mute(_ context.Context, id int64, until time.Time) error {
	return b.editChat(id, func(c *chat.Chat) { c.Muted = !until.IsZero() })
}

func (b *Backend) Archive(_ context.Context, id int64, on bool) error {
	return b.editChat(id, func(c *chat.Chat) { c.Archived = on })
}

func (b *Backend) PinChat(_ context.Context, id int64, on bool) error {
	return b.editChat(id, func(c *chat.Chat) { c.Pinned = on })
}

func (b *Backend) MarkUnread(_ context.Context, id int64, on bool) error {
	return b.editChat(id, func(c *chat.Chat) { c.Marked = on })
}

func (b *Backend) Search(_ context.Context, q chat.SearchQuery) ([]chat.Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []chat.Message
	for where, list := range b.msgs {
		if q.Chat != 0 && q.Chat != where {
			continue
		}
		for _, m := range list {
			if q.Matches(&m) && (q.Topic == 0 || m.Topic == q.Topic) {
				out = append(out, m)
			}
		}
	}
	slices.SortFunc(out, func(a, b chat.Message) int { return b.Date.Compare(a.Date) })
	return out[:min(q.Limit, len(out))], nil
}

// put stores a message, or schedules it.
func (b *Backend) put(to chat.Target, m chat.Message) chat.Message {
	m.ChatID, m.ReplyTo, m.Topic, m.Out, m.Sender, m.SenderID = to.Chat, to.ReplyTo, to.Topic, true, "You", 1
	if to.Quote != nil {
		m.Quoted = chat.CleanLine(to.Quote.Text)
	}
	if to.Chat == forum && m.Topic == 0 {
		m.Topic = 1
	}
	if to.Chat == discussion.ID {
		m.Thread, m.Topic = to.Topic, 0
		if m.ReplyTo == 0 {
			m.ReplyTo = to.Topic
		}
	}
	if to.At.IsZero() {
		return b.add(m)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	m.ID, m.Date = b.nextID, to.At
	b.nextID++
	b.later[to.Chat] = append(b.later[to.Chat], m)
	return m
}

func (b *Backend) SendFiles(ctx context.Context, to chat.Target, files []chat.Upload, caption string, ents []chat.Entity) ([]chat.Message, error) {
	var out []chat.Message
	album := int64(0)
	if len(files) > 1 {
		album = time.Now().UnixNano()
	}
	for i, up := range files {
		m, err := b.sendFile(up)
		if err != nil {
			return out, err
		}
		if m.Album = album; i == 0 {
			m.Text, m.Entities = caption, ents
		}
		out = append(out, b.put(to, m))
	}
	return out, nil
}

func (b *Backend) Forward(_ context.Context, from int64, ids []int, to chat.Target, hide bool) ([]chat.Message, error) {
	b.mu.Lock()
	var found []chat.Message
	for _, m := range b.msgs[from] {
		if slices.Contains(ids, m.ID) {
			if m.Forward = m.Sender; hide {
				m.Forward = ""
			}
			m.Buttons, m.Pinned, m.Edited = nil, false, false
			found = append(found, m)
		}
	}
	b.mu.Unlock()
	var out []chat.Message
	for _, m := range found {
		out = append(out, b.put(to, m))
	}
	return out, nil
}

func (b *Backend) SendPoll(_ context.Context, to chat.Target, p chat.Poll) (chat.Message, error) {
	p.ID = time.Now().UnixNano()
	for i := range p.Options {
		p.Options[i].Data = []byte(fmt.Sprint(i))
	}
	return b.put(to, chat.Message{Media: "poll " + p.Question, Poll: &p}), nil
}

func (b *Backend) Vote(_ context.Context, id int64, msg int, options [][]byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.msgs[id] {
		m := &b.msgs[id][i]
		if m.ID != msg || m.Poll == nil {
			continue
		}
		p := *m.Poll
		p.Options = slices.Clone(p.Options)
		if p.Voted() {
			p.Total--
		}
		for j := range p.Options {
			o := &p.Options[j]
			if o.Chosen {
				o.Votes--
			}
			if o.Chosen = slices.ContainsFunc(options, func(d []byte) bool { return string(d) == string(o.Data) }); o.Chosen {
				o.Votes++
			}
		}
		if len(options) > 0 {
			p.Total++
		}
		m.Poll = &p
		b.events <- chat.PollChanged{Poll: p}
		return nil
	}
	return errors.New("that message is gone")
}

func (b *Backend) Press(_ context.Context, id int64, msg int, x chat.Button) (chat.Answer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.msgs[id] {
		if m := &b.msgs[id][i]; m.ID == msg && string(x.Data) == "deploy" {
			m.Text, m.Edited = "🚀 build #214 is live", true
			m.Buttons = [][]chat.Button{{{Text: "Roll back", Data: []byte("back")}}}
			b.events <- chat.EditedMessage{Message: *m}
		}
	}
	if string(x.Data) == "back" {
		return chat.Answer{Text: "Only admins can roll back.", Alert: true}, nil
	}
	return chat.Answer{Text: x.Text + ": done"}, nil
}

func (b *Backend) StartBot(_ context.Context, id int64, _ string) error {
	b.events <- chat.NewMessage{Message: b.add(chat.Message{ChatID: id, Text: "/start", Out: true, Sender: "You", SenderID: 1})}
	return nil
}

func (b *Backend) SetTyping(context.Context, chat.Target) error { return nil }

func (b *Backend) Scheduled(_ context.Context, id int64) ([]chat.Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.later[id]), nil
}

func (b *Backend) SendScheduled(ctx context.Context, id int64, ids []int) error {
	b.mu.Lock()
	var now []chat.Message
	for _, m := range b.later[id] {
		if slices.Contains(ids, m.ID) {
			now = append(now, m)
		}
	}
	b.mu.Unlock()
	for _, m := range now {
		b.events <- chat.NewMessage{Message: b.add(m)}
	}
	return b.DeleteScheduled(ctx, id, ids)
}

func (b *Backend) DeleteScheduled(_ context.Context, id int64, ids []int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.later[id] = slices.DeleteFunc(b.later[id], func(m chat.Message) bool { return slices.Contains(ids, m.ID) })
	return nil
}
