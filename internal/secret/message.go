package secret

import (
	"errors"
	"math"
	"slices"
	"time"

	"github.com/gotd/td/tg/e2e"
)

// Notes are messages which the app writes.
const (
	NoteAsked      = "asked"
	NoteStarted    = "started"
	NoteEnded      = "ended"
	NoteBroken     = "broken" // ended, as it wasn't safe any more
	NoteTimer      = "timer"  // Arg is the time
	NoteScreenshot = "screenshot"
)

// Message is a text or file, or a note.
type Message struct {
	ID      int
	Random  int64
	Out     bool
	Pending bool // not on the server yet
	Date    int64
	Text    string
	// Entities count in UTF-16, like Telegram does.
	Entities []Entity `json:",omitempty"`
	Reply    int64    `json:",omitempty"` // Random of another one
	Album    int64    `json:",omitempty"`
	Media    *Media   `json:",omitempty"`
	Service  string   `json:",omitempty"`
	Arg      int      `json:",omitempty"`
	// Timer is how long it stays once it was read, and Dies when it goes.
	Timer int   `json:",omitempty"`
	Dies  int64 `json:",omitempty"`
}

func (m *Message) light(now time.Time) {
	if m.Timer > 0 && m.Dies == 0 {
		m.Dies = now.Unix() + int64(m.Timer)
	}
}

// Entity formats a part of a text.
type Entity struct {
	Kind     string
	From, N  int
	URL      string `json:",omitempty"` // or the language of code
	Document int64  `json:",omitempty"` // of a custom emoji
}

// Kinds of media.
const (
	Photo   = "photo"
	Video   = "video"
	Voice   = "voice"
	Audio   = "audio"
	Doc     = "file"
	Sticker = "sticker"
	Place   = "place"
	Contact = "contact"
	Unknown = "unknown"
)

// Media is what a message has besides text.
type Media struct {
	Kind           string
	File           *File  `json:",omitempty"`
	Key, IV        []byte `json:",omitempty"`
	Size           int64  `json:",omitempty"`
	Mime           string `json:",omitempty"`
	Name           string `json:",omitempty"`
	Thumb          []byte `json:",omitempty"`
	ThumbW, ThumbH int    `json:",omitempty"`
	W, H           int    `json:",omitempty"`
	Duration       int    `json:",omitempty"`
	Wave           []byte `json:",omitempty"`
	Motion         bool   `json:",omitempty"`
	Round          bool   `json:",omitempty"`
	// Title is that of a song or place, the name of a contact, or the emoji of
	// a sticker. Detail is the artist, address or number.
	Title     string  `json:",omitempty"`
	Detail    string  `json:",omitempty"`
	Lat, Long float64 `json:",omitempty"`
}

// File is where the server has an encrypted file.
type File struct {
	ID, Hash, Size int64
	DC             int
	Print          int
}

// Message finds one by its ID.
func (c *Chat) Message(id int) *Message {
	if i, ok := slices.BinarySearchFunc(c.Messages, id, func(m Message, id int) int { return m.ID - id }); ok && id != 0 {
		return &c.Messages[i]
	}
	return nil
}

func (c *Chat) byRandom(id int64) *Message {
	for i := range c.Messages {
		if m := &c.Messages[i]; m.Random == id && m.Service == "" {
			return m
		}
	}
	return nil
}

// ByRandom is the ID of a message other apps call by a random number.
func (c *Chat) ByRandom(id int64) int {
	if m := c.byRandom(id); id != 0 && m != nil {
		return m.ID
	}
	return 0
}

func (c *Chat) add(m Message) Message {
	c.LastID++
	m.ID = c.LastID
	c.Messages = append(c.Messages, m)
	return m
}

func (c *Chat) receiveNew(m Message) {
	c.news.New = append(c.news.New, c.add(m))
}

// note adds a line about the chat itself.
func (c *Chat) note(m Message) { c.news.New = append(c.news.New, c.add(m)) }

// Note does so from outside.
func (c *Chat) Note(m Message) News { c.note(m); return c.take() }

func (c *Chat) drop(which func(*Message) bool) {
	c.Messages = slices.DeleteFunc(c.Messages, func(m Message) bool {
		if !which(&m) {
			return false
		}
		c.news.Gone = append(c.news.Gone, m.ID)
		return true
	})
}

func (c *Chat) empty() {
	c.drop(func(*Message) bool { return true })
	c.news.Cleared = true
}

// Write sends a text, a file or both. The message comes back as we show it.
func (c *Chat) Write(m Message, up *Upload, now time.Time) (Message, error) {
	if c.Status != Ready {
		return m, errors.New("this secret chat isn't open")
	}
	if m.Media != nil && m.Media.Size > math.MaxInt32 && c.layer() < layerBigFiles {
		return m, errors.New("their app can't take files of this size")
	}
	c.renewKey(now)
	m.Random, m.Out, m.Pending, m.Date, m.Timer = random(), true, true, now.Unix(), c.Timer
	out := &e2e.DecryptedMessage{RandomID: m.Random, TTL: m.Timer, Message: m.Text, Entities: c.write(m.Entities)}
	if m.Media != nil {
		out.Media = c.writeMedia(m.Media, m.Text)
		out.SetMedia(out.Media)
	}
	if len(out.Entities) > 0 {
		out.SetEntities(out.Entities)
	}
	if m.Reply != 0 {
		out.SetReplyToRandomID(m.Reply)
	}
	if m.Album != 0 {
		out.SetGroupedID(m.Album)
	}
	m = c.add(m)
	e := c.push(out, m.Random, false)
	e.Msg, e.Upload = m.ID, up
	return m, nil
}

// SetTimer changes how long messages stay, for both sides.
func (c *Chat) SetTimer(seconds int, now time.Time) News {
	c.Timer = seconds
	c.service(&e2e.DecryptedMessageActionSetMessageTTL{TTLSeconds: seconds})
	c.note(Message{Service: NoteTimer, Arg: seconds, Out: true, Date: now.Unix()})
	return c.take()
}

// Delete removes messages on both sides.
func (c *Chat) Delete(ids []int) News {
	var random []int64
	for _, id := range ids {
		if m := c.Message(id); m != nil && m.Service == "" {
			random = append(random, m.Random)
		}
	}
	c.drop(func(m *Message) bool { return slices.Contains(ids, m.ID) })
	if len(random) > 0 && c.Status == Ready {
		// Nobody knows yet whether they got the newest ones, and those must
		// not be sent again with their text.
		for i := range c.Log {
			if e := &c.Log[i]; !e.Service && slices.Contains(random, e.Random) {
				c.blank(e)
			}
		}
		c.service(&e2e.DecryptedMessageActionDeleteMessages{RandomIDs: random})
	}
	return c.take()
}

// Clear removes all messages here, and there too if everyone is set.
func (c *Chat) Clear(everyone bool) News {
	c.empty()
	if everyone && c.Status == Ready {
		for i := range c.Log {
			if e := &c.Log[i]; !e.Service {
				c.blank(e)
			}
		}
		c.service(&e2e.DecryptedMessageActionFlushHistory{})
	}
	return c.take()
}

// Unread is how many messages we haven't seen.
func (c *Chat) Unread() (n int) {
	for i := len(c.Messages) - 1; i >= 0 && c.Messages[i].ID > c.ReadIn; i-- {
		if m := &c.Messages[i]; !m.Out && m.Service == "" {
			n++
		}
	}
	return n
}

// Read notes that we saw everything up to a message. It returns the date to
// tell the server, 0 if there is nothing new.
func (c *Chat) Read(upTo int, now time.Time) (date int64) {
	var opened []int64
	for i := range c.Messages {
		m := &c.Messages[i]
		if m.Out || m.Service != "" || m.ID <= c.ReadIn || m.ID > upTo {
			continue
		}
		date = max(date, m.Date)
		m.light(now)
		if m.Timer > 0 && m.Media != nil {
			opened = append(opened, m.Random)
		}
	}
	c.ReadIn = max(c.ReadIn, min(upTo, c.LastID))
	if len(opened) > 0 && c.Status == Ready { // their timers start with ours
		c.service(&e2e.DecryptedMessageActionReadMessages{RandomIDs: opened})
	}
	return date
}

// TheyRead notes that they saw our messages up to a date.
func (c *Chat) TheyRead(date int64, now time.Time) News {
	for i := range c.Messages {
		if m := &c.Messages[i]; m.Out && !m.Pending && m.Date <= date {
			m.light(now)
			if m.ID > c.ReadOut {
				c.ReadOut, c.news.Read = m.ID, true
			}
		}
	}
	return c.take()
}

// Expire removes messages whose time is over. next is when to look again, 0 if
// nothing is counting.
func (c *Chat) Expire(now time.Time) (n News, next int64) {
	c.drop(func(m *Message) bool { return m.Dies != 0 && m.Dies <= now.Unix() })
	for _, m := range c.Messages {
		if m.Dies != 0 && (next == 0 || m.Dies < next) {
			next = m.Dies
		}
	}
	for i := range c.Log { // the text isn't kept longer here either
		if e := &c.Log[i]; !e.Service && slices.Contains(c.news.Gone, e.Msg) {
			c.blank(e)
		}
	}
	return c.take(), next
}

// Translating to and from the protocol.

func (c *Chat) write(ents []Entity) []e2e.MessageEntityClass {
	var out []e2e.MessageEntityClass
	for _, e := range ents {
		at, n := e.From, e.N
		switch e.Kind {
		case "bold":
			out = append(out, &e2e.MessageEntityBold{Offset: at, Length: n})
		case "italic":
			out = append(out, &e2e.MessageEntityItalic{Offset: at, Length: n})
		case "code":
			out = append(out, &e2e.MessageEntityCode{Offset: at, Length: n})
		case "pre":
			out = append(out, &e2e.MessageEntityPre{Offset: at, Length: n, Language: e.URL})
		case "link":
			out = append(out, &e2e.MessageEntityTextURL{Offset: at, Length: n, URL: e.URL})
		}
		if c.layer() >= layerStrike {
			switch e.Kind {
			case "underline":
				out = append(out, &e2e.MessageEntityUnderline{Offset: at, Length: n})
			case "strike":
				out = append(out, &e2e.MessageEntityStrike{Offset: at, Length: n})
			case "quote":
				out = append(out, &e2e.MessageEntityBlockquote{Offset: at, Length: n})
			}
		}
		if c.layer() >= layerSpoiler && e.Kind == "spoiler" {
			out = append(out, &e2e.MessageEntitySpoiler{Offset: at, Length: n})
		}
	}
	return out
}

func readEntities(raw []e2e.MessageEntityClass) []Entity {
	var out []Entity
	for _, r := range raw {
		e := Entity{From: r.GetOffset(), N: r.GetLength()}
		switch x := r.(type) {
		case *e2e.MessageEntityBold:
			e.Kind = "bold"
		case *e2e.MessageEntityItalic:
			e.Kind = "italic"
		case *e2e.MessageEntityUnderline:
			e.Kind = "underline"
		case *e2e.MessageEntityStrike:
			e.Kind = "strike"
		case *e2e.MessageEntityBlockquote:
			e.Kind = "quote"
		case *e2e.MessageEntitySpoiler:
			e.Kind = "spoiler"
		case *e2e.MessageEntityCode:
			e.Kind = "code"
		case *e2e.MessageEntityPre:
			e.Kind, e.URL = "pre", x.Language
		case *e2e.MessageEntityTextURL:
			e.Kind, e.URL = "link", x.URL
		case *e2e.MessageEntityURL:
			e.Kind = "url"
		case *e2e.MessageEntityMention:
			e.Kind = "mention"
		case *e2e.MessageEntityHashtag, *e2e.MessageEntityCashtag:
			e.Kind = "tag"
		default:
			continue
		}
		out = append(out, e)
	}
	return out
}

func read(raw e2e.DecryptedMessageClass) (Message, bool) {
	switch m := raw.(type) {
	case *e2e.DecryptedMessage:
		return Message{Random: m.RandomID, Text: m.Message, Timer: max(0, m.TTL), Entities: readEntities(m.Entities), Reply: m.ReplyToRandomID, Album: m.GroupedID}.with(m.Media), true
	case *e2e.DecryptedMessage46:
		return Message{Random: m.RandomID, Text: m.Message, Timer: max(0, m.TTL), Entities: readEntities(m.Entities), Reply: m.ReplyToRandomID}.with(m.Media), true
	case *e2e.DecryptedMessage23:
		return Message{Random: m.RandomID, Text: m.Message, Timer: max(0, m.TTL)}.with(m.Media), true
	}
	return Message{}, false
}

// with adds the media. Apps put the caption in either place.
func (m Message) with(raw e2e.DecryptedMessageMediaClass) Message {
	caption := ""
	file := func(kind, mime string, size int64, key, iv []byte) *Media {
		return &Media{Kind: kind, Mime: mime, Size: size, Key: key, IV: iv}
	}
	switch x := raw.(type) {
	case nil, *e2e.DecryptedMessageMediaEmpty, *e2e.DecryptedMessageMediaWebPage:
	case *e2e.DecryptedMessageMediaPhoto:
		m.Media, caption = file(Photo, "image/jpeg", int64(x.Size), x.Key, x.Iv), x.Caption
		m.Media.W, m.Media.H, m.Media.Thumb, m.Media.ThumbW, m.Media.ThumbH = x.W, x.H, x.Thumb, x.ThumbW, x.ThumbH
	case *e2e.DecryptedMessageMediaVideo:
		m.Media, caption = file(Video, x.MimeType, int64(x.Size), x.Key, x.Iv), x.Caption
		m.Media.W, m.Media.H, m.Media.Duration, m.Media.Thumb, m.Media.ThumbW, m.Media.ThumbH = x.W, x.H, x.Duration, x.Thumb, x.ThumbW, x.ThumbH
	case *e2e.DecryptedMessageMediaAudio:
		m.Media = file(Voice, x.MimeType, int64(x.Size), x.Key, x.Iv)
		m.Media.Duration = x.Duration
	case *e2e.DecryptedMessageMediaDocument:
		m.Media, caption = file(Doc, x.MimeType, x.Size, x.Key, x.Iv), x.Caption
		m.Media.Thumb, m.Media.ThumbW, m.Media.ThumbH = x.Thumb, x.ThumbW, x.ThumbH
		m.Media.describe(x.Attributes)
	case *e2e.DecryptedMessageMediaDocument46:
		m.Media, caption = file(Doc, x.MimeType, int64(x.Size), x.Key, x.Iv), x.Caption
		m.Media.Thumb, m.Media.ThumbW, m.Media.ThumbH = x.Thumb, x.ThumbW, x.ThumbH
		m.Media.describe(x.Attributes)
	case *e2e.DecryptedMessageMediaExternalDocument: // on Telegram, such as a sticker
		m.Media = &Media{Kind: Sticker}
		m.Media.describe(x.Attributes)
		m.Media.Kind = Sticker
	case *e2e.DecryptedMessageMediaGeoPoint:
		m.Media = &Media{Kind: Place, Lat: x.Lat, Long: x.Long}
	case *e2e.DecryptedMessageMediaVenue:
		m.Media = &Media{Kind: Place, Lat: x.Lat, Long: x.Long, Title: x.Title, Detail: x.Address}
	case *e2e.DecryptedMessageMediaContact:
		m.Media = &Media{Kind: Contact, Title: x.FirstName + " " + x.LastName, Detail: x.PhoneNumber}
	default:
		m.Media = &Media{Kind: Unknown}
	}
	if m.Text == "" {
		m.Text = caption
	}
	return m
}

func (d *Media) describe(attrs []e2e.DocumentAttributeClass) {
	for _, a := range attrs {
		switch a := a.(type) {
		case *e2e.DocumentAttributeFilename:
			d.Name = a.FileName
		case *e2e.DocumentAttributeImageSize:
			d.W, d.H = a.W, a.H
		case *e2e.DocumentAttributeAnimated:
			d.Motion = true
		case *e2e.DocumentAttributeVideo:
			d.Kind, d.Duration, d.W, d.H, d.Round = Video, a.Duration, a.W, a.H, a.RoundMessage
		case *e2e.DocumentAttributeVideo23:
			d.Kind, d.Duration, d.W, d.H = Video, a.Duration, a.W, a.H
		case *e2e.DocumentAttributeAudio:
			d.Kind, d.Duration, d.Title, d.Detail = Audio, a.Duration, a.Title, a.Performer
			if a.Voice {
				d.Kind, d.Wave = Voice, a.Waveform
			}
		case *e2e.DocumentAttributeSticker:
			d.Kind, d.Title = Sticker, a.Alt
		case *e2e.DocumentAttributeSticker23:
			d.Kind = Sticker
		}
	}
}

func (c *Chat) writeMedia(d *Media, caption string) e2e.DecryptedMessageMediaClass {
	switch d.Kind {
	case Photo:
		return &e2e.DecryptedMessageMediaPhoto{Thumb: d.Thumb, ThumbW: d.ThumbW, ThumbH: d.ThumbH, W: d.W, H: d.H, Size: int(d.Size), Key: d.Key, Iv: d.IV, Caption: caption}
	case Video:
		if d.Size <= math.MaxInt32 {
			return &e2e.DecryptedMessageMediaVideo{Thumb: d.Thumb, ThumbW: d.ThumbW, ThumbH: d.ThumbH, Duration: d.Duration, MimeType: d.Mime, W: d.W, H: d.H, Size: int(d.Size), Key: d.Key, Iv: d.IV, Caption: caption}
		}
	}
	var attrs []e2e.DocumentAttributeClass
	if d.Name != "" {
		attrs = append(attrs, &e2e.DocumentAttributeFilename{FileName: d.Name})
	}
	if d.Kind == Voice || d.Kind == Audio {
		attrs = append(attrs, &e2e.DocumentAttributeAudio{Voice: d.Kind == Voice, Duration: d.Duration})
	}
	if c.layer() < layerBigFiles {
		return &e2e.DecryptedMessageMediaDocument46{Thumb: d.Thumb, ThumbW: d.ThumbW, ThumbH: d.ThumbH, MimeType: d.Mime, Size: int(d.Size), Key: d.Key, Iv: d.IV, Attributes: attrs, Caption: caption}
	}
	return &e2e.DecryptedMessageMediaDocument{Thumb: d.Thumb, ThumbW: d.ThumbW, ThumbH: d.ThumbH, MimeType: d.Mime, Size: d.Size, Key: d.Key, Iv: d.IV, Attributes: attrs, Caption: caption}
}
