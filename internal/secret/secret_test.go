package secret

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"crypto/aes"
	"crypto/sha1"

	"github.com/gotd/ige"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/crypto"
	"github.com/gotd/td/tg/e2e"
)

const prime = "C71CAEB9C6B1C9048E6C522F70F13F73980D40238E3E21C14934D037563D930F48198A0AA7C14058229493D22530F4DBFA336F6E0AC925139543AED44CCE7C3720FD51F69458705AC68CD4FE6B6B13ABDC9746512969328454F18FAF8C595F642477FE96BB2A941D5BCD1D4AC8CC49880708FA9B378E3C4F3A9060BEE67CF9A4A4A695811051907E162753B56B0F6B410DBA74D8A84B2A14B3144E0EF1284754FD17ED950D5965B4B9DD46582DB1178D169C6BC465B0D6FF9CA3928FEF5B9AE4E418FC15E83EBEA0F87FA9FF5EED70050DED2849F47BF959D956850CE929851F0D8115F635B105EE2E4E15D04B2454BF6F4FADF034B10403119CD8E3B92FCC5B"

var start = time.Unix(1_700_000_000, 0)

func params(t *testing.T) Params {
	p, err := hex.DecodeString(prime)
	if err != nil {
		t.Fatal(err)
	}
	return Params{G: 3, P: p}
}

// pair returns both sides of a new chat.
func pair(t *testing.T) (a, b *Chat) {
	t.Helper()
	p := params(t)
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	a, b = New(5, 1, 20, true, start), New(5, 2, 10, false, start)
	a.Params, b.Params = p, p
	ownA, pubA, err := p.Make(bytes.Repeat([]byte{9}, 256))
	if err != nil {
		t.Fatal(err)
	}
	ownB, pubB, err := p.Make(nil)
	if err != nil {
		t.Fatal(err)
	}
	keyA, err := p.Key(ownA, pubB)
	if err != nil {
		t.Fatal(err)
	}
	keyB, err := p.Key(ownB, pubA)
	if err != nil || !bytes.Equal(keyA, keyB) {
		t.Fatal("the keys differ", err)
	}
	if _, err := a.Begin(keyA, start); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Begin(keyB, start); err != nil {
		t.Fatal(err)
	}
	return a, b
}

// flush encrypts all that waits to be sent.
func flush(t *testing.T, c *Chat) (out []Raw) {
	t.Helper()
	for e := c.Next(); e != nil; e = c.Next() {
		data, err := c.Seal(e)
		if err != nil {
			t.Fatal(err)
		}
		if len(data)%16 != 24%16 {
			t.Fatal("bad size", len(data))
		}
		out = append(out, Raw{Data: data, File: e.File, Date: start.Unix()})
		c.Sent(e.Seq, start.Unix(), nil)
	}
	return out
}

func give(t *testing.T, c *Chat, list []Raw) (n News) {
	t.Helper()
	for _, r := range list {
		got, err := c.Receive(r, start)
		if err != nil {
			t.Fatal(err)
		}
		n.New = append(n.New, got.New...)
		n.Gone = append(n.Gone, got.Gone...)
	}
	return n
}

// settle lets both sides talk until they have nothing more to say.
func settle(t *testing.T, a, b *Chat) {
	t.Helper()
	for range 50 {
		x, y := flush(t, a), flush(t, b)
		if len(x)+len(y) == 0 {
			return
		}
		give(t, b, x)
		give(t, a, y)
	}
	t.Fatal("they never stop talking")
}

func say(t *testing.T, c *Chat, text string) Message {
	t.Helper()
	m, err := c.Write(Message{Text: text}, nil, start)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func texts(c *Chat, out bool) (list []string) {
	for _, m := range c.Messages {
		if m.Out == out && m.Service == "" {
			list = append(list, m.Text)
		}
	}
	return list
}

func TestTalking(t *testing.T) {
	a, b := pair(t)
	if len(a.Picture) != 36 || !bytes.Equal(a.Picture, b.Picture) {
		t.Fatal("the pictures of the key differ")
	}
	settle(t, a, b)
	if a.TheirLayer != Layer || b.TheirLayer != Layer {
		t.Error("layers", a.TheirLayer, b.TheirLayer)
	}
	first := say(t, a, "hello")
	settle(t, a, b)
	if _, err := b.Write(Message{Text: "hi there", Reply: first.Random, Entities: []Entity{{Kind: "bold", From: 0, N: 2}, {Kind: "spoiler", From: 3, N: 5}}}, nil, start); err != nil {
		t.Fatal(err)
	}
	settle(t, a, b)
	got := a.Messages[len(a.Messages)-1]
	if got.Text != "hi there" || a.ByRandom(got.Reply) != first.ID || len(got.Entities) != 2 || got.Out || got.Pending {
		t.Errorf("%+v", got)
	}
	if a.Unread() != 1 || a.Read(got.ID, start) == 0 || a.Unread() != 0 || a.Read(got.ID, start) != 0 {
		t.Error("reading doesn't count right")
	}
	// Both sides learn what the other got, and forget it.
	say(t, a, "x")
	settle(t, a, b)
	if len(b.Log) > 1 {
		t.Errorf("%d entries kept", len(b.Log))
	}
}

// TestBadNetwork loses nothing for good, but delivers in any order, twice, and
// sometimes only after being asked again, with restarts in between.
func TestBadNetwork(t *testing.T) {
	for seed := range int64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewSource(seed))
			a, b := pair(t)
			store, err := OpenStore(t.TempDir(), bytes.Repeat([]byte{1}, 32))
			if err != nil {
				t.Fatal(err)
			}
			firstKey := append([]byte(nil), a.Key...)
			var toA, toB []Raw
			var saidA, saidB []string
			lossy := true
			deliver := func(q *[]Raw, c *Chat) {
				if len(*q) == 0 {
					return
				}
				i := r.Intn(min(4, len(*q)))
				m := (*q)[i]
				if r.Intn(10) != 0 { // else it comes again later
					*q = slices.Delete(*q, i, i+1)
				}
				if lossy && r.Intn(12) == 0 {
					return
				}
				if _, err := c.Receive(m, start); err != nil {
					t.Fatal(err)
				}
			}
			for i := range 700 {
				switch r.Intn(6) {
				case 0:
					saidA = append(saidA, say(t, a, fmt.Sprint("a", i)).Text)
				case 1:
					saidB = append(saidB, say(t, b, fmt.Sprint("b", i)).Text)
				case 2:
					toB = append(toB, flush(t, a)...)
				case 3:
					toA = append(toA, flush(t, b)...)
				case 4:
					deliver(&toA, a)
					deliver(&toA, a)
				case 5:
					deliver(&toB, b)
					deliver(&toB, b)
				}
				if i%97 == 0 { // a restart
					if err := store.Save(a); err != nil {
						t.Fatal(err)
					}
					list, err := store.Load()
					if err != nil || len(list) != 1 {
						t.Fatal(err)
					}
					a = list[0]
				}
			}
			lossy = false
			for i := 0; i < 50 || len(toA)+len(toB) > 0; i++ {
				toB, toA = append(toB, flush(t, a)...), append(toA, flush(t, b)...)
				deliver(&toA, a)
				deliver(&toB, b)
			}
			// What was lost at the very end is only noticed with the next message.
			for range 60 {
				saidA, saidB = append(saidA, say(t, a, "end").Text), append(saidB, say(t, b, "end").Text)
				settle(t, a, b)
			}
			if got := texts(b, false); !slices.Equal(got, saidA) {
				t.Errorf("b has %d of %d", len(got), len(saidA))
			}
			if got := texts(a, false); !slices.Equal(got, saidB) {
				t.Errorf("a has %d of %d", len(got), len(saidB))
			}
			if !bytes.Equal(a.Key, b.Key) || bytes.Equal(a.Key, firstKey) {
				t.Error("the key wasn't changed on both sides")
			}
			if !bytes.Equal(a.Picture, Picture(firstKey)) {
				t.Error("the picture changed")
			}
		})
	}
}

func TestBothChangeTheKey(t *testing.T) {
	for range 6 {
		a, b := pair(t)
		settle(t, a, b)
		old := append([]byte(nil), a.Key...)
		a.KeyUsed, b.KeyUsed = maxKeyUse+1, maxKeyUse+1
		say(t, a, "1")
		say(t, b, "2")
		if a.Exchange == nil || b.Exchange == nil {
			t.Fatal("nobody began")
		}
		settle(t, a, b)
		if bytes.Equal(a.Key, old) || !bytes.Equal(a.Key, b.Key) || a.Exchange != nil || b.Exchange != nil || a.OldKey != nil || b.OldKey != nil {
			t.Fatal("the change isn't complete")
		}
		say(t, a, "3")
		settle(t, a, b)
		if got := texts(b, false); !slices.Equal(got, []string{"1", "3"}) {
			t.Fatal(got)
		}
	}
	a, _ := pair(t)
	if _, err := a.Write(Message{Text: "x"}, nil, start.Add(8*24*time.Hour)); err != nil || a.Exchange == nil {
		t.Error("an old key stays", err)
	}
}

func TestForgeries(t *testing.T) {
	a, b := pair(t)
	settle(t, a, b)
	say(t, a, "pay 10 to Bo")
	raw := flush(t, a)[0]
	before := len(b.Messages)
	for i := range raw.Data {
		bad := append([]byte(nil), raw.Data...)
		bad[i] ^= 1
		if _, err := b.Receive(Raw{Data: bad}, start); err != nil {
			t.Fatal("a stranger can end the chat", err)
		}
	}
	for n := range len(raw.Data) {
		if _, err := b.Receive(Raw{Data: raw.Data[:n]}, start); err != nil {
			t.Fatal(err)
		}
	}
	if len(b.Messages) != before {
		t.Fatal("took a changed message")
	}
	// Sent back to where it came from.
	if _, err := a.Receive(raw, start); err != nil || len(texts(a, false)) != 0 {
		t.Fatal("took its own message", err)
	}
	give(t, b, []Raw{raw, raw, raw})
	if got := texts(b, false); len(got) != 1 {
		t.Fatal("repeated messages count", got)
	}
}

// forge writes a message with any numbers, as a broken app with the key would.
func forge(t *testing.T, from *Chat, in, out int, m e2e.DecryptedMessageClass) Raw {
	t.Helper()
	l := e2e.DecryptedMessageLayer{RandomBytes: make([]byte, 15), Layer: 144, InSeqNo: in, OutSeqNo: out, Message: m}
	var b bin.Buffer
	if err := l.Encode(&b); err != nil {
		t.Fatal(err)
	}
	data, err := seal(from.Key, from.Started, b.Buf)
	if err != nil {
		t.Fatal(err)
	}
	return Raw{Data: data}
}

func TestWrongCounters(t *testing.T) {
	text := &e2e.DecryptedMessage{RandomID: 1, Message: "x"}
	resend := func(from, to int) e2e.DecryptedMessageClass {
		return &e2e.DecryptedMessageService{Action: &e2e.DecryptedMessageActionResend{StartSeqNo: from, EndSeqNo: to}}
	}
	// a started the chat: its out is odd and its in is even. Each side has sent
	// one message, the one about the layer.
	for name, x := range map[string]struct {
		in, out int
		m       e2e.DecryptedMessageClass
		ok      bool
	}{
		"right":            {2, 3, text, true},
		"out parity":       {2, 2, text, false},
		"in parity":        {3, 3, text, false},
		"negative":         {-2, 3, text, false},
		"never sent":       {40, 3, text, false},
		"goes back":        {0, 3, text, false},
		"resend":           {2, 3, resend(0, 0), true},
		"resend parity":    {2, 3, resend(1, 1), false},
		"resend future":    {2, 3, resend(0, 60), false},
		"resend backwards": {2, 3, resend(2, 0), false},
		"commit":           {2, 3, &e2e.DecryptedMessageService{Action: &e2e.DecryptedMessageActionCommitKey{}}, false},
		"accept":           {2, 3, &e2e.DecryptedMessageService{Action: &e2e.DecryptedMessageActionAcceptKey{}}, false},
		"weak key":         {2, 3, &e2e.DecryptedMessageService{Action: &e2e.DecryptedMessageActionRequestKey{GA: []byte{1}}}, false},
	} {
		a, b := pair(t)
		give(t, b, flush(t, a))
		give(t, a, flush(t, b))
		b.Acked = 1
		b.Log = append(b.Log, Entry{Seq: 0, Sent: true})
		_, err := b.Receive(forge(t, a, x.in, x.out, x.m), start)
		if fatal := (Fatal{}); x.ok != (err == nil) || err != nil && !errors.As(err, &fatal) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOldEncryption(t *testing.T) {
	a, b := pair(t)
	l := e2e.DecryptedMessageLayer{RandomBytes: make([]byte, 15), Layer: 46, InSeqNo: 0, OutSeqNo: 1, Message: &e2e.DecryptedMessage46{RandomID: 1, Message: "from an old app"}}
	var body bin.Buffer
	if err := l.Encode(&body); err != nil {
		t.Fatal(err)
	}
	plain := append(binary.LittleEndian.AppendUint32(nil, uint32(len(body.Buf))), body.Buf...)
	sum := sha1.Sum(plain)
	msgKey := bin.Int128(sum[4:])
	plain = append(plain, make([]byte, (16-len(plain)%16)%16)...)
	key, iv := crypto.OldKeys(crypto.Key(a.Key), msgKey, crypto.Client)
	block, _ := aes.NewCipher(key[:])
	out := append(binary.LittleEndian.AppendUint64(nil, uint64(Fingerprint(a.Key))), msgKey[:]...)
	sealed := make([]byte, len(plain))
	ige.EncryptBlocks(block, iv[:], sealed, plain)
	raw := Raw{Data: append(out, sealed...)}

	strict := *b
	strict.Second = true
	give(t, &strict, []Raw{raw})
	if len(texts(&strict, false)) != 0 {
		t.Error("took the old encryption after the new one was used")
	}
	give(t, b, []Raw{raw})
	if got := texts(b, false); len(got) != 1 || got[0] != "from an old app" {
		t.Error(got)
	}
}

func TestDeletingAndTimers(t *testing.T) {
	a, b := pair(t)
	settle(t, a, b)
	m := say(t, a, "oops")
	say(t, a, "stays")
	a.Delete([]int{m.ID})
	for _, e := range a.Log {
		if bytes.Contains(e.Data, []byte("oops")) {
			t.Error("a deleted message is still going to be sent")
		}
	}
	settle(t, a, b)
	if got := texts(b, false); !slices.Equal(got, []string{"stays"}) {
		t.Error(got)
	}
	x := say(t, b, "gone soon")
	settle(t, a, b)
	b.Delete([]int{x.ID})
	settle(t, a, b)
	if got := texts(a, false); len(got) != 0 {
		t.Error(got)
	}

	a.SetTimer(5, start)
	settle(t, a, b)
	if b.Timer != 5 {
		t.Fatal("no timer")
	}
	m = say(t, b, "read me")
	settle(t, a, b)
	if _, next := a.Expire(start.Add(time.Hour)); next != 0 || len(texts(a, false)) != 1 {
		t.Error("an unread message is gone")
	}
	date := a.Read(a.LastID, start)
	if date == 0 {
		t.Error("nothing to tell the server")
	}
	if n := b.TheyRead(date, start); !n.Read || b.ReadOut != m.ID {
		t.Error("not read")
	}
	for _, c := range []*Chat{a, b} {
		if _, next := c.Expire(start.Add(4 * time.Second)); next != start.Unix()+5 {
			t.Error("gone too soon")
		}
		c.Expire(start.Add(5 * time.Second))
		if strings.Contains(fmt.Sprint(c.Messages), "read me") {
			t.Error("still there")
		}
	}

	a.Clear(true)
	settle(t, a, b)
	if len(b.Messages) != 0 {
		t.Error("not cleared", b.Messages)
	}
}

func TestRefused(t *testing.T) {
	a, b := pair(t)
	settle(t, a, b)
	say(t, a, "too long")
	say(t, a, "fine")
	if n := a.Refuse(a.Next().Seq); len(n.Gone) != 1 {
		t.Error(n)
	}
	settle(t, a, b)
	if got := texts(b, false); !slices.Equal(got, []string{"fine"}) {
		t.Error(got)
	}
}

func TestEarlyMessages(t *testing.T) {
	a, b := pair(t)
	key := b.Key
	b = New(5, 2, 10, false, start)
	b.Params = a.Params
	say(t, a, "already?")
	give(t, b, flush(t, a))
	n, err := b.Begin(key, start)
	if err != nil || len(n.New) != 2 || n.New[1].Text != "already?" {
		t.Error(n, err)
	}
}

func TestMediaMessages(t *testing.T) {
	a, b := pair(t)
	key, iv, _ := FileKey()
	for _, layer := range []int{73, 144} {
		a.TheirLayer = layer
		for _, d := range []Media{
			{Kind: Photo, W: 3, H: 4, Thumb: []byte{1}, ThumbW: 1, ThumbH: 1, Mime: "image/jpeg"},
			{Kind: Video, W: 3, H: 4, Duration: 7, Mime: "video/mp4"},
			{Kind: Voice, Duration: 7, Mime: "audio/ogg"},
			{Kind: Doc, Name: "a.pdf", Mime: "application/pdf"},
		} {
			d.Key, d.IV, d.Size = key, iv, 100
			if _, err := a.Write(Message{Text: "caption", Media: &d}, nil, start); err != nil {
				t.Fatal(err)
			}
			e := a.Next()
			for ; e.Service; e = a.Next() {
				give(t, b, []Raw{{Data: must(a.Seal(e))}})
				a.Sent(e.Seq, 0, nil)
			}
			file := &File{ID: 4, Hash: 5, Size: 112, DC: 2}
			raw := must(a.Seal(e))
			a.Sent(e.Seq, start.Unix(), file)
			give(t, b, []Raw{{Data: raw, File: file}})
			got := b.Messages[len(b.Messages)-1]
			if got.Text != "caption" || got.Media == nil {
				t.Fatalf("%+v", got)
			}
			if m := *got.Media; m.Kind != d.Kind || m.Name != d.Name || m.W != d.W || m.Duration != d.Duration || m.Size != 100 || !bytes.Equal(m.Key, key) || m.File == nil || m.File.ID != 4 {
				t.Errorf("%d: %+v", layer, m)
			}
		}
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func TestFiles(t *testing.T) {
	for _, n := range []int{0, 1, 15, 16, 17, 64 << 10, 64<<10 + 5, 300_001} {
		data := make([]byte, n)
		rand.New(rand.NewSource(1)).Read(data)
		key, iv, err := FileKey()
		if err != nil {
			t.Fatal(err)
		}
		r, err := SealFile(iotest.HalfReader(bytes.NewReader(data)), key, iv)
		if err != nil {
			t.Fatal(err)
		}
		sealed, err := io.ReadAll(r)
		if err != nil || int64(len(sealed)) != SealedSize(int64(n)) {
			t.Fatal(len(sealed), err)
		}
		// Not by our own way of doing it in pieces.
		if n > 0 {
			block, _ := aes.NewCipher(key)
			plain := make([]byte, len(sealed))
			ige.DecryptBlocks(block, iv, plain, sealed)
			if !bytes.Equal(plain[:n], data) {
				t.Fatal("wrongly encrypted")
			}
		}
		var out bytes.Buffer
		u, err := UnsealFile(&out, key, iv, int64(n))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(u, iotest.OneByteReader(bytes.NewReader(sealed))); err != nil || u.Close() != nil || !bytes.Equal(out.Bytes(), data) {
			t.Fatal("wrongly decrypted", n, err)
		}
		if n > 16 {
			u, _ = UnsealFile(io.Discard, key, iv, int64(n))
			u.Write(sealed[:n/2])
			if u.Close() == nil {
				t.Error("half a file is enough")
			}
		}
	}
}

func TestStore(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{7}, 32)
	s, err := OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := pair(t)
	a.Name = "Hana"
	say(t, a, "nobody may read this")
	if err := s.Save(a); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(s.path(5))
	for _, x := range [][]byte{[]byte("nobody"), []byte("Hana"), a.Key[:16]} {
		if bytes.Contains(raw, x) {
			t.Error("readable on disk")
		}
	}
	if info, _ := os.Stat(s.path(5)); info.Mode().Perm() != 0o600 {
		t.Error("others may read it")
	}
	// Under another number, changed, and with another key.
	os.WriteFile(s.path(6), raw, 0o600)
	changed := append([]byte(nil), raw...)
	changed[len(changed)/2] ^= 1
	os.WriteFile(s.path(7), changed, 0o600)
	list, err := s.Load()
	if len(list) != 1 || err == nil || strings.Count(err.Error(), "\n") != 1 {
		t.Error(len(list), err)
	}
	other, _ := OpenStore(dir, make([]byte, 32))
	if list, err := other.Load(); len(list) != 0 || err == nil {
		t.Error("opened without the key")
	}
	if !HasChats(dir) || s.Remove(5) != nil || s.Remove(5) != nil {
		t.Error("can't remove")
	}
}

func FuzzReceive(f *testing.F) {
	key := bytes.Repeat([]byte{3}, 256)
	f.Add([]byte{1, 2, 3, 4})
	f.Fuzz(func(t *testing.T, body []byte) {
		c := New(1, 1, 1, false, start)
		c.Status, c.Key = Ready, key
		var b bin.Buffer
		b.PutID(e2e.DecryptedMessageLayerTypeID)
		b.PutBytes(make([]byte, 15))
		b.PutInt(144)
		b.PutInt(0)
		b.PutInt(1)
		b.Put(body[:len(body)/4*4])
		raw, err := seal(key, true, b.Buf)
		if err != nil {
			t.Fatal(err)
		}
		c.Receive(Raw{Data: raw}, start)
	})
}
