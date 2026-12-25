package chat

import "time"

// Reader is someone who saw a message of ours.
type Reader struct {
	ID      int64
	Name    string
	PhotoID int64
	When    time.Time
}

// Listened reports whether the sender finds out when we play the message. A
// mention in one only counts as seen after that.
func (m *Message) Listened() bool {
	return m.File != nil && (m.File.Kind == Voice || m.File.Round)
}
