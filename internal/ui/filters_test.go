package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

func TestParsingSearches(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2025, 9, d, 0, 0, 0, 0, time.Local) }
	for typed, want := range map[string]search{
		"":                                 {},
		"two  words":                       {words: "two  words"},
		"from:hana beach":                  {from: "hana", words: "beach"},
		"the from:@hana  long beach":       {from: "@hana", words: "the long beach"},
		`from:"Anna Maria" hi`:             {from: "Anna Maria", words: "hi"},
		"FROM:Me HAS:Photos":               {from: "Me", kind: chat.Photos},
		"has:audio":                        {kind: chat.Music},
		"has:gif has a dog":                {kind: chat.GIFs, words: "has a dog"},
		"after:2025-09-01 before:2025-9-3": {since: day(1), until: day(3)},
		"https://example.com/a:b":          {words: "https://example.com/a:b"},
		"note: hi":                         {words: "note: hi"},
		"from: anna":                       {words: "from: anna"},
		"12:30 re:invent":                  {words: "12:30 re:invent"},
		`"has:foto"`:                       {words: "has:foto"},
		`"before:the storm" has:link`:      {words: "before:the storm", kind: chat.Links},
		`say "hello world"`:                {words: `say "hello world"`},
		`5" screen  has:photo`:             {words: `5" screen`, kind: chat.Photos},
		"привет has:voice":                 {words: "привет", kind: chat.Voices},
	} {
		got, err := parseSearch(typed)
		if err != nil || got != want {
			t.Errorf("%q: %+v, %v", typed, got, err)
		}
	}
	for typed, want := range map[string]string{
		"has:foto cat":                       "has: can be photo, video",
		"before:dawn":                        "before: needs a date like 2025-10-31",
		"after:2025-02-30":                   "after: needs a date",
		"after:31.10.2025":                   "after: needs a date",
		"from:@":                             "from: needs a name",
		"has:photo has:video":                "has: can only be there once",
		"after:2025-09-03 before:2025-09-01": "turn them around",
		"after:2025-09-03 before:2025-09-03": "turn them around",
	} {
		if _, err := parseSearch(typed); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", typed, err)
		}
	}
}

// searchFor types a search in the open chat, or for all chats.
func searchFor(t *testing.T, m *Model, id int64, typed string) {
	t.Helper()
	m.finder = nil
	m.askSearch(id)
	checkSize(t, m)
	m.prompt.input.SetValue(typed)
	found(m, press(m, tea.KeyEnter))
	checkSize(t, m)
}

// found waits for the results, but not for a notice to go away.
func found(m *Model, cmd tea.Cmd) {
	for m.finder != nil && m.finder.loading && cmd != nil {
		_, cmd = m.Update(cmd())
	}
}

func TestSearchFilters(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	all, _ := m.backend.History(t.Context(), chat.HistoryQuery{Chat: nerds, Limit: 1000})
	want := func(typed string, ok func(chat.Message) bool) {
		t.Helper()
		searchFor(t, m, nerds, typed)
		if m.finder == nil || m.finder.err != nil || m.menu != nil {
			t.Fatalf("%q: %+v %v", typed, m.finder, m.menu)
		}
		n := 0
		for _, msg := range all {
			if ok(msg) && !msg.Service {
				n++
			}
		}
		for range 50 {
			run(m, m.loadFinder())
		}
		for _, msg := range m.finder.list {
			if !ok(msg) {
				t.Errorf("%q found %+v", typed, msg)
			}
		}
		if n == 0 || len(m.finder.list) != n {
			t.Errorf("%q found %d of %d", typed, len(m.finder.list), n)
		}
	}
	want("from:hana", func(x chat.Message) bool { return x.Sender == "Hana" })
	want("from:@dawit", func(x chat.Message) bool { return x.Sender == "Dawit" })
	want("from:me", func(x chat.Message) bool { return x.Out })
	want("from:hana the", func(x chat.Message) bool {
		return x.Sender == "Hana" && strings.Contains(strings.ToLower(x.Text), "the")
	})

	// Everyone who could be meant is offered.
	searchFor(t, m, nerds, "from:member")
	if m.menu == nil || len(m.menu.items) < 10 || m.finder == nil {
		t.Fatal("no choice")
	}
	checkSize(t, m)
	found(m, press(m, tea.KeyEnter))
	if m.menu != nil || m.finder.find.From == 0 || m.finder.err != nil {
		t.Errorf("%+v", m.finder)
	}
	searchFor(t, m, nerds, "from:nobodyhere")
	if m.finder == nil || !strings.Contains(screen(m), "nobody called nobodyhere") {
		t.Error("it should say that there's nobody")
	}

	open(m, meron)
	searchFor(t, m, meron, "has:photo")
	if len(m.finder.list) == 0 || m.finder.list[0].File.Kind != chat.Photo || !strings.Contains(screen(m), "“has:photo” in Meron") {
		t.Errorf("no photos: %+v\n%s", m.finder.list, screen(m))
	}
	searchFor(t, m, meron, "from:mer")
	if len(m.finder.list) == 0 || m.finder.list[0].Out {
		t.Error("from: doesn't work between two people")
	}
	tomorrow := time.Now().AddDate(0, 0, 1).Format(time.DateOnly)
	searchFor(t, m, meron, "after:"+tomorrow)
	if m.finder == nil || len(m.finder.list) != 0 {
		t.Error("found something from the future")
	}
	searchFor(t, m, meron, "before:"+tomorrow)
	if len(m.finder.list) == 0 {
		t.Error("nothing without words")
	}
}

func TestSearchFiltersAskAgain(t *testing.T) {
	m := setup(t)
	open(m, meron)
	for _, c := range []struct {
		id          int64
		typed, want string
	}{
		{meron, "has:foto cat", "has: can be"},
		{meron, "from:hana", "from: can only be me or Meron here"},
		{0, "from:me beach", "from: only works in one chat"},
		{0, "after:2025-09-01", "add a word or has:"},
		{chat.ChannelID(8), "from:me", "doesn't work in channels"},
	} {
		searchFor(t, m, c.id, c.typed)
		if m.finder != nil || m.prompt == nil || m.prompt.input.Value() != c.typed {
			t.Fatalf("%q should stay to be corrected", c.typed)
		}
		if !strings.Contains(screen(m), c.want) {
			t.Errorf("%q: no %q in\n%s", c.typed, c.want, screen(m))
		}
		press(m, tea.KeyEscape)
	}
	searchFor(t, m, 0, "has:photo")
	if m.finder == nil || len(m.finder.list) == 0 {
		t.Error("has: should work in all chats")
	}
	searchFor(t, m, 0, "buy after:2020-01-01")
	if m.finder == nil || len(m.finder.list) == 0 {
		t.Error("dates should work in all chats with a word")
	}
}

func TestSearchTips(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	m.askSearch(nerds)
	for _, want := range []string{"from:me", "has:photo", "after:2025-10-31", "until the day before"} {
		if !strings.Contains(screen(m), want) {
			t.Errorf("no %q in\n%s", want, screen(m))
		}
	}
	m.prompt = nil
	m.askSearch(0)
	if strings.Contains(screen(m), "from:") || !strings.Contains(screen(m), "has:photo") {
		t.Errorf("wrong tips for all chats:\n%s", screen(m))
	}
}

func TestLateSenderIsIgnored(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	first := m.startSearch(nerds, 0, "x", "from:hana")
	msg := first()
	m.startSearch(nerds, 0, "x", "from:me")
	m.Update(msg)
	if m.finder.find.From != m.backend.Self() {
		t.Error("an old answer changed the search")
	}
}

type pages struct {
	chat.Backend
	asked []chat.SearchQuery
}

func (p *pages) Search(_ context.Context, q chat.SearchQuery) ([]chat.Message, error) {
	p.asked = append(p.asked, q)
	var out []chat.Message
	for i := range q.Limit {
		out = append(out, chat.Message{ID: 1000 - 100*len(p.asked) - i, ChatID: q.Chat, Text: "x"})
	}
	return out, nil
}

func TestPagesKeepTheFilters(t *testing.T) {
	m := setup(t)
	open(m, meron)
	p := &pages{Backend: m.backend}
	m.backend = p
	m.conv.topic = 4
	searchFor(t, m, meron, "from:me has:link after:2025-09-01 before:2025-10-01 x")
	run(m, m.moveFinder(100))
	if len(p.asked) != 2 {
		t.Fatalf("asked %d times", len(p.asked))
	}
	a, b := p.asked[0], p.asked[1]
	if a.Before != 0 || b.Before == 0 || a.Topic != 4 || a.Kind != chat.Links || a.From != m.backend.Self() || a.Since.IsZero() || a.Until.IsZero() || a.Text != "x" {
		t.Errorf("%+v", a)
	}
	if b.Before = 0; a != b {
		t.Errorf("%+v, then %+v", a, b)
	}
}
