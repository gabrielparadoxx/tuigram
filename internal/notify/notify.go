// Package notify shows notifications on the desktop which can be clicked and
// answered.
package notify

import (
	"context"
	"errors"
	"fmt"
	"html"
	"image"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/godbus/dbus/v5"
	"golang.org/x/image/draw"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
)

// How much notifications say.
const (
	Full    = "full" // also if empty
	Private = "names"
	Off     = "off"
)

const (
	busName = "org.freedesktop.Notifications"
	busPath = dbus.ObjectPath("/org/freedesktop/Notifications")

	callTimeout = 5 * time.Second
	// settled is how long a notification has to stay the same before an answer
	// surely is about the message in it.
	settled = time.Minute
)

// Kind is what a person did with a notification.
type Kind int

const (
	Open Kind = iota
	Reply
	Read
)

// Response is what a person did with the notification of a message.
type Response struct {
	Kind  Kind
	Chat  int64
	Msg   int
	Topic int
	Text  string // of a reply
	Quote bool   // the reply should say which message it's about
}

// Target is where a reply goes.
func (r Response) Target() chat.Target {
	to := chat.Target{Chat: r.Chat, Topic: r.Topic}
	if r.Quote {
		to.ReplyTo = r.Msg
	}
	return to
}

// Note is a notification about a message.
type Note struct {
	Chat     int64
	Msg      int
	Topic    int
	Group    bool
	CanReply bool
	// Secret ones say nothing about who or what, and only open the chat.
	Secret bool
	Title  string
	Body   string
	Photo  image.Image // may be nil
}

// For describes a message. It returns false if nobody has to know about it.
func For(c *chat.Chat, msg chat.Message, how string, since time.Time) (Note, bool) {
	asked := c != nil && c.Secret != nil && c.Secret.State == chat.SecretAsked
	if c == nil || c.Muted || c.Outside || msg.Out || msg.Service && !asked || how == Off || msg.Date.Before(since) {
		return Note{}, false
	}
	if c.Secret != nil {
		n := Note{Chat: c.ID, Msg: msg.ID, Secret: true, Title: "tuigram", Body: lang.T("New secret message")}
		if asked {
			n.Body = lang.T("Someone wants to start a secret chat")
		}
		return n, true
	}
	n := Note{Chat: c.ID, Msg: msg.ID, Topic: msg.Topic, Group: c.Kind == chat.Group, CanReply: c.CanSend, Title: c.Name, Body: msg.Summary()}
	if n.Group && msg.Sender != "" {
		n.Body = msg.Sender + ": " + n.Body
	}
	if how == Private {
		n.Body = lang.T("New message")
	}
	n.Body = ansi.Truncate(n.Body, 300, "…")
	return n, true
}

// Calling describes a call, as the title and text of a notification.
func Calling(c chat.Call, how string) (title, body string) {
	body = lang.T("Answer on your phone")
	if c.From.Phone != "" && how != Private {
		body = c.From.Phone + " · " + body
	}
	return lang.F("%s is calling", c.From.Name), body
}

type entry struct {
	Note
	replaced time.Time // when it took the place of an older one
}

// Desktop talks to the notification service.
type Desktop struct {
	conn      *dbus.Conn
	responses chan Response

	sending sync.Mutex // one after the other, so that they can be replaced
	mu      sync.Mutex
	shown   map[uint32]entry
	byChat  map[int64]uint32
	read    map[int64]int // newest message which was read, by chat
}

// Connect returns an error if there is no desktop to talk to.
func Connect(ctx context.Context) (*Desktop, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	d := &Desktop{conn: conn, responses: make(chan Response, 16), shown: map[uint32]entry{}, byChat: map[int64]uint32{}, read: map[int64]int{}}
	signals := make(chan *dbus.Signal, 64)
	conn.Signal(signals)
	err = errors.Join(
		conn.AddMatchSignal(dbus.WithMatchSender(busName), dbus.WithMatchObjectPath(busPath), dbus.WithMatchInterface(busName)),
		conn.AddMatchSignal(dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchInterface("org.freedesktop.DBus"),
			dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, busName)))
	if err != nil {
		conn.Close()
		return nil, err
	}
	go d.listen(ctx, signals)
	return d, nil
}

// Done is closed once the desktop is gone.
func (d *Desktop) Done() <-chan struct{} { return d.conn.Context().Done() }

// Responses is what people do with the notifications.
func (d *Desktop) Responses() <-chan Response { return d.responses }

// Close takes away all notifications, since nothing would happen on a click.
func (d *Desktop) Close() {
	d.mu.Lock()
	var ids []uint32
	for id := range d.shown {
		ids = append(ids, id)
	}
	d.mu.Unlock()
	for _, id := range ids {
		d.close(id)
	}
	d.conn.Close()
}

func (d *Desktop) call(method string, args ...any) *dbus.Call {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return d.conn.Object(busName, busPath).CallWithContext(ctx, busName+"."+method, 0, args...)
}

func (d *Desktop) close(id uint32) { d.call("CloseNotification", id) }

// Clear takes away the notification of a chat up to a message, 0 for whatever
// is shown.
func (d *Desktop) Clear(chatID int64, upTo int) {
	d.sending.Lock()
	defer d.sending.Unlock()
	d.mu.Lock()
	id := d.byChat[chatID]
	e := d.shown[id]
	if upTo == 0 {
		upTo = e.Msg
	}
	d.read[chatID] = max(d.read[chatID], upTo)
	d.mu.Unlock()
	if id != 0 && e.Msg <= upTo {
		d.close(id)
	}
}

// Show shows a notification in place of the one before from the same chat.
func (d *Desktop) Show(n Note) error {
	d.sending.Lock()
	defer d.sending.Unlock()
	d.mu.Lock()
	old := d.byChat[n.Chat]
	before := d.shown[old]
	late := n.Msg <= d.read[n.Chat] || old != 0 && n.Msg <= before.Msg
	d.mu.Unlock()
	if late {
		return nil
	}
	id, err := d.send(old, n)
	if err != nil {
		return err
	}
	e := entry{Note: n}
	e.Photo = nil
	if old != 0 {
		e.replaced = time.Now()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if old != id {
		delete(d.shown, old)
	}
	d.shown[id], d.byChat[n.Chat] = e, id
	return nil
}

// Tell shows a notification which isn't about a message.
func (d *Desktop) Tell(title, body string) error {
	_, err := d.send(0, Note{Title: title, Body: body})
	return err
}

func (d *Desktop) send(old uint32, n Note) (id uint32, err error) {
	// Asked every time, since another service may have taken over.
	var can []string
	if err := d.call("GetCapabilities").Store(&can); err != nil {
		return 0, err
	}
	hints := map[string]dbus.Variant{"category": dbus.MakeVariant("im.received")}
	actions := []string{}
	if n.Chat != 0 && slices.Contains(can, "actions") {
		actions = append(actions, "default", lang.T("Open"))
		if n.CanReply && slices.Contains(can, "inline-reply") {
			actions = append(actions, "inline-reply", lang.T("Reply"))
			hints["x-kde-reply-placeholder-text"] = dbus.MakeVariant(lang.F("Reply to %s…", n.Title))
		}
		if !n.Secret {
			actions = append(actions, "read", lang.T("Mark as read"))
		}
	}
	if n.Photo != nil {
		hints["image-data"] = dbus.MakeVariant(pixels(n.Photo))
	}
	body := n.Body
	if slices.Contains(can, "body-markup") {
		body = html.EscapeString(body) // messages don't bring along markup
	}
	err = d.call("Notify", "tuigram", old, "", n.Title, body, actions, hints, int32(-1)).Store(&id)
	return id, err
}

// picture is an image the way the specification wants it.
type picture struct {
	Width, Height, Stride int32
	Alpha                 bool
	Bits, Channels        int32
	Data                  []byte
}

func pixels(img image.Image) picture {
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return picture{int32(b.Dx()), int32(b.Dy()), int32(out.Stride), true, 8, 4, out.Pix}
}

func (d *Desktop) listen(ctx context.Context, signals <-chan *dbus.Signal) {
	for s := range signals {
		r, ok := d.signal(s)
		if !ok {
			continue
		}
		select {
		case d.responses <- r:
		case <-ctx.Done():
			return
		}
	}
}

func (d *Desktop) signal(s *dbus.Signal) (Response, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if s.Name == "org.freedesktop.DBus.NameOwnerChanged" {
		// A new service doesn't know the notifications of the old one.
		clear(d.shown)
		clear(d.byChat)
		return Response{}, false
	}
	if len(s.Body) < 2 {
		return Response{}, false
	}
	id, _ := s.Body[0].(uint32)
	e, ok := d.shown[id]
	if !ok {
		return Response{}, false // of another app
	}
	r := Response{Chat: e.Chat, Msg: e.Msg, Topic: e.Topic}
	text, _ := s.Body[1].(string)
	switch strings.TrimPrefix(s.Name, busName+".") {
	case "NotificationClosed":
		delete(d.shown, id)
		if d.byChat[e.Chat] == id {
			delete(d.byChat, e.Chat)
		}
	case "NotificationReplied":
		r.Kind, r.Text = Reply, strings.TrimSpace(chat.CleanText(text))
		r.Quote = e.Group && (e.replaced.IsZero() || time.Since(e.replaced) > settled)
		return r, r.Text != ""
	case "ActionInvoked":
		switch text {
		case "default":
			r.Kind = Open
			return r, true
		case "read":
			r.Kind = Read
			return r, true
		}
	}
	return Response{}, false
}

// String writes a message the way -open reads it.
func (r Response) String() string { return fmt.Sprintf("%d:%d", r.Chat, r.Msg) }

// Parse reads what String wrote.
func Parse(s string) (r Response, err error) {
	if _, err := fmt.Sscanf(s, "%d:%d", &r.Chat, &r.Msg); err != nil || r.String() != s || r.Chat == 0 {
		return Response{}, errors.New("that isn't a chat and a message")
	}
	return r, nil
}
