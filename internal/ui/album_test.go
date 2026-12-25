package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

func TestAlbumsAreSideBySide(t *testing.T) {
	m := setup(t)
	open(m, meron)
	photo := func(id int, w, h int, text string, out bool) chat.Message {
		return chat.Message{ID: 9000 + id, ChatID: meron, Sender: "Meron", SenderID: meron, Date: time.Now(), Album: 7, Text: text, Out: out,
			Media: "photo", File: &chat.File{Kind: chat.Photo, Key: string(rune('a' + id)), W: w, H: h, HasPreview: true}}
	}
	base := m.conv.msgs
	for _, out := range []bool{false, true} {
		c := &m.conv
		c.msgs = append(base[:len(base):len(base)], photo(1, 800, 600, "", out), photo(2, 600, 800, "the whole trip", out), photo(3, 800, 800, "", out))
		c.layout()
		for _, size := range [][2]int{{120, 40}, {64, 18}, {100, 30}, {200, 60}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			checkSize(t, m)
			byID := map[int]pic{}
			for _, p := range c.pics {
				byID[p.id] = p
			}
			a, b, d := byID[9001], byID[9002], byID[9003]
			if a.line != b.line || b.line != d.line || !(a.col < b.col && b.col < d.col) || a.col+a.cols >= b.col {
				t.Fatalf("%v out=%v: not side by side: %+v %+v %+v", size, out, a, b, d)
			}
			caption := c.spans[9002].to
			for i := a.line; i < len(c.lines) && i < caption; i++ {
				if strings.Contains(c.lines[i], "the whole trip") && i < a.line+max(a.rows, b.rows, d.rows) {
					t.Errorf("%v: the caption is beside the photos", size)
				}
			}
			if !strings.Contains(strings.Join(c.lines[a.line:], "\n"), "the whole trip") {
				t.Errorf("%v: no caption", size)
			}
			if strings.Count(strings.Join(c.lines, "\n"), "the whole trip") != 1 {
				t.Error("the caption twice")
			}
			// Each photo can be chosen by itself.
			if id, ok := c.at(d.line, d.col+1); !ok || id != 9003 {
				t.Errorf("%v: found %d", size, id)
			}
		}
		c.choose(9001)
		c.move(1)
		if c.selected != 9002 {
			t.Error("j should go to the next photo")
		}
		c.move(-5)
		c.choose(9003)
		c.move(1)
		if c.selected != 9003 {
			t.Error(c.selected)
		}
	}
}

func TestAlbumsWithSeveralCaptionsStayApart(t *testing.T) {
	m := setup(t)
	open(m, meron)
	c := &m.conv
	for i, text := range []string{"one", "two"} {
		c.msgs = append(c.msgs, chat.Message{ID: 9000 + i, ChatID: meron, Album: 3, Text: text, Media: "photo",
			File: &chat.File{Kind: chat.Photo, W: 10, H: 10, HasPreview: true}})
	}
	c.layout()
	if c.pics[len(c.pics)-1].line == c.pics[len(c.pics)-2].line {
		t.Error("each caption belongs to its photo")
	}
}
