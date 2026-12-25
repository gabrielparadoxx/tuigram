package ui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// gifBot is the bot of Telegram which finds GIFs, as in its own apps.
const gifBot = "gif"

// findGIFs searches all GIFs for what was typed, or shows the saved ones
// again once it's empty.
func (m *Model) findGIFs(query string) tea.Cmd {
	p := &picker{tab: gifTab, query: query, loading: true}
	m.pick = p
	if strings.TrimSpace(query) == "" {
		p.query = ""
		return m.loadFiles()
	}
	return tea.Tick(searchDelay, func(time.Time) tea.Msg { return searchTickMsg{p} })
}

// askGIFs asks for a page of GIFs, from where the last one ended.
func (m *Model) askGIFs(p *picker, offset string) tea.Cmd {
	if m.conv.chat == nil {
		return nil
	}
	p.loading, p.waiting = true, 1
	chatID, query := m.conv.chat.ID, p.query
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		res, err := m.backend.AskInline(ctx, chatID, gifBot, query, offset)
		if err == nil && !res.Bot {
			err = errSearchGIFs
		}
		var files []chat.File
		for _, r := range res.Results {
			// Only those which are files on Telegram can be sent and saved.
			if r.File != nil && r.File.Kind != chat.Photo {
				files = append(files, *r.File)
			}
		}
		return foundMsg{view: p, files: files, next: res.Next, err: err}
	}
}

type searchError string

func (e searchError) Error() string { return string(e) }

const errSearchGIFs = searchError("GIFs can't be searched right now")

// morePicks loads the next page of found GIFs when the cursor gets near the
// end.
func (m *Model) morePicks() tea.Cmd {
	p := m.pick
	if p == nil || p.tab != gifTab || p.query == "" || p.next == "" || p.loading {
		return nil
	}
	_, _, cols, rows := m.grid()
	if p.cursor/cols < (p.count()-1)/cols-rows {
		return nil
	}
	next := p.next
	p.next = ""
	return m.askGIFs(p, next)
}

// addPick keeps what is picked: a GIF among the saved ones, a sticker's
// pack among ours.
func (m *Model) addPick() tea.Cmd {
	p := m.pick
	if p == nil || p.tab == emojiTab || p.cursor >= len(p.files) {
		return nil
	}
	f := p.files[p.cursor]
	if p.tab == gifTab {
		if p.query == "" {
			return m.say(tr("That one is saved already; ctrl+t can remove it"), false)
		}
		return m.do(tr("Couldn't save the GIF"), tr("Saved to your GIFs"), func(ctx context.Context) error { return m.backend.KeepGIF(ctx, f, true) }, nil)
	}
	var set chat.StickerSet
	return m.do(tr("Couldn't add the pack"), "", func(ctx context.Context) (err error) {
		set, err = m.backend.SetOf(ctx, f)
		return err
	}, func() tea.Cmd {
		if set.Installed {
			return m.say(trf("%s is one of your packs already", set.Title), false)
		}
		return m.install(set)
	})
}
