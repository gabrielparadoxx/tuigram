package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/background"
	"tuigram/internal/chat"
	"tuigram/internal/notify"
)

// Opening chats.

// visit opens a chat which may not be in the list, and does something then.
func (m *Model) visit(id int64, then func() tea.Cmd) tea.Cmd {
	open := func() tea.Cmd {
		if then == nil {
			return m.openChat(id)
		}
		return then()
	}
	if m.chat(id) != nil {
		return open()
	}
	var c chat.Chat
	return m.do("Couldn't open the chat", "", func(ctx context.Context) (err error) {
		c, err = m.backend.Chat(ctx, id)
		return err
	}, func() tea.Cmd { m.meet(c); return open() })
}

// meet adds a chat to the list.
func (m *Model) meet(c chat.Chat) {
	if old := m.chat(c.ID); old != nil {
		old.CanSend, old.Outside = c.CanSend, c.Outside
		return
	}
	m.chats = append(m.chats, &c)
	m.sortChats()
}

// show opens a chat or a topic of it, at a message or at the end.
func (m *Model) show(c *chat.Chat, topic *chat.Topic, at int) tea.Cmd {
	m.uncover()
	m.cursor = c.ID
	m.stopEdit()
	m.pick = nil
	if m.conv.chat != nil {
		m.drafts[m.conv.chat.ID] = m.composer.Value()
	}
	m.open++
	m.replyTo = 0
	m.conv = conversation{chat: c, follow: true, cell: m.cell, play: m.play, goTo: at}
	if topic != nil {
		m.conv.topic, m.conv.topicName, m.conv.closed = topic.ID, topic.Name, topic.Closed
	}
	for _, o := range m.outbox {
		if o.chatID == c.ID && o.topic == m.conv.topic && o.at.IsZero() && at == 0 {
			m.conv.put(o.message())
		}
	}
	m.composer.SetValue(m.drafts[c.ID])
	m.composer.MoveToEnd()
	m.resize()
	m.conv.layout()
	q := chat.HistoryQuery{}
	cmd := m.compose()
	if at != 0 {
		m.conv.gap, m.conv.follow = true, false
		q.Around = at
		cmd = m.setFocus(onMessages)
	}
	return tea.Batch(cmd, m.history(q))
}

// jump opens the chat of a message and shows it there.
func (m *Model) jump(msg chat.Message) tea.Cmd {
	return m.visit(msg.ChatID, func() tea.Cmd {
		c := m.chat(msg.ChatID)
		if m.conv.chat == c {
			if _, ok := m.conv.find(msg.ID); ok {
				m.uncover()
				m.conv.choose(msg.ID)
				return m.setFocus(onMessages)
			}
		}
		var topic *chat.Topic
		if m.conv.chat == c && m.conv.topic != 0 && m.conv.topic == msg.Topic {
			topic = &chat.Topic{ID: m.conv.topic, Name: m.conv.topicName, Closed: m.conv.closed}
		}
		return m.show(c, topic, msg.ID)
	})
}

// toNewest goes to the end of the conversation.
func (m *Model) toNewest() tea.Cmd {
	c := &m.conv
	if !c.gap {
		c.bottom()
		return nil
	}
	m.open++ // answers about old messages don't matter any more
	c.msgs, c.gap, c.loading, c.exhausted, c.follow = nil, false, false, false, true
	c.layout()
	return m.history(chat.HistoryQuery{})
}

// Topics.

func (m *Model) openTopics() tea.Cmd {
	c := m.conv.chat
	if c == nil || !c.Forum {
		return m.say("This chat has no topics", false)
	}
	var list []chat.Topic
	return m.do("Couldn't load the topics", "", func(ctx context.Context) (err error) {
		list, err = m.backend.Topics(ctx, c.ID)
		return err
	}, func() tea.Cmd {
		if m.conv.chat != c || m.covered() {
			return nil // somewhere else by now
		}
		items := []menuItem{{label: "all topics together", run: func() tea.Cmd { return m.show(c, nil, 0) }}}
		for _, t := range list {
			label := t.Name
			if t.Pinned {
				label = "⌃ " + label
			}
			if t.Closed {
				label += "  (closed)"
			}
			if t.Unread > 0 {
				label += fmt.Sprintf("  · %d new", t.Unread)
			}
			items = append(items, menuItem{label: label, note: t.Preview, run: func() tea.Cmd { return m.show(c, &t, 0) }})
		}
		m.showSearch("topics in "+c.Name, "", items...)
		for i, t := range list {
			if t.ID == m.conv.topic {
				m.menu.cursor = i + 1
			}
		}
		return nil
	})
}

// target is where something written now goes.
func (m *Model) target() chat.Target {
	return chat.Target{Chat: m.conv.chat.ID, Topic: m.conv.topic, ReplyTo: m.replyTo}
}

// Forwarding.

// picked returns the marked messages, or the selected one with its album.
func (m *Model) picked() []chat.Message {
	c := &m.conv
	var out []chat.Message
	sel := m.selected()
	for _, msg := range c.msgs {
		if msg.Pending || msg.Service {
			continue
		}
		if len(c.marked) > 0 && c.marked[msg.ID] || len(c.marked) == 0 && sel != nil && (msg.ID == sel.ID || sel.Album != 0 && sel.Album == msg.Album) {
			out = append(out, msg)
		}
	}
	return out
}

func (m *Model) mark() tea.Cmd {
	msg := m.selected()
	if msg == nil || msg.Pending || msg.Service {
		return m.say("Pick a message with j and k first", false)
	}
	if m.conv.marked == nil {
		m.conv.marked = map[int]bool{}
	}
	if m.conv.marked[msg.ID] {
		delete(m.conv.marked, msg.ID)
	} else if len(m.conv.marked) >= 100 {
		return m.say("100 messages is the most at once", true)
	} else {
		m.conv.marked[msg.ID] = true
	}
	m.conv.layout()
	if n := len(m.conv.marked); n > 0 {
		return m.say(plural(n, "message")+" marked: f forwards, d deletes, esc unmarks", false)
	}
	return nil
}

func (m *Model) unmark() {
	m.conv.marked = nil
	m.conv.layout()
}

// chooseChat asks for a chat to send something to.
func (m *Model) chooseChat(title, note string, done func(*chat.Chat) tea.Cmd) tea.Cmd {
	var items []menuItem
	for _, c := range slices.Concat(m.only(func(c *chat.Chat) bool { return c.Self }), m.only(func(c *chat.Chat) bool { return !c.Self })) {
		if c.CanSend && !c.Outside {
			items = append(items, menuItem{label: c.Name, run: func() tea.Cmd { return done(c) }})
		}
	}
	return m.showSearch(title, note, items...)
}

func (m *Model) only(f func(*chat.Chat) bool) []*chat.Chat {
	var out []*chat.Chat
	for _, c := range m.chats {
		if f(c) {
			out = append(out, c)
		}
	}
	return out
}

func (m *Model) forward() tea.Cmd {
	list := m.picked()
	if len(list) == 0 {
		return m.say("Pick a message with j and k first", false)
	}
	from := m.conv.chat.ID
	ids := make([]int, len(list))
	for i, msg := range list {
		ids[i] = msg.ID
	}
	what := plural(len(list), "message")
	return m.chooseChat("forward "+what+" to", "", func(to *chat.Chat) tea.Cmd {
		send := func(hide bool) func() tea.Cmd {
			return func() tea.Cmd {
				var sent []chat.Message
				return m.do("Couldn't forward", "Forwarded to "+to.Name, func(ctx context.Context) (err error) {
					sent, err = m.backend.Forward(ctx, from, ids, chat.Target{Chat: to.ID}, hide)
					return err
				}, func() tea.Cmd {
					if m.conv.chat != nil && m.conv.chat.ID == from {
						m.unmark()
					}
					for _, msg := range sent {
						m.added(msg)
					}
					return nil
				})
			}
		}
		return m.showMenu("forward "+what+" to "+to.Name+"?", cut(list[0].Summary(), 200),
			menuItem{label: "forward", run: send(false)},
			menuItem{label: "forward without saying who wrote it", run: send(true)},
			menuItem{label: "cancel"})
	})
}

// Things in messages.

// act does what a click on a spot means.
func (m *Model) act(s spot) tea.Cmd {
	i, ok := m.conv.find(s.id)
	if !ok {
		return nil
	}
	msg := m.conv.msgs[i]
	switch s.kind {
	case onOption:
		return m.vote(msg, s.i)
	case onButton:
		return m.press(msg, msg.Buttons[s.i][s.j])
	case onPlace:
		return m.openPlace(msg)
	case onQuote:
		return m.jump(chat.Message{ChatID: msg.ChatID, ID: msg.ReplyTo, Topic: msg.Topic})
	case onCode:
		if s.i < len(msg.Entities) {
			if e := msg.Entities[s.i]; e.Style == chat.Pre && e.To <= len(msg.Text) {
				return m.copyCode(strings.Trim(msg.Text[e.From:e.To], "\n"))
			}
		}
	case onSpoiler:
		m.reveal(msg.ID)
	}
	return nil
}

func (m *Model) copyCode(code string) tea.Cmd {
	return tea.Batch(tea.SetClipboard(code), m.say("Copied the code", false))
}

func (m *Model) reveal(id int) {
	if m.conv.revealed == nil {
		m.conv.revealed = map[int]bool{}
	}
	m.conv.revealed[id] = !m.conv.revealed[id]
	m.conv.layout()
}

// openExtra opens what else a message has besides a file.
func (m *Model) openExtra(msg chat.Message) (tea.Cmd, bool) {
	switch links := linksIn(msg); {
	case msg.Poll != nil:
		return m.voteMenu(msg), true
	case len(msg.Buttons) > 0:
		return m.buttonMenu(msg), true
	case msg.Place != nil:
		return m.openPlace(msg), true
	case hidesSomething(&msg) && !m.conv.revealed[msg.ID]:
		m.reveal(msg.ID)
		return nil, true
	case len(links) == 1:
		return m.askLink(links[0]), true
	case len(links) > 1:
		return m.linkMenu(links), true
	}
	return nil, false
}

func linksIn(msg chat.Message) []string {
	var out []string
	for _, e := range msg.Entities {
		if e.Style == chat.Link && !slices.Contains(out, e.URL) {
			out = append(out, e.URL)
		}
	}
	return out
}

func (m *Model) linkMenu(links []string) tea.Cmd {
	var items []menuItem
	for _, l := range links {
		items = append(items, menuItem{label: l, run: func() tea.Cmd { return m.openLink(l) }})
	}
	return m.showMenu("open a link", "", append(items, menuItem{label: "cancel"})...)
}

// askLink shows where a link really goes.
func (m *Model) askLink(link string) tea.Cmd {
	return m.showMenu("open this link?", link,
		menuItem{label: "open", run: func() tea.Cmd { return m.openLink(link) }},
		menuItem{label: "copy it", run: func() tea.Cmd { return tea.Batch(tea.SetClipboard(link), m.say("Copied", false)) }},
		menuItem{label: "cancel"})
}

// onTelegram reports whether a link is about Telegram itself.
func onTelegram(link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	return u.Scheme == "tg" || host == "t.me" || host == "telegram.me" || host == "telegram.dog"
}

func (m *Model) openPlace(msg chat.Message) tea.Cmd {
	p := msg.Place
	if p == nil {
		return nil
	}
	num := func(f float64) string { return strconv.FormatFloat(f, 'f', 5, 64) }
	note := num(p.Lat) + ", " + num(p.Long)
	if p.Title != "" {
		note = strings.Trim(p.Title+", "+p.Address, ", ") + "\n" + note
	}
	if p.Live {
		note += "\nThis is where it was when the message loaded."
	}
	link := "https://www.openstreetmap.org/?mlat=" + num(p.Lat) + "&mlon=" + num(p.Long) + "#map=16/" + num(p.Lat) + "/" + num(p.Long)
	return m.showMenu("location", note,
		menuItem{label: "show it on openstreetmap.org", run: func() tea.Cmd { return m.openLink(link) }},
		menuItem{label: "copy the coordinates", run: func() tea.Cmd {
			return tea.Batch(tea.SetClipboard(num(p.Lat)+", "+num(p.Long)), m.say("Copied", false))
		}},
		menuItem{label: "close"})
}

// Polls.

func (m *Model) sendVote(msg chat.Message, options [][]byte, ok string) tea.Cmd {
	return m.do("Couldn't vote", ok, func(ctx context.Context) error {
		return m.backend.Vote(ctx, msg.ChatID, msg.ID, options)
	}, nil)
}

// vote is a click on an answer. Once voted, or with several answers, it opens
// the menu.
func (m *Model) vote(msg chat.Message, i int) tea.Cmd {
	p := msg.Poll
	if p == nil || i >= len(p.Options) {
		return nil
	}
	if p.Closed || p.Voted() || p.Multiple {
		return m.voteMenu(msg)
	}
	return m.sendVote(msg, [][]byte{p.Options[i].Data}, "Voted for "+p.Options[i].Text)
}

func (m *Model) voteMenu(msg chat.Message) tea.Cmd {
	p := msg.Poll
	note := "Your vote is anonymous."
	if p.Public {
		note = "Others can see what you vote for."
	}
	switch {
	case p.Closed:
		return m.say("This poll is closed", false)
	case p.Voted() && p.Final:
		return m.say("You have voted, and it can't be changed here", false)
	case p.Voted():
		return m.showMenu("your vote", "You can vote again after taking it back.",
			menuItem{label: "take back my vote", run: func() tea.Cmd { return m.sendVote(msg, nil, "Took back your vote") }},
			menuItem{label: "cancel"})
	}
	var items []menuItem
	if !p.Multiple {
		for i, o := range p.Options {
			items = append(items, menuItem{label: o.Text, run: func() tea.Cmd { return m.vote(msg, i) }})
		}
		return m.showMenu(p.Question, note, append(items, menuItem{label: "cancel"})...)
	}
	on := make([]bool, len(p.Options))
	for i, o := range p.Options {
		items = append(items, menuItem{label: o.Text, on: &on[i]})
	}
	return m.showMenu(p.Question, "Pick one or more. "+note, append(items, menuItem{label: "vote", run: func() tea.Cmd {
		var data [][]byte
		for i, o := range p.Options {
			if on[i] {
				data = append(data, o.Data)
			}
		}
		if len(data) == 0 {
			return m.say("Pick at least one answer", true)
		}
		return m.sendVote(msg, data, "Voted")
	}}, menuItem{label: "cancel"})...)
}

const maxPollOptions = 10

// newPoll asks for a question and answers.
func (m *Model) newPoll() tea.Cmd {
	c, to := m.conv.chat, m.target()
	p := chat.Poll{Public: false}
	var option func() tea.Cmd
	option = func() tea.Cmd {
		n := len(p.Options)
		note := "one of the answers"
		if n >= 2 {
			note = "another answer, or nothing if that's all"
		}
		return m.ask(fmt.Sprintf("poll: answer %d", n+1), note, "", 100, func(s string) tea.Cmd {
			if s != "" {
				p.Options = append(p.Options, chat.PollOption{Text: s})
			} else if n < 2 {
				return tea.Batch(m.say("A poll needs at least two answers", true), option())
			}
			if s == "" || len(p.Options) == maxPollOptions {
				return m.finishPoll(c, to, p)
			}
			return option()
		})
	}
	return m.ask("new poll", "the question", "", 255, func(s string) tea.Cmd {
		if s == "" {
			return nil
		}
		p.Question = s
		return option()
	})
}

func (m *Model) finishPoll(c *chat.Chat, to chat.Target, p chat.Poll) tea.Cmd {
	send := func() tea.Cmd {
		var sent chat.Message
		return m.do("Couldn't send the poll", "", func(ctx context.Context) (err error) {
			sent, err = m.backend.SendPoll(ctx, to, p)
			return err
		}, func() tea.Cmd { m.replyTo = 0; m.added(sent); return nil })
	}
	answers := make([]string, len(p.Options))
	for i, o := range p.Options {
		answers[i] = "· " + o.Text
	}
	items := []menuItem{{label: "send to " + c.Name, run: send}, {label: "allow several answers", on: &p.Multiple}}
	if c.Kind != chat.Channel {
		items = append(items, menuItem{label: "show who voted for what", on: &p.Public})
	}
	items = append(items, menuItem{label: "send as a quiz with one right answer…", run: func() tea.Cmd {
		var right []menuItem
		for i, o := range p.Options {
			right = append(right, menuItem{label: o.Text, run: func() tea.Cmd {
				p.Quiz, p.Multiple, p.Options[i].Correct = true, false, true
				return send()
			}})
		}
		return m.showMenu("which answer is right?", "It's sent when you pick one.", append(right, menuItem{label: "cancel"})...)
	}}, menuItem{label: "cancel"})
	return m.showMenu("send this poll?", p.Question+"\n"+strings.Join(answers, "\n"), items...)
}

// Bots.

type answerMsg struct {
	answer chat.Answer
	err    error
}

func (m *Model) press(msg chat.Message, b chat.Button) tea.Cmd {
	switch b.Kind {
	case chat.CallbackButton:
		return tea.Batch(m.say("Asking the bot…", false), func() tea.Msg {
			ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
			defer cancel()
			a, err := m.backend.Press(ctx, msg.ChatID, msg.ID, b)
			return answerMsg{a, err}
		})
	case chat.LinkButton:
		return m.askLink(b.Value)
	case chat.CopyButton:
		return tea.Batch(tea.SetClipboard(b.Value), m.say("Copied "+cut(b.Value, 60), false))
	case chat.ProfileButton:
		return m.openProfile(b.User)
	case chat.TextButton:
		return m.enqueue(outgoing{chatID: msg.ChatID, topic: m.conv.topic, text: b.Value})
	case chat.PollButton:
		return m.newPoll()
	case chat.PhoneButton:
		return m.confirm("share your phone number?", m.conv.chat.Name+" asks for it.", "share my number", func() tea.Cmd {
			var sent chat.Message
			return m.do("Couldn't share it", "Shared", func(ctx context.Context) (err error) {
				sent, err = m.backend.ShareContact(ctx, m.backend.Self(), msg.ChatID)
				return err
			}, func() tea.Cmd { m.added(sent); return nil })
		})
	}
	return m.say("This button only works in Telegram's own apps", true)
}

func (m *Model) gotAnswer(msg answerMsg) tea.Cmd {
	switch a := msg.answer; {
	case msg.err != nil:
		return m.fail("The button didn't work", msg.err)
	case a.URL != "":
		return m.askLink(a.URL)
	case a.Text == "":
		m.notice = ""
	case a.Alert:
		return m.showMenu("the bot says", a.Text, menuItem{label: "ok"})
	default:
		return m.say(a.Text, false)
	}
	return nil
}

func (m *Model) buttonMenu(msg chat.Message) tea.Cmd {
	var items []menuItem
	for _, row := range msg.Buttons {
		for _, b := range row {
			items = append(items, menuItem{label: b.Text, run: func() tea.Cmd { return m.press(msg, b) }})
		}
	}
	return m.showMenu("press a button", cut(msg.Summary(), 200), append(items, menuItem{label: "cancel"})...)
}

// Sending later or quietly.

func (m *Model) sendMenu() tea.Cmd {
	c := m.conv.chat
	if c == nil || !c.CanSend {
		return m.say("You can't write here", true)
	}
	var items []menuItem
	_, files := m.attached()
	if (strings.TrimSpace(m.composer.Value()) != "" || files) && m.editing == 0 {
		items = append(items,
			menuItem{label: "send without a sound", run: func() tea.Cmd { return m.sendWith(true, time.Time{}) }},
			menuItem{label: "send later…", run: m.scheduleMenu})
	}
	items = append(items,
		menuItem{label: "new poll…", run: m.newPoll},
		menuItem{label: "messages waiting to be sent…", run: m.openScheduled},
		menuItem{label: "cancel"})
	return m.showMenu("sending", "Type **bold**, __italic__, ~~struck~~, `code`, ||hidden|| or [text](link) to format a message.", items...)
}

func (m *Model) scheduleMenu() tea.Cmd {
	now := time.Now()
	day := func(add, hour int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+add, hour, 0, 0, 0, time.Local)
	}
	at := func(label string, t time.Time) menuItem {
		return menuItem{label: label, run: func() tea.Cmd { return m.sendWith(false, t) }}
	}
	items := []menuItem{at("in an hour", now.Add(time.Hour))}
	if now.Hour() < 19 {
		items = append(items, at("today at 20:00", day(0, 20)))
	}
	items = append(items, at("tomorrow at 9:00", day(1, 9)))
	if m.conv.chat.Kind == chat.User && !m.conv.chat.Self {
		items = append(items, at("when "+m.conv.chat.Name+" is online", chat.WhenOnline))
	}
	items = append(items, menuItem{label: "another time…", run: func() tea.Cmd {
		return m.ask("send later", "like 18:30, tomorrow 9:00, in 2h or 25 Dec 18:00", "", 40, func(s string) tea.Cmd {
			if s == "" {
				return nil
			}
			t, ok := moment(s, time.Now())
			if !ok {
				return m.say("I don't understand that time, or it has passed", true)
			}
			return m.sendWith(false, t)
		})
	}}, menuItem{label: "cancel"})
	return m.showMenu("send later", "Telegram sends it, also when this computer is off.", items...)
}

// moment reads a time in the future.
func moment(s string, now time.Time) (time.Time, bool) {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	ok := func(t time.Time) (time.Time, bool) { return t, t.After(now) && t.Before(now.AddDate(1, 0, 0)) }
	if d, found := strings.CutPrefix(s, "in "); found {
		d = strings.NewReplacer(" ", "", "days", "d", "day", "d", "hours", "h", "hour", "h", "minutes", "m", "minute", "m", "min", "m").Replace(d)
		if n, err := strconv.Atoi(strings.TrimSuffix(d, "d")); err == nil && strings.HasSuffix(d, "d") && n > 0 {
			return ok(now.AddDate(0, 0, n))
		}
		n, err := time.ParseDuration(d)
		if err != nil {
			return time.Time{}, false
		}
		return ok(now.Add(n))
	}
	add, asked := 0, false
	if rest, found := strings.CutPrefix(s, "tomorrow"); found {
		add, asked, s = 1, true, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), "at"))
	} else if rest, found := strings.CutPrefix(s, "today"); found {
		asked, s = true, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), "at"))
	}
	s = strings.TrimSpace(s)
	if t, err := time.ParseInLocation("15:04", s, time.Local); err == nil {
		at := time.Date(now.Year(), now.Month(), now.Day()+add, t.Hour(), t.Minute(), 0, 0, time.Local)
		if !at.After(now) && !asked {
			at = at.AddDate(0, 0, 1) // the next time it's that late
		}
		return ok(at)
	}
	if asked {
		return time.Time{}, false
	}
	for _, layout := range []string{"2 Jan 2006 15:04", "2 January 2006 15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return ok(t)
		}
	}
	for _, layout := range []string{"2 Jan 15:04 2006", "2 January 15:04 2006"} {
		for year := now.Year(); year <= now.Year()+1; year++ {
			if t, err := time.ParseInLocation(layout, fmt.Sprintf("%s %d", s, year), time.Local); err == nil && t.After(now) {
				return ok(t)
			}
		}
	}
	return time.Time{}, false
}

func momentName(t time.Time) string {
	if t.Equal(chat.WhenOnline) {
		return "when they are online"
	}
	return t.Format("2 January at 15:04")
}

func (m *Model) openScheduled() tea.Cmd {
	c := m.conv.chat
	var list []chat.Message
	return m.do("Couldn't load them", "", func(ctx context.Context) (err error) {
		list, err = m.backend.Scheduled(ctx, c.ID)
		return err
	}, func() tea.Cmd {
		if m.conv.chat != c || m.covered() {
			return nil
		}
		if len(list) == 0 {
			return m.say("Nothing is waiting to be sent here", false)
		}
		var items []menuItem
		for _, msg := range list {
			items = append(items, menuItem{label: momentName(msg.Date) + "  " + msg.Summary(), run: func() tea.Cmd {
				ids := []int{msg.ID}
				return m.showMenu("waiting: "+momentName(msg.Date), msg.Summary(),
					menuItem{label: "send now", run: func() tea.Cmd {
						return m.do("Couldn't send it", "Sent", func(ctx context.Context) error { return m.backend.SendScheduled(ctx, c.ID, ids) }, nil)
					}},
					menuItem{label: "copy text", run: func() tea.Cmd { return tea.Batch(tea.SetClipboard(msg.Text), m.say("Copied", false)) }},
					menuItem{label: "delete", danger: true, run: func() tea.Cmd {
						return m.do("Couldn't delete it", "Deleted, it won't be sent", func(ctx context.Context) error { return m.backend.DeleteScheduled(ctx, c.ID, ids) }, nil)
					}},
					menuItem{label: "cancel"})
			}})
		}
		return m.showMenu("waiting to be sent", "", append(items, menuItem{label: "close"})...)
	})
}

// Finding, joining and creating chats.

func (m *Model) newMenu() tea.Cmd {
	return m.showMenu("new", "",
		menuItem{label: "chat with a contact…", run: m.contactMenu},
		menuItem{label: "find a person, group or channel…", run: func() tea.Cmd { return m.findChats("") }},
		menuItem{label: "open or join with a link…", run: func() tea.Cmd {
			return m.ask("open a link", "a t.me link or a @name", "", 200, func(s string) tea.Cmd {
				if s == "" {
					return nil
				}
				return m.resolve(s)
			})
		}},
		menuItem{label: "new group…", run: m.newGroup},
		menuItem{label: "new channel…", run: m.newChannel},
		menuItem{label: "cancel"})
}

func (m *Model) contactMenu() tea.Cmd {
	var list []chat.Chat
	return m.do("Couldn't load your contacts", "", func(ctx context.Context) (err error) {
		list, err = m.backend.Contacts(ctx)
		return err
	}, func() tea.Cmd {
		if len(list) == 0 {
			return m.say("You have no contacts yet", false)
		}
		var items []menuItem
		for _, c := range list {
			items = append(items, menuItem{label: c.Name, run: func() tea.Cmd { return m.visit(c.ID, nil) }})
		}
		return m.showSearch("chat with", "", items...)
	})
}

func (m *Model) findChats(start string) tea.Cmd {
	search := func(q string) tea.Cmd {
		if len([]rune(q)) < 2 {
			return nil
		}
		var list []chat.Chat
		return m.do("Couldn't search", "", func(ctx context.Context) (err error) {
			list, err = m.backend.FindChats(ctx, q)
			return err
		}, func() tea.Cmd {
			if len(list) == 0 {
				return m.say("Nobody found for “"+q+"”", false)
			}
			var items []menuItem
			for _, c := range list {
				kind := map[chat.Kind]string{chat.Bot: "bot", chat.Group: "group", chat.Channel: "channel", chat.User: "person"}[c.Kind]
				items = append(items, menuItem{label: c.Name + "  · " + kind, run: func() tea.Cmd { return m.visit(c.ID, nil) }})
			}
			return m.showSearch("found for “"+q+"”", "", items...)
		})
	}
	if start != "" {
		return search(start)
	}
	return m.ask("find on Telegram", "a name or @username", "", 64, search)
}

// resolve follows a link to a chat, a message or an invitation.
func (m *Model) resolve(link string) tea.Cmd {
	var i chat.Invite
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		var err error
		if i, err = m.backend.Resolve(ctx, link); errors.Is(err, chat.ErrNoChat) && strings.HasPrefix(link, "http") {
			return inBrowser(link)
		}
		return doneMsg{problem: "Couldn't open the link", err: err, after: func() tea.Cmd { return m.gotInvite(i) }}
	}
}

func (m *Model) gotInvite(i chat.Invite) tea.Cmd {
	if i.Chat != nil && (!i.Chat.Outside || i.Message != 0) {
		c := *i.Chat
		return m.visit(c.ID, func() tea.Cmd {
			switch {
			case i.Message != 0:
				return m.jump(chat.Message{ChatID: c.ID, ID: i.Message})
			case i.Start != "":
				cmd := m.openChat(c.ID)
				return tea.Batch(cmd, m.showMenu("start "+c.Name+"?", "The link wants to tell this bot: "+i.Start,
					menuItem{label: "start", run: func() tea.Cmd {
						return m.do("Couldn't start the bot", "", func(ctx context.Context) error { return m.backend.StartBot(ctx, c.ID, i.Start) }, nil)
					}}, menuItem{label: "cancel"}))
			}
			return m.openChat(c.ID)
		})
	}
	return m.askJoin(i)
}

func (m *Model) askJoin(i chat.Invite) tea.Cmd {
	what := "group"
	if i.Kind == chat.Channel {
		what = "channel"
	}
	note := i.About
	if i.Members > 0 {
		note = strings.TrimSpace(note + "\n" + plural(i.Members, "member"))
	}
	label := "join"
	if i.Approval {
		label, note = "ask to join", strings.TrimSpace(note+"\nAn admin has to let you in.")
	}
	items := []menuItem{{label: label, run: func() tea.Cmd {
		var got *chat.Chat
		return m.do("Couldn't join", "", func(ctx context.Context) (err error) {
			got, err = m.backend.Join(ctx, i)
			return err
		}, func() tea.Cmd {
			if got == nil {
				return m.say("You asked to join, an admin has to let you in", false)
			}
			return m.enter(*got, "You joined "+got.Name)
		})
	}}}
	if i.Chat != nil {
		items = append(items, menuItem{label: "look inside first", run: func() tea.Cmd { return m.visit(i.Chat.ID, nil) }})
	}
	return m.showMenu("join the "+what+" "+i.Name+"?", note, append(items, menuItem{label: "cancel"})...)
}

// enter opens a chat we are new in.
func (m *Model) enter(c chat.Chat, ok string) tea.Cmd {
	again := m.conv.chat != nil && m.conv.chat.ID == c.ID
	m.meet(c)
	cmd := m.openChat(c.ID)
	if again {
		cmd = m.compose()
	}
	return tea.Batch(m.say(ok, false), cmd, m.reload())
}

func (m *Model) newGroup() tea.Cmd {
	return m.ask("new group", "its name", "", 128, func(name string) tea.Cmd {
		if name == "" {
			return nil
		}
		var list []chat.Chat
		return m.do("Couldn't load your contacts", "", func(ctx context.Context) (err error) {
			list, err = m.backend.Contacts(ctx)
			return err
		}, func() tea.Cmd {
			on := make([]bool, len(list))
			items := []menuItem{{label: "create the group", always: true, run: func() tea.Cmd {
				var members []int64
				for i, c := range list {
					if on[i] {
						members = append(members, c.ID)
					}
				}
				var c chat.Chat
				var missing []string
				return m.do("Couldn't create the group", "", func(ctx context.Context) (err error) {
					c, missing, err = m.backend.CreateGroup(ctx, name, members)
					return err
				}, func() tea.Cmd {
					ok := "Created " + name
					if len(missing) > 0 {
						ok += ", but couldn't add " + strings.Join(missing, ", ") + "; send them an invite link"
					}
					return m.enter(c, ok)
				})
			}}}
			for i, c := range list {
				items = append(items, menuItem{label: c.Name, on: &on[i]})
			}
			return m.showSearch("who should be in "+name+"?", "Enter picks people. You can also add them later with an invite link.", items...)
		})
	})
}

func (m *Model) newChannel() tea.Cmd {
	return m.ask("new channel", "its name", "", 128, func(name string) tea.Cmd {
		if name == "" {
			return nil
		}
		return m.ask("new channel", "what it's about, may be empty", "", 255, func(about string) tea.Cmd {
			return m.confirm("create the channel "+name+"?", "It's private: people need an invite link.", "create channel", func() tea.Cmd {
				var c chat.Chat
				return m.do("Couldn't create the channel", "", func(ctx context.Context) (err error) {
					c, err = m.backend.CreateChannel(ctx, name, about)
					return err
				}, func() tea.Cmd { return m.enter(c, "Created "+name) })
			})
		})
	})
}

// Muting and archiving.

func (m *Model) muteMenu(c *chat.Chat) tea.Cmd {
	set := func(until time.Time, ok string) func() tea.Cmd {
		return func() tea.Cmd {
			return m.do("That didn't work", ok, func(ctx context.Context) error { return m.backend.Mute(ctx, c.ID, until) },
				func() tea.Cmd { return m.event(chat.MuteChanged{ChatID: c.ID, Muted: !until.IsZero()}) })
		}
	}
	if c.Muted {
		return set(time.Time{}, c.Name+" can notify you again")()
	}
	return m.showMenu("mute "+c.Name, "No notifications on any of your devices.",
		menuItem{label: "for an hour", run: set(forHours(1), "Muted for an hour")},
		menuItem{label: "for 8 hours", run: set(forHours(8), "Muted for 8 hours")},
		menuItem{label: "for 2 days", run: set(forHours(48), "Muted for 2 days")},
		menuItem{label: "until I turn it back on", run: set(time.Unix(0x7FFFFFFF, 0), "Muted")},
		menuItem{label: "cancel"})
}

func (m *Model) toggleArchive(c *chat.Chat) tea.Cmd {
	on, ok := !c.Archived, "Archived "+c.Name
	if !on {
		ok = c.Name + " is back in the list"
	}
	if on && c.Self {
		return m.say("Saved Messages can't be archived", true)
	}
	return m.do("That didn't work", ok, func(ctx context.Context) error { return m.backend.Archive(ctx, c.ID, on) }, func() tea.Cmd {
		if m.cursor == c.ID { // go on with the next one
			l := m.listed()
			if i := slices.Index(l, c); i >= 0 && len(l) > 1 {
				m.cursor = l[min(i+1, len(l)-1)].ID
				if i == len(l)-1 {
					m.cursor = l[i-1].ID
				}
			}
		}
		c.Archived = on
		return m.reload()
	})
}

// Typing.

const (
	typingLasts = 6 * time.Second
	typingEvery = 5 * time.Second
)

type typist struct {
	action string
	until  time.Time
}

type typingTickMsg struct{}

func (m *Model) gotTyping(e chat.Typing) tea.Cmd {
	if e.Action == "" {
		delete(m.typing[e.ChatID], e.Who)
		return nil
	}
	if m.typing[e.ChatID] == nil {
		m.typing[e.ChatID] = map[string]typist{}
	}
	m.typing[e.ChatID][e.Who] = typist{e.Action, time.Now().Add(typingLasts)}
	return tea.Tick(typingLasts+50*time.Millisecond, func(time.Time) tea.Msg { return typingTickMsg{} })
}

// typingIn says who is writing in a chat, or nothing.
func (m *Model) typingIn(id int64) string {
	var names []string
	action := ""
	for who, t := range m.typing[id] {
		if time.Now().After(t.until) {
			delete(m.typing[id], who)
			continue
		}
		names, action = append(names, who), t.action
	}
	switch {
	case len(names) == 0:
		return ""
	case len(names) > 1:
		return fmt.Sprintf("%d people are typing…", len(names))
	case names[0] == "":
		return action + "…"
	}
	return names[0] + " is " + action + "…"
}

// tellTyping lets the others know that we write, now and then.
func (m *Model) tellTyping() tea.Cmd {
	c := m.conv.chat
	if c == nil || c.Self || c.Kind == chat.Channel || m.editing != 0 || strings.TrimSpace(m.composer.Value()) == "" {
		return nil
	}
	if m.toldTyping == c.ID && time.Since(m.toldAt) < typingEvery {
		return nil
	}
	m.toldTyping, m.toldAt = c.ID, time.Now()
	to := m.target()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		m.backend.SetTyping(ctx, to) // not worth an error
		return nil
	}
}

// Notifications.

// notify tells about a message we may not see.
func (m *Model) notify(msg chat.Message) tea.Cmd {
	if m.opts.Notify == nil {
		return nil
	}
	c := m.chat(msg.ChatID)
	if msg.Out { // answered, maybe on another device
		return m.unnotify(msg.ChatID, msg.ID)
	}
	n, ok := notify.For(c, msg, m.opts.Settings.Notify, time.Now().Add(-2*time.Minute))
	if !ok {
		return nil
	}
	here := m.conv.chat == c && (m.conv.topic == 0 || m.conv.topic == msg.Topic)
	if m.termFocused && here && m.conv.follow && !m.covered() && m.paneVisible() {
		return nil // in plain sight
	}
	who := *c
	return func() tea.Msg {
		n.Photo = background.Photo(m.ctx, m.backend, who)
		m.opts.Notify.Show(n)
		return nil
	}
}

// unnotify takes back the notification of a chat.
func (m *Model) unnotify(id int64, upTo int) tea.Cmd {
	if m.opts.Notify == nil {
		return nil
	}
	return func() tea.Msg { m.opts.Notify.Clear(id, upTo); return nil }
}

type responseMsg notify.Response

// responses waits for a click on a notification.
func (m *Model) responses() tea.Cmd {
	if m.opts.Notify == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case r := <-m.opts.Notify.Responses():
			return responseMsg(r)
		case <-m.ctx.Done():
			return nil
		}
	}
}

func (m *Model) respond(r notify.Response) tea.Cmd {
	read := func() tea.Cmd {
		if c := m.chat(r.Chat); c != nil && r.Topic == 0 && c.LastID <= r.Msg {
			c.Unread = 0
		}
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
			defer cancel()
			return readMsg{m.backend.MarkRead(ctx, r.Chat, r.Topic, r.Msg)}
		}
	}
	switch r.Kind {
	case notify.Open:
		raise := func() tea.Msg {
			if m.opts.Raise != nil {
				m.opts.Raise()
			}
			return nil
		}
		return tea.Batch(raise, m.openNotified(r))
	case notify.Read:
		return read()
	}
	text, ents := chat.ParseMarkdown(r.Text)
	to := r.Target()
	return tea.Batch(read(), m.enqueue(outgoing{chatID: r.Chat, topic: r.Topic, replyTo: to.ReplyTo, text: text, ents: ents, typed: r.Text, notified: true}))
}

// openNotified opens the chat of a notification.
func (m *Model) openNotified(r notify.Response) tea.Cmd {
	return m.visit(r.Chat, func() tea.Cmd {
		c := m.chat(r.Chat)
		if c.Forum { // where the message is, rather than asking for a topic
			return m.jump(chat.Message{ChatID: r.Chat, ID: r.Msg, Topic: r.Topic})
		}
		if m.conv.chat == c { // it's open already, maybe with something half written
			m.uncover()
			return tea.Batch(m.toNewest(), m.compose())
		}
		return m.openChat(r.Chat)
	})
}
