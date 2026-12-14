package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
	"tuigram/internal/notify"
)

var (
	bot      = int64(12)
	goWeekly = chat.ChannelID(8)
	openHub  = chat.ChannelID(20)
	plans    = chat.ChannelID(21)
	landlord = int64(13)
)

func typed(m *Model, text string) tea.Cmd {
	var cmds []tea.Cmd
	for _, r := range text {
		_, cmd := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

// news takes in what the server tells on its own.
func news(m *Model) {
	for {
		select {
		case e := <-m.backend.Events():
			m.event(e)
		default:
			return
		}
	}
}

// answer fills in the question on screen.
func answer(m *Model, text string) {
	typed(m, text)
	run(m, press(m, tea.KeyEnter))
}

// take picks the menu item which starts with a label.
func take(t *testing.T, m *Model, label string) {
	t.Helper()
	if m.menu == nil {
		t.Fatalf("no menu to pick %q from; notice %q", label, m.notice)
	}
	for i, it := range m.menu.items {
		if strings.HasPrefix(it.label, label) {
			run(m, m.choose(i))
			return
		}
	}
	t.Fatalf("no %q in %q", label, labels(m.menu.items))
}

func last(m *Model) chat.Message { return m.conv.msgs[len(m.conv.msgs)-1] }

func TestArchivedChatsHaveTheirOwnFolder(t *testing.T) {
	m := setup(t)
	m.setFocus(onSidebar)
	if strings.Contains(screen(m), "Old Landlord") {
		t.Fatal("archived chat among the others")
	}
	press(m, '6')
	if l := m.listed(); len(l) != 1 || l[0].ID != landlord {
		t.Fatalf("%+v", l)
	}
	m.cursor = landlord
	run(m, press(m, 'A'))
	press(m, '1')
	if m.chat(landlord).Archived || !strings.Contains(screen(m), "Old Landlord") {
		t.Error("still archived")
	}
}

func TestBotButtons(t *testing.T) {
	m := setup(t)
	open(m, bot)
	if s := screen(m); !strings.Contains(s, "Deploy") || !strings.Contains(s, "Status") {
		t.Fatal(s)
	}
	checkSize(t, m)
	clickOn(t, m, "Skip", tea.MouseLeft)
	if m.notice == "" || strings.Contains(m.notice, "Asking") {
		t.Errorf("no answer from the bot: %q", m.notice)
	}
	clickOn(t, m, "View the log", tea.MouseLeft)
	if m.menu == nil || !strings.Contains(m.menu.note, "https://example.com/log/214") {
		t.Error("should show the address before opening it")
	}
	m.menu = nil
	clickOn(t, m, "Status", tea.MouseLeft)
	if !strings.Contains(screen(m), "Status") || !last(m).Out {
		t.Errorf("a keyboard button should send its text, last: %+v", last(m))
	}
}

func TestVoting(t *testing.T) {
	m := setup(t)
	open(m, plans)
	if strings.Contains(screen(m), "%") {
		t.Error("results before voting")
	}
	clickOn(t, m, "Saturday", tea.MouseLeft)
	news(m)
	if s := screen(m); !strings.Contains(s, "40%") {
		t.Fatal(s)
	}
	checkSize(t, m)
	for i := range m.conv.msgs {
		if m.conv.msgs[i].Poll != nil {
			m.voteMenu(m.conv.msgs[i])
		}
	}
	take(t, m, "take back")
	news(m)
	if strings.Contains(screen(m), "%") {
		t.Error("vote wasn't taken back")
	}
}

func TestNewPoll(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.setFocus(onComposer)
	m.sendMenu()
	take(t, m, "new poll")
	answer(m, "Tea?")
	answer(m, "Yes")
	answer(m, "No")
	answer(m, "")
	take(t, m, "send to")
	if p := last(m).Poll; p == nil || p.Question != "Tea?" || len(p.Options) != 2 {
		t.Fatalf("%+v", last(m))
	}
}

func TestForwarding(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.setFocus(onMessages)
	press(m, 'k')
	press(m, 'v')
	press(m, 'k')
	press(m, 'v')
	if len(m.conv.marked) != 2 || !strings.Contains(screen(m), "◆") {
		t.Fatal("marks", m.conv.marked)
	}
	press(m, 'f')
	typed(m, "gopher")
	for _, it := range m.menu.items {
		if !strings.Contains(strings.ToLower(it.label), "gopher") {
			t.Error("not filtered:", it.label)
		}
	}
	press(m, tea.KeyEscape) // clears the search
	if m.menu == nil {
		t.Fatal("esc closed the menu before clearing the search")
	}
	typed(m, "saved")
	run(m, press(m, tea.KeyEnter))
	take(t, m, "forward")
	if len(m.conv.marked) != 0 || !strings.Contains(m.notice, "Forwarded") {
		t.Error(m.notice)
	}
}

func TestSearchJumpsAndComesBack(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	newest := last(m).ID
	m.setFocus(onMessages)
	press(m, '/')
	old := m.conv.msgs[1]
	word := strings.Fields(old.Text + " the")[0]
	answer(m, word)
	if m.finder == nil || len(m.finder.list) == 0 {
		t.Fatal("nothing found for", word)
	}
	checkSize(t, m)
	run(m, m.jump(chat.Message{ChatID: nerds, ID: old.ID}))
	if m.finder != nil || m.conv.selected != old.ID {
		t.Fatalf("selected %d, want %d", m.conv.selected, old.ID)
	}
	run(m, press(m, 'G'))
	if m.conv.gap || last(m).ID != newest {
		t.Error("didn't come back to the newest")
	}
}

func TestNewMessagesDontLandNextToOldOnes(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	c := m.chat(nerds)
	m.conv.gap = true
	n := len(m.conv.msgs)
	run(m, m.event(chat.NewMessage{Message: chat.Message{ID: c.LastID + 500, ChatID: nerds, Text: "far away", Date: time.Now()}}))
	if len(m.conv.msgs) != n {
		t.Error("the new message hides the gap")
	}
	if m.conv.follow = true; m.markRead() != nil {
		t.Error("messages we haven't seen became read")
	}
}

func TestTopics(t *testing.T) {
	m := setup(t)
	run(m, m.openChat(openHub))
	if m.menu == nil || !strings.Contains(labels(m.menu.items), "Releases") {
		t.Fatal("no topics")
	}
	take(t, m, "Releases")
	if m.conv.topic != 900 || !strings.Contains(screen(m), "› Releases") {
		t.Fatal(screen(m))
	}
	for _, msg := range m.conv.msgs {
		if msg.Topic != 900 {
			t.Errorf("from another topic: %+v", msg)
		}
	}
	n := len(m.conv.msgs)
	m.event(chat.NewMessage{Message: chat.Message{ID: 99999, ChatID: openHub, Topic: 901, Text: "x"}})
	if len(m.conv.msgs) != n {
		t.Error("message of another topic shown")
	}
	m.composer.SetValue("shipped")
	run(m, m.send())
	if got := last(m); got.Text != "shipped" || got.Topic != 900 {
		t.Errorf("%+v", got)
	}
}

func TestFormattingSurvivesEditing(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.composer.SetValue("this is **bold** and ||secret||")
	run(m, m.send())
	msg := last(m)
	if msg.Text != "this is bold and secret" || len(msg.Entities) != 2 {
		t.Fatalf("%+v", msg)
	}
	if s := screen(m); strings.Contains(s, "secret") || !strings.Contains(s, "░") {
		t.Error("hidden text in plain sight")
	}
	m.conv.choose(msg.ID)
	m.openExtra(msg)
	if !strings.Contains(screen(m), "secret") {
		t.Error("can't reveal it")
	}
	m.startEdit(msg)
	if m.composer.Value() != "this is **bold** and ||secret||" {
		t.Errorf("%q", m.composer.Value())
	}
	if m.send() != nil {
		t.Error("nothing changed, nothing to send")
	}
}

func TestSendingLater(t *testing.T) {
	m := setup(t)
	open(m, meron)
	n := len(m.conv.msgs)
	m.composer.SetValue("happy birthday")
	m.sendMenu()
	take(t, m, "send later")
	take(t, m, "tomorrow")
	if len(m.conv.msgs) != n || !strings.Contains(m.notice, "will be sent") {
		t.Fatalf("%d messages, %q", len(m.conv.msgs), m.notice)
	}
	m.sendMenu()
	take(t, m, "messages waiting")
	if !strings.Contains(screen(m), "happy birthday") {
		t.Error(screen(m))
	}
}

func TestMoments(t *testing.T) {
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.Local)
	for s, want := range map[string]string{
		"18:30": "2026-12-14 18:30", "9:00": "2026-12-15 09:00", "tomorrow 9:00": "2026-12-15 09:00",
		"Tomorrow at 09:15": "2026-12-15 09:15", "in 2h": "2026-12-14 17:00", "in 2 hours": "2026-12-14 17:00",
		"in 30 min": "2026-12-14 15:30", "in 3 days": "2026-12-17 15:00", "25 dec 18:00": "2026-12-25 18:00",
		"3 jan 8:00": "2027-01-03 08:00", "2026-12-20 10:00": "2026-12-20 10:00",
		"today 9:00": "", "soon": "", "in -2h": "", "2020-01-01 10:00": "", "in": "", "tomorrow": "",
	} {
		got, ok := moment(s, now)
		if ok != (want != "") || ok && got.Format("2006-01-02 15:04") != want {
			t.Errorf("%q: %v %v, want %q", s, got, ok, want)
		}
	}
}

func TestSeveralFilesGoTogether(t *testing.T) {
	m := setup(t)
	open(m, meron)
	dir := t.TempDir()
	var paths []string
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte(n), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	m.attach(meron, paths...)
	m.attach(meron, paths[0]) // again, which changes nothing
	if files, _ := m.attached(); len(files) != 3 || !strings.Contains(screen(m), "3 files") {
		t.Fatal(files)
	}
	checkSize(t, m)
	m.composer.SetValue("all of it")
	m.send()
	// The first one arrives, the others fail.
	m.Update(sentMsg{msgs: []chat.Message{{ID: 5000, ChatID: meron, Out: true, Media: "a.txt"}}, err: errors.New("no network")})
	if files, _ := m.attached(); len(files) != 2 || files[0].Path != paths[1] {
		t.Errorf("gave back %+v", files)
	}
	if m.composer.Value() != "" {
		t.Error("the caption was sent already")
	}
}

func TestJoiningAndCreating(t *testing.T) {
	m := setup(t)
	run(m, m.openLink("https://t.me/addisnews"))
	take(t, m, "look inside")
	if c := m.conv.chat; c == nil || !c.Outside || !strings.Contains(screen(m), "click here to join") {
		t.Fatal(screen(m))
	}
	clickOn(t, m, "click here to join", tea.MouseLeft)
	take(t, m, "join")
	if m.conv.chat.Outside || !strings.Contains(m.notice, "You joined") {
		t.Error("not joined", m.notice)
	}

	m.newMenu()
	take(t, m, "new group")
	answer(m, "Hikers")
	typed(m, "meron")
	if len(m.menu.items) < 2 {
		t.Fatal(labels(m.menu.items))
	}
	press(m, tea.KeyEnter) // Meron
	if it := m.menu.items[m.menu.cursor]; it.on == nil || !*it.on {
		t.Error("enter should pick the person, not create the group")
	}
	take(t, m, "create the group")
	if m.conv.chat.Name != "Hikers" {
		t.Error("open:", m.conv.chat.Name)
	}
}

func TestFindingSomeoneNew(t *testing.T) {
	m := setup(t)
	press(m, '/')
	typed(m, "selam")
	run(m, press(m, tea.KeyEnter))
	take(t, m, "Selam")
	if c := m.conv.chat; c == nil || c.Name != "Selam" {
		t.Fatal("didn't open")
	}
}

func TestTypingShows(t *testing.T) {
	m := setup(t)
	open(m, meron)
	m.event(chat.Typing{ChatID: meron, Who: "", Action: "typing"})
	if !strings.Contains(screen(m), "typing…") {
		t.Error(screen(m))
	}
	m.typing[meron][""] = typist{"typing", time.Now().Add(-time.Second)}
	if strings.Contains(screen(m), "typing…") {
		t.Error("typing for ever")
	}
	if typed(m, ""); m.tellTyping() != nil {
		t.Error("told about an empty text")
	}
	m.composer.SetValue("hi")
	if m.tellTyping() == nil || m.tellTyping() != nil {
		t.Error("should tell once, not for every key")
	}
}

// board stands in for the desktop.
type board struct {
	notes     []notify.Note
	cleared   []int64
	told      []string
	responses chan notify.Response
}

func (b *board) Show(n notify.Note) error          { b.notes = append(b.notes, n); return nil }
func (b *board) Tell(_, body string) error         { b.told = append(b.told, body); return nil }
func (b *board) Clear(id int64, _ int)             { b.cleared = append(b.cleared, id) }
func (b *board) Responses() <-chan notify.Response { return b.responses }

func TestNotifications(t *testing.T) {
	m := setup(t)
	d := &board{}
	m.opts.Notify = d
	send := func(id int64, date time.Time) []notify.Note {
		d.notes = nil
		if cmd := m.notify(chat.Message{ID: 9000, ChatID: id, Sender: "Meron", Text: "psst", Date: date}); cmd != nil {
			cmd()
		}
		return d.notes
	}
	if got := send(meron, time.Now()); len(got) != 1 || got[0].Body != "psst" || got[0].Photo == nil || !got[0].CanReply {
		t.Errorf("%+v", got)
	}
	if len(send(meron, time.Now().Add(-time.Hour))) != 0 {
		t.Error("told about an old message")
	}
	m.opts.Settings.Notify = notify.Private
	if got := send(nerds, time.Now()); len(got) != 1 || strings.Contains(got[0].Body, "psst") || strings.Contains(got[0].Body, "Meron") {
		t.Errorf("shows the text: %+v", got)
	}
	m.chat(meron).Muted = true
	if len(send(meron, time.Now())) != 0 {
		t.Error("muted chat")
	}
	m.chat(meron).Muted = false
	open(m, meron)
	m.termFocused = true
	if len(send(meron, time.Now())) != 0 {
		t.Error("the message is in plain sight")
	}
	m.termFocused = false
	if len(send(meron, time.Now())) != 1 {
		t.Error("nobody is looking")
	}
}

func TestAnsweringNotifications(t *testing.T) {
	m := setup(t)
	d := &board{responses: make(chan notify.Response, 1)}
	m.opts.Notify = d
	raised := 0
	m.opts.Raise = func() { raised++ }
	open(m, meron)
	m.composer.SetValue("half written")

	last := m.chat(nerds).LastID
	run(m, m.respond(notify.Response{Kind: notify.Reply, Chat: nerds, Msg: last, Quote: true, Text: "from **outside**"}))
	if c := m.chat(nerds); c.Preview != "You: from outside" || c.Unread != 0 {
		t.Errorf("%+v", c)
	}
	if m.conv.chat.ID != meron || m.composer.Value() != "half written" || raised != 0 {
		t.Error("answering shouldn't disturb what is open")
	}

	run(m, m.respond(notify.Response{Kind: notify.Open, Chat: nerds, Msg: last}))
	if m.conv.chat.ID != nerds || raised != 1 {
		t.Error("click didn't open the chat")
	}
	open(m, meron)
	if m.composer.Value() != "half written" {
		t.Error("draft lost")
	}

	// One which fails isn't lost, and is noticed outside.
	m.respond(notify.Response{Kind: notify.Reply, Chat: nerds, Msg: last, Text: "lost?"})
	_, cmd := m.Update(sentMsg{err: errors.New("no network")})
	run(m, cmd)
	if m.drafts[nerds] != "lost?" || len(d.told) != 1 {
		t.Errorf("%q %q", m.drafts[nerds], d.told)
	}
}

func TestStartingAtAMessage(t *testing.T) {
	m := setup(t)
	m.opts.Open = notify.Response{Chat: meron, Msg: 1}
	m.Update(m.reload()())
	if m.conv.chat == nil || m.conv.chat.ID != meron {
		t.Fatal("not open")
	}
	open(m, nerds)
	m.Update(m.reload()())
	if m.conv.chat.ID != nerds {
		t.Error("went back there on the next reload")
	}
}

func TestBackgroundSetting(t *testing.T) {
	m := setup(t)
	m.opts.Notify = &board{}
	stopped, atLogin := false, false
	m.opts.QuitAll = func() { stopped = true }
	m.opts.StartAtLogin = func(on bool) error { atLogin = on; return nil }
	m.settingsMenu()
	take(t, m, "run in the background")
	take(t, m, "always")
	if !atLogin || m.opts.Settings.Background != AtLogin {
		t.Error("not set")
	}
	m.settingsMenu()
	take(t, m, "run in the background")
	take(t, m, "off")
	if atLogin || m.opts.Settings.Background != NotInBackground {
		t.Error("not off")
	}
	m.opts.Settings.Background = ""
	m.settingsMenu()
	take(t, m, "quit, also")
	if !stopped {
		t.Error("goes on")
	}
}

func TestMutingFromTheList(t *testing.T) {
	m := setup(t)
	m.setFocus(onSidebar)
	m.cursor = meron
	run(m, press(m, 'M'))
	take(t, m, "for 8 hours")
	if !m.chat(meron).Muted {
		t.Fatal("not muted")
	}
	run(m, press(m, 'M'))
	if m.chat(meron).Muted {
		t.Error("still muted")
	}
}

func TestNewChatsFillTheWindow(t *testing.T) {
	m := setup(t)
	for _, id := range []int64{bot, goWeekly, openHub, plans} {
		open(m, id)
		for _, size := range [][2]int{{100, 30}, {200, 60}, {64, 20}, {50, 16}, {30, 12}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			for _, f := range []focus{onSidebar, onMessages, onComposer} {
				m.setFocus(f)
				m.resize()
				checkSize(t, m)
			}
		}
	}
}

func TestSnippet(t *testing.T) {
	s := ansi.Strip(snippet(strings.Repeat("long ", 40)+"NEEDLE here", "needle", 30))
	if !strings.Contains(s, "NEEDLE") || ansi.StringWidth(s) > 30 {
		t.Errorf("%q", s)
	}
}

func TestLinksToTelegram(t *testing.T) {
	for l, want := range map[string]bool{"https://t.me/x": true, "https://t.me.evil.com/x": false, "https://example.com/t.me": false, "tg://resolve?domain=x": true} {
		if onTelegram(l) != want {
			t.Error(l)
		}
	}
}

func TestClickingCodeCopiesIt(t *testing.T) {
	m := setup(t)
	open(m, meron)
	text, ents := chat.ParseMarkdown("try this:\n```go\nfunc f() {\n\treturn // " + strings.Repeat("long ", 30) + "\n}\n```\nand ```py print(1)``` ok")
	m.added(chat.Message{ID: 7000, ChatID: meron, Sender: "Meron", Text: text, Entities: ents, Date: time.Now()})
	msg := last(m)
	code := codeIn(msg)
	if len(code) != 2 || !strings.HasPrefix(code[0], "func f() {\n\treturn") || code[1] != "print(1)" {
		t.Fatalf("%q", code)
	}
	for _, size := range [][2]int{{100, 30}, {50, 24}, {30, 16}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		checkSize(t, m)
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.hideSidebar = true // its preview has the same words
	m.resize()
	for _, line := range []string{"func f()", "print(1)"} {
		m.notice = ""
		clickOn(t, m, line, tea.MouseLeft)
		if m.notice != "Copied the code" {
			t.Errorf("click on %s: %q", line, m.notice)
		}
	}
	m.notice = ""
	clickOn(t, m, "try this", tea.MouseLeft)
	if m.notice != "" {
		t.Error("copied from outside the code")
	}
	// What is copied is the code as written, not as wrapped on screen.
	var copied []string
	for _, s := range m.conv.spots {
		if s.id == msg.ID && s.kind == onCode && (len(copied) == 0 || s.i != 0) {
			if batch, ok := m.act(s)().(tea.BatchMsg); ok {
				copied = append(copied, fmt.Sprint(batch[0]()))
			}
		}
	}
	if len(copied) < 2 || copied[0] != code[0] || copied[1] != code[1] {
		t.Errorf("%q", copied)
	}
	// Code behind a spoiler isn't given away.
	hidden := pieces("secret", []chat.Entity{{Style: chat.Pre, To: 6}, {Style: chat.Spoiler, To: 6}}, false)
	if len(hidden) != 1 || hidden[0].code != -1 {
		t.Errorf("%+v", hidden)
	}
}
