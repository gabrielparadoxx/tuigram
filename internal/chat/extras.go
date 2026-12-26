package chat

import (
	"bytes"
	"errors"
	"time"
)

// Target says where and how to send something.
type Target struct {
	Chat    int64
	ReplyTo int
	Quote   *Excerpt // the part of that message it's about, or nil
	Topic   int      // in a forum, 0 for "General"
	Silent  bool
	// At is when to send it, zero for now.
	At time.Time
}

// Excerpt is a part of a message, as it's written there.
type Excerpt struct {
	Text     string
	Entities []Entity
	At       int // where it starts, in UTF-16 units
}

// WhenOnline as the time sends a message once the other person is online.
var WhenOnline = time.Unix(0x7FFFFFFE, 0)

// HistoryQuery asks for messages of a chat, or of one topic in it. At most one
// of Before, After and Around is set; without any it's about the newest ones.
type HistoryQuery struct {
	Chat                  int64
	Topic                 int
	Before, After, Around int
	Limit                 int
}

// Topic is a part of a forum.
type Topic struct {
	ID     int
	Name   string
	Unread int
	LastID int
	// ReadInbox is the newest message in it we have read.
	ReadInbox int
	// Preview is the newest message.
	Preview        string
	Closed, Pinned bool
}

// Place is a location on a map.
type Place struct {
	Lat, Long      float64
	Title, Address string
	Live           bool
}

type PollOption struct {
	Text            string
	Data            []byte // how the server calls it
	Votes           int
	Chosen, Correct bool
}

type Poll struct {
	ID       int64
	Question string
	Options  []PollOption
	Total    int // people who voted
	// Multiple allows several answers. A Quiz has a right one.
	Multiple, Quiz bool
	// Public shows who voted for what.
	Public bool
	Closed bool
	// Final votes can't be changed.
	Final    bool
	Solution string
}

// Voted reports whether we did.
func (p *Poll) Voted() bool {
	for _, o := range p.Options {
		if o.Chosen {
			return true
		}
	}
	return false
}

// Update takes over new numbers. Partial ones don't say what we chose.
func (p Poll) Update(n Poll, partial bool) Poll {
	out := p
	out.Options = append([]PollOption(nil), p.Options...)
	out.Total = n.Total
	out.Closed = p.Closed || n.Closed
	if n.Solution != "" {
		out.Solution = n.Solution
	}
	for i := range out.Options {
		for _, o := range n.Options {
			if bytes.Equal(o.Data, out.Options[i].Data) {
				out.Options[i].Votes = o.Votes
				if !partial {
					out.Options[i].Chosen, out.Options[i].Correct = o.Chosen, o.Correct
				}
			}
		}
	}
	return out
}

type ButtonKind int

const (
	// CallbackButton asks the bot to do something.
	CallbackButton ButtonKind = iota
	LinkButton
	CopyButton
	ProfileButton
	// The rest are from the keyboard of a bot.
	TextButton // sends its text
	PhoneButton
	PollButton
	// OtherButton is something we can't do.
	OtherButton
)

// Button is below a message from a bot.
type Button struct {
	Text string
	Kind ButtonKind
	Data []byte
	// Value is the address to open or the text to copy.
	Value string
	User  int64
}

// ErrNoChat says that a link is about something else than a chat.
var ErrNoChat = errors.New("that isn't a link to a chat")

// Answer is what a bot says to a pressed button.
type Answer struct {
	Text  string
	Alert bool // important enough to be confirmed
	URL   string
}

// Invite is what a link to a chat leads to.
type Invite struct {
	// Chat is nil for private groups we aren't in yet.
	Chat     *Chat
	Joined   bool
	Name     string
	About    string
	Kind     Kind
	Members  int
	Approval bool // an admin has to let us in
	// Message is set for links to a message, and Start for links to a bot.
	Message int
	Start   string
	// Ref belongs to the backend.
	Ref any
}
