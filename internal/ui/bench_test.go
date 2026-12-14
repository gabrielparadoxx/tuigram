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
