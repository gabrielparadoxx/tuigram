package ui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

// spot is a place inside a message which reacts to clicks.
type spot struct {
	line, col, w int
	id           int // of the message
	kind         spotKind
	i, j         int
}

type spotKind int

const (
	onOption spotKind = iota
	onButton
	onPlace
	onQuote
	onSpoiler
	onCode // i is which of the entities
	onForward
	onComments
	onPost // the post on top of its comments
	onWeb  // the preview of a link
	onReaction
	onTicks // whether our message was seen
)

// paint styles a text of several lines without filling them up.
func paint(s lipgloss.Style, text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = s.Render(l)
		}
	}
	return strings.Join(lines, "\n")
}

const tab = "    "

// piece is a part of a text which is drawn on lines of its own. code is the
// index of its entity, or -1.
type piece struct {
	text string
	ents []chat.Entity
	code int
	from int // where it starts in the whole text
}

// pieces takes the blocks of code out of a text. Hidden ones stay inside.
func pieces(text string, ents []chat.Entity, showHidden bool) []piece {
	part := func(from, to int) piece {
		p := piece{text: text[from:to], code: -1, from: from}
		for _, e := range ents {
			e.From, e.To = max(e.From, from)-from, min(e.To, to)-from
			if e.From < e.To {
				p.ents = append(p.ents, e)
			}
		}
		return p
	}
	var out []piece
	at := 0
	for i, e := range ents {
		if e.Style != chat.Pre || e.From < at || e.From >= e.To || e.To > len(text) {
			continue
		}
		if !showHidden && slices.ContainsFunc(ents, func(x chat.Entity) bool {
			return x.Style == chat.Spoiler && x.From < e.To && e.From < x.To
		}) {
			continue
		}
		// The block starts a new line anyway.
		if before := strings.TrimSuffix(text[at:e.From], "\n"); strings.TrimSpace(before) != "" {
			out = append(out, part(at, at+len(before)))
		}
		out = append(out, piece{text: text[e.From:e.To], code: i, from: e.From})
		at = e.To
		if strings.HasPrefix(text[at:], "\n") {
			at++
		}
	}
	if strings.TrimSpace(text[at:]) != "" || len(out) == 0 {
		out = append(out, part(at, len(text)))
	}
	return out
}

// codeLines draws a block of code under a line with its language.
func codeLines(code, lang string, width int) []string {
	lines := wrapped(strings.ReplaceAll(strings.Trim(code, "\n"), "\t", tab), width)
	hint := tr("copy")
	w := min(width, ansi.StringWidth(lang)+2+len(hint))
	for _, l := range lines {
		w = max(w, ansi.StringWidth(l))
	}
	on := func(s lipgloss.Style) lipgloss.Style { return s.Background(cRowSoft) }
	out := []string{on(sAccent).Render(pad(hint, w))}
	if room := w - len(hint) - 1; lang != "" && room > 0 {
		name := cut(lang, room)
		out[0] = on(sDim).Render(pad(name, w-len(hint))) + on(sAccent).Render(hint)
	}
	for _, l := range lines {
		out = append(out, on(sSubtext).Render(pad(l, w)))
	}
	return out
}

// codeIn returns the blocks of code in a message.
func codeIn(m chat.Message) []string {
	var out []string
	for _, e := range m.Entities {
		if e.Style == chat.Pre && e.From >= 0 && e.From < e.To && e.To <= len(m.Text) {
			out = append(out, strings.Trim(m.Text[e.From:e.To], "\n"))
		}
	}
	return out
}

// rich draws a text with its formatting, wrapped into the lines of each
// paragraph.
func rich(text string, ents []chat.Entity, width int, showHidden bool) [][]string {
	if len(ents) == 0 {
		return paragraphs(paint(sText, text), width)
	}
	cuts := []int{0, len(text)}
	for _, e := range ents {
		if e.From >= 0 && e.From < e.To && e.To <= len(text) {
			cuts = append(cuts, e.From, e.To)
		}
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	var out strings.Builder
	for i := 1; i < len(cuts); i++ {
		from, to := cuts[i-1], cuts[i]
		part, style := text[from:to], sText
		hidden := false
		for _, e := range ents {
			if e.From > from || e.To < to || e.To > len(text) {
				continue
			}
			switch e.Style {
			case chat.Bold:
				style = style.Bold(true)
			case chat.Italic:
				style = style.Italic(true)
			case chat.Underline:
				style = style.Underline(true)
			case chat.Strike:
				style = style.Strikethrough(true)
			case chat.Code, chat.Pre:
				style = style.Foreground(cSubtext).Background(cRowSoft)
			case chat.Quote:
				style = style.Foreground(cSubtext).Italic(true)
			case chat.Link:
				style = style.Foreground(cAccent).Underline(true).Hyperlink(e.URL)
			case chat.Mention, chat.Tag:
				style = style.Foreground(cAccent)
			case chat.Spoiler:
				hidden = !showHidden
			}
		}
		if hidden {
			var b strings.Builder
			for _, line := range strings.SplitAfter(part, "\n") {
				word := strings.TrimSuffix(line, "\n")
				b.WriteString(strings.Repeat("░", ansi.StringWidth(word)) + line[len(word):])
			}
			part, style = b.String(), sDim
		}
		out.WriteString(paint(style, part))
	}
	return paragraphs(out.String(), width)
}

func paragraphs(s string, width int) [][]string {
	var out [][]string
	for part := range strings.SplitSeq(s, "\n") {
		out = append(out, wrapped(part, width))
	}
	return out
}

func wrapped(s string, width int) []string {
	s = strings.ReplaceAll(s, "\t", tab)
	lines := strings.Split(lipgloss.Wrap(s, max(1, width), ""), "\n")
	for i, l := range lines {
		lines[i] = cut(l, width)
	}
	return lines
}

func hidesSomething(m *chat.Message) bool {
	return slices.ContainsFunc(m.Entities, func(e chat.Entity) bool { return e.Style == chat.Spoiler })
}

// pollLines draws a poll. The results show once we voted or it's over.
func pollLines(p *chat.Poll, width int) (lines []string, options []int) {
	width = min(width, 46)
	for _, l := range wrapShown(p.Question, width) {
		lines = append(lines, sText.Bold(true).Render(strings.TrimRight(l, " ")))
	}
	kind := tr("anonymous poll")
	if p.Public {
		kind = tr("public poll")
	}
	if p.Quiz {
		kind = tr("anonymous quiz")
		if p.Public {
			kind = tr("public quiz")
		}
	}
	if p.Multiple {
		kind += tr(", several answers")
	}
	if p.Closed {
		kind = tr("final results")
	}
	lines = append(lines, sDim.Render(shownParts(cut(kind+" · "+plural(p.Total, "vote"), width))))
	voted := p.Voted()
	results := voted || p.Closed
	for _, o := range p.Options {
		mark, style := sDim.Render("○ "), sText
		switch {
		case o.Chosen && p.Quiz && !o.Correct:
			mark = sRed.Render("✕ ")
		case o.Correct && results:
			mark = sGreen.Render("✓ ")
		case o.Chosen:
			mark = sAccent.Render("● ")
		}
		if !results {
			lines = append(lines, mark+style.Render(fit(o.Text, width-2)))
			options = append(options, len(lines)-1)
			continue
		}
		percent := 0
		if p.Total > 0 {
			percent = (200*o.Votes + p.Total) / (2 * p.Total)
		}
		share := fmt.Sprintf("%d%%", percent)
		lines = append(lines, between(mark+style.Render(fit(o.Text, width-3-len(share))), sSubtext.Render(share), width))
		options = append(options, len(lines)-1)
		full := min(width-2, (width-2)*percent/100)
		lines = append(lines, "  "+sAccent.Render(strings.Repeat("━", full))+sLine.Render(strings.Repeat("━", width-2-full)))
	}
	if voted && p.Solution != "" {
		for _, l := range wrapShown(p.Solution, width) {
			lines = append(lines, sSubtext.Italic(true).Render(strings.TrimRight(l, " ")))
		}
	}
	return lines, options
}

// buttonRow draws the buttons of a bot next to each other. It returns where
// each starts and how wide it is.
func buttonRow(row []chat.Button, width int) (line string, at [][2]int) {
	n := len(row)
	width = min(width, 48)
	for i, b := range row {
		w := (width - (n - 1)) / n
		if i < width-(n-1)-w*n {
			w++
		}
		label, mark := b.Text, ""
		switch b.Kind {
		case chat.LinkButton:
			mark = " ↗"
		case chat.CopyButton:
			mark = " ⧉"
		}
		style := fg(cAccent).Background(cRow)
		if b.Kind == chat.OtherButton {
			style = fg(cDim).Background(cRowSoft)
		}
		if i > 0 {
			line += " "
		}
		w = max(1, w)
		at = append(at, [2]int{ansi.StringWidth(line), w})
		line += style.Render(pad(center(cut(fit(label, w-ansi.StringWidth(mark))+mark, w), w), w))
	}
	return line, at
}
