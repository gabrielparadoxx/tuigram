package chat

import (
	"slices"
	"strings"
	"time"
)

// SearchQuery says which messages to look for. Everything that is set has to
// match.
type SearchQuery struct {
	Chat  int64 // 0 for everywhere, which only finds the first page
	Topic int
	Text  string
	From  int64      // who wrote it, not for a search everywhere
	Kind  SharedKind // what is in it, 0 for anything
	// Messages from Since on and before Until.
	Since, Until time.Time
	Before       int // older than this message, for the next page
	Limit        int
}

// Matches reports whether a message is one of those, wherever it is.
func (q SearchQuery) Matches(m *Message) bool {
	return !m.Service && strings.Contains(strings.ToLower(m.Text), strings.ToLower(q.Text)) &&
		(q.From == 0 || m.SenderID == q.From) && (q.Kind == 0 || m.Shares(q.Kind)) &&
		(q.Since.IsZero() || !m.Date.Before(q.Since)) && (q.Until.IsZero() || m.Date.Before(q.Until)) &&
		(q.Before == 0 || m.ID < q.Before)
}

// Shares reports whether a message has a kind of content, sorted like Telegram
// does it.
func (m *Message) Shares(kind SharedKind) bool {
	if kind == Links {
		return m.Link != "" || m.Web != nil || slices.ContainsFunc(m.Entities, func(e Entity) bool {
			return e.Style == Link && WebAddress(e.URL) != ""
		})
	}
	f := m.File
	if f == nil || f.Kind == Sticker {
		return false
	}
	clip := f.Motion != ""
	switch kind {
	case Photos:
		return f.Kind == Photo
	case Videos:
		return f.Kind == Video && !clip && !f.Round
	case Files:
		return f.Kind == Document && !clip
	case Music:
		return f.Kind == Audio
	case Voices:
		return f.Kind == Voice || f.Round
	case GIFs:
		return clip && !f.Round
	}
	return false
}
