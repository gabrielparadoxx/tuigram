package background

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"tuigram/internal/chat"
	"tuigram/internal/demo"
	"tuigram/internal/notify"
)

// account is the demo with the events under our control.
type account struct {
	*demo.Backend
	events chan chat.Event
	mu     sync.Mutex
	sent   []chat.Target
	read   []int
	broken bool
}

func (a *account) Events() <-chan chat.Event { return a.events }

func (a *account) Send(ctx context.Context, to chat.Target, text string, ents []chat.Entity) (chat.Message, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.broken {
		return chat.Message{}, errors.New("no network")
	}
	a.sent = append(a.sent, to)
	return chat.Message{Text: text}, nil
}

func (a *account) MarkRead(_ context.Context, _ int64, _, id int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.read = append(a.read, id)
	return nil
}

type desktop struct {
	notes     chan notify.Note
	told      chan string
	cleared   chan int64
	responses chan notify.Response
	done      chan struct{}
}

func (d *desktop) Show(n notify.Note) error          { d.notes <- n; return nil }
func (d *desktop) Tell(_, s string) error            { d.told <- s; return nil }
func (d *desktop) Clear(id int64, _ int)             { d.cleared <- id }
func (d *desktop) Responses() <-chan notify.Response { return d.responses }
func (d *desktop) Done() <-chan struct{}             { return d.done }

func get[T any](t *testing.T, ch <-chan T) (v T) {
	t.Helper()
	select {
	case v = <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("nothing happened")
	}
	return v
}

func TestRun(t *testing.T) {
	a := &account{Backend: demo.New(), events: make(chan chat.Event)}
	d := &desktop{make(chan notify.Note, 9), make(chan string, 9), make(chan int64, 9), make(chan notify.Response), make(chan struct{})}
	opened := make(chan notify.Response, 1)
	ended := make(chan error, 1)
	var mu sync.Mutex
	unread := -1
	count := func() int { mu.Lock(); defer mu.Unlock(); return unread }
	go func() {
		ended <- Run(t.Context(), a, d, "", func(r notify.Response) error { opened <- r; return nil }, func(n int) { mu.Lock(); unread = n; mu.Unlock() })
	}()
	msg := func(id int64, text string) chat.NewMessage {
		return chat.NewMessage{Message: chat.Message{ID: 9000, ChatID: id, Sender: "Meron", Text: text, Date: time.Now()}}
	}
	a.events <- msg(10, "hi")
	if n := get(t, d.notes); n.Body != "hi" || n.Title != "Meron" || n.Photo == nil {
		t.Errorf("%+v", n)
	}
	a.events <- chat.MuteChanged{ChatID: 10, Muted: true}
	a.events <- msg(10, "quiet")
	a.events <- msg(401, "a stranger") // not in the list
	if n := get(t, d.notes); n.Body != "a stranger" {
		t.Errorf("%+v", n)
	}
	a.events <- msg(chat.SecretID(5), "the plan")
	if n := get(t, d.notes); !n.Secret || n.Photo != nil || n.CanReply || strings.Contains(n.Title+n.Body, "Saron") || strings.Contains(n.Title+n.Body, "plan") {
		t.Errorf("says too much: %+v", n)
	}
	a.events <- chat.ReadInbox{ChatID: chat.SecretID(5)}
	get(t, d.cleared)
	if count() != 2 {
		t.Error("two chats have news, not", count())
	}
	a.events <- chat.Call{ID: 1, From: chat.Profile{Name: "Meron", Phone: "+251900000000"}}
	if s := get(t, d.told); !strings.Contains(s, "+251900000000") {
		t.Error(s)
	}
	a.events <- chat.ReadInbox{ChatID: 10}
	if get(t, d.cleared) != 10 {
		t.Error("cleared another chat")
	}
	if count() != 1 {
		t.Error("still counted:", count())
	}

	d.responses <- notify.Response{Kind: notify.Open, Chat: 10, Msg: 5}
	if get(t, opened).Msg != 5 {
		t.Error("opened something else")
	}
	d.responses <- notify.Response{Kind: notify.Reply, Chat: 10, Msg: 6, Text: "yes"}
	for range 100 {
		a.mu.Lock()
		ok := len(a.sent) == 1 && len(a.read) == 1 && a.read[0] == 6
		a.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.mu.Lock()
	if len(a.sent) != 1 || len(a.read) != 1 {
		t.Error("not sent", a.sent, a.read)
	}
	a.broken = true
	a.mu.Unlock()
	d.responses <- notify.Response{Kind: notify.Reply, Chat: 10, Msg: 6, Text: "precious words"}
	if s := get(t, d.told); !strings.Contains(s, "precious words") {
		t.Errorf("the reply is lost: %q", s)
	}
	close(d.done)
	if err := get(t, ended); !errors.Is(err, ErrNoDesktop) {
		t.Error(err)
	}
}
