package telegram

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

// maxWaiting bounds the messages whose preview is still being made. Telegram
// tells us when one is ready, but not if it gives up.
const maxWaiting = 200

// msgAt is where a message is.
type msgAt struct {
	chatID int64
	msgID  int
}

// webPage reads the preview of a link. One which isn't ready yet is noted, so
// the message can be fetched again once it is.
func (c *Client) webPage(m *tg.Message, chatID int64) *chat.WebPage {
	media, ok := m.Media.(*tg.MessageMediaWebPage)
	if !ok {
		return nil
	}
	switch p := media.Webpage.(type) {
	case *tg.WebPagePending:
		c.wait(p.ID, msgAt{chatID, m.ID})
	case *tg.WebPage:
		return webPage(p, media, m.InvertMedia, chatID, m.ID)
	}
	return nil
}

func webPage(p *tg.WebPage, media *tg.MessageMediaWebPage, above bool, chatID int64, msgID int) *chat.WebPage {
	w := &chat.WebPage{
		ID: p.ID, URL: p.URL, Above: above,
		Site:  chat.CleanLine(p.SiteName),
		Title: chat.CleanLine(p.Title),
		Text:  strings.TrimSpace(chat.Clean(p.Description)),
	}
	if w.Site == "" {
		w.Site = siteOf(p.URL)
	}
	if p.Type == "video" || p.EmbedType == "iframe" && p.Duration > 0 {
		w.Duration = p.Duration
	}
	if photo, ok := p.Photo.(*tg.Photo); ok {
		ref := fileRef{chatID: chatID, msgID: msgID, photo: photo}
		if s, ok := pick(photo.Sizes, previewSide); ok && s.w > 0 && s.h > 0 {
			w.Photo = &chat.File{Kind: chat.Photo, Key: fmt.Sprint("p", photo.ID), Ref: ref,
				W: s.w, H: s.h, HasPreview: true, Name: fmt.Sprintf("photo_%d.jpg", photo.ID)}
		}
	}
	switch {
	case media.ForceLargeMedia:
		w.Large = true
	case media.ForceSmallMedia:
		w.Large = false
	default:
		w.Large = p.HasLargeMedia
	}
	if w.Title == "" && w.Text == "" && w.Photo == nil {
		return nil // nothing to show but the link, which is in the text
	}
	return w
}

// siteOf is the host of a web address, without "www.".
func siteOf(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return chat.CleanLine(strings.TrimPrefix(u.Hostname(), "www."))
}

func (c *Client) wait(id int64, at msgAt) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.waiting) >= maxWaiting {
		clear(c.waiting)
	}
	for _, p := range c.waiting[id] {
		if p == at {
			return
		}
	}
	c.waiting[id] = append(c.waiting[id], at)
}

// webPageReady fetches the messages again which waited for a preview.
func (c *Client) webPageReady(raw tg.WebPageClass) {
	p, ok := raw.(*tg.WebPage)
	if !ok {
		return
	}
	c.mu.Lock()
	places := c.waiting[p.ID]
	delete(c.waiting, p.ID)
	c.mu.Unlock()
	if len(places) == 0 {
		return
	}
	// Not in the handler of updates, which waits for us.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		go func() {
			select {
			case <-c.done:
				cancel()
			case <-ctx.Done():
			}
		}()
		for _, at := range places {
			raw, err := c.getMessage(ctx, at.chatID, at.msgID)
			if err != nil {
				continue
			}
			if m, ok := c.message(raw); ok {
				c.emit(ctx, chat.EditedMessage{Message: m})
			}
		}
	}()
}
