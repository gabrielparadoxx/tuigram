package telegram

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
	"tuigram/internal/photo"
	"tuigram/internal/secret"
	"tuigram/internal/video"
)

var (
	errNoSecrets = errors.New("secret chats aren't available")
	errNotSecret = errors.New("that doesn't work in a secret chat")
	errGone      = errors.New("this secret chat has ended")
)

const (
	// answerTime is how long Send waits for the server. A message which takes
	// longer still goes out later.
	answerTime = 20 * time.Second
	longestTry = 30 * time.Second
	// retrySave is after how many seconds a chat is written again if that failed.
	retrySave  = 30
	secretText = 4096
)

// Keys gives us the key which locks the secret chats on disk. create makes one
// if there is none, and ask may show a window for the password.
type Keys interface {
	Key(ctx context.Context, create, ask bool) ([]byte, error)
}

// secrets has the secret chats of this device.
type secrets struct {
	c     *Client
	dir   string // empty if they are off
	keys  Keys
	alone bool // nobody is there to answer the keyring

	opening   sync.Mutex // held while the keyring is asked
	accepting sync.Mutex

	mu      sync.Mutex
	store   *secret.Store
	chats   map[int]*secret.Chat
	strange map[int][]secret.Raw // for chats we don't have yet
	closed  bool                 // there are chats, but they can't be read now
	unsaved map[int]bool         // chats which couldn't be written
	waiters map[sentKey]chan error
	wake    chan struct{}
	// fetch downloads an encrypted file in order.
	fetch func(ctx context.Context, f secret.File, to io.Writer) error
}

type sentKey struct{ chat, msg int }

// secretRef finds the content of a file in a secret chat.
type secretRef struct{ chat, msg int }

// UseSecrets turns secret chats on. They are kept in a folder, locked with a
// key. Without a person at the screen, the keyring isn't asked to open.
func (c *Client) UseSecrets(dir string, keys Keys, alone bool) {
	c.secret.dir, c.secret.keys, c.secret.alone = dir, keys, alone
	c.place.path = filepath.Join(dir, "place.json")
}

func newSecrets(c *Client) *secrets {
	fetch := func(ctx context.Context, f secret.File, to io.Writer) error {
		b, err := c.from(ctx, f.DC, &tg.InputEncryptedFileLocation{ID: f.ID, AccessHash: f.Hash})
		if err == nil {
			_, err = b.Stream(ctx, to)
		}
		return err
	}
	return &secrets{c: c, fetch: fetch, chats: map[int]*secret.Chat{}, strange: map[int][]secret.Raw{}, unsaved: map[int]bool{}, waiters: map[sentKey]chan error{}, wake: make(chan struct{}, 1)}
}

// open reads the chats from the disk, the first time it's needed.
func (s *secrets) open(ctx context.Context, create bool) error {
	if s.dir == "" {
		return errNoSecrets
	}
	s.opening.Lock()
	defer s.opening.Unlock()
	s.mu.Lock()
	ready := s.store != nil
	s.mu.Unlock()
	if ready {
		return nil
	}
	// A new key must not take the place of one which only can't be found.
	key, err := s.keys.Key(ctx, create && !secret.HasChats(s.dir), !s.alone)
	if err != nil {
		return err
	}
	store, err := secret.OpenStore(s.dir, key)
	if err != nil {
		return err
	}
	store.Sweep()
	list, err := store.Load()
	if err != nil {
		if len(list) == 0 {
			return err
		}
		s.complain(lang.F("Some secret chats can't be read: %s", err))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.store, s.closed = store, false
	for _, x := range list {
		s.chats[x.ID] = x
	}
	for id := range s.strange {
		s.catchUp(ctx, id)
	}
	for _, x := range s.chats { // those from before it was open
		s.save(x)
	}
	s.poke()
	return nil
}

// start loads the chats if there are any. It runs before the first update.
func (s *secrets) start(ctx context.Context) {
	if s.dir == "" || !secret.HasChats(s.dir) {
		return
	}
	if err := s.open(ctx, false); err != nil {
		s.mu.Lock()
		s.closed = true // the server has to keep the messages for us
		s.mu.Unlock()
		s.complain(lang.F("Your secret chats are closed: %s", lang.T(err.Error())))
	}
}

// complain shows a problem nobody asked about.
func (s *secrets) complain(text string) { go s.c.emit(context.Background(), chat.Notice{Text: text}) }

// holds reports whether the server has to keep what it sent.
func (s *secrets) holds() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed || len(s.unsaved) > 0 || len(s.strange) > 0
}

// save writes a chat. The lock is held.
func (s *secrets) save(x *secret.Chat) {
	if err := s.keep(x); err != nil {
		s.complain(lang.F("Couldn't save a secret chat: %s", err))
	}
}

// keep writes a chat, and remembers whether that still has to be done: another
// chat which was saved doesn't make up for it. The lock is held.
func (s *secrets) keep(x *secret.Chat) error {
	s.unsaved[x.ID] = true
	if s.store == nil {
		return nil // open does it
	}
	if err := s.store.Save(x); err != nil {
		return err
	}
	delete(s.unsaved, x.ID)
	return nil
}

// forget drops everything about a chat. The lock is held.
func (s *secrets) forget(id int) error {
	delete(s.chats, id)
	delete(s.strange, id)
	delete(s.unsaved, id)
	if s.store == nil {
		return nil
	}
	return s.store.Remove(id)
}

func (s *secrets) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *secrets) peer(x *secret.Chat) tg.InputEncryptedChat {
	return tg.InputEncryptedChat{ChatID: x.ID, AccessHash: x.AccessHash}
}

// look reads something of a chat.
func (s *secrets) look(chatID int64, f func(x *secret.Chat)) error {
	id, ok := chat.SecretNumber(chatID)
	if !ok {
		return errNotSecret
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.chats[id]
	if x == nil {
		return errGone
	}
	f(x)
	return nil
}

// with runs f on a chat, and saves and tells what it changed.
func (s *secrets) with(ctx context.Context, chatID int64, f func(x *secret.Chat) (secret.News, error)) error {
	id, ok := chat.SecretNumber(chatID)
	if !ok {
		return errNotSecret
	}
	s.mu.Lock()
	x := s.chats[id]
	if x == nil {
		s.mu.Unlock()
		return errGone
	}
	state := x.Status
	n, err := f(x)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.save(x)
	events := s.events(x, n)
	if x.Status != state {
		events = append(events, chat.ChatsChanged{})
	}
	s.mu.Unlock()
	s.poke()
	for _, e := range events {
		s.c.emit(ctx, e)
	}
	return nil
}

// events are what a change means for the interface. The lock is held.
func (s *secrets) events(x *secret.Chat, n secret.News) []chat.Event {
	var out []chat.Event
	id := chat.SecretID(x.ID)
	if len(n.Gone) > 0 {
		out = append(out, chat.Deleted{ChatID: id, IDs: n.Gone})
	}
	for _, m := range n.New {
		if y := x.Message(m.ID); y != nil { // not deleted again meanwhile
			out = append(out, chat.NewMessage{Message: s.message(x, y)})
		}
	}
	if n.Read {
		out = append(out, chat.ReadOutbox{ChatID: id, MaxID: x.ReadOut})
	}
	if slices.ContainsFunc(n.New, func(m secret.Message) bool { return m.Service == secret.NoteTimer }) {
		out = append(out, chat.ChatsChanged{})
	}
	return out
}

// Describing chats and messages.

func (s *secrets) chat(x *secret.Chat) chat.Chat {
	p, known := s.c.peer(x.User)
	out := chat.Chat{ID: chat.SecretID(x.ID), Name: x.Name, Kind: chat.User, CanSend: x.Status == secret.Ready, Unread: x.Unread(), ReadInbox: x.ReadIn, ReadOutbox: x.ReadOut, LastID: x.LastID,
		Muted: x.Muted > time.Now().Unix(), Last: time.Unix(x.Since, 0),
		Secret: &chat.Secret{User: x.User, Timer: x.Timer, State: map[secret.Status]chat.SecretState{secret.Waiting: chat.SecretWaiting, secret.Asked: chat.SecretAsked, secret.Ready: chat.SecretReady, secret.Ended: chat.SecretEnded}[x.Status]}}
	if known {
		out.Name, out.PhotoID = p.name, p.photo
	}
	if out.Name == "" {
		out.Name = unknown
	}
	if n := len(x.Messages); n > 0 {
		m := s.message(x, &x.Messages[n-1])
		out.Last, out.Preview = m.Date, m.Preview(chat.User)
	}
	return out
}

func (s *secrets) list() []chat.Chat {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []chat.Chat
	for _, x := range s.chats {
		out = append(out, s.chat(x))
	}
	slices.SortFunc(out, func(a, b chat.Chat) int { return b.Last.Compare(a.Last) })
	return out
}

func (s *secrets) message(x *secret.Chat, m *secret.Message) chat.Message {
	out := chat.Message{ID: m.ID, ChatID: chat.SecretID(x.ID), Out: m.Out, Pending: m.Pending, Timer: m.Timer, Date: time.Unix(m.Date, 0), ReplyTo: x.ByRandom(m.Reply), Album: m.Album}
	out.SenderID, out.Sender = x.User, x.Name
	if m.Out {
		out.SenderID = s.c.selfID
	}
	if p, ok := s.c.peer(out.SenderID); ok {
		out.SenderPhoto, out.Sender = p.photo, p.name
	}
	if m.Out {
		out.Sender = lang.T("You")
	}
	if m.Service != "" {
		out.Service = true
		out.Text = secretNote(m, out.Sender)
		return out
	}
	out.Text, out.Entities = formatted(m.Text, fromSecret(m.Entities))
	if m.Media != nil {
		out.File, out.Media, out.Place = secretMedia(x.ID, m)
	}
	if out.Text == "" && out.Media == "" {
		out.Media = lang.T("unsupported message")
	}
	return out
}

func secretNote(m *secret.Message, who string) string {
	switch m.Service {
	case secret.NoteAsked:
		if m.Out {
			return lang.T("Waiting for them to accept the secret chat on their phone")
		}
		return lang.F("%s wants to start a secret chat", who)
	case secret.NoteStarted:
		return lang.T("Only you two can read this chat. To be sure, compare the key")
	case secret.NoteEnded:
		return lang.T("This secret chat has ended")
	case secret.NoteBroken:
		return lang.T("The secret chat was ended, because something was wrong with its messages or keys")
	case secret.NoteScreenshot:
		return who + " " + lang.T("took a screenshot")
	case secret.NoteTimer:
		if m.Arg == 0 {
			return who + " " + lang.T("turned the timer off")
		}
		return who + " " + lang.F("set the timer to %s", chat.Span(m.Arg))
	}
	return ""
}

func fromSecret(list []secret.Entity) []tg.MessageEntityClass {
	var out []tg.MessageEntityClass
	for _, e := range list {
		at, n := e.From, e.N
		switch e.Kind {
		case "bold":
			out = append(out, &tg.MessageEntityBold{Offset: at, Length: n})
		case "italic":
			out = append(out, &tg.MessageEntityItalic{Offset: at, Length: n})
		case "underline":
			out = append(out, &tg.MessageEntityUnderline{Offset: at, Length: n})
		case "strike":
			out = append(out, &tg.MessageEntityStrike{Offset: at, Length: n})
		case "quote":
			out = append(out, &tg.MessageEntityBlockquote{Offset: at, Length: n})
		case "spoiler":
			out = append(out, &tg.MessageEntitySpoiler{Offset: at, Length: n})
		case "code":
			out = append(out, &tg.MessageEntityCode{Offset: at, Length: n})
		case "pre":
			out = append(out, &tg.MessageEntityPre{Offset: at, Length: n, Language: e.URL})
		case "link":
			out = append(out, &tg.MessageEntityTextURL{Offset: at, Length: n, URL: e.URL})
		case "url":
			out = append(out, &tg.MessageEntityURL{Offset: at, Length: n})
		case "mention":
			out = append(out, &tg.MessageEntityMention{Offset: at, Length: n})
		case "tag":
			out = append(out, &tg.MessageEntityHashtag{Offset: at, Length: n})
		}
	}
	return out
}

func toSecret(list []tg.MessageEntityClass) []secret.Entity {
	var out []secret.Entity
	for _, raw := range list {
		e := secret.Entity{From: raw.GetOffset(), N: raw.GetLength()}
		switch x := raw.(type) {
		case *tg.MessageEntityBold:
			e.Kind = "bold"
		case *tg.MessageEntityItalic:
			e.Kind = "italic"
		case *tg.MessageEntityUnderline:
			e.Kind = "underline"
		case *tg.MessageEntityStrike:
			e.Kind = "strike"
		case *tg.MessageEntityBlockquote:
			e.Kind = "quote"
		case *tg.MessageEntitySpoiler:
			e.Kind = "spoiler"
		case *tg.MessageEntityCode:
			e.Kind = "code"
		case *tg.MessageEntityPre:
			e.Kind, e.URL = "pre", x.Language
		case *tg.MessageEntityTextURL:
			e.Kind, e.URL = "link", x.URL
		default:
			continue
		}
		out = append(out, e)
	}
	return out
}

// secretMedia describes what is in a message. All of it comes from the other
// person, and no server has checked it.
func secretMedia(chatID int, m *secret.Message) (*chat.File, string, *chat.Place) {
	d := m.Media
	seconds := min(max(0, d.Duration), 1_000_000)
	name := chat.CleanLine(d.Name)
	f := &chat.File{Key: fmt.Sprint("s", chatID, "-", m.ID), Private: true, Ref: secretRef{chatID, m.ID}, Name: name, Size: d.Size, Duration: seconds}
	ok := func(w, h int) bool { return w > 0 && h > 0 && w <= 20_000 && h <= 20_000 }
	ext := func(usual string) {
		if f.Name != "" {
			return
		}
		f.Name = fmt.Sprint("secret_", m.ID, usual)
	}
	var label string
	switch d.Kind {
	case secret.Photo:
		f.Kind, label = chat.Photo, lang.T("photo")
		ext(".jpg")
	case secret.Video:
		f.Kind, label = chat.Video, lang.T("video")+" "+clock(seconds)
		ext(".mp4")
		if d.Motion {
			label = lang.T("GIF")
			f.Motion = map[string]string{"video/mp4": "mp4", "image/gif": "gif"}[d.Mime]
		}
	case secret.Voice:
		f.Kind, label, f.Wave = chat.Voice, lang.T("voice")+" "+clock(seconds), waveform(d.Wave)
		ext(".ogg")
	case secret.Audio:
		f.Kind, label = chat.Audio, lang.T("audio")+" "+clock(seconds)
		if title := strings.Trim(chat.CleanLine(d.Detail)+" - "+chat.CleanLine(d.Title), " -"); title != "" {
			f.Name = title + filepath.Ext(f.Name)
		}
		ext(".mp3")
	case secret.Sticker:
		return nil, strings.TrimSpace(lang.T("sticker") + " " + chat.CleanLine(d.Title)), nil
	case secret.Place:
		where := &chat.Place{Lat: d.Lat, Long: d.Long, Title: chat.CleanLine(d.Title), Address: chat.CleanLine(d.Detail)}
		return nil, strings.TrimSpace(lang.T("location") + " " + where.Title), where
	case secret.Contact:
		return nil, strings.TrimSpace(lang.T("contact") + " " + chat.CleanLine(d.Title) + " " + chat.CleanLine(d.Detail)), nil
	case secret.Unknown:
		return nil, lang.T("unsupported message"), nil
	default:
		f.Kind, label = chat.Document, lang.T("file")
		usual := ""
		if list, _ := mime.ExtensionsByType(d.Mime); len(list) > 0 {
			usual = list[0]
		}
		ext(usual)
		label += " " + f.Name
		if d.Motion && d.Mime == "image/gif" {
			f.Motion = "gif"
		}
	}
	if d.File == nil {
		f.Key += "-tiny" // until the real picture is there
	}
	switch {
	case (d.Kind == secret.Photo || f.Motion != "") && ok(d.W, d.H) && d.File != nil:
		f.W, f.H, f.HasPreview = d.W, d.H, true
	case len(d.Thumb) > 0 && ok(d.ThumbW, d.ThumbH):
		f.W, f.H, f.HasPreview = d.ThumbW, d.ThumbH, true
		if ok(d.W, d.H) {
			f.W, f.H = d.W, d.H
		}
	}
	return f, label, nil
}

// Starting and ending.

func (s *secrets) params(ctx context.Context) (p secret.Params, extra []byte, err error) {
	raw, err := s.c.api.MessagesGetDhConfig(ctx, &tg.MessagesGetDhConfigRequest{RandomLength: 256})
	if err != nil {
		return p, nil, friendly(err)
	}
	conf, ok := raw.(*tg.MessagesDhConfig)
	if !ok {
		return p, nil, errors.New("Telegram sent no numbers for the key")
	}
	p = secret.Params{G: conf.G, P: conf.P}
	if err := p.Check(); err != nil {
		return p, nil, errors.New("Telegram sent unsafe numbers for the key")
	}
	return p, conf.Random, nil
}

// StartSecret asks someone for a secret chat.
func (c *Client) StartSecret(ctx context.Context, userID int64) (chat.Chat, error) {
	s := c.secret
	who, err := c.inputUser(userID)
	if err != nil {
		return chat.Chat{}, err
	}
	if err := s.open(ctx, true); err != nil {
		return chat.Chat{}, err
	}
	p, extra, err := s.params(ctx)
	if err != nil {
		return chat.Chat{}, err
	}
	own, public, err := p.Make(extra)
	if err != nil {
		return chat.Chat{}, err
	}
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return chat.Chat{}, err
	}
	res, err := c.api.MessagesRequestEncryption(ctx, &tg.MessagesRequestEncryptionRequest{UserID: who, RandomID: int(int32(binary.LittleEndian.Uint32(b[:]))), GA: public})
	if err != nil {
		return chat.Chat{}, friendly(err)
	}
	w, ok := res.(*tg.EncryptedChatWaiting)
	if !ok {
		return chat.Chat{}, errors.New("Telegram didn't start the secret chat")
	}
	now := time.Now()
	x := secret.New(w.ID, w.AccessHash, userID, true, now)
	x.Params, x.Own, x.Name = p, own, c.name(userID)
	x.Note(secret.Message{Service: secret.NoteAsked, Out: true, Date: now.Unix()})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chats[x.ID] = x
	s.save(x)
	return s.chat(x), nil
}

// AcceptSecret agrees to a secret chat someone asked for.
func (c *Client) AcceptSecret(ctx context.Context, chatID int64) error {
	s := c.secret
	if err := s.open(ctx, true); err != nil {
		return err
	}
	s.accepting.Lock()
	defer s.accepting.Unlock()
	var public []byte
	var in tg.InputEncryptedChat
	if err := s.look(chatID, func(x *secret.Chat) {
		if x.Status == secret.Asked {
			public, in = x.Public, s.peer(x)
		}
	}); err != nil {
		return err
	}
	if public == nil {
		return errors.New("nobody waits for that any more")
	}
	p, extra, err := s.params(ctx)
	if err != nil {
		return err
	}
	own, ours, err := p.Make(extra)
	if err != nil {
		return err
	}
	key, err := p.Key(own, public)
	if err != nil {
		s.discard(in, false)
		s.with(ctx, chatID, func(x *secret.Chat) (secret.News, error) { return x.End(secret.NoteBroken, time.Now()), nil })
		return errors.New("their number for the key is unsafe")
	}
	res, err := c.api.MessagesAcceptEncryption(ctx, &tg.MessagesAcceptEncryptionRequest{Peer: in, GB: ours, KeyFingerprint: secret.Fingerprint(key)})
	if err != nil {
		if tgerr.Is(err, "ENCRYPTION_ALREADY_ACCEPTED", "ENCRYPTION_ALREADY_DECLINED", "CHAT_ID_INVALID", "ENCRYPTION_ID_INVALID") {
			s.remove(ctx, in.ChatID)
		}
		return friendly(err)
	}
	if _, ok := res.(*tg.EncryptedChat); !ok {
		return errors.New("Telegram didn't start the secret chat")
	}
	return s.with(ctx, chatID, func(x *secret.Chat) (secret.News, error) {
		x.Params = p
		n, err := x.Begin(key, time.Now())
		return s.check(x, n, err), nil
	})
}

// check ends a chat which isn't safe any more. The lock is held.
func (s *secrets) check(x *secret.Chat, n secret.News, err error) secret.News {
	if err == nil {
		return n
	}
	in := s.peer(x)
	go s.discard(in, false)
	end := s.end(x, secret.NoteBroken)
	n.New, n.Gone = append(n.New, end.New...), append(n.Gone, end.Gone...)
	return n
}

// end closes a chat here. The lock is held.
func (s *secrets) end(x *secret.Chat, why string) secret.News {
	for k, ch := range s.waiters {
		if k.chat == x.ID {
			ch <- errGone
			delete(s.waiters, k)
		}
	}
	return x.End(why, time.Now())
}

// discard tells the server and the other side that a chat has ended.
func (s *secrets) discard(in tg.InputEncryptedChat, history bool) error {
	ctx, cancel := context.WithTimeout(s.c.running, answerTime)
	defer cancel()
	_, err := s.c.api.MessagesDiscardEncryption(ctx, &tg.MessagesDiscardEncryptionRequest{ChatID: in.ChatID, DeleteHistory: history})
	if tgerr.Is(err, "ENCRYPTION_ALREADY_DECLINED", "CHAT_ID_INVALID", "ENCRYPTION_ID_INVALID", "CHAT_ID_EMPTY") {
		return nil // it's over there already
	}
	return friendly(err)
}

// remove forgets a chat.
func (s *secrets) remove(ctx context.Context, id int) error {
	s.mu.Lock()
	if x := s.chats[id]; x != nil {
		s.end(x, "")
	}
	err := s.forget(id)
	s.mu.Unlock()
	s.c.emit(ctx, chat.ChatsChanged{})
	return err
}

// EndSecret declines a secret chat, or ends it but keeps the messages.
func (c *Client) EndSecret(ctx context.Context, chatID int64) error {
	s := c.secret
	var state secret.Status
	var in tg.InputEncryptedChat
	if err := s.look(chatID, func(x *secret.Chat) { state, in = x.Status, s.peer(x) }); err != nil {
		return err
	}
	if state == secret.Ended {
		return nil
	}
	if err := s.discard(in, false); err != nil {
		return err
	}
	if state == secret.Asked {
		return s.remove(ctx, in.ChatID)
	}
	return s.with(ctx, chatID, func(x *secret.Chat) (secret.News, error) { return s.end(x, secret.NoteEnded), nil })
}

func (s *secrets) delete(ctx context.Context, chatID int64, everyone bool) error {
	var in tg.InputEncryptedChat
	over := false
	if err := s.look(chatID, func(x *secret.Chat) { in, over = s.peer(x), x.Status == secret.Ended }); err != nil {
		return err
	}
	if !over {
		if err := s.discard(in, everyone); err != nil {
			return err
		}
	}
	return s.remove(ctx, in.ChatID)
}

// SetSecretTimer changes how long new messages stay.
func (c *Client) SetSecretTimer(ctx context.Context, chatID int64, seconds int) error {
	return c.secret.with(ctx, chatID, func(x *secret.Chat) (secret.News, error) {
		if x.Status != secret.Ready {
			return secret.News{}, errGone
		}
		return x.SetTimer(max(0, seconds), time.Now()), nil
	})
}

// SecretKey returns the picture of the key.
func (c *Client) SecretKey(_ context.Context, chatID int64) (key []byte, err error) {
	err = c.secret.look(chatID, func(x *secret.Chat) { key = slices.Clone(x.Picture) })
	if err == nil && len(key) == 0 {
		err = errors.New("there is no key yet")
	}
	return key, err
}

// Receiving.

func (c *Client) handleSecrets(d tg.UpdateDispatcher) {
	s := c.secret
	d.OnEncryption(func(ctx context.Context, e tg.Entities, u *tg.UpdateEncryption) error {
		c.remember(e)
		if s.dir != "" {
			s.changed(ctx, u.Chat)
		}
		return nil
	})
	d.OnNewEncryptedMessage(func(ctx context.Context, _ tg.Entities, u *tg.UpdateNewEncryptedMessage) error {
		if s.dir == "" {
			return nil
		}
		switch m := u.Message.(type) {
		case *tg.EncryptedMessage:
			r := secret.Raw{Data: m.Bytes, Date: int64(m.Date)}
			if f, ok := m.File.(*tg.EncryptedFile); ok {
				r.File = secretFile(f)
			}
			s.receive(ctx, m.ChatID, r)
		case *tg.EncryptedMessageService:
			s.receive(ctx, m.ChatID, secret.Raw{Data: m.Bytes, Date: int64(m.Date)})
		}
		return nil
	})
	d.OnEncryptedMessagesRead(func(ctx context.Context, _ tg.Entities, u *tg.UpdateEncryptedMessagesRead) error {
		s.with(ctx, chat.SecretID(u.ChatID), func(x *secret.Chat) (secret.News, error) { return x.TheyRead(int64(u.MaxDate), time.Now()), nil })
		return nil
	})
	d.OnEncryptedChatTyping(func(ctx context.Context, _ tg.Entities, u *tg.UpdateEncryptedChatTyping) error {
		s.mu.Lock()
		known := s.chats[u.ChatID] != nil
		s.mu.Unlock()
		if !known {
			return nil
		}
		return c.emit(ctx, chat.Typing{ChatID: chat.SecretID(u.ChatID), Action: lang.T("typing")})
	})
}

func secretFile(f *tg.EncryptedFile) *secret.File {
	return &secret.File{ID: f.ID, Hash: f.AccessHash, Size: f.Size, DC: f.DCID, Print: f.KeyFingerprint}
}

// changed handles news about a chat itself.
func (s *secrets) changed(ctx context.Context, raw tg.EncryptedChatClass) {
	now := time.Now()
	var events []chat.Event
	s.mu.Lock()
	defer func() {
		s.mu.Unlock()
		s.poke()
		for _, e := range events {
			s.c.emit(ctx, e)
		}
	}()
	x := s.chats[raw.GetID()]
	tell := func(x *secret.Chat, n secret.News) {
		s.save(x)
		events = append(append(events, chat.ChatsChanged{}), s.events(x, n)...)
	}
	forget := func(id int) {
		if s.chats[id] != nil {
			s.end(s.chats[id], "")
		}
		s.forget(id)
		events = append(events, chat.ChatsChanged{})
	}
	switch e := raw.(type) {
	case *tg.EncryptedChatRequested:
		if x != nil || e.AdminID == s.c.selfID {
			return
		}
		x = secret.New(e.ID, e.AccessHash, e.AdminID, false, now)
		x.Public, x.Name = e.GA, s.c.name(e.AdminID)
		s.chats[e.ID] = x
		n := x.Note(secret.Message{Service: secret.NoteAsked, Date: int64(e.Date)})
		s.catchUp(ctx, e.ID)
		tell(x, n)
	case *tg.EncryptedChat:
		if x == nil {
			delete(s.strange, e.ID) // it belongs to another device
			return
		}
		if x.Status == secret.Waiting {
			key, err := x.Params.Key(x.Own, e.GAOrB)
			if err != nil || secret.Fingerprint(key) != e.KeyFingerprint {
				tell(x, s.check(x, secret.News{}, errors.New("the keys don't match")))
				return
			}
			x.AccessHash = e.AccessHash
			n, err := x.Begin(key, now)
			tell(x, s.check(x, n, err))
		}
	case *tg.EncryptedChatDiscarded:
		switch {
		case x == nil:
			delete(s.strange, e.ID)
		case x.Status == secret.Asked || e.HistoryDeleted:
			forget(e.ID)
		case x.Status != secret.Ended:
			tell(x, s.end(x, secret.NoteEnded))
		}
	}
}

// receive takes an encrypted message.
func (s *secrets) receive(ctx context.Context, id int, r secret.Raw) {
	s.mu.Lock()
	x := s.chats[id]
	if x == nil {
		// Either it's a chat of another device, or ours can't be read now.
		if s.store == nil && secret.HasChats(s.dir) && len(s.strange[id]) < 1000 {
			s.strange[id] = append(s.strange[id], r)
		}
		s.mu.Unlock()
		return
	}
	events := s.take(x, r)
	s.save(x)
	s.mu.Unlock()
	s.poke()
	for _, e := range events {
		s.c.emit(ctx, e)
	}
}

// take gives a message to its chat. The lock is held.
func (s *secrets) take(x *secret.Chat, r secret.Raw) []chat.Event {
	state := x.Status
	n, err := x.Receive(r, time.Now())
	events := s.events(x, s.check(x, n, err))
	if x.Status != state {
		events = append(events, chat.ChatsChanged{})
	}
	return events
}

// catchUp handles what came before we had the chat. The lock is held.
func (s *secrets) catchUp(ctx context.Context, id int) {
	list := s.strange[id]
	delete(s.strange, id)
	x := s.chats[id]
	if x == nil {
		return
	}
	var events []chat.Event
	for _, r := range list {
		events = append(events, s.take(x, r)...)
	}
	if len(events) > 0 {
		go func() {
			for _, e := range events {
				s.c.emit(ctx, e)
			}
		}()
	}
}

// Sending.

// run sends what is waiting, one after the other, and removes messages whose
// time is over.
func (s *secrets) run(ctx context.Context) {
	go s.watchClock(ctx)
	wait := time.Second
	for {
		again, err := s.sendNext(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil: // try again soon, the message is safe here
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return
			}
			wait = min(2*wait, longestTry)
		case again:
			wait = time.Second
		default:
			select {
			case <-s.wake:
			case <-ctx.Done():
				return
			}
		}
	}
}

func (s *secrets) watchClock(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	next := map[int]int64{}
	for round := 0; ; round++ {
		now := time.Now()
		var events []chat.Event
		s.mu.Lock()
		if round%retrySave == 0 {
			for id := range s.unsaved {
				if x := s.chats[id]; x != nil {
					s.keep(x) // they heard of the problem already
				}
			}
		}
		for id, x := range s.chats {
			// Timers start for many reasons, so look now and then as well.
			if at := next[id]; (at == 0 || at > now.Unix()) && round%2 != 0 {
				continue
			}
			n, at := x.Expire(now)
			if next[id] = at; len(n.Gone) > 0 {
				s.save(x)
				events = append(events, s.events(x, n)...)
			}
		}
		s.mu.Unlock()
		for _, e := range events {
			s.c.emit(ctx, e)
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return
		}
	}
}

// sendNext sends one entry. It returns false if there was none.
func (s *secrets) sendNext(ctx context.Context) (bool, error) {
	s.mu.Lock()
	var x *secret.Chat
	var e secret.Entry
	for _, y := range s.chats {
		if n := y.Next(); n != nil && s.store != nil {
			x, e = y, *n
			break
		}
	}
	if x == nil {
		s.mu.Unlock()
		return false, nil
	}
	data, err := x.Seal(&e)
	in := s.peer(x)
	s.mu.Unlock()
	if err != nil {
		return false, err
	}

	date, file, err := s.send(ctx, in, e, data)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	refused := false
	if err != nil && !tgerr.Is(err, "RANDOM_ID_DUPLICATE") {
		if rpc, ok := tgerr.As(err); !ok || rpc.Code != 400 && rpc.Code != 403 {
			return false, err
		}
		refused = true
	}

	s.mu.Lock()
	if s.chats[x.ID] != x { // deleted meanwhile
		s.mu.Unlock()
		return true, nil
	}
	var events []chat.Event
	key := sentKey{x.ID, e.Msg}
	waiter := s.waiters[key]
	delete(s.waiters, key)
	switch {
	case !refused:
		x.Sent(e.Seq, date, file)
		if m := x.Message(e.Msg); m != nil {
			events = append(events, chat.EditedMessage{Message: s.message(x, m)})
		}
	case e.Service || tgerr.Is(err, "ENCRYPTION_DECLINED", "ENCRYPTION_ID_INVALID", "CHAT_ID_INVALID"):
		events = append(s.events(x, s.end(x, secret.NoteEnded)), chat.ChatsChanged{})
	default:
		events = s.events(x, x.Refuse(e.Seq))
	}
	s.save(x)
	s.mu.Unlock()
	if waiter != nil {
		if refused {
			waiter <- friendly(err)
		} else {
			waiter <- nil
		}
	}
	for _, e := range events {
		s.c.emit(ctx, e)
	}
	return true, nil
}

func (s *secrets) send(ctx context.Context, in tg.InputEncryptedChat, e secret.Entry, data []byte) (int64, *secret.File, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var res tg.MessagesSentEncryptedMessageClass
	var err error
	switch {
	case e.Service:
		res, err = s.c.api.MessagesSendEncryptedService(ctx, &tg.MessagesSendEncryptedServiceRequest{Peer: in, RandomID: e.Random, Data: data})
	case e.File != nil || e.Upload != nil:
		var f tg.InputEncryptedFileClass
		switch up := e.Upload; {
		case e.File != nil:
			f = &tg.InputEncryptedFile{ID: e.File.ID, AccessHash: e.File.Hash}
		case up.MD5 != "":
			f = &tg.InputEncryptedFileUploaded{ID: up.ID, Parts: up.Parts, MD5Checksum: up.MD5, KeyFingerprint: up.Print}
		default:
			f = &tg.InputEncryptedFileBigUploaded{ID: up.ID, Parts: up.Parts, KeyFingerprint: up.Print}
		}
		res, err = s.c.api.MessagesSendEncryptedFile(ctx, &tg.MessagesSendEncryptedFileRequest{Peer: in, RandomID: e.Random, Data: data, File: f})
	default:
		res, err = s.c.api.MessagesSendEncrypted(ctx, &tg.MessagesSendEncryptedRequest{Peer: in, RandomID: e.Random, Data: data})
	}
	if err != nil {
		return 0, nil, err
	}
	switch r := res.(type) {
	case *tg.MessagesSentEncryptedMessage:
		return int64(r.Date), nil, nil
	case *tg.MessagesSentEncryptedFile:
		if f, ok := r.File.(*tg.EncryptedFile); ok {
			return int64(r.Date), secretFile(f), nil
		}
		return int64(r.Date), nil, nil
	}
	return 0, nil, nil
}

// write adds a message and waits for the server, but not for too long: it goes
// out later if the connection is bad.
func (s *secrets) write(ctx context.Context, to chat.Target, m secret.Message, up *secret.Upload) (chat.Message, error) {
	if !to.At.IsZero() {
		return chat.Message{}, errNotSecret
	}
	id, _ := chat.SecretNumber(to.Chat)
	done := make(chan error, 1)
	var x *secret.Chat
	err := s.with(ctx, to.Chat, func(y *secret.Chat) (secret.News, error) {
		x = y
		if r := x.Message(to.ReplyTo); r != nil {
			m.Reply = r.Random
		}
		var err error
		if m, err = x.Write(m, up, time.Now()); err == nil {
			s.waiters[sentKey{id, m.ID}] = done
		}
		return secret.News{}, err
	})
	if err != nil {
		return chat.Message{}, err
	}
	timeout := time.NewTimer(answerTime)
	defer timeout.Stop()
	select {
	case err = <-done:
	case <-timeout.C:
	case <-ctx.Done():
	}
	if err != nil {
		return chat.Message{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.waiters, sentKey{id, m.ID})
	if now := x.Message(m.ID); now != nil {
		m = *now
	}
	return s.message(x, &m), nil
}

func (s *secrets) sendText(ctx context.Context, to chat.Target, text string, ents []chat.Entity) (chat.Message, error) {
	if len([]rune(text)) > secretText {
		return chat.Message{}, errors.New("this is too long for one message")
	}
	return s.write(ctx, to, secret.Message{Text: text, Entities: toSecret(s.c.entities(text, ents))}, nil)
}

func (s *secrets) sendFiles(ctx context.Context, to chat.Target, files []chat.Upload, caption string, ents []chat.Entity) ([]chat.Message, error) {
	var out []chat.Message
	for _, group := range albums(files) {
		var album int64
		if len(group) > 1 {
			var err error
			if album, err = randomID(); err != nil {
				return out, err
			}
		}
		for _, up := range group {
			d, sent, err := s.upload(ctx, to.Chat, up)
			if err != nil {
				return out, fmt.Errorf("%s: %w", chat.CleanLine(filepath.Base(up.Path)), err)
			}
			m, err := s.write(ctx, to, secret.Message{Text: caption, Entities: toSecret(s.c.entities(caption, ents)), Album: album, Media: d}, sent)
			if err != nil {
				return out, err
			}
			out = append(out, m)
			caption, ents = "", nil
		}
	}
	return out, nil
}

// upload encrypts a file on its way to the server.
func (s *secrets) upload(ctx context.Context, chatID int64, up chat.Upload) (*secret.Media, *secret.Upload, error) {
	open := false
	if err := s.look(chatID, func(x *secret.Chat) { open = x.Status == secret.Ready }); err != nil {
		return nil, nil, err
	} else if !open {
		return nil, nil, errGone
	}
	f, err := os.Open(up.Path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, nil, errors.New("there is nothing in this file")
	}
	d := &secret.Media{Kind: secret.Doc, Size: info.Size(), Name: filepath.Base(up.Path), Duration: up.Duration}
	var from io.Reader = f
	ext := strings.ToLower(filepath.Ext(up.Path))
	if d.Mime, _, _ = strings.Cut(mime.TypeByExtension(ext), ";"); d.Mime == "" {
		d.Mime = "application/octet-stream"
	}
	switch {
	case up.Voice:
		d.Kind, d.Mime, d.Name = secret.Voice, "audio/ogg", ""
	case isPhoto(ext, 0):
		full, tiny, err := photo.ToSend(up.Path)
		if err != nil {
			return nil, nil, err
		}
		d.Kind, d.Mime, d.Name, d.Size, from = secret.Photo, "image/jpeg", "", int64(len(full.Data)), bytes.NewReader(full.Data)
		d.W, d.H, d.Thumb, d.ThumbW, d.ThumbH = full.W, full.H, tiny.Data, tiny.W, tiny.H
	case ext == ".mp4":
		if v, err := video.Probe(ctx, up.Path); err == nil {
			d.Kind, d.W, d.H, d.Duration = secret.Video, v.W, v.H, v.Seconds
		}
	case strings.HasPrefix(d.Mime, "audio/"):
		d.Kind = secret.Audio
	}
	if d.Key, d.IV, err = secret.FileKey(); err != nil {
		return nil, nil, err
	}
	sealed, err := secret.SealFile(io.LimitReader(from, d.Size), d.Key, d.IV)
	if err != nil {
		return nil, nil, err
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(stallTimeout, func() { cancel(errors.New("the upload got stuck")) })
	defer timer.Stop()
	res, err := uploader.NewUploader(s.c.api).WithProgress(progress{timer, up.Progress}).Upload(ctx, uploader.NewUpload("", sealed, secret.SealedSize(d.Size)))
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		return nil, nil, fmt.Errorf("uploading: %w", err)
	}
	sent := &secret.Upload{Print: secret.FilePrint(d.Key, d.IV)}
	switch f := res.(type) {
	case *tg.InputFile:
		sent.ID, sent.Parts, sent.MD5 = f.ID, f.Parts, f.MD5Checksum
	case *tg.InputFileBig:
		sent.ID, sent.Parts = f.ID, f.Parts
	default:
		return nil, nil, errors.New("Telegram didn't accept the file")
	}
	return d, sent, nil
}

// Reading files.

func (s *secrets) media(ref secretRef) (secret.Media, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x := s.chats[ref.chat]; x != nil {
		if m := x.Message(ref.msg); m != nil && m.Media != nil {
			return *m.Media, nil
		}
	}
	return secret.Media{}, errors.New("the message was deleted")
}

func (s *secrets) download(ctx context.Context, d secret.Media, to io.Writer) error {
	if d.File == nil {
		return errors.New("this file isn't available yet")
	}
	if secret.FilePrint(d.Key, d.IV) != d.File.Print || d.Size <= 0 || secret.SealedSize(d.Size) > d.File.Size {
		return errors.New("this file doesn't belong to the message")
	}
	u, err := secret.UnsealFile(to, d.Key, d.IV, d.Size)
	if err != nil {
		return err
	}
	if err := s.fetch(ctx, *d.File, u); err != nil {
		return err
	}
	return u.Close()
}

func (s *secrets) image(ctx context.Context, ref secretRef, large bool) ([]byte, error) {
	d, err := s.media(ref)
	if err != nil {
		return nil, err
	}
	if d.Kind == secret.Photo && d.File != nil && d.Size <= maxImage {
		var out limited
		err := s.download(ctx, d, &out)
		return out.Bytes(), err
	}
	if len(d.Thumb) == 0 {
		return nil, errors.New("there is no picture of this file")
	}
	return d.Thumb, nil
}

// Reading messages.

func (s *secrets) history(q chat.HistoryQuery) ([]chat.Message, error) {
	id, _ := chat.SecretNumber(q.Chat)
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.chats[id]
	if x == nil {
		return nil, errGone
	}
	all := x.Messages
	place := func(id int) int {
		return slices.IndexFunc(append(all[:len(all):len(all)], secret.Message{ID: 1 << 62}), func(m secret.Message) bool { return m.ID >= id })
	}
	from, to := max(0, len(all)-q.Limit), len(all)
	switch {
	case q.Before != 0:
		to = place(q.Before)
		from = max(0, to-q.Limit)
	case q.After != 0:
		from = place(q.After + 1)
		to = min(len(all), from+q.Limit)
	case q.Around != 0:
		from = max(0, place(q.Around)-q.Limit/2)
		to = min(len(all), from+q.Limit)
	}
	out := make([]chat.Message, 0, to-from)
	for i := from; i < to; i++ {
		out = append(out, s.message(x, &all[i]))
	}
	return out, nil
}

// search looks through what is on this device. Nothing goes to the server.
func (s *secrets) search(q chat.SearchQuery) ([]chat.Message, error) {
	id, _ := chat.SecretNumber(q.Chat)
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.chats[id]
	if x == nil {
		return nil, errGone
	}
	var out []chat.Message
	for i := len(x.Messages) - 1; i >= 0 && len(out) < q.Limit; i-- {
		if m := s.message(x, &x.Messages[i]); q.Matches(&m) {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *secrets) markRead(ctx context.Context, chatID int64, upTo int) error {
	var date int64
	var in tg.InputEncryptedChat
	if err := s.with(ctx, chatID, func(x *secret.Chat) (secret.News, error) {
		in = s.peer(x)
		if date = x.Read(upTo, time.Now()); x.Status != secret.Ready {
			date = 0
		}
		return secret.News{}, nil
	}); err != nil || date == 0 {
		return err
	}
	_, err := s.c.api.MessagesReadEncryptedHistory(ctx, &tg.MessagesReadEncryptedHistoryRequest{Peer: in, MaxDate: int(date)})
	return err
}

func (s *secrets) typing(ctx context.Context, chatID int64) error {
	var in tg.InputEncryptedChat
	open := false
	if err := s.look(chatID, func(x *secret.Chat) { in, open = s.peer(x), x.Status == secret.Ready }); err != nil {
		return err
	} else if !open {
		return errGone
	}
	_, err := s.c.api.MessagesSetEncryptedTyping(ctx, &tg.MessagesSetEncryptedTypingRequest{Peer: in, Typing: true})
	return err
}

func (s *secrets) mute(ctx context.Context, chatID int64, until time.Time) error {
	err := s.with(ctx, chatID, func(x *secret.Chat) (secret.News, error) {
		if x.Muted = 0; !until.IsZero() {
			x.Muted = until.Unix()
		}
		return secret.News{}, nil
	})
	if err != nil {
		return err
	}
	return s.c.emit(ctx, chat.MuteChanged{ChatID: chatID, Muted: until.After(time.Now())})
}
