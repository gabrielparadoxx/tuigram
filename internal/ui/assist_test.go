package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// write types a text and runs what follows from it, without the pauses.
func write(m *Model, text string) {
	m.setFocus(onComposer)
	for _, r := range text {
		run(m, press(m, r))
	}
	if a := m.assist; a != nil {
		switch a.kind {
		case peopleList:
			run(m, m.findPeople(a))
		case inlineList:
			run(m, m.askInline(a, ""))
		}
	}
	m.resize()
}

const buildBot = int64(12)

func TestCommands(t *testing.T) {
	m := setup(t)
	open(m, buildBot)
	m.composer.Reset()
	write(m, "/")
	if s := screen(m); !strings.Contains(s, "/status") || !strings.Contains(s, "deploy a build") {
		t.Fatalf("no commands:\n%s", s)
	}
	checkSize(t, m)
	write(m, "st")
	if len(m.assist.items) != 2 {
		t.Fatalf("%+v", m.assist.items)
	}
	press(m, tea.KeyDown)
	press(m, tea.KeyEnter)
	if m.composer.Value() != "/status " || m.assist != nil || len(m.outbox) != 0 {
		t.Fatalf("%q %+v", m.composer.Value(), m.assist)
	}
	press(m, tea.KeyEnter)
	if len(m.outbox) != 1 || m.outbox[0].text != "/status" {
		t.Fatalf("%+v", m.outbox)
	}
	m.composer.Reset()
	write(m, "/help")
	press(m, tea.KeyEnter) // nothing left to complete
	if len(m.outbox) != 2 || m.outbox[1].text != "/help" {
		t.Errorf("%+v", m.outbox)
	}
	write(m, "/")
	clickOn(t, m, "/deploy", tea.MouseLeft)
	if m.composer.Value() != "/deploy " {
		t.Errorf("%q", m.composer.Value())
	}
	m.composer.Reset()
	write(m, "see a/")
	if m.assist != nil {
		t.Error("only at the start")
	}
}

func TestCommandsInAGroupNameTheBot(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	write(m, "/hel")
	press(m, tea.KeyTab)
	if m.composer.Value() != "/help@demo_build_bot " {
		t.Errorf("%q", m.composer.Value())
	}
}

func TestMentions(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	write(m, "hey @")
	s := screen(m)
	for _, name := range []string{"Hana", "Dawit", "Lia"} {
		if !strings.Contains(s, name) {
			t.Errorf("%s is missing", name)
		}
	}
	for _, it := range m.assist.items {
		if it.name == "You" || it.name == "@pic" {
			t.Errorf("shouldn't offer %s", it.name)
		}
	}
	checkSize(t, m)
	write(m, "ha")
	press(m, tea.KeyEnter)
	if m.composer.Value() != "hey @hana " {
		t.Fatalf("%q", m.composer.Value())
	}
	write(m, "and @lia") // has no username
	press(m, tea.KeyTab)
	text, ents := chat.ParseMarkdown(m.composer.Value())
	if text != "hey @hana and Lia " || len(ents) != 1 || ents[0].User != 22 {
		t.Errorf("%q %+v", text, ents)
	}

	m.composer.Reset()
	write(m, "to me@ha")
	if m.assist != nil {
		t.Error("an address isn't a mention")
	}

	m.composer.Reset()
	write(m, "x @")
	press(m, tea.KeyEscape)
	write(m, "h")
	if m.assistHeight() != 0 || m.focus != onComposer {
		t.Error("esc should close the list until something else is written")
	}
}

func TestMentionInTheMiddle(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	m.setFocus(onComposer)
	m.composer.SetValue("one\nhi  there")
	m.composer.SetCursorColumn(3)
	write(m, "@daw")
	press(m, tea.KeyEnter)
	if m.composer.Value() != "one\nhi @dawit  there" {
		t.Errorf("%q", m.composer.Value())
	}
}

func TestInlineBots(t *testing.T) {
	m := setup(t)
	open(m, meron)
	write(m, "@pi")
	press(m, tea.KeyEnter)
	if m.composer.Value() != "@pic " || m.assist.kind != inlineList || !strings.Contains(screen(m), "write what to search for") && !m.assist.loading {
		t.Fatalf("%q\n%s", m.composer.Value(), screen(m))
	}
	write(m, "cats")
	a := m.assist
	if len(a.results) != 20 || !a.gallery || len(m.pickerPlacements()) == 0 {
		t.Fatalf("%d results\n%s", len(a.results), screen(m))
	}
	for _, size := range [][2]int{{120, 40}, {80, 24}, {64, 18}, {30, 12}, {100, 30}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		checkSize(t, m)
		for _, p := range m.pickerPlacements() {
			if p.y+p.h > m.height-3 {
				t.Errorf("%v: picture over the text field: %+v", size, p)
			}
		}
	}
	n := len(m.conv.msgs)
	press(m, tea.KeyEnter)
	if a.cursor != 0 || len(m.outbox) != 0 {
		t.Fatal("enter should go to the results, not send the text")
	}
	for range 6 {
		run(m, press(m, tea.KeyDown))
	}
	if len(a.results) <= 20 {
		t.Error("should load more")
	}
	checkSize(t, m)
	run(m, press(m, tea.KeyEnter))
	if len(m.conv.msgs) != n+1 || m.conv.msgs[n].File == nil || m.composer.Value() != "" {
		t.Errorf("not sent: %+v", m.conv.msgs[len(m.conv.msgs)-1])
	}

	write(m, "@wiki coffee")
	if !strings.Contains(screen(m), "coffee in popular culture") {
		t.Errorf("no articles:\n%s", screen(m))
	}
	checkSize(t, m)
	m.composer.Reset()
	write(m, "@someone hello")
	if m.assistHeight() != 0 {
		t.Error("not a bot")
	}
	press(m, tea.KeyEnter)
	if o := m.outbox; len(o) != 1 || o[0].text != "@someone hello" {
		t.Errorf("%+v", o)
	}
}
