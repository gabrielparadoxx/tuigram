// Package background shows notifications while no window is open.
package background

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"time"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
	"tuigram/internal/notify"
	"tuigram/internal/photo"
)

// ErrNoDesktop says that there is nobody to notify any more.
var ErrNoDesktop = errors.New("the desktop session has ended")

const (
	requestTimeout = 30 * time.Second
	photoSize      = 96
	firstChats     = 100
)

// Desktop is what notify.Desktop does.
type Desktop interface {
	Show(notify.Note) error
	Tell(title, body string) error
	Clear(chatID int64, upTo int)
	Responses() <-chan notify.Response
	Done() <-chan struct{}
}

// Photo loads the round photo of a chat, or draws one.
func Photo(ctx context.Context, b chat.Backend, c chat.Chat) image.Image {
	if c.PhotoID != 0 {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if raw, err := b.Avatar(ctx, c.ID, c.PhotoID, false); err == nil {
			if img, err := photo.Round(raw, photoSize); err == nil {
				return img
			}
		}
	}
	return photo.Nobody(c.ID, photoSize)
}

// Run notifies about new messages until ctx ends. open shows a message in a
// new window, and unread hears how many chats have something new.
func Run(ctx context.Context, b chat.Backend, d Desktop, how string, open func(notify.Response) error, unread func(int)) error {
	fresh := map[int64]bool{}
	news := func(id int64, on bool) {
		if on {
			fresh[id] = true
		} else {
			delete(fresh, id)
		}
		unread(len(fresh))
	}
	unread(0)
	started := time.Now().Add(-time.Minute) // clocks differ a bit
	chats := map[int64]*chat.Chat{}
	limited := func(f func(context.Context) error) error {
		ctx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()
		return f(ctx)
	}
	load := func() error {
		return limited(func(ctx context.Context) error {
			for _, archived := range []bool{false, true} {
				list, err := b.Chats(ctx, archived, firstChats)
				if err != nil {
					return err
				}
				for _, c := range list {
					chats[c.ID] = &c
				}
			}
			return nil
		})
	}
	if err := load(); err != nil {
		return err
	}
	find := func(id int64) *chat.Chat {
		if c := chats[id]; c != nil {
			return c
		}
		limited(func(ctx context.Context) error {
			c, err := b.Chat(ctx, id)
			if err == nil {
				chats[id] = &c
			}
			return err
		})
		return chats[id]
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-d.Done():
			return ErrNoDesktop
		case e := <-b.Events():
			switch e := e.(type) {
			case chat.NewMessage:
				if e.Message.Out { // answered on another device
					news(e.Message.ChatID, false)
					go d.Clear(e.Message.ChatID, e.Message.ID)
					continue
				}
				c := find(e.Message.ChatID)
				if n, ok := notify.For(c, e.Message, how, started); ok {
					news(c.ID, true)
					who := *c
					go func() {
						if who.Secret == nil {
							n.Photo = Photo(ctx, b, who)
						}
						d.Show(n)
					}()
				}
			case chat.Call:
				if how != notify.Off {
					go d.Tell(notify.Calling(e, how))
				}
			case chat.ReadInbox:
				if e.Unread == 0 {
					news(e.ChatID, false)
					go d.Clear(e.ChatID, 0)
				}
			case chat.MuteChanged:
				if c := chats[e.ChatID]; c != nil {
					c.Muted = e.Muted
				}
			case chat.Notice:
				fmt.Fprintln(os.Stderr, e.Text)
			case chat.ChatsChanged:
				clear(chats) // looked up again when they are needed
			}
		case r := <-d.Responses():
			if r.Kind != notify.Open {
				news(r.Chat, false)
			}
			name := lang.T("the chat")
			if c := find(r.Chat); c != nil {
				name = c.Name
			}
			go func() {
				var err error
				problem := ""
				switch r.Kind {
				case notify.Open:
					problem, err = lang.F("Couldn't open %s", name), open(r)
				case notify.Read:
					problem = lang.F("Couldn't mark %s as read", name)
					err = limited(func(ctx context.Context) error { return b.MarkRead(ctx, r.Chat, r.Topic, r.Msg) })
				case notify.Reply:
					// The text is in there, so that it isn't lost.
					problem = lang.F("Your reply to %s may not have arrived: “%s”", name, r.Text)
					text, ents := chat.ParseMarkdown(r.Text)
					err = limited(func(ctx context.Context) error {
						_, err := b.Send(ctx, r.Target(), text, ents)
						return err
					})
					if err == nil {
						limited(func(ctx context.Context) error { return b.MarkRead(ctx, r.Chat, r.Topic, r.Msg) })
					}
				}
				if err != nil && ctx.Err() == nil {
					d.Tell("tuigram", problem+" ("+err.Error()+")")
				}
			}()
		}
	}
}
