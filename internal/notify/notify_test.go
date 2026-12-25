package notify

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"tuigram/internal/chat"
	"tuigram/internal/photo"
)

type shownNote struct {
	ID, Replaces uint32
	Title, Body  string
	Actions      []string
	Hints        map[string]dbus.Variant
}

// service is a notification service on a bus of its own.
type service struct {
	conn   *dbus.Conn
	mu     sync.Mutex
	next   uint32
	notes  []shownNote
	closed []uint32
}

func (s *service) GetCapabilities() ([]string, *dbus.Error) {
	return []string{"body", "body-markup", "actions", "inline-reply"}, nil
}

func (s *service) Notify(_ string, replaces uint32, _, title, body string, actions []string, hints map[string]dbus.Variant, _ int32) (uint32, *dbus.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := replaces
	if id == 0 {
		s.next++
		id = s.next
	}
	s.notes = append(s.notes, shownNote{id, replaces, title, body, actions, hints})
	return id, nil
}

func (s *service) CloseNotification(id uint32) *dbus.Error {
	s.mu.Lock()
	s.closed = append(s.closed, id)
	s.mu.Unlock()
	s.conn.Emit(busPath, busName+".NotificationClosed", id, uint32(3))
	return nil
}

func (s *service) seen() []shownNote {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.notes
}

func (s *service) gone() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.closed)
}

func serve(t *testing.T) *service {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("needs dbus-daemon")
	}
	cmd := exec.Command(daemon, "--session", "--nofork", "--print-address", "--address=unix:path="+filepath.Join(t.TempDir(), "bus"))
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	s := &service{conn: conn}
	if err := conn.Export(s, busPath, busName); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.RequestName(busName, 0); err != nil {
		t.Fatal(err)
	}
	return s
}

func next(t *testing.T, d *Desktop) Response {
	t.Helper()
	select {
	case r := <-d.Responses():
		return r
	case <-time.After(3 * time.Second):
		t.Fatal("no response")
	}
	return Response{}
}

func TestDesktop(t *testing.T) {
	s := serve(t)
	d, err := Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	n := Note{Chat: -5, Msg: 10, Topic: 3, Group: true, CanReply: true, Title: "Nerds", Body: "Dawit: <b>hi</b>", Photo: photo.Nobody(5, 32)}
	if err := d.Show(n); err != nil {
		t.Fatal(err)
	}
	got := s.seen()[0]
	if got.Body != "Dawit: &lt;b&gt;hi&lt;/b&gt;" || strings.Join(got.Actions, "|") != "default|Open|inline-reply|Reply|read|Mark as read" {
		t.Errorf("%+v", got)
	}
	if _, ok := got.Hints["image-data"]; !ok {
		t.Error("no photo")
	}
	if sig := dbus.MakeVariant(pixels(n.Photo)).Signature().String(); sig != "(iiibiiay)" {
		t.Errorf("the photo is sent as %q", sig)
	}

	// Clicks and replies, also some which aren't ours.
	s.conn.Emit(busPath, busName+".ActionInvoked", uint32(99), "default")
	s.conn.Emit(busPath, busName+".ActionInvoked", got.ID, "default")
	if r := next(t, d); r.Kind != Open || r.Chat != -5 || r.Msg != 10 || r.Topic != 3 {
		t.Errorf("%+v", r)
	}
	s.conn.Emit(busPath, busName+".NotificationReplied", got.ID, " hello\x1b[31m ")
	if r := next(t, d); r.Kind != Reply || r.Text != "hello" || r.Target() != (chat.Target{Chat: -5, Topic: 3, ReplyTo: 10}) {
		t.Errorf("%+v", r)
	}

	// The next message takes its place. Who was just writing an answer to the
	// first one doesn't answer the second.
	n.Msg, n.Body = 11, "again"
	d.Show(n)
	if s.seen()[1].Replaces != got.ID {
		t.Error("a second notification for the same chat")
	}
	s.conn.Emit(busPath, busName+".NotificationReplied", got.ID, "yes")
	if r := next(t, d); r.Quote || r.Msg != 11 {
		t.Errorf("%+v", r)
	}
	n.Msg = 9 // its photo took longer to load
	d.Show(n)
	if len(s.seen()) != 2 {
		t.Error("an older message took the place of a newer one")
	}

	d.Clear(-5, 0)
	if s.gone() != 1 {
		t.Error("read, but still there")
	}
	n.Msg = 11
	d.Show(n)
	if len(s.seen()) != 2 {
		t.Error("shown after it was read")
	}
	n.Msg = 12
	time.Sleep(50 * time.Millisecond) // the signal about closing
	d.Show(n)
	if len(s.seen()) != 3 || s.seen()[2].Replaces != 0 {
		t.Errorf("%+v", s.seen())
	}
	d.Close()
	if s.gone() != 2 {
		t.Error("left behind after closing")
	}
	select {
	case <-d.Done():
	case <-time.After(time.Second):
		t.Error("not done")
	}
}

func TestFor(t *testing.T) {
	now := time.Now()
	c := &chat.Chat{ID: 1, Name: "Meron", CanSend: true}
	for name, x := range map[string]struct {
		c    chat.Chat
		m    chat.Message
		how  string
		want bool
	}{
		"normal":  {*c, chat.Message{Date: now}, "", true},
		"own":     {*c, chat.Message{Date: now, Out: true}, "", false},
		"old":     {*c, chat.Message{Date: now.Add(-time.Hour)}, "", false},
		"muted":   {chat.Chat{Muted: true}, chat.Message{Date: now}, "", false},
		"outside": {chat.Chat{Outside: true}, chat.Message{Date: now}, "", false},
		"off":     {*c, chat.Message{Date: now}, Off, false},
	} {
		if _, ok := For(&x.c, x.m, x.how, now.Add(-time.Minute)); ok != x.want {
			t.Error(name)
		}
	}
	if _, ok := For(nil, chat.Message{Date: now}, "", now); ok {
		t.Error("unknown chat")
	}
}

func TestWindowOf(t *testing.T) {
	clients := []byte(`[{"address":"0xaa","pid":50},{"address":"0xbb","pid":60},{"address":"0x\" })","pid":70}]`)
	parents := map[int]int{100: 90, 90: 60, 60: 1, 200: 1, 300: 70, 70: 1}
	up := func(pid int) int { return parents[pid] }
	for pid, want := range map[int]string{100: "0xbb", 200: "", 300: ""} {
		if got := windowOf(clients, []int{pid}, up); got != want {
			t.Errorf("%d: %q", pid, got)
		}
	}
	if windowOf(clients, []int{200, 100}, up) != "0xbb" {
		t.Error("only looked at the first")
	}
	if parent(os.Getpid()) != os.Getppid() {
		t.Error("parent")
	}
}

func TestParse(t *testing.T) {
	r := Response{Chat: -1000000000007, Msg: 42}
	if got, err := Parse(r.String()); err != nil || got != r {
		t.Error(got, err)
	}
	for _, s := range []string{"", "5", "x:y", "5:6 --demo", "0:1"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("%q", s)
		}
	}
}

func TestTerminal(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	script := "#!/bin/sh\necho \"$@ [$HERDR_PANE_ID]\" > '" + out + ".new'\nmv '" + out + ".new' '" + out + "'\nsleep 1\n"
	if err := os.WriteFile(filepath.Join(dir, "myterm"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("TERMINAL", "myterm --title x")
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	if err := Terminal("tuigram", "-open", "5:6"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(out); string(got) != "--title x tuigram -open 5:6 []\n" {
		t.Errorf("%q", got)
	}
}

func TestSecretNotesSayNothing(t *testing.T) {
	now := time.Now()
	c := &chat.Chat{ID: chat.SecretID(1), Name: "Meron", CanSend: true, Secret: &chat.Secret{State: chat.SecretReady}}
	for _, how := range []string{"", Off} {
		n, ok := For(c, chat.Message{ID: 3, Sender: "Meron", Text: "the plan", Date: now}, how, now.Add(-time.Minute))
		if ok != (how != Off) || strings.Contains(n.Title+n.Body, "Meron") || strings.Contains(n.Title+n.Body, "plan") || n.CanReply {
			t.Errorf("%q: %+v", how, n)
		}
	}
	note := chat.Message{ID: 1, Service: true, Text: "Meron wants to start a secret chat", Date: now}
	if _, ok := For(c, note, "", now.Add(-time.Minute)); ok {
		t.Error("a note in a running chat isn't news")
	}
	c.Secret.State = chat.SecretAsked
	if n, ok := For(c, note, "", now.Add(-time.Minute)); !ok || strings.Contains(n.Body, "Meron") {
		t.Errorf("%v %+v", ok, n)
	}
}
