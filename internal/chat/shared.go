package chat

// SharedKind is a kind of content shared in a chat.
type SharedKind int

const (
	SavedMessages SharedKind = iota // messages from this chat in Saved Messages
	Photos
	Videos
	Files
	Music
	Links
	Voices
	GIFs
	SharedKinds int = iota
)
