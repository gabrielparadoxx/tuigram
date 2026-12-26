package ui

import (
	"strings"
	"testing"

	"tuigram/internal/chat"
)

// The start of it looks like another website, and a list cuts off the rest.
var sly = "https://accounts.google.com." + strings.Repeat("a", 150) + ".evil.example/login"

func showsWhereItGoes(t *testing.T, m *Model) {
	t.Helper()
	if m.menu == nil {
		t.Fatal("opened without asking")
	}
	var text strings.Builder
	for _, l := range strings.Split(screen(m), "\n") {
		if i := strings.LastIndex(strings.TrimRight(l, "│ "), "│"); i >= 0 {
			text.WriteString(strings.Trim(l[i:], "│ "))
		}
	}
	if !strings.Contains(text.String(), ".evil.example/login") {
		t.Error("doesn't show the whole address:\n" + screen(m))
	}
}

func TestLinkMenuAsks(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	m.linkMenu([]string{"https://ok.example", sly})
	m.choose(1)
	showsWhereItGoes(t, m)
}

func TestSharedLinksAsk(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	m.shared = &sharedView{kind: chat.Links, list: []chat.Message{{ID: 1, Sender: "Hana", Link: sly}}, end: true}
	m.takeShared(0)
	showsWhereItGoes(t, m)
	press(m, 27) // esc
	if m.menu != nil || m.shared == nil {
		t.Error("doesn't lead back to the list")
	}
}
