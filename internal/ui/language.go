package ui

import (
	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
)

// Everything the app says goes through these, but nothing written by people.

func tr(s string) string                 { return lang.T(s) }
func trf(format string, a ...any) string { return lang.F(format, a...) }
func plural(n int, what string) string   { return lang.N(n, what) }

func languageLabel(code string) string {
	if code == "" {
		return trf("same as the system (%s)", lang.NameOf(lang.System()))
	}
	return lang.NameOf(code)
}

func (m *Model) chooseLanguage() tea.Cmd {
	set := func(code string) func() tea.Cmd {
		return func() tea.Cmd {
			lang.Use(code)
			m.fieldNames()
			m.conv.layout()
			cmds := []tea.Cmd{m.keep(func(s *Settings) { s.Language = code }, trf("Language: %s", languageLabel(code))), m.reload()}
			if m.conv.chat != nil && !m.conv.gap { // for notices like "joined the group"
				cmds = append(cmds, m.history(chat.HistoryQuery{}))
			}
			return tea.Batch(cmds...)
		}
	}
	items := []menuItem{{label: languageLabel(""), run: set("")}}
	for _, l := range lang.All {
		items = append(items, menuItem{label: l.Name, run: set(l.Code)})
	}
	return m.showMenu(tr("language"), tr("For what tuigram says itself. Messages stay as they are."), append(items, menuItem{label: tr("cancel")})...)
}

// fieldNames writes what empty text fields say.
func (m *Model) fieldNames() {
	m.search.Placeholder = tr("find a chat")
	m.path.Prompt = tr("file:") + " "
	m.path.Placeholder = tr("~/Pictures/… (tab completes)")
}
