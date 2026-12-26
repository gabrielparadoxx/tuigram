package ui

import (
	"slices"
	"strings"
	"testing"
)

// TestChoosingDrawsNothingAgain is about long chats, where that takes too long.
func TestChoosingDrawsNothingAgain(t *testing.T) {
	m := setup(t)
	open(m, nerds)
	c := &m.conv
	before := slices.Clone(c.lines)
	for _, msg := range slices.Clone(c.msgs) {
		c.spans[-1] = span{} // gone after drawing
		c.choose(msg.ID)
		if _, ok := c.spans[-1]; !ok {
			t.Fatal("drew all messages again")
		}
		marked := 0
		for _, l := range c.view() {
			marked += strings.Count(l, "▌") + strings.Count(l, "▐")
		}
		if s := c.spans[msg.ID]; marked == 0 || marked > s.to-s.from {
			t.Errorf("message %d has %d lines, and %d are marked", msg.ID, s.to-s.from, marked)
		}
	}
	if !slices.Equal(before, c.lines) {
		t.Error("the marks stay in the lines")
	}
}
