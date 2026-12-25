package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

// chip is a reaction as it's drawn: in which row, and where.
type chip struct{ row, col, w int }

// reactionRows draws the reactions under a message, side by side.
func reactionRows(list []chat.Reaction, width int) (rows []string, at []chip) {
	line := ""
	for _, r := range list {
		style := sSubtext.Background(cRowSoft)
		if r.Mine {
			style = sAccent.Bold(true).Background(cRow)
		}
		label := cut(style.Render(" "+r.Emoji+" "+shortCount(r.Count)+" "), width)
		w, col := ansi.StringWidth(label), 0
		if line != "" {
			col = ansi.StringWidth(line) + 1
			if col+w > width {
				rows, line, col = append(rows, line), "", 0
			} else {
				line += " "
			}
		}
		line += label
		at = append(at, chip{len(rows), col, w})
	}
	if line != "" {
		rows = append(rows, line)
	}
	return rows, at
}

// shortCount writes large numbers the way Telegram does.
func shortCount(n int) string {
	unit := ""
	x := float64(n)
	switch {
	case n >= 1_000_000:
		x, unit = x/1_000_000, "M"
	case n >= 1000:
		x, unit = x/1000, "K"
	default:
		return fmt.Sprint(n)
	}
	x = float64(int(x*10)) / 10 // not rounded up to 1000K
	return strings.TrimSuffix(fmt.Sprintf("%.1f", x), ".0") + unit
}

// reactable returns the message which has the reactions: photos in an album
// share those of one of them.
func (c *conversation) reactable(id int) *chat.Message {
	i, ok := c.find(id)
	if !ok {
		return nil
	}
	first := i
	for c.msgs[i].Album != 0 && first > 0 && c.msgs[first-1].Album == c.msgs[i].Album {
		first--
	}
	run := c.albumAt(first)
	if !slices.ContainsFunc(run, func(m *chat.Message) bool { return m.ID == id }) {
		return &c.msgs[i]
	}
	return withReactions(run)
}

func withReactions(run []*chat.Message) *chat.Message {
	for _, m := range run {
		if len(m.Reactions) > 0 {
			return m
		}
	}
	return run[0]
}

func canReact(m *chat.Message) bool {
	return m != nil && !m.Pending && !m.Service && !chat.IsSecret(m.ChatID)
}

// reactMenu offers the reactions which are allowed in the chat.
func (m *Model) reactMenu() tea.Cmd {
	sel := m.selected()
	if sel == nil {
		return m.say(tr("Pick a message with j and k first"), false)
	}
	msg := m.conv.reactable(sel.ID)
	if !canReact(msg) {
		return m.say(tr("Can't react to this"), false)
	}
	id, chatID, open := msg.ID, msg.ChatID, m.open
	show := func() tea.Cmd {
		if m.open != open {
			return nil // in another chat by now
		}
		list := m.choices[chatID]
		if len(list) == 0 {
			return m.say(tr("Reactions are off in this chat"), false)
		}
		var items []menuItem
		if msg := m.conv.reactable(id); msg == nil {
			return nil
		} else if i := slices.IndexFunc(msg.Reactions, func(r chat.Reaction) bool { return r.Mine }); i >= 0 {
			items = append(items, menuItem{label: trf("take back %s", msg.Reactions[i].Emoji), run: func() tea.Cmd { return m.react(id, "") }})
		}
		for _, r := range m.usedFirst(list) {
			items = append(items, menuItem{label: r.Emoji + " " + strings.ToLower(r.Name), run: func() tea.Cmd { return m.react(id, r.Emoji) }})
		}
		return m.showSearch(tr("react"), "", items...)
	}
	if _, ok := m.choices[chatID]; ok {
		return show()
	}
	var list []chat.ReactionChoice
	return m.do(tr("Couldn't load the reactions"), "", func(ctx context.Context) (err error) {
		list, err = m.backend.Reactions(ctx, chatID)
		return err
	}, func() tea.Cmd {
		m.choices[chatID] = list
		return show()
	})
}

// usedFirst puts the ones we used lately at the start.
func (m *Model) usedFirst(list []chat.ReactionChoice) []chat.ReactionChoice {
	place := func(r chat.ReactionChoice) int {
		if i := slices.Index(m.usedReactions, r.Emoji); i >= 0 {
			return i
		}
		return len(m.usedReactions)
	}
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b chat.ReactionChoice) int { return place(a) - place(b) })
	return list
}

// clickReaction adds the same one, or takes ours back.
func (m *Model) clickReaction(id, i int) tea.Cmd {
	msg := m.conv.reactable(id)
	if !canReact(msg) || i >= len(msg.Reactions) {
		return nil
	}
	switch r := msg.Reactions[i]; {
	case r.Special:
		return m.say(tr("This one only works in Telegram's apps"), false)
	case r.Mine:
		return m.react(msg.ID, "")
	default:
		return m.react(msg.ID, r.Emoji)
	}
}

// react shows our reaction once the server has it.
func (m *Model) react(id int, emoji string) tea.Cmd {
	if m.conv.chat == nil {
		return nil
	}
	chatID := m.conv.chat.ID
	return m.do(tr("Couldn't react"), "", func(ctx context.Context) error {
		return m.backend.React(ctx, chatID, id, emoji)
	}, func() tea.Cmd {
		if emoji != "" {
			m.usedReactions = slices.DeleteFunc(m.usedReactions, func(s string) bool { return s == emoji })
			m.usedReactions = slices.Insert(m.usedReactions, 0, emoji)
		}
		if i, ok := m.conv.find(id); ok && m.conv.chat != nil && m.conv.chat.ID == chatID {
			msg := &m.conv.msgs[i]
			// The news about it may have come first.
			mine := slices.ContainsFunc(msg.Reactions, func(r chat.Reaction) bool { return r.Mine && (emoji == "" || r.Emoji != emoji) })
			has := slices.ContainsFunc(msg.Reactions, func(r chat.Reaction) bool { return r.Mine && r.Emoji == emoji })
			if mine || emoji != "" && !has {
				msg.Reactions = chat.Reacted(msg.Reactions, emoji)
				m.conv.layout()
			}
		}
		return nil
	})
}

// gotReactions shows what others did.
func (m *Model) gotReactions(e chat.ReactionsChanged) {
	c := &m.conv
	if c.chat == nil || c.chat.ID != e.ChatID {
		return
	}
	i, ok := c.find(e.ID)
	if !ok {
		return
	}
	now := e.Reactions
	if e.Partial {
		now = chat.KeepMine(now, c.msgs[i].Reactions)
	}
	if !slices.Equal(now, c.msgs[i].Reactions) {
		c.msgs[i].Reactions = now
		c.layout()
	}
}
