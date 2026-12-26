// Package chat holds the types shared by the interface and the backends.
package chat

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"tuigram/internal/lang"
)

type Kind int

const (
	User Kind = iota
	Bot
	Group
	Channel
)

// channelBase separates channel and supergroup IDs from the other chats, using
// the same numbering as Telegram's bot API: users are positive, basic groups
// negative, and channels are -(channelBase + id).
const channelBase int64 = 1_000_000_000_000

// GroupID and ChannelID turn Telegram's IDs into ours, which are unique across
// all kinds of chats. People keep theirs.
func GroupID(id int64) int64   { return -id }
func ChannelID(id int64) int64 { return -(channelBase + id) }

// secretBase does the same for secret chats, whose own numbers have 32 bits.
const secretBase int64 = 10_000_000_000_000_000

// SecretID turns the number of a secret chat into ours.
func SecretID(id int) int64 { return -secretBase + int64(id) }

// SecretNumber is the way back. It returns false for all other chats.
func SecretNumber(chatID int64) (int, bool) {
	n := chatID + secretBase
	return int(n), n == int64(int32(n))
}

// IsSecret reports whether a chat is encrypted from end to end.
func IsSecret(chatID int64) bool {
	_, ok := SecretNumber(chatID)
	return ok
}

// OwnIDSpace reports whether a chat numbers its messages independently.
// Users and basic groups share one sequence per account; channels do not.
func OwnIDSpace(chatID int64) bool { return chatID < -channelBase }

type Chat struct {
	ID   int64
	Name string
	// Username is without the @, empty if there is none.
	Username string
	Kind     Kind
	Pinned   bool
	Muted    bool
	CanSend  bool
	Unread   int
	// Marked is set for chats marked as unread by hand.
	Marked bool
	// ReadInbox is the newest message we have read.
	ReadInbox int
	// Mentions is how many messages mention or answer us and weren't seen.
	Mentions int
	// ReadOutbox is the newest of our messages the other side has read.
	ReadOutbox int
	LastID     int
	Last       time.Time
	Preview    string
	// PhotoID identifies the current profile picture, 0 if there is none.
	PhotoID int64
	// Owner and Rights are what we may do in a group or channel.
	Owner  bool
	Rights Right
	// Self is set for Saved Messages.
	Self     bool
	Archived bool
	// Forum is set for groups which are split into topics.
	Forum bool
	// Outside is set for public groups and channels we haven't joined.
	Outside bool
	// Contact is set for people in our contacts.
	Contact bool
	// Draft is an unsent text on the server, as ParseMarkdown reads it.
	Draft string
	// Secret is set for chats which are encrypted from end to end.
	Secret *Secret
}

// New reports whether a chat has something unread, or was marked so.
func (c *Chat) New() bool { return c.Unread > 0 || c.Marked }

// SecretState is how far a secret chat got.
type SecretState int

const (
	// SecretWaiting is for the other side to accept.
	SecretWaiting SecretState = iota
	// SecretAsked waits for us to accept.
	SecretAsked
	SecretReady
	SecretEnded
)

// Span writes a time in the biggest unit which fits, such as 5s or 1w.
func Span(seconds int) string {
	for _, u := range []struct {
		name string
		n    int
	}{{"w", 7 * 24 * 3600}, {"d", 24 * 3600}, {"h", 3600}, {"m", 60}} {
		if seconds >= u.n && seconds%u.n == 0 {
			return fmt.Sprint(seconds/u.n, u.name)
		}
	}
	return fmt.Sprint(seconds, "s")
}

// Secret is what is special about a secret chat. It exists only on this device
// and one of theirs.
type Secret struct {
	User  int64 // who it's with
	State SecretState
	// Timer is how many seconds messages stay after they were read, 0 for
	// always.
	Timer int
}

// Can reports whether we have a right as an admin.
func (c *Chat) Can(r Right) bool { return c.Owner || c.Rights&r != 0 }

type FileKind int

const (
	Photo FileKind = iota
	Sticker
	Video
	Voice
	Audio
	Document
)

// File is something attached to a message.
type File struct {
	Kind FileKind
	// Key is unique to the content.
	Key string
	// W and H are the shape of the picture, if HasPreview is set.
	W, H       int
	HasPreview bool
	Duration   int // seconds
	Name       string
	Size       int64
	// Wave has loudness samples from 0 to 31, for voice messages.
	Wave []byte
	// Motion is the container of a short silent clip: "mp4", "webm", "gif" or
	// empty if the file doesn't move.
	Motion string
	// Container is "mp4" or "webm" if the file can be watched while it loads.
	Container string
	// Round is set for video messages, which are shown as a circle.
	Round bool
	// Emoji is the one a sticker stands for.
	Emoji string
	// Private files must not be written to disk, other than where the person
	// saves them.
	Private bool
	// Ref belongs to the backend.
	Ref any
}

// WebPage is the preview of a link, which Telegram makes: we never load the
// page ourselves.
type WebPage struct {
	ID  int64
	URL string
	// Site is the name of the website, or its address if it has none.
	Site, Title, Text string
	// Duration is the length of a video, in seconds.
	Duration int
	// Photo is a picture of the page, nil if there is none.
	Photo *File
	// Large puts the picture under the text, rather than small beside it.
	Large bool
	// Above shows the preview before the text of the message.
	Above bool
}

// Playable reports whether we can play the file as sound.
func (f *File) Playable() bool { return f != nil && (f.Kind == Voice || f.Kind == Audio) }

// HasPicture reports whether there is a picture to show for the file.
func (f *File) HasPicture() bool { return f != nil && f.HasPreview }

// Upload is a file to send.
type Upload struct {
	Path     string
	Voice    bool
	Duration int // seconds, for voice messages and videos
	W, H     int // the size of a video
	// Progress is called from other goroutines while sending.
	Progress func(done, total int64)
}

// Profile describes a person, group or channel.
type Profile struct {
	ID       int64
	Name     string
	Kind     Kind
	PhotoID  int64
	Username string
	Phone    string
	Bio      string
	Status   string
	Birthday string
	Members  int
	Online   int
	Common   int // groups we share
	// For people: the parts of the name, and what they are to us.
	First, Last            string
	Contact, Blocked, Self bool
}

type Message struct {
	ID       int
	ChatID   int64
	SenderID int64
	Sender   string
	// SenderPhoto is the profile picture of the sender, 0 if none is known.
	SenderPhoto int64
	Text        string
	Entities    []Entity
	// Media is a short label such as "photo", empty for plain text.
	Media string
	File  *File
	// Link is a web address, in lists of shared links.
	Link    string
	Forward string
	// ForwardChat is where a forwarded message came from, if it can be
	// opened; ForwardMsg is the message there, for channels.
	ForwardChat int64
	ForwardMsg  int
	ReplyTo     int
	// Quoted is the part of that message it answers, on one line, if it's only one.
	Quoted string
	// ReplyChat is set if the message replies to one in another chat, which
	// ReplyQuote describes.
	ReplyChat  int64
	ReplyQuote string
	// Thread is the message a reply chain started at, in groups which aren't
	// forums. Comments on a post have the group's copy of the post.
	Thread int
	// Comments is how many there are on a channel post, if it can have any.
	Comments   int
	CanComment bool
	Date       time.Time
	Out        bool
	Edited     bool
	// Service marks notices such as "joined the group".
	Service bool
	Pinned  bool
	// Mention is set if it mentions or answers us and we haven't seen it.
	Mention bool
	// Pending marks a message which the server has not confirmed yet.
	Pending bool
	// Timer is how many seconds it stays after it was read, 0 for always.
	Timer int

	// Topic is the part of a forum it's in, 1 for "General".
	Topic int
	// Album is the same for pictures and files which were sent together.
	Album int64
	Poll  *Poll
	Place *Place
	// Reactions are in the order of the server. PartialReactions don't say
	// which are ours.
	Reactions        []Reaction
	PartialReactions bool
	// Web is the preview of a link in the text, nil if there is none.
	Web *WebPage
	// Buttons are rows of buttons from a bot. Keyboard is set if they aren't
	// about this message, but answers for the person to send: only the newest
	// ones count, until a message with EndKeyboard.
	Buttons               [][]Button
	Keyboard, EndKeyboard bool
}

// Summary is the message on one line.
func (m Message) Summary() string {
	text := strings.Join(strings.Fields(hideSpoilers(m.Text, m.Entities)), " ")
	if m.Media == "" {
		return text
	}
	return strings.TrimSpace("[" + m.Media + "] " + text)
}

// Preview is the summary as shown in the chat list.
func (m Message) Preview(kind Kind) string {
	switch {
	case m.Service:
		return m.Summary()
	case m.Out:
		return lang.T("You") + ": " + m.Summary()
	case kind == Group && m.Sender != "":
		return m.Sender + ": " + m.Summary()
	}
	return m.Summary()
}

// Event is something that happened on the server.
type Event interface{ event() }

type (
	NewMessage    struct{ Message Message }
	EditedMessage struct{ Message Message }
	// Deleted has ChatID 0 when the server only says "one of the chats which
	// share an ID sequence".
	Deleted struct {
		ChatID int64
		IDs    []int
	}
	ReadInbox struct {
		ChatID int64
		MaxID  int
		Unread int
	}
	// MarkChanged says that a chat was marked as unread by hand, or no longer is.
	MarkChanged struct {
		ChatID int64
		Marked bool
	}
	// PinsChanged says that messages were pinned or unpinned.
	PinsChanged struct {
		ChatID int64
		IDs    []int
		Pinned bool
	}
	ReadOutbox struct {
		ChatID int64
		MaxID  int
	}
	// MentionsRead says that another device showed these messages, or played
	// them. ChatID is 0 as in Deleted.
	MentionsRead struct {
		ChatID int64
		IDs    []int
	}
	Connection struct{ Online bool }
	// Typing says that someone is writing, or doing what Action says.
	Typing struct {
		ChatID int64
		Topic  int
		Who    string // only in groups
		Action string
	}
	MuteChanged struct {
		ChatID int64
		Muted  bool
	}
	// PollChanged has new numbers for a poll. Partial ones don't say what we
	// chose.
	PollChanged struct {
		Poll    Poll
		Partial bool
	}
	// ReactionsChanged has all reactions of a message. Partial ones don't say
	// which are ours.
	ReactionsChanged struct {
		ChatID    int64
		ID        int
		Reactions []Reaction
		Partial   bool
	}
	// Call says that someone is calling us. It can't be answered here.
	Call struct {
		ID    int64
		From  Profile // only who it is, not all of it
		Video bool
	}
	// CallEnded is also sent if another device answered.
	CallEnded struct{ ID int64 }
	// DraftChanged has what was written on another device but not sent, or
	// nothing if it's gone.
	DraftChanged struct {
		ChatID int64
		Text   string
	}
	// Notice is a problem to show which isn't about anything the person did.
	Notice struct{ Text string }
	// ChatsChanged says to load the list and the folders again.
	ChatsChanged struct{}
)

func (NewMessage) event()       {}
func (EditedMessage) event()    {}
func (Deleted) event()          {}
func (ReadInbox) event()        {}
func (ReadOutbox) event()       {}
func (Connection) event()       {}
func (Typing) event()           {}
func (MuteChanged) event()      {}
func (PollChanged) event()      {}
func (ChatsChanged) event()     {}
func (Call) event()             {}
func (CallEnded) event()        {}
func (DraftChanged) event()     {}
func (ReactionsChanged) event() {}
func (Notice) event()           {}
func (MentionsRead) event()     {}
func (MarkChanged) event()      {}
func (PinsChanged) event()      {}

// RingTime is how long a call rings at most.
const RingTime = 90 * time.Second

// Backend is everything the interface needs from Telegram. internal/telegram
// implements it for real, internal/demo with made-up chats, and internal/cache
// wraps either one. All methods but Self and Events may take a while.
type Backend interface {
	// Chats returns the newest chats, or the archived ones. Fewer than limit
	// means that there are no more.
	Chats(ctx context.Context, archived bool, limit int) ([]Chat, error)
	// Chat returns a single chat, which may not be in the list.
	Chat(ctx context.Context, id int64) (Chat, error)
	// Folders returns the folders the person made in Telegram's apps.
	Folders(ctx context.Context) ([]Folder, error)
	// ChatsOf returns chats by their IDs, for those in folders which aren't
	// among the newest. It leaves out what isn't available.
	ChatsOf(ctx context.Context, ids []int64) ([]Chat, error)
	// SaveDraft keeps an unsent text on the server. An empty one removes it.
	SaveDraft(ctx context.Context, chatID int64, text string, ents []Entity) error
	// History returns messages, oldest first.
	History(ctx context.Context, q HistoryQuery) ([]Message, error)
	// Search finds messages, newest first. Fewer than the limit doesn't mean
	// that there are no more.
	Search(ctx context.Context, q SearchQuery) ([]Message, error)

	Send(ctx context.Context, to Target, text string, ents []Entity) (Message, error)
	// SendFiles sends one or more files together. The caption is for the first.
	SendFiles(ctx context.Context, to Target, files []Upload, caption string, ents []Entity) ([]Message, error)
	// Forward sends messages on, with or without saying who wrote them.
	Forward(ctx context.Context, from int64, ids []int, to Target, hideAuthor bool) ([]Message, error)
	// SendPoll creates a poll.
	SendPoll(ctx context.Context, to Target, p Poll) (Message, error)
	// Vote answers a poll. No options take the vote back.
	Vote(ctx context.Context, chatID int64, id int, options [][]byte) error
	// Press presses a button of a bot.
	Press(ctx context.Context, chatID int64, id int, b Button) (Answer, error)
	// StartBot sends the hidden start message of a link to a bot.
	StartBot(ctx context.Context, id int64, start string) error
	// Commands returns what the bots of a chat understand.
	Commands(ctx context.Context, chatID int64) ([]Command, error)
	// Mentions finds people in a chat by the start of a name. It also reports
	// whether these are all there are, whatever the query.
	Mentions(ctx context.Context, chatID int64, topic int, query string) ([]Member, bool, error)
	// AskInline asks a bot for things to send. An offset of "" starts.
	AskInline(ctx context.Context, chatID int64, bot, query, offset string) (Inline, error)
	// SendInline sends one of the things a bot answered with.
	SendInline(ctx context.Context, to Target, r InlineResult) (Message, error)
	// Discussion returns the group with the comments on a channel post, and
	// its copy of the post there. The comments are its thread.
	Discussion(ctx context.Context, channelID int64, postID int) (Chat, Message, error)
	// Decline ends a call which comes in.
	Decline(ctx context.Context, callID int64) error
	// SetTyping tells the others that we are writing.
	SetTyping(ctx context.Context, to Target) error

	// Scheduled returns our messages which are sent later.
	Scheduled(ctx context.Context, chatID int64) ([]Message, error)
	// SendScheduled sends some of them now.
	SendScheduled(ctx context.Context, chatID int64, ids []int) error
	// DeleteScheduled drops some of them.
	DeleteScheduled(ctx context.Context, chatID int64, ids []int) error

	// Mute turns notifications off until a time, or on with a zero time.
	Mute(ctx context.Context, chatID int64, until time.Time) error
	Archive(ctx context.Context, chatID int64, on bool) error
	// PinChat keeps a chat at the top of the list, or no longer.
	PinChat(ctx context.Context, chatID int64, on bool) error
	// MarkUnread marks a chat as unread by hand, or takes the mark away.
	MarkUnread(ctx context.Context, chatID int64, on bool) error
	Topics(ctx context.Context, chatID int64) ([]Topic, error)

	// FindChats looks for people, groups and channels by name.
	FindChats(ctx context.Context, query string) ([]Chat, error)
	Contacts(ctx context.Context) ([]Chat, error)
	// Resolve finds out what a t.me link or a @name leads to.
	Resolve(ctx context.Context, link string) (Invite, error)
	// Join enters a group or channel. It returns no chat if an admin has to
	// agree first.
	Join(ctx context.Context, i Invite) (*Chat, error)
	// CreateGroup also returns who couldn't be added.
	CreateGroup(ctx context.Context, name string, members []int64) (Chat, []string, error)
	CreateChannel(ctx context.Context, name, about string) (Chat, error)
	// Image returns the encoded picture of a message. The small version fits
	// the conversation.
	Image(ctx context.Context, m Message, large bool) ([]byte, error)
	// Avatar returns the current profile photo. photo is its PhotoID.
	Avatar(ctx context.Context, id, photo int64, large bool) ([]byte, error)
	Download(ctx context.Context, m Message, to io.WriterAt) error
	// Parts returns a function to read any part of a file. Offsets must be
	// a multiple of the limit, which is a power of two up to 1 MiB.
	Parts(m Message) (func(ctx context.Context, offset int64, limit int) ([]byte, error), error)
	Profile(ctx context.Context, id int64) (Profile, error)

	// Self is the ID of our own account.
	Self() int64
	// ProfilePhotos returns the profile photos of a person, group or channel,
	// as messages with a file. The current one is first.
	ProfilePhotos(ctx context.Context, id int64) ([]Message, error)
	// SetPhoto uses the middle of a picture as the new photo of ourselves, or
	// of a group or channel.
	SetPhoto(ctx context.Context, id int64, path string) error
	// RemovePhoto leaves a group or channel without a photo.
	RemovePhoto(ctx context.Context, id int64) error
	// UsePhoto makes an older photo of ourselves the current one.
	UsePhoto(ctx context.Context, photo Message) error
	// DeletePhoto deletes a photo of ourselves.
	DeletePhoto(ctx context.Context, photo Message) error
	SetName(ctx context.Context, first, last string) error
	SetBio(ctx context.Context, bio string) error
	// SetUsername changes our public name. An empty one removes it.
	SetUsername(ctx context.Context, name string) error
	// SetBirthday takes a year of 0 to hide it, and a day of 0 to remove the
	// birthday.
	SetBirthday(ctx context.Context, day, month, year int) error

	// SharedCounts returns how much of each kind was shared in a chat.
	SharedCounts(ctx context.Context, id int64) (map[SharedKind]int, error)
	// Shared returns up to limit messages of a kind older than before, newest
	// first.
	Shared(ctx context.Context, id int64, kind SharedKind, before, limit int) ([]Message, error)
	// CommonChats returns the groups we share with someone.
	CommonChats(ctx context.Context, id int64) ([]Chat, error)

	// SetContact adds or renames a contact.
	SetContact(ctx context.Context, id int64, first, last string) error
	DeleteContact(ctx context.Context, id int64) error
	SetBlocked(ctx context.Context, id int64, blocked bool) error
	// ShareContact sends the contact id to the chat to.
	ShareContact(ctx context.Context, id, to int64) (Message, error)

	// ClearHistory removes all messages but keeps the chat. Everyone only
	// works with one person.
	ClearHistory(ctx context.Context, chatID int64, everyone bool) error
	// DeleteChat removes the chat too, after leaving it if it's a group.
	DeleteChat(ctx context.Context, chatID int64, everyone bool) error
	Leave(ctx context.Context, chatID int64) error
	// MarkRead tells the server that we saw everything up to maxID.
	MarkRead(ctx context.Context, chatID int64, topic, maxID int) error
	// NextMention returns the oldest unseen message after an ID which mentions
	// or answers us, or false if there is none.
	NextMention(ctx context.Context, chatID int64, after int) (Message, bool, error)
	// ReadMentions tells the server that we saw such messages.
	ReadMentions(ctx context.Context, chatID int64, ids []int) error
	// Readers returns who saw a message of ours, the latest first.
	Readers(ctx context.Context, chatID int64, id int) ([]Reader, error)

	// StartSecret asks someone for a secret chat.
	StartSecret(ctx context.Context, userID int64) (Chat, error)
	AcceptSecret(ctx context.Context, chatID int64) error
	// EndSecret declines a secret chat, or ends it but keeps the messages.
	EndSecret(ctx context.Context, chatID int64) error
	// SetSecretTimer changes how long new messages stay, for both sides.
	SetSecretTimer(ctx context.Context, chatID int64, seconds int) error
	// SecretKey returns what both sides can compare to be sure that nobody is
	// in between: 36 bytes.
	SecretKey(ctx context.Context, chatID int64) ([]byte, error)

	// Events is where news arrives. Someone has to keep reading it.
	Events() <-chan Event

	Edit(ctx context.Context, chatID int64, id int, text string, ents []Entity) error
	// Delete removes messages for us, or for everyone.
	Delete(ctx context.Context, chatID int64, ids []int, everyone bool) error
	Pin(ctx context.Context, chatID int64, id int, pin bool) error
	// Pinned returns the pinned messages of a chat or a topic, newest first.
	Pinned(ctx context.Context, chatID int64, topic, limit int) ([]Message, error)
	// Reactions returns those which are allowed in a chat, none if they are off.
	Reactions(ctx context.Context, chatID int64) ([]ReactionChoice, error)
	// React changes our reaction to a message. An empty one removes it.
	React(ctx context.Context, chatID int64, id int, emoji string) error

	StickerSets(ctx context.Context) ([]StickerSet, error)
	Stickers(ctx context.Context, set StickerSet) ([]File, error)
	FindStickers(ctx context.Context, q StickerQuery) ([]File, error)
	// FindSets searches for packs. Without a query it returns trending ones.
	FindSets(ctx context.Context, query string) ([]StickerSet, error)
	// SetOf returns the pack a sticker is from.
	SetOf(ctx context.Context, sticker File) (StickerSet, error)
	// InstallSet adds a pack, or removes it.
	InstallSet(ctx context.Context, set StickerSet, add bool) error
	// KeepSticker adds a sticker to the favorites, or removes it.
	KeepSticker(ctx context.Context, sticker File, keep bool) error
	// KeepGIF adds a GIF to the saved ones, or removes it.
	KeepGIF(ctx context.Context, gif File, keep bool) error
	SavedGIFs(ctx context.Context) ([]File, error)
	// Resend sends a file Telegram already has, such as a sticker.
	Resend(ctx context.Context, to Target, file File) (Message, error)

	// Members returns a page of members and how many there are in total.
	Members(ctx context.Context, chatID int64, filter MemberFilter, query string, offset int) ([]Member, int, error)
	// SetAdmin changes the rights of a member. No rights means no admin.
	SetAdmin(ctx context.Context, chatID int64, who Member, rights Right, title string) error
	SetTitle(ctx context.Context, chatID int64, who Member, title string) error
	Restrict(ctx context.Context, chatID int64, userID int64, what Restriction, until time.Time) error
	InviteLink(ctx context.Context, chatID int64) (string, error)
	Rename(ctx context.Context, chatID int64, name string) error
	SetAbout(ctx context.Context, chatID int64, about string) error
	SetSlowMode(ctx context.Context, chatID int64, seconds int) error
}

// Clean makes text from other people safe to print: without it a message could
// carry escape sequences that control the terminal or scramble the layout.
func Clean(s string) string {
	s = ansi.Strip(strings.ReplaceAll(s, "\r\n", "\n"))
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r),
			r >= 0x202A && r <= 0x202E, // bidirectional overrides
			r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
}

// CleanText is Clean but keeps tabs, which matter in code. They have to be
// expanded before they are shown.
func CleanText(s string) string {
	parts := strings.Split(ansi.Strip(s), "\t")
	for i, p := range parts {
		parts[i] = Clean(p)
	}
	return strings.Join(parts, "\t")
}

// CleanLine is Clean for names and titles.
func CleanLine(s string) string { return strings.Join(strings.Fields(Clean(s)), " ") }
