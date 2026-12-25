package ui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/chat"
)

var hackerNews = chat.ChannelID(40)

func webPics(m *Model) []pic {
	var out []pic
	for _, p := range m.conv.pics {
		if p.web {
			out = append(out, p)
		}
	}
	return out
}

// emptyUnder checks that nothing is drawn where pictures go.
func emptyUnder(t *testing.T, m *Model) {
	t.Helper()
	for _, p := range m.conv.pics {
		for y := p.line; y < p.line+p.rows; y++ {
			l := ansi.Strip(m.conv.lines[y])
			if cells := ansi.Cut(l, p.col, p.col+p.cols); strings.TrimSpace(cells) != "" {
				t.Errorf("line %d, cells %d to %d: %q in %q", y, p.col, p.col+p.cols, cells, l)
			}
			if bar := ansi.Cut(l, p.col-2, p.col-1); p.web && p.col >= 2 && bar != "┃" && !strings.Contains(ansi.Cut(l, 0, p.col), "┃") {
				t.Errorf("line %d: the picture is outside of its card: %q", y, l)
			}
		}
	}
}

func TestLinkPreviews(t *testing.T) {
	m := setup(t)
	open(m, hackerNews)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 60})
	m.conv.layout()
	s := screen(m)
	if os.Getenv("SHOW") != "" {
		t.Log("\n" + strings.Join(func() []string {
			var l []string
			for _, x := range m.conv.lines {
				l = append(l, ansi.Strip(x))
			}
			return l
		}(), "\n"))
	}
	for _, want := range []string{"lists.x.org", "[ANNOUNCE] xorg-server 26.1.0", "YouTube · ▶ 12:34", "GitHub", "Ask HN: What are you reading"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if !strings.Contains(s, "…") {
		t.Error("the long description isn't cut")
	}
	pics := webPics(m)
	if len(pics) != 3 {
		t.Fatalf("%d pictures: %+v", len(pics), pics)
	}
	if small := pics[1]; small.cols > thumbCols || small.rows > thumbRows || small.col < 20 {
		t.Errorf("the GitHub picture should be small on the right: %+v", small)
	}
	if large := pics[0]; large.cols < 20 {
		t.Errorf("the article picture should be large: %+v", large)
	}
	emptyUnder(t, m)
	var keys []string
	for _, p := range m.placements() {
		keys = append(keys, p.key)
	}
	if n := strings.Count(strings.Join(keys, " "), "web:"); n != 3 {
		t.Errorf("%d pictures placed: %v", n, keys)
	}
	checkSize(t, m)

	// Ours go on the right; their pictures go with them.
	for i := range m.conv.msgs {
		m.conv.msgs[i].Out = true
	}
	m.conv.layout()
	emptyUnder(t, m)

	m.conv.previews = PreviewsText
	m.conv.layout()
	if len(webPics(m)) != 0 || !strings.Contains(screen(m), "[ANNOUNCE]") {
		t.Error("text only")
	}
	m.conv.previews = PreviewsOff
	m.conv.layout()
	if strings.Contains(screen(m), "[ANNOUNCE]") {
		t.Error("off")
	}
}

func TestLinkPreviewsFit(t *testing.T) {
	m := setup(t)
	open(m, hackerNews)
	for _, size := range [][2]int{{200, 60}, {100, 30}, {64, 20}, {50, 16}, {30, 12}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.resize()
		checkSize(t, m)
		emptyUnder(t, m)
	}
}

func TestOpenPreview(t *testing.T) {
	m := setup(t)
	open(m, hackerNews)
	msg := m.conv.msgs[0]
	if l := linksIn(msg); len(l) == 0 || l[len(l)-1] != msg.Web.URL {
		t.Error("links:", l)
	}
	var hit *spot
	for i, s := range m.conv.spots {
		if s.kind == onWeb && s.id == msg.ID {
			hit = &m.conv.spots[i]
			break
		}
	}
	if hit == nil || hit.w < 10 {
		t.Fatal("the preview can't be clicked:", hit)
	}
	// The card can claim to be any site, so the address is shown first.
	m.conv.msgs[0].Web.Site = "GitHub"
	m.act(*hit)
	if m.menu == nil || m.menu.items[0].label != "open" {
		t.Fatal("clicking doesn't ask first")
	}
	if s := strings.Join(strings.Fields(screen(m)), ""); !strings.Contains(s, strings.TrimSuffix(msg.Web.URL, "/")) {
		t.Errorf("the real address isn't shown:\n%s", screen(m))
	}
}

func TestChoosePreviews(t *testing.T) {
	m := setup(t)
	var saved Settings
	m.opts.Save = func(s Settings) error { saved = s; return nil }
	open(m, hackerNews)
	m.choosePreviews()
	for _, it := range m.menu.items {
		if it.label == "text only" {
			it.run()
		}
	}
	if saved.Previews != PreviewsText || m.conv.previews != PreviewsText || len(webPics(m)) != 0 {
		t.Error(saved.Previews, m.conv.previews)
	}
	open(m, meron)
	if m.conv.previews != PreviewsText {
		t.Error("forgotten in another chat")
	}
}
