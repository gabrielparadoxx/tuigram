package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
	"tuigram/internal/notify"
)

type phone struct {
	chat.Backend
	declined []int64
	err      error
}

func (p *phone) Decline(_ context.Context, id int64) error {
	p.declined = append(p.declined, id)
	return p.err
}

func TestCalls(t *testing.T) {
	m := setup(t)
	p := &phone{Backend: m.backend}
	m.backend = p
	open(m, meron)
	write(m, "half written")
	call := func(id int64) {
		m.Update(eventMsg{chat.Call{ID: id, From: chat.Profile{ID: meron, Name: "Meron", Phone: "+251900000000", PhotoID: 1}}})
	}
	call(1)
	call(1) // told twice
	if len(m.calls) != 1 {
		t.Fatal(len(m.calls))
	}
	for _, sharp := range []bool{true, false} {
		m.sharp = sharp
		for _, size := range [][2]int{{120, 40}, {64, 18}, {30, 12}, {100, 30}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			loadPictures(t, m)
			checkSize(t, m)
			if s := strings.Join(strings.Split(screen(m), "\n")[:callHeight], "\n"); !strings.Contains(s, "Meron") || !strings.Contains(s, "decline") || !strings.Contains(s, "+251900000000") {
				t.Errorf("%v:\n%s", size, s)
			}
			for _, x := range m.placements() {
				if x.y >= callHeight-1 && x.clip.Min.Y < callHeight {
					t.Errorf("%v: a picture covers the call: %+v", size, x)
				}
			}
		}
	}
	// Writing goes on, and what is below can't be hit.
	press(m, '!')
	before := m.hideFolders
	m.Update(tea.MouseClickMsg{X: 3, Y: 0, Button: tea.MouseLeft})
	if m.composer.Value() != "half written!" || m.hideFolders != before || len(p.declined) != 0 {
		t.Error("the call is in the way")
	}
	call(2)
	clickOn(t, m, "decline", tea.MouseLeft)
	if len(p.declined) != 1 || p.declined[0] != 1 || m.ringing() == nil || m.ringing().ID != 2 {
		t.Fatal("the next one should show", p.declined)
	}
	p.err = errors.New("it was already answered")
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt})
	run(m, cmd)
	if len(p.declined) != 2 || m.ringing() != nil || !strings.Contains(m.notice, "already answered") || m.composer.Value() != "half written!" {
		t.Error(p.declined, m.notice, m.composer.Value())
	}
	call(3)
	m.Update(eventMsg{chat.CallEnded{ID: 3}})
	call(4)
	m.Update(callOverMsg(4))
	if m.ringing() != nil || strings.Contains(screen(m), "✕ decline") {
		t.Error("still ringing")
	}
}

func TestCallerIsLookedUp(t *testing.T) {
	m := setup(t)
	m.gotCall(chat.Call{ID: 1, From: chat.Profile{ID: 11, Name: "Yonas"}})
	m.Update(callerMsg{1, chat.Profile{Phone: "+1", Username: "yonas", PhotoID: 3}})
	if f := m.ringing().From; f.Name != "Yonas" || f.Phone != "+1" || f.PhotoID != 3 || !strings.Contains(screen(m), "@yonas") {
		t.Errorf("%+v", f)
	}
}

func TestCallNotification(t *testing.T) {
	c := chat.Call{From: chat.Profile{Name: "Meron", Phone: "+251900000000"}}
	if title, body := notify.Calling(c, ""); title != "Meron is calling" || !strings.Contains(body, "+251900000000") {
		t.Error(title, body)
	}
	if _, body := notify.Calling(c, notify.Private); strings.Contains(body, "+251") {
		t.Error("shows the number", body)
	}
}
