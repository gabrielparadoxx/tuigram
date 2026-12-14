package telegram

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

const unknown = "Unknown"

// peer is what we remember about a user, group or channel.
type peer struct {
	name    string
	kind    chat.Kind
	canSend bool
	// input is nil if we only know the name.
	input tg.InputPeerClass
	// photo is 0 without a profile picture.
	photo   int64
	photoDC int
	owner   bool
	forum   bool
	left    bool // a public one we aren't in
	rights  chat.Right
}

func peerID(p tg.PeerClass) int64 {
	switch p := p.(type) {
	case *tg.PeerUser:
		return p.UserID
	case *tg.PeerChat:
		return chat.GroupID(p.ChatID)
	case *tg.PeerChannel:
		return chat.ChannelID(p.ChannelID)
	}
	return 0
}

func userPeer(u *tg.User) peer {
	p := peer{kind: chat.User, canSend: !u.Deleted}
	p.name = chat.CleanLine(u.FirstName + " " + u.LastName)
	switch {
	case u.Self:
		p.name = "Saved Messages"
	case u.Deleted:
		p.name = "Deleted account"
	case p.name == "" && u.Username != "":
		p.name = "@" + chat.CleanLine(u.Username)
	case p.name == "":
		p.name = "Unnamed"
	}
	if u.Bot {
		p.kind = chat.Bot
	}
	if ph, ok := u.Photo.(*tg.UserProfilePhoto); ok {
		p.photo, p.photoDC = ph.PhotoID, ph.DCID
	}
	if !u.Min {
		p.input = &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash}
	}
	return p
}

func groupPeer(c *tg.Chat) peer {
	rights, admin := c.GetAdminRights()
	p := peer{
		owner: c.Creator, rights: fromRights(rights),
		name:    title(c.Title),
		kind:    chat.Group,
		canSend: !c.Left && !c.Deactivated && (c.Creator || admin || !c.DefaultBannedRights.SendMessages),
		input:   &tg.InputPeerChat{ChatID: c.ID},
	}
	p.setPhoto(c.Photo)
	return p
}

func (p *peer) setPhoto(photo tg.ChatPhotoClass) {
	if ph, ok := photo.(*tg.ChatPhoto); ok {
		p.photo, p.photoDC = ph.PhotoID, ph.DCID
	}
}

func channelPeer(c *tg.Channel) peer {
	p := peer{name: title(c.Title), kind: chat.Group}
	admin, isAdmin := c.GetAdminRights()
	p.owner, p.rights = c.Creator, fromRights(admin)
	p.forum, p.left = c.Forum, c.Left
	if c.Broadcast {
		p.kind = chat.Channel
		p.canSend = c.Creator || admin.PostMessages
	} else {
		banned := c.BannedRights.SendMessages || c.DefaultBannedRights.SendMessages
		p.canSend = c.Creator || isAdmin || (!c.Left && !banned)
	}
	p.setPhoto(c.Photo)
	if !c.Min {
		p.input = &tg.InputPeerChannel{ChannelID: c.ID, AccessHash: c.AccessHash}
	}
	return p
}

func title(s string) string {
	if s = chat.CleanLine(s); s != "" {
		return s
	}
	return "Untitled"
}

func (c *Client) remember(e tg.Entities) {
	c.mu.Lock()
	defer c.mu.Unlock()
	put := func(id int64, p peer) {
		// "Min" records lack a usable access hash, and may have partial
		// rights, so they never replace a full one.
		if old, ok := c.peers[id]; ok && old.input != nil && p.input == nil {
			if old.name != unknown {
				return
			}
			p.input = old.input
		}
		c.peers[id] = p
	}
	for _, u := range e.Users {
		put(u.ID, userPeer(u))
	}
	for _, g := range e.Chats {
		put(chat.GroupID(g.ID), groupPeer(g))
	}
	for _, ch := range e.Channels {
		put(chat.ChannelID(ch.ID), channelPeer(ch))
	}
}

func (c *Client) peer(id int64) (peer, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.peers[id]
	return p, ok
}

func (c *Client) name(id int64) string {
	if id == c.selfID {
		return "You"
	}
	if p, ok := c.peer(id); ok {
		return p.name
	}
	return unknown
}

func (c *Client) message(raw tg.MessageClass) (chat.Message, bool) {
	switch m := raw.(type) {
	case *tg.Message:
		out := chat.Message{
			ID:     m.ID,
			ChatID: peerID(m.PeerID),
			Media:  mediaLabel(m.Media),
			Date:   time.Unix(int64(m.Date), 0),
			Out:    m.Out,
			Pinned: m.Pinned,
			Edited: m.EditDate != 0 && !m.EditHide,
		}
		out.Text, out.Entities = formatted(m.Message, m.Entities)
		out.Album, _ = m.GetGroupedID()
		out.Buttons, out.Keyboard, out.EndKeyboard = buttons(m.ReplyMarkup)
		out.Topic = c.topic(out.ChatID, m.ReplyTo)
		switch x := m.Media.(type) {
		case *tg.MessageMediaPoll:
			p := poll(x.Poll, x.Results)
			out.Poll = &p
		case *tg.MessageMediaGeo:
			out.Place = place(x.Geo)
		case *tg.MessageMediaGeoLive:
			if out.Place = place(x.Geo); out.Place != nil {
				out.Place.Live = true
			}
		case *tg.MessageMediaVenue:
			if out.Place = place(x.Geo); out.Place != nil {
				out.Place.Title, out.Place.Address = chat.CleanLine(x.Title), chat.CleanLine(x.Address)
			}
		}
		out.File = file(m.Media, out.ChatID, out.ID)
		c.sender(&out, m.FromID)
		if r, ok := m.ReplyTo.(*tg.MessageReplyHeader); ok && r.ReplyToPeerID == nil {
			// In forums every message "replies" to the start of its topic.
			if !r.ForumTopic || r.ReplyToTopID != 0 {
				out.ReplyTo = r.ReplyToMsgID
			}
		}
		if f, ok := m.GetFwdFrom(); ok {
			out.Forward = chat.CleanLine(f.FromName)
			if f.FromID != nil {
				out.Forward = c.name(peerID(f.FromID))
			}
			if out.Forward == "" {
				out.Forward = unknown
			}
		}
		if out.Text == "" && out.Media == "" {
			out.Media = "unsupported message"
		}
		return out, true
	case *tg.MessageService:
		out := chat.Message{
			ID:      m.ID,
			ChatID:  peerID(m.PeerID),
			Date:    time.Unix(int64(m.Date), 0),
			Out:     m.Out,
			Service: true,
			Topic:   c.topic(peerID(m.PeerID), m.ReplyTo),
		}
		if _, ok := m.Action.(*tg.MessageActionTopicCreate); ok {
			out.Topic = m.ID // it's the start of it
		}
		c.sender(&out, m.FromID)
		out.Text = out.Sender + " " + c.action(m.Action)
		return out, true
	}
	return chat.Message{}, false
}

// topic returns the part of a forum a message is in.
func (c *Client) topic(chatID int64, raw tg.MessageReplyHeaderClass) int {
	if p, _ := c.peer(chatID); !p.forum {
		return 0
	}
	if r, ok := raw.(*tg.MessageReplyHeader); ok && r.ForumTopic {
		if r.ReplyToTopID != 0 {
			return r.ReplyToTopID
		}
		return r.ReplyToMsgID
	}
	return 1
}

func place(raw tg.GeoPointClass) *chat.Place {
	if g, ok := raw.(*tg.GeoPoint); ok {
		return &chat.Place{Lat: g.Lat, Long: g.Long}
	}
	return nil
}

func (c *Client) sender(m *chat.Message, from tg.PeerClass) {
	// Private chats and channel posts leave out the sender.
	switch {
	case from != nil:
		m.SenderID = peerID(from)
	case m.Out:
		m.SenderID = c.selfID
	default:
		m.SenderID = m.ChatID
	}
	m.Sender = c.name(m.SenderID)

	// Some senders come without an access hash. Telegram lets us refer to
	// them through a message they wrote instead.
	c.mu.Lock()
	defer c.mu.Unlock()
	who, known := c.peers[m.SenderID]
	where, ok := c.peers[m.ChatID].input.(*tg.InputPeerChannel)
	if known && ok && who.input == nil && m.SenderID > 0 {
		who.input = &tg.InputPeerUserFromMessage{Peer: where, MsgID: m.ID, UserID: m.SenderID}
		c.peers[m.SenderID] = who
	}
}

func (c *Client) action(a tg.MessageActionClass) string {
	switch a := a.(type) {
	case *tg.MessageActionChatCreate:
		return "created the group"
	case *tg.MessageActionChannelCreate:
		return "was created"
	case *tg.MessageActionChatEditTitle:
		return fmt.Sprintf("renamed the chat to %q", chat.CleanLine(a.Title))
	case *tg.MessageActionChatEditPhoto:
		return "changed the chat photo"
	case *tg.MessageActionChatDeletePhoto:
		return "removed the chat photo"
	case *tg.MessageActionChatAddUser:
		names := make([]string, len(a.Users))
		for i, id := range a.Users {
			names[i] = c.name(id)
		}
		return "added " + strings.Join(names, ", ")
	case *tg.MessageActionChatDeleteUser:
		return "removed " + c.name(a.UserID)
	case *tg.MessageActionChatJoinedByLink, *tg.MessageActionChatJoinedByRequest:
		return "joined the group"
	case *tg.MessageActionPinMessage:
		return "pinned a message"
	case *tg.MessageActionPhoneCall:
		if a.Duration > 0 {
			return "called, " + (time.Duration(a.Duration) * time.Second).String()
		}
		return "called, no answer"
	case *tg.MessageActionGroupCall:
		return "started or ended a call"
	case *tg.MessageActionContactSignUp:
		return "joined Telegram"
	case *tg.MessageActionHistoryClear:
		return "cleared the history"
	case *tg.MessageActionTopicCreate:
		return fmt.Sprintf("created the topic %q", chat.CleanLine(a.Title))
	}
	return "did something this app can't show yet"
}

func mediaLabel(m tg.MessageMediaClass) string {
	switch m := m.(type) {
	case nil, *tg.MessageMediaEmpty, *tg.MessageMediaWebPage:
		return ""
	case *tg.MessageMediaPhoto:
		return "photo"
	case *tg.MessageMediaDocument:
		if d, ok := m.Document.(*tg.Document); ok {
			return documentLabel(d)
		}
		return "file"
	case *tg.MessageMediaContact:
		return "contact " + chat.CleanLine(m.FirstName+" "+m.LastName)
	case *tg.MessageMediaGeo, *tg.MessageMediaGeoLive:
		return "location"
	case *tg.MessageMediaVenue:
		return "location " + chat.CleanLine(m.Title)
	case *tg.MessageMediaPoll:
		return "poll " + chat.CleanLine(m.Poll.Question.Text)
	case *tg.MessageMediaDice:
		return fmt.Sprintf("%s %d", chat.CleanLine(m.Emoticon), m.Value)
	case *tg.MessageMediaStory:
		return "story"
	case *tg.MessageMediaGame:
		return "game"
	case *tg.MessageMediaInvoice:
		return "invoice"
	case *tg.MessageMediaToDo:
		return "checklist"
	}
	return "unsupported media"
}

func documentLabel(d *tg.Document) string {
	var name, label string
	for _, attr := range d.Attributes {
		switch a := attr.(type) {
		case *tg.DocumentAttributeSticker:
			return strings.TrimSpace("sticker " + chat.CleanLine(a.Alt))
		case *tg.DocumentAttributeAnimated:
			label = "GIF"
		case *tg.DocumentAttributeVideo:
			if label == "" {
				label = "video " + clock(int(a.Duration))
				if a.RoundMessage {
					label = "video message " + clock(int(a.Duration))
				}
			}
		case *tg.DocumentAttributeAudio:
			label = "audio " + clock(a.Duration)
			if a.Voice {
				label = "voice " + clock(a.Duration)
			}
		case *tg.DocumentAttributeFilename:
			name = chat.CleanLine(a.FileName)
		}
	}
	if label != "" {
		return label
	}
	return strings.TrimSpace("file " + name)
}

func clock(seconds int) string { return fmt.Sprintf("%d:%02d", seconds/60, seconds%60) }

// utf16Part cuts a piece out of a text. Telegram counts in UTF-16 units.
func utf16Part(s string, offset, length int) string {
	u := utf16.Encode([]rune(s))
	if offset < 0 || length < 0 || offset > len(u) || length > len(u)-offset {
		return ""
	}
	return string(utf16.Decode(u[offset : offset+length]))
}
