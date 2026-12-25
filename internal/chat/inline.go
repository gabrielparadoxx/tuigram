package chat

// Command is something a bot understands, such as /start.
type Command struct {
	Name  string // without the slash
	About string
	// Bot is the username of the bot, set in groups, where there may be
	// several.
	Bot string
}

// Inline is what a bot found for a text like "@pic cats".
type Inline struct {
	// Bot is unset if the name isn't one of a bot which can do this.
	Bot     bool
	Gallery bool // the pictures matter, not the titles
	Results []InlineResult
	// Next is where to go on, empty at the end.
	Next string
}

// InlineResult can be sent to the chat it was searched in.
type InlineResult struct {
	Title, About string
	// File is the picture to show, if there is one.
	File *File
	// Ref belongs to the backend.
	Ref any
}
