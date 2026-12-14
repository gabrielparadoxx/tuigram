package chat

// Right is a set of admin rights.
type Right uint32

const (
	ChangeInfo Right = 1 << iota
	DeleteMessages
	BanUsers
	InviteUsers
	PinMessages
	AddAdmins
	ManageCalls
	ManageTopics
	ManageTitles
	Anonymous
	PostMessages
	EditMessages
)

// Rights lists all of them with a description. The last two are for channels
// only, and those marked GroupOnly for groups only.
var Rights = []struct {
	Right       Right
	Name        string
	ChannelOnly bool
	GroupOnly   bool
}{
	{ChangeInfo, "change name and photo", false, false},
	{DeleteMessages, "delete messages", false, false},
	{BanUsers, "remove and mute people", false, true},
	{InviteUsers, "invite people", false, false},
	{PinMessages, "pin messages", false, true},
	{ManageCalls, "manage calls", false, false},
	{ManageTopics, "manage topics", false, true},
	{ManageTitles, "change member titles", false, true},
	{AddAdmins, "add new admins", false, false},
	{Anonymous, "stay anonymous", false, true},
	{PostMessages, "post messages", true, false},
	{EditMessages, "edit others' messages", true, false},
}

// UsualRights is a sensible start for a new admin.
const UsualRights = ChangeInfo | DeleteMessages | BanUsers | InviteUsers | PinMessages | ManageCalls

type Role int

const (
	Regular Role = iota
	Admin
	Owner
	Muted
	Banned
)

type Member struct {
	ID       int64
	Name     string
	Username string
	Role     Role
	// Title is shown next to the name, such as "moderator".
	Title  string
	Rights Right
	// CanEdit reports whether we may change this admin.
	CanEdit bool
	Self    bool
	Online  bool
	Status  string
	// Ref belongs to the backend.
	Ref any
}

type MemberFilter int

const (
	AllMembers MemberFilter = iota
	Admins
	MutedMembers
	BannedMembers
)

type Restriction int

const (
	// Lift removes a ban or mute.
	Lift Restriction = iota
	Mute
	Kick // can come back
	Ban
)

// StickerSet is a sticker pack, or a list such as the recent stickers.
type StickerSet struct {
	Title string
	Count int
	// Installed is set for packs we have added.
	Installed bool
	// List is set for lists, which can't be added or removed.
	List bool
	Ref  any
}

// StickerQuery says which stickers to find.
type StickerQuery struct {
	// Text is what was typed, and Emojis are the emojis it stands for.
	Text   string
	Emojis []string
	// Mine looks in our own packs, otherwise all of Telegram is searched.
	Mine bool
}
