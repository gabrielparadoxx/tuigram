package telegram

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
	"tuigram/internal/secret"
)

const dhPrime = "C71CAEB9C6B1C9048E6C522F70F13F73980D40238E3E21C14934D037563D930F48198A0AA7C14058229493D22530F4DBFA336F6E0AC925139543AED44CCE7C3720FD51F69458705AC68CD4FE6B6B13ABDC9746512969328454F18FAF8C595F642477FE96BB2A941D5BCD1D4AC8CC49880708FA9B378E3C4F3A9060BEE67CF9A4A4A695811051907E162753B56B0F6B410DBA74D8A84B2A14B3144E0EF1284754FD17ED950D5965B4B9DD46582DB1178D169C6BC465B0D6FF9CA3928FEF5B9AE4E418FC15E83EBEA0F87FA9FF5EED70050DED2849F47BF959D956850CE929851F0D8115F635B105EE2E4E15D04B2454BF6F4FADF034B10403119CD8E3B92FCC5B"

type testKeys struct {
	mu  sync.Mutex
	key []byte
	err error
}

func (k *testKeys) Key(_ context.Context, create, ask bool) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.err != nil {
		return nil, k.err
	}
	if k.key == nil {
		if !create {
			return nil, errors.New("no key")
		}
		k.key = bytes.Repeat([]byte{5}, 32)
	}
	return k.key, nil
}

// post is a server between two people, 1 and 2.
type post struct {
	t        *testing.T
	mu       sync.Mutex
	who      map[int64]*person
	parts    map[int64][]byte
	files    map[int64][]byte
	seen     [][]byte // all that went through it
	offline  bool
	refuse   string
	starter  int64
	discards int
}

type person struct {
	id     int64
	client *Client
	news   tg.UpdateDispatcher
	keys   *testKeys
	dir    string
	stop   func()
	queue  []tg.UpdateClass
	away   bool
	events []chat.Event
	mu     sync.Mutex
}

func (p *person) got() []chat.Event {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.events)
}

func (s *post) start(id int64) *person {
	p := s.who[id]
	if p == nil {
		p = &person{id: id, keys: &testKeys{}, dir: filepath.Join(s.t.TempDir(), "secret")}
		s.who[id] = p
	}
	c := client(func(req bin.Encoder) (bin.Encoder, error) { return s.answer(id, req) })
	c.selfID = id
	c.UseSecrets(p.dir, p.keys, false)
	c.secret.fetch = func(_ context.Context, f secret.File, to io.Writer) error {
		s.mu.Lock()
		data := s.files[f.ID]
		s.mu.Unlock()
		_, err := to.Write(data)
		return err
	}
	c.remember(tg.EntitiesFrom([]tg.UserClass{&tg.User{ID: 1, AccessHash: 1, FirstName: "Abel"}, &tg.User{ID: 2, AccessHash: 1, FirstName: "Hana"}}, nil))
	ctx, stop := context.WithCancel(s.t.Context())
	c.running = ctx
	d := tg.NewUpdateDispatcher()
	c.handleSecrets(d)
	p.client, p.news, p.away = c, d, false
	done := make(chan struct{})
	p.stop = func() { stop(); <-done; p.away = true }
	go func() {
		defer close(done)
		for {
			select {
			case e := <-c.events:
				p.mu.Lock()
				p.events = append(p.events, e)
				p.mu.Unlock()
			case <-ctx.Done():
				return
			}
		}
	}()
	c.secret.start(ctx)
	go c.secret.run(ctx)
	return p
}

// tell sends news to someone. The lock is held.
func (s *post) tell(id int64, u tg.UpdateClass) {
	p := s.who[id]
	p.queue = append(p.queue, u)
}

// deliver hands out what is waiting.
func (s *post) deliver() {
	for _, p := range s.who {
		if p.away {
			continue
		}
		s.mu.Lock()
		list := p.queue
		p.queue = nil
		s.mu.Unlock()
		for _, u := range list {
			p.news.Handle(s.t.Context(), &tg.Updates{Updates: []tg.UpdateClass{u}})
		}
	}
}

func (s *post) until(what string, ok func() bool) {
	s.t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if s.deliver(); ok() {
			return
		}
	}
	s.t.Fatal("waited in vain for: " + what)
}

func (s *post) answer(from int64, req bin.Encoder) (bin.Encoder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.offline {
		return nil, errors.New("no network")
	}
	other := 3 - from
	pass := func(m tg.EncryptedMessageClass) {
		var b bin.Buffer
		m.Encode(&b)
		s.seen = append(s.seen, b.Buf)
		s.tell(other, &tg.UpdateNewEncryptedMessage{Message: m, Qts: 1})
	}
	now := int(time.Now().Unix())
	if s.refuse != "" {
		switch req.(type) {
		case *tg.MessagesSendEncryptedRequest:
			err := tgerr.New(400, s.refuse)
			s.refuse = ""
			return nil, err
		}
	}
	switch r := req.(type) {
	case *tg.MessagesGetDhConfigRequest:
		p, _ := hex.DecodeString(dhPrime)
		return &tg.MessagesDhConfig{G: 3, P: p, Version: 1, Random: make([]byte, 256)}, nil
	case *tg.MessagesRequestEncryptionRequest:
		s.starter = from
		s.tell(other, &tg.UpdateEncryption{Chat: &tg.EncryptedChatRequested{ID: 77, AccessHash: 2, Date: now, AdminID: from, ParticipantID: other, GA: r.GA}})
		return &tg.EncryptedChatWaiting{ID: 77, AccessHash: 1, Date: now, AdminID: from, ParticipantID: other}, nil
	case *tg.MessagesAcceptEncryptionRequest:
		s.tell(other, &tg.UpdateEncryption{Chat: &tg.EncryptedChat{ID: 77, AccessHash: 1, Date: now, AdminID: other, ParticipantID: from, GAOrB: r.GB, KeyFingerprint: r.KeyFingerprint}})
		return &tg.EncryptedChat{ID: 77, AccessHash: 2, Date: now, AdminID: other, ParticipantID: from, GAOrB: []byte{1}, KeyFingerprint: r.KeyFingerprint}, nil
	case *tg.MessagesDiscardEncryptionRequest:
		s.discards++
		s.tell(other, &tg.UpdateEncryption{Chat: &tg.EncryptedChatDiscarded{ID: r.ChatID, HistoryDeleted: r.DeleteHistory}})
		return &tg.BoolTrue{}, nil
	case *tg.MessagesSendEncryptedRequest:
		pass(&tg.EncryptedMessage{RandomID: r.RandomID, ChatID: r.Peer.ChatID, Date: now, Bytes: r.Data, File: &tg.EncryptedFileEmpty{}})
		return &tg.MessagesSentEncryptedMessage{Date: now}, nil
	case *tg.MessagesSendEncryptedServiceRequest:
		pass(&tg.EncryptedMessageService{RandomID: r.RandomID, ChatID: r.Peer.ChatID, Date: now, Bytes: r.Data})
		return &tg.MessagesSentEncryptedMessage{Date: now}, nil
	case *tg.UploadSaveFilePartRequest:
		if s.parts[r.FileID] == nil {
			s.parts[r.FileID] = make([]byte, 0)
		}
		if need := r.FilePart*len(r.Bytes) + len(r.Bytes); len(s.parts[r.FileID]) < need {
			s.parts[r.FileID] = append(s.parts[r.FileID], make([]byte, need-len(s.parts[r.FileID]))...)
		}
		copy(s.parts[r.FileID][r.FilePart*len(r.Bytes):], r.Bytes)
		return &tg.BoolTrue{}, nil
	case *tg.MessagesSendEncryptedFileRequest:
		up, ok := r.File.(*tg.InputEncryptedFileUploaded)
		if !ok {
			return nil, tgerr.New(400, "FILE_EMTPY")
		}
		data := s.parts[up.ID]
		s.files[900] = data
		s.seen = append(s.seen, data)
		f := &tg.EncryptedFile{ID: 900, AccessHash: 9, Size: int64(len(data)), KeyFingerprint: up.KeyFingerprint}
		pass(&tg.EncryptedMessage{RandomID: r.RandomID, ChatID: r.Peer.ChatID, Date: now, Bytes: r.Data, File: f})
		return &tg.MessagesSentEncryptedFile{Date: now, File: f}, nil
	case *tg.MessagesReadEncryptedHistoryRequest:
		s.tell(other, &tg.UpdateEncryptedMessagesRead{ChatID: r.Peer.ChatID, MaxDate: r.MaxDate, Date: now})
		return &tg.BoolTrue{}, nil
	case *tg.MessagesSetEncryptedTypingRequest:
		s.tell(other, &tg.UpdateEncryptedChatTyping{ChatID: r.Peer.ChatID})
		return &tg.BoolTrue{}, nil
	}
	s.t.Errorf("unexpected request %T", req)
	return nil, tgerr.New(400, "UNEXPECTED")
}

var secretChat = chat.SecretID(77)

// talk starts a chat between 1 and 2.
func talk(t *testing.T) (s *post, a, b *person) {
	t.Helper()
	s = &post{t: t, who: map[int64]*person{}, parts: map[int64][]byte{}, files: map[int64][]byte{}}
	a, b = s.start(1), s.start(2)
	c, err := a.client.StartSecret(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != secretChat || c.Name != "Hana" || c.CanSend || c.Secret == nil || c.Secret.State != chat.SecretWaiting {
		t.Fatalf("%+v", c)
	}
	s.until("the question", func() bool { return stateOf(b) == chat.SecretAsked })
	if err := b.client.AcceptSecret(t.Context(), secretChat); err != nil {
		t.Fatal(err)
	}
	s.until("the start", func() bool { return stateOf(a) == chat.SecretReady && stateOf(b) == chat.SecretReady })
	return s, a, b
}

func stateOf(p *person) chat.SecretState {
	c, err := p.client.Chat(context.Background(), secretChat)
	if err != nil {
		return -1
	}
	return c.Secret.State
}

func messages(p *person) []chat.Message {
	list, _ := p.client.History(context.Background(), chat.HistoryQuery{Chat: secretChat, Limit: 100})
	return slices.DeleteFunc(list, func(m chat.Message) bool { return m.Service })
}

func has(p *person, text string) bool {
	return slices.ContainsFunc(messages(p), func(m chat.Message) bool { return m.Text == text })
}

func TestSecretChat(t *testing.T) {
	s, a, b := talk(t)
	ctx := t.Context()
	keyA, errA := a.client.SecretKey(ctx, secretChat)
	keyB, errB := b.client.SecretKey(ctx, secretChat)
	if errA != nil || errB != nil || len(keyA) != 36 || !bytes.Equal(keyA, keyB) {
		t.Error("the keys can't be compared", errA, errB)
	}
	text, ents := chat.ParseMarkdown("meet me **at noon**")
	m, err := a.client.Send(ctx, chat.Target{Chat: secretChat}, text, ents)
	if err != nil || m.Pending || !m.Out || m.Text != "meet me at noon" {
		t.Fatal(m, err)
	}
	s.until("a message", func() bool { return has(b, "meet me at noon") })
	got := messages(b)[0]
	if got.Sender != "Abel" || got.Out || len(got.Entities) != 1 || got.Entities[0].Style != chat.Bold {
		t.Errorf("%+v", got)
	}
	if _, err := b.client.Send(ctx, chat.Target{Chat: secretChat, ReplyTo: got.ID}, "ok \x1b[2Jfine", nil); err != nil {
		t.Fatal(err)
	}
	s.until("the answer", func() bool { return has(a, "ok fine") })
	if r := messages(a)[1]; r.ReplyTo != m.ID {
		t.Error("answers something else", r.ReplyTo)
	}

	// Reading and typing.
	b.client.SetTyping(ctx, chat.Target{Chat: secretChat})
	if err := b.client.MarkRead(ctx, secretChat, 0, got.ID); err != nil {
		t.Fatal(err)
	}
	s.until("the ticks", func() bool {
		read, typing := false, false
		for _, e := range a.got() {
			if r, ok := e.(chat.ReadOutbox); ok && r.ChatID == secretChat && r.MaxID == m.ID {
				read = true
			}
			if r, ok := e.(chat.Typing); ok && r.ChatID == secretChat {
				typing = true
			}
		}
		return read && typing
	})

	list, err := b.client.Search(ctx, chat.SearchQuery{Chat: secretChat, Text: "NOON", Limit: 10})
	if err != nil || len(list) != 1 {
		t.Error("not found", list, err)
	}

	// Nothing readable went over the net or is on the disk.
	for _, p := range []*person{a, b} {
		files, _ := filepath.Glob(filepath.Join(p.dir, "*"))
		if len(files) == 0 {
			t.Error("nothing was saved")
		}
		for _, f := range files {
			raw, _ := os.ReadFile(f)
			s.seen = append(s.seen, raw)
		}
	}
	for _, raw := range s.seen {
		if bytes.Contains(raw, []byte("noon")) || bytes.Contains(raw, []byte("fine")) || bytes.Contains(raw, []byte("Hana")) {
			t.Error("readable for others")
		}
	}

	// What isn't made for secret chats must fail, not go out in the open.
	c, to := a.client, chat.Target{Chat: secretChat}
	_, forward := c.Forward(ctx, secretChat, []int{m.ID}, chat.Target{Chat: 2}, false)
	_, into := c.Forward(ctx, 2, []int{1}, to, false)
	_, poll := c.SendPoll(ctx, to, chat.Poll{})
	_, sticker := c.Resend(ctx, to, chat.File{})
	_, bot := c.AskInline(ctx, secretChat, "pic", "x", "")
	_, later := c.Send(ctx, chat.Target{Chat: secretChat, At: time.Now().Add(time.Hour)}, "later", nil)
	for i, err := range []error{forward, into, poll, sticker, bot, later, c.Edit(ctx, secretChat, m.ID, "x", nil), c.Pin(ctx, secretChat, m.ID, true),
		c.React(ctx, secretChat, m.ID, "👍"), c.SaveDraft(ctx, secretChat, "a secret", nil), c.Archive(ctx, secretChat, true)} {
		if err == nil {
			t.Error("this worked:", i)
		}
	}

	if err := b.client.Delete(ctx, secretChat, []int{got.ID}, true); err != nil {
		t.Fatal(err)
	}
	s.until("deleting", func() bool { return !has(a, "meet me at noon") && !has(b, "meet me at noon") })
	if err := a.client.EndSecret(ctx, secretChat); err != nil {
		t.Fatal(err)
	}
	s.until("the end", func() bool { return stateOf(b) == chat.SecretEnded })
	if !has(b, "ok fine") {
		t.Error("the messages are gone")
	}
	if _, err := b.client.Send(ctx, to, "still there?", nil); err == nil {
		t.Error("sent after the end")
	}
	if err := b.client.DeleteChat(ctx, secretChat, true); err != nil || secret.HasChats(b.dir) {
		t.Error("still on the disk", err)
	}
}

func TestSecretFiles(t *testing.T) {
	s, a, b := talk(t)
	ctx := t.Context()
	dir := t.TempDir()
	pic, doc := filepath.Join(dir, "holiday.jpg"), filepath.Join(dir, "plan.txt")
	var buf bytes.Buffer
	jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 300, 200)), nil)
	os.WriteFile(pic, buf.Bytes(), 0o600)
	plan := bytes.Repeat([]byte("the plan. "), 9000)
	os.WriteFile(doc, plan, 0o600)
	for _, path := range []string{pic, doc} {
		sent, err := a.client.SendFiles(ctx, chat.Target{Chat: secretChat}, []chat.Upload{{Path: path}}, "see "+filepath.Base(path), nil)
		if err != nil || len(sent) != 1 || sent[0].File == nil || sent[0].Pending {
			t.Fatal(sent, err)
		}
		s.until(path, func() bool { return has(b, "see "+filepath.Base(path)) })
		list := messages(b)
		m := list[len(list)-1]
		if !m.File.Private {
			t.Error("the cache would keep it")
		}
		if path == pic {
			raw, err := b.client.Image(ctx, m, true)
			if conf, _, err2 := image.DecodeConfig(bytes.NewReader(raw)); err != nil || err2 != nil || conf.Width != 300 || m.File.W != 300 || m.File.H != 200 {
				t.Error("the picture is broken", err, err2)
			}
			if strings.Contains(m.File.Name, "holiday") {
				t.Error("the name of the photo went along")
			}
			continue
		}
		f, _ := os.Create(filepath.Join(dir, "got"))
		err = b.client.Download(ctx, m, f)
		f.Close()
		got, _ := os.ReadFile(f.Name())
		if err != nil || !bytes.Equal(got, plan) || m.File.Name != "plan.txt" {
			t.Error("the file is broken", err, len(got))
		}
		s.mu.Lock()
		s.files[900] = s.files[900][:32]
		s.mu.Unlock()
		if b.client.Download(ctx, m, f) == nil {
			t.Error("half a file is enough")
		}
	}
	for _, raw := range s.seen {
		if bytes.Contains(raw, []byte("the plan")) || bytes.Contains(raw, []byte("JFIF")) {
			t.Error("readable for the server")
		}
	}
}

func TestSecretOffline(t *testing.T) {
	s, a, b := talk(t)
	s.mu.Lock()
	s.offline = true
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	m, err := a.client.Send(ctx, chat.Target{Chat: secretChat}, "on its way", nil)
	if err != nil || !m.Pending {
		t.Fatal(m, err)
	}
	// Closed before it got out, and the other one is away too.
	a.stop()
	b.stop()
	s.mu.Lock()
	s.offline = false
	s.mu.Unlock()
	s.start(1)
	s.until("sending after a restart", func() bool { return len(messages(a)) == 1 && !messages(a)[0].Pending })

	// The keyring of b is closed: the server has to keep the message.
	b.keys.err = errors.New("locked")
	s.start(2)
	s.deliver()
	if !b.client.secret.holds() {
		t.Error("the message would be lost")
	}
	s.until("a word about it", func() bool {
		return slices.ContainsFunc(b.got(), func(e chat.Event) bool { _, ok := e.(chat.Notice); return ok })
	})
	b.keys.mu.Lock()
	b.keys.err = nil
	b.keys.mu.Unlock()
	if err := b.client.secret.open(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	s.until("the message after opening", func() bool { return has(b, "on its way") })
	if b.client.secret.holds() {
		t.Error("the server keeps messages for ever")
	}
}

func TestSecretRefusals(t *testing.T) {
	s, a, b := talk(t)
	ctx := t.Context()
	s.mu.Lock()
	s.refuse = "DATA_TOO_LONG"
	s.mu.Unlock()
	if _, err := a.client.Send(ctx, chat.Target{Chat: secretChat}, "too much", nil); err == nil {
		t.Error("nobody said that it failed")
	}
	if _, err := a.client.Send(ctx, chat.Target{Chat: secretChat}, "next", nil); err != nil {
		t.Fatal(err)
	}
	s.until("the next message", func() bool { return has(b, "next") })
	if len(messages(b)) != 1 || len(messages(a)) != 1 {
		t.Error(messages(a), messages(b))
	}
	s.mu.Lock()
	s.refuse = "ENCRYPTION_DECLINED"
	s.mu.Unlock()
	if _, err := a.client.Send(ctx, chat.Target{Chat: secretChat}, "hello?", nil); err == nil || stateOf(a) != chat.SecretEnded {
		t.Error("the chat goes on", err)
	}
}

func TestSecretDeclined(t *testing.T) {
	s := &post{t: t, who: map[int64]*person{}}
	a, b := s.start(1), s.start(2)
	if _, err := a.client.StartSecret(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	s.until("the question", func() bool { return stateOf(b) == chat.SecretAsked })
	if err := b.client.EndSecret(t.Context(), secretChat); err != nil {
		t.Fatal(err)
	}
	if stateOf(b) != -1 {
		t.Error("still there")
	}
	s.until("the answer", func() bool { return stateOf(a) == chat.SecretEnded })
}

// TestSecretInBetween has a server which gives each side another key.
func TestSecretInBetween(t *testing.T) {
	s := &post{t: t, who: map[int64]*person{}}
	a := s.start(1)
	s.start(2)
	if _, err := a.client.StartSecret(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	p, _ := hex.DecodeString(dhPrime)
	_, public, _ := secret.Params{G: 3, P: p}.Make(nil)
	a.client.secret.changed(t.Context(), &tg.EncryptedChat{ID: 77, AdminID: 1, ParticipantID: 2, GAOrB: public, KeyFingerprint: 5})
	if stateOf(a) != chat.SecretEnded {
		t.Error("went on with the wrong key")
	}
	s.until("telling them", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.discards == 1 })
}

func TestPlaceInQueue(t *testing.T) {
	api := tg.NewClient(fakeServer(func(bin.Encoder) (bin.Encoder, error) {
		return &tg.UpdatesState{Pts: 100, Qts: 50, Date: 5000, Seq: 9}, nil
	}))
	ctx := t.Context()
	hold := false
	path := filepath.Join(t.TempDir(), "x", "place.json")
	open := func(user int64) (*state, updates.State) {
		s := &state{path: path, hold: func() bool { return hold }}
		if err := s.begin(ctx, api, user); err != nil {
			t.Fatal(err)
		}
		now, ok, _ := s.GetState(ctx, user)
		if !ok {
			t.Fatal("no state")
		}
		return s, now
	}
	s, now := open(1)
	if now != (updates.State{Pts: 100, Qts: 50, Date: 5000, Seq: 9}) {
		t.Error(now)
	}
	s.SetDate(ctx, 1, 4000)
	s.SetQts(ctx, 1, 40)
	hold = true
	s.SetQts(ctx, 1, 45)
	if _, now := open(1); now != (updates.State{Pts: 100, Qts: 40, Date: 4000, Seq: 9}) {
		t.Error("skips secret messages, or repeats others:", now)
	}
	if _, now := open(2); now.Qts != 50 {
		t.Error("took the place of another account", now)
	}
	os.WriteFile(path, []byte("{"), 0o600)
	if _, now := open(1); now.Qts != 50 {
		t.Error(fmt.Sprint("a damaged file: ", now))
	}
}

func TestUnsavedChatIsNotForgotten(t *testing.T) {
	c := client(func(bin.Encoder) (bin.Encoder, error) { return nil, errors.New("offline") })
	s, dir := c.secret, t.TempDir()
	store, err := secret.OpenStore(dir, make([]byte, secret.StoreKeySize))
	if err != nil {
		t.Fatal(err)
	}
	s.dir, s.store = dir, store
	// A folder in its place keeps the first chat from being written.
	inTheWay := filepath.Join(dir, "1.chat")
	if err := os.MkdirAll(filepath.Join(inTheWay, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	a, b := secret.New(1, 1, 1, true, time.Now()), secret.New(2, 1, 2, true, time.Now())
	s.chats[1], s.chats[2] = a, b
	s.save(a)
	s.save(b)
	if !s.holds() {
		t.Error("the server would forget what couldn't be saved")
	}
	if err := os.RemoveAll(inTheWay); err != nil {
		t.Fatal(err)
	}
	go s.watchClock(t.Context()) // tries again by itself
	for wait := time.Now().Add(5 * time.Second); s.holds(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("the server keeps messages for ever")
		}
	}

	s.mu.Lock()
	s.unsaved[2] = true
	s.mu.Unlock()
	s.remove(t.Context(), 2)
	if s.holds() {
		t.Error("waits for a chat which is gone")
	}
}
