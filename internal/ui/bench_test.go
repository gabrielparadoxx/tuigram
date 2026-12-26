package ui

import (
	tea "charm.land/bubbletea/v2"
	"testing"
)

func BenchmarkFrame(b *testing.B) {
	m := benchModel(b)
	b.ReportAllocs()
	for b.Loop() {
		m.Update(clipTickMsg{})
		m.View()
	}
}

func benchModel(b *testing.B) *Model {
	m := setupTB(b)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	open(m, nerds)
	run(m, m.animate())
	return m
}

// BenchmarkChoose goes through a long chat, which has to stay quick.
func BenchmarkChoose(b *testing.B) {
	m := benchModel(b)
	c := &m.conv
	base := c.msgs[0]
	base.Album, base.File, base.Media = 0, nil, ""
	c.msgs = nil
	for i := range 5000 {
		base.ID = i + 1
		c.msgs = append(c.msgs, base)
	}
	c.layout()
	m.focus = onMessages
	for b.Loop() {
		m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
		m.View()
	}
}
