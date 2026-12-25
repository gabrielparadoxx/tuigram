package secret

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"slices"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg/e2e"
)

const (
	// Layer is the version of the messages we understand, and firstLayer what
	// every app of the last years does.
	Layer      = 144
	firstLayer = 73
	// These versions brought more kinds of formatting, and big files.
	layerStrike, layerBigFiles, layerSpoiler = 101, 143, 144

	// A key is replaced after this many messages or this time, so that a stolen
	// one doesn't open older messages.
	maxKeyUse = 100
	maxKeyAge = 7 * 24 * time.Hour
	// maxHeld is how many messages wait for a missing one.
	maxHeld = 1000
)

// Status is how far a chat got.
type Status int

const (
	Waiting Status = iota // for the other side to accept
	Asked                 // the other side waits for us
	Ready
	Ended
)

// Fatal is an error after which the chat has to end: the messages don't fit
// together, by a mistake or because someone changed them.
type Fatal struct{ why string }

func (f Fatal) Error() string { return f.why }

// Chat is one side of a secret chat, with all its messages. They are nowhere
// else, so it has to be saved after each change.
type Chat struct {
	ID         int
	AccessHash int64
	User       int64
	Name       string // of the user, if nothing better is known
	Started    bool   // by us
	Status     Status
	Since      int64

	Params   Params
	Own      []byte `json:",omitempty"` // our secret number, until there is a key
	Public   []byte `json:",omitempty"` // theirs, until we accept
	Key      []byte `json:",omitempty"`
	OldKey   []byte `json:",omitempty"` // for what is still on its way
	Picture  []byte
	KeySince int64
	KeyUsed  int
	Exchange *Exchange `json:",omitempty"`

	// TheirLayer is the newest version they told us about.
	TheirLayer int
	// Second is set once they used the second version of the protocol.
	Second bool

	// In and Out count the messages we got and sent. Acked is how many of
	// ours they got.
	In, Out, Acked int
	// Held came too early, and AskedUpTo is what we asked to be sent again.
	Held      []Held
	AskedUpTo int
	AskedAt   int // how many were held then
	// Log has what we sent until they got it, and what we still have to send.
	Log []Entry
	// Early came before there was a key.
	Early []Raw

	Timer    int // seconds, 0 is off
	Messages []Message
	LastID   int
	ReadIn   int // the newest we have seen
	ReadOut  int // the newest of ours they have read
	Muted    int64

	news News
}

// Exchange is a change of the key.
type Exchange struct {
	ID       int64
	Own      []byte
	Accepted bool   // we accepted theirs, and wait for them to use it
	Key      []byte // the new one, once known
}

// Raw is an encrypted message as the server sent it.
type Raw struct {
	Data []byte
	File *File
	Date int64
}

// Held is a decrypted message waiting for its turn.
type Held struct {
	Seq, Acked, Layer int
	Data              []byte
	File              *File
	Date              int64
	Print             int64
	Done              bool // handled ahead of its turn
}

// Entry is a message of ours, as the protocol counts them.
type Entry struct {
	Seq, In, Layer int
	Random         int64
	Service        bool
	Data           []byte
	Print          int64 // of the key it belongs to
	Sent           bool
	File           *File   `json:",omitempty"`
	Upload         *Upload `json:",omitempty"`
	Msg            int     // the one it shows as, or 0
}

// Upload is a file on the server which isn't in a message yet.
type Upload struct {
	ID    int64
	Parts int
	MD5   string // empty for big files
	Print int
}

// News is what a change means for the person.
type News struct {
	New     []Message
	Gone    []int
	Cleared bool
	Read    bool // ReadOut changed
}

func (c *Chat) take() News {
	n := c.news
	c.news = News{}
	return n
}

// New is a chat which either side just asked for.
func New(id int, hash, user int64, started bool, now time.Time) *Chat {
	c := &Chat{ID: id, AccessHash: hash, User: user, Started: started, TheirLayer: firstLayer, Since: now.Unix()}
	if !started {
		c.Status = Asked
	}
	return c
}

// Begin sets the first key and tells the other side what we understand.
func (c *Chat) Begin(key []byte, now time.Time) (News, error) {
	c.Key, c.Picture, c.KeySince, c.Status = key, Picture(key), now.Unix(), Ready
	c.Own, c.Public = nil, nil
	c.service(&e2e.DecryptedMessageActionNotifyLayer{Layer: Layer})
	c.note(Message{Service: NoteStarted, Date: now.Unix()})
	early := c.Early
	c.Early = nil
	for _, r := range early {
		if err := c.receive(r, now); err != nil {
			return c.take(), err
		}
	}
	return c.take(), nil
}

// End forgets the keys. The messages stay to be read.
func (c *Chat) End(why string, now time.Time) News {
	c.Status = Ended
	c.Key, c.OldKey, c.Own, c.Exchange = nil, nil, nil, nil
	c.Held, c.Log, c.Early = nil, nil, nil
	if why != "" {
		c.note(Message{Service: why, Date: now.Unix()})
	}
	return c.take()
}

// Sending.

func random() int64 {
	var b [8]byte
	rand.Read(b[:]) // never fails
	return int64(binary.LittleEndian.Uint64(b[:]))
}

// layer is the version both sides know.
func (c *Chat) layer() int { return min(Layer, max(firstLayer, c.TheirLayer)) }

func encode(m e2e.DecryptedMessageClass) []byte {
	var b bin.Buffer
	if err := m.Encode(&b); err != nil {
		panic(err) // only for our own mistakes
	}
	return b.Buf
}

// push puts something at the end of what we send. Its numbers never change
// after this.
func (c *Chat) push(m e2e.DecryptedMessageClass, id int64, service bool) *Entry {
	c.Log = append(c.Log, Entry{Seq: c.Out, In: c.In, Layer: c.layer(), Random: id, Service: service, Data: encode(m), Print: Fingerprint(c.Key)})
	c.Out++
	c.KeyUsed++
	return &c.Log[len(c.Log)-1]
}

func (c *Chat) service(a e2e.DecryptedMessageActionClass) {
	id := random()
	c.push(&e2e.DecryptedMessageService{RandomID: id, Action: a}, id, true)
}

// Next is the first thing which has to be sent, or nil.
func (c *Chat) Next() *Entry {
	if c.Status != Ready {
		return nil
	}
	for i := range c.Log {
		if !c.Log[i].Sent {
			return &c.Log[i]
		}
	}
	return nil
}

// number protects the counters from being mirrored back to us.
func number(raw int, odd bool) int {
	if odd {
		return 2*raw + 1
	}
	return 2 * raw
}

// Seal encrypts an entry for the way.
func (c *Chat) Seal(e *Entry) ([]byte, error) {
	noise := make([]byte, 31)
	if _, err := rand.Read(noise); err != nil {
		return nil, err
	}
	var b bin.Buffer
	b.PutID(e2e.DecryptedMessageLayerTypeID)
	b.PutBytes(noise)
	b.PutInt(e.Layer)
	b.PutInt(number(e.In, !c.Started))
	b.PutInt(number(e.Seq, c.Started))
	b.Put(e.Data)
	key := c.Key
	if c.OldKey != nil && e.Print == Fingerprint(c.OldKey) {
		key = c.OldKey
	}
	if len(key) != keySize {
		return nil, errors.New("this secret chat has no key")
	}
	return seal(key, c.Started, b.Buf)
}

// Sent notes that the server has an entry.
func (c *Chat) Sent(seq int, date int64, file *File) {
	for i := range c.Log {
		e := &c.Log[i]
		if e.Seq != seq {
			continue
		}
		e.Sent, e.Upload = true, nil
		if file != nil {
			e.File = file
		}
		if m := c.Message(e.Msg); m != nil && m.Pending {
			m.Pending = false
			if date != 0 {
				m.Date = date
			}
			if m.Media != nil && file != nil {
				m.Media.File = file
			}
		}
	}
	c.forgetAcked()
}

// Refuse replaces an entry the server doesn't want. The counters have to go on
// without a gap, so it becomes a message about nothing.
func (c *Chat) Refuse(seq int) News {
	for i := range c.Log {
		if e := &c.Log[i]; e.Seq == seq {
			if e.Msg != 0 {
				c.drop(func(m *Message) bool { return m.ID == e.Msg })
			}
			c.blank(e)
		}
	}
	return c.take()
}

// blank removes the text of an entry, which then only deletes itself.
func (c *Chat) blank(e *Entry) {
	clear(e.Data)
	e.Data = encode(&e2e.DecryptedMessageService{RandomID: e.Random, Action: &e2e.DecryptedMessageActionDeleteMessages{RandomIDs: []int64{e.Random}}})
	e.Service, e.File, e.Upload, e.Msg = true, nil, nil, 0
}

func (c *Chat) forgetAcked() {
	c.Log = slices.DeleteFunc(c.Log, func(e Entry) bool { return e.Sent && e.Seq < c.Acked })
}

// Receiving.

// Receive takes a message from the server.
func (c *Chat) Receive(r Raw, now time.Time) (News, error) {
	if c.Status == Waiting || c.Status == Asked {
		if len(c.Early) < maxHeld {
			c.Early = append(c.Early, r)
		}
		return News{}, nil
	}
	if c.Status == Ended {
		return News{}, nil
	}
	err := c.receive(r, now)
	return c.take(), err
}

func (c *Chat) receive(r Raw, now time.Time) error {
	if len(r.Data) < 8 {
		return nil
	}
	keys := [][]byte{c.Key, c.OldKey}
	if x := c.Exchange; x != nil && x.Accepted {
		keys = append(keys, x.Key)
	}
	print := int64(binary.LittleEndian.Uint64(r.Data))
	i := slices.IndexFunc(keys, func(k []byte) bool { return len(k) == keySize && Fingerprint(k) == print })
	if i < 0 {
		return nil // not for any key we have
	}
	data, old, err := unseal(keys[i], !c.Started, r.Data, !c.Second)
	if err != nil {
		return nil
	}

	b := bin.Buffer{Buf: data}
	if b.ConsumeID(e2e.DecryptedMessageLayerTypeID) != nil {
		return nil // from before there were versions
	}
	noise, err := b.Bytes()
	if err != nil || len(noise) < 15 {
		return nil
	}
	h := Held{File: r.File, Date: r.Date, Print: print}
	var in, out int
	for _, x := range []*int{&h.Layer, &in, &out} {
		if *x, err = b.Int(); err != nil {
			return nil
		}
	}
	// Only someone with the key could have written this, so from here on
	// anything odd is a reason to stop.
	if in < 0 || out < 0 || (in%2 == 1) != c.Started || (out%2 == 1) == c.Started {
		return Fatal{"the counters of a message are wrong"}
	}
	h.Seq, h.Acked, h.Data = out/2, in/2, append([]byte(nil), b.Buf...)
	if h.Acked > c.Out {
		return Fatal{"a message answers one that was never sent"}
	}
	if !old {
		c.Second = true
	}

	switch {
	case h.Seq < c.In:
		return nil // a repeated one
	case h.Seq > c.In:
		if slices.ContainsFunc(c.Held, func(x Held) bool { return x.Seq == h.Seq }) {
			return nil
		}
		if len(c.Held) >= maxHeld {
			return Fatal{"too many messages are missing"}
		}
		// The other side may be stuck the same way, so a request to send
		// something again can't wait for its turn.
		if a, ok := action(h.Data).(*e2e.DecryptedMessageActionResend); ok {
			if err := c.again(a); err != nil {
				return err
			}
			h.Done = true
		}
		c.Held = append(c.Held, h)
		slices.SortFunc(c.Held, func(a, b Held) int { return a.Seq - b.Seq })
		c.askAgain()
		return nil
	}
	if err := c.accept(h, now); err != nil {
		return err
	}
	for len(c.Held) > 0 && c.Held[0].Seq <= c.In {
		next := c.Held[0]
		c.Held = c.Held[1:]
		if next.Seq < c.In {
			continue
		}
		if err := c.accept(next, now); err != nil {
			return err
		}
	}
	if len(c.Held) > 0 {
		c.askAgain()
	} else {
		c.Held = nil
	}
	return nil
}

// askAgain asks for what is missing before the first held message. It only
// repeats that once twice as many are waiting, as both sides could otherwise
// keep each other busy.
func (c *Chat) askAgain() {
	if c.AskedUpTo > c.In && len(c.Held) < 2*c.AskedAt {
		return
	}
	last := c.Held[0].Seq - 1
	c.AskedUpTo, c.AskedAt = last+1, len(c.Held)
	c.service(&e2e.DecryptedMessageActionResend{StartSeqNo: number(c.In, !c.Started), EndSeqNo: number(last, !c.Started)})
}

// again sends what the other side is missing.
func (c *Chat) again(a *e2e.DecryptedMessageActionResend) error {
	from, to := a.StartSeqNo, a.EndSeqNo
	if from < 0 || to < from || (from%2 == 1) != c.Started || (to%2 == 1) != c.Started || to/2 >= c.Out {
		return Fatal{"they asked for messages which don't exist"}
	}
	// Those which aren't in the log any more have arrived since.
	for i := range c.Log {
		if e := &c.Log[i]; e.Seq >= from/2 && e.Seq <= to/2 {
			e.Sent = false
		}
	}
	return nil
}

func action(data []byte) e2e.DecryptedMessageActionClass {
	m, err := e2e.DecodeDecryptedMessage(&bin.Buffer{Buf: append([]byte(nil), data...)})
	if err != nil {
		return nil
	}
	if s, ok := m.(*e2e.DecryptedMessageService); ok {
		return s.Action
	}
	return nil
}

// accept handles the next message in order.
func (c *Chat) accept(h Held, now time.Time) error {
	if h.Acked < c.Acked {
		return Fatal{"the messages are in the wrong order"}
	}
	c.In++
	c.Acked = h.Acked
	c.KeyUsed++
	c.forgetAcked()
	if h.Layer > c.TheirLayer {
		c.TheirLayer = h.Layer
	}
	// They use the new key and nothing older is missing: the old one is done.
	if c.OldKey != nil && h.Print == Fingerprint(c.Key) && len(c.Held) == 0 {
		clear(c.OldKey)
		c.OldKey = nil
	}
	if h.Done {
		return nil
	}
	m, err := e2e.DecodeDecryptedMessage(&bin.Buffer{Buf: h.Data})
	if err != nil {
		c.receiveNew(Message{Random: random(), Date: h.Date, Media: &Media{Kind: Unknown}}) // from a newer app
		return nil
	}
	if s, ok := m.(*e2e.DecryptedMessageService); ok {
		return c.do(s.Action, h.Date, now)
	}
	msg, ok := read(m)
	if !ok {
		msg = Message{Random: random(), Media: &Media{Kind: Unknown}}
	}
	msg.Date = h.Date
	if msg.Media != nil {
		msg.Media.File = h.File
	}
	if c.byRandom(msg.Random) == nil {
		c.receiveNew(msg)
	}
	c.renewKey(now)
	return nil
}

func (c *Chat) do(a e2e.DecryptedMessageActionClass, date int64, now time.Time) error {
	switch a := a.(type) {
	case *e2e.DecryptedMessageActionSetMessageTTL:
		c.Timer = max(0, a.TTLSeconds)
		c.note(Message{Service: NoteTimer, Arg: c.Timer, Date: date})
	case *e2e.DecryptedMessageActionReadMessages:
		for i := range c.Messages {
			if m := &c.Messages[i]; m.Out && slices.Contains(a.RandomIDs, m.Random) {
				m.light(now)
			}
		}
	case *e2e.DecryptedMessageActionDeleteMessages:
		c.drop(func(m *Message) bool { return m.Service == "" && slices.Contains(a.RandomIDs, m.Random) })
	case *e2e.DecryptedMessageActionScreenshotMessages:
		c.note(Message{Service: NoteScreenshot, Date: date})
	case *e2e.DecryptedMessageActionFlushHistory:
		c.empty()
	case *e2e.DecryptedMessageActionNotifyLayer:
		c.TheirLayer = max(c.TheirLayer, a.Layer)
	case *e2e.DecryptedMessageActionResend:
		return c.again(a)
	case *e2e.DecryptedMessageActionRequestKey, *e2e.DecryptedMessageActionAcceptKey, *e2e.DecryptedMessageActionCommitKey, *e2e.DecryptedMessageActionAbortKey:
		return c.exchange(a, now)
	}
	return nil // nothing to do, or a kind we don't know
}

// Changing the key. One side proposes a number, the other accepts with its own,
// and the first then commits to the new key.

func (c *Chat) renewKey(now time.Time) {
	old := now.Sub(time.Unix(c.KeySince, 0)) > maxKeyAge && c.KeyUsed > 0
	if c.Status != Ready || c.Exchange != nil || c.OldKey != nil || c.KeyUsed <= maxKeyUse && !old {
		return
	}
	own, public, err := c.Params.Make(nil)
	if err != nil {
		return // with the next message
	}
	c.Exchange = &Exchange{ID: random(), Own: own}
	c.service(&e2e.DecryptedMessageActionRequestKey{ExchangeID: c.Exchange.ID, GA: public})
}

func (c *Chat) use(key []byte, now time.Time) {
	c.Key, c.KeySince, c.KeyUsed, c.Exchange = key, now.Unix(), 0, nil
}

func (c *Chat) exchange(a e2e.DecryptedMessageActionClass, now time.Time) error {
	x := c.Exchange
	switch a := a.(type) {
	case *e2e.DecryptedMessageActionRequestKey:
		if x != nil {
			switch {
			case x.Accepted:
				return Fatal{"a second change of the key began during the first"}
			case x.ID > a.ExchangeID:
				return nil // ours goes on, and they know
			case x.ID == a.ExchangeID:
				c.Exchange = nil
				return nil
			}
		}
		own, public, err := c.Params.Make(nil)
		if err != nil {
			return Fatal{err.Error()}
		}
		key, err := c.Params.Key(own, a.GA)
		if err != nil {
			return Fatal{"the number for a new key is unsafe"}
		}
		clear(own)
		c.Exchange = &Exchange{ID: a.ExchangeID, Accepted: true, Key: key}
		c.service(&e2e.DecryptedMessageActionAcceptKey{ExchangeID: a.ExchangeID, GB: public, KeyFingerprint: Fingerprint(key)})
	case *e2e.DecryptedMessageActionAcceptKey:
		if x == nil || x.Accepted || x.ID != a.ExchangeID {
			return Fatal{"they accepted a key nobody proposed"}
		}
		key, err := c.Params.Key(x.Own, a.GB)
		if err != nil {
			return Fatal{"the number for a new key is unsafe"}
		}
		if Fingerprint(key) != a.KeyFingerprint {
			return Fatal{"the new keys aren't the same"}
		}
		clear(x.Own)
		c.service(&e2e.DecryptedMessageActionCommitKey{ExchangeID: x.ID, KeyFingerprint: a.KeyFingerprint}) // still with the old one
		c.OldKey = c.Key
		c.use(key, now)
	case *e2e.DecryptedMessageActionCommitKey:
		if x == nil || !x.Accepted || x.ID != a.ExchangeID || Fingerprint(x.Key) != a.KeyFingerprint {
			return Fatal{"they changed to a key nobody accepted"}
		}
		// Everything before this has arrived, so the old key is done.
		clear(c.Key)
		c.use(x.Key, now)
		c.service(&e2e.DecryptedMessageActionNoop{}) // so that they can forget it too
	case *e2e.DecryptedMessageActionAbortKey:
		if x != nil && !x.Accepted && x.ID == a.ExchangeID {
			c.Exchange = nil
		}
	}
	return nil
}
