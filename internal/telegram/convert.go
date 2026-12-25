package telegram

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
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
	// username is without the @.
	username string
	// inline is set for bots which answer inside of messages.
	inline  bool
	contact bool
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
	p := peer{kind: chat.User, canSend: !u.Deleted, contact: u.Contact}
	p.name = chat.CleanLine(u.FirstName + " " + u.LastName)
	switch {
	case u.Self:
		p.name = lang.T("Saved Messages")
	case u.Deleted:
		p.name = lang.T("Deleted account")
	case p.name == "" && u.Username != "":
		p.name = "@" + chat.CleanLine(u.Username)
	case p.name == "":
		p.name = lang.T("Unnamed")
	}
	if u.Bot {
		p.kind = chat.Bot
		_, p.inline = u.GetBotInlinePlaceholder()
	}
	p.username = publicName(u.Username, u.Usernames)
	if ph, ok := u.Photo.(*tg.UserProfilePhoto); ok {
		p.photo, p.photoDC = ph.PhotoID, ph.DCID
	}
	if !u.Min {
		p.input = &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash}
	}
	return p
}

// publicName returns the username of a person, group or channel. Some have
// several, and then only the list is set.
func publicName(only string, list []tg.Username) string {
	if only != "" {
		return chat.CleanLine(only)
	}
	for _, n := range list {
		if n.Active {
			return chat.CleanLine(n.Username)
		}
	}
	return ""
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
	p.username = publicName(c.Username, c.Usernames)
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
	return lang.T("Untitled")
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
		return lang.T("You")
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
			// "Media" is what Telegram calls it, even if there is none.
			Mention: m.Mentioned && m.MediaUnread && !m.Out,
			Edited:  m.EditDate != 0 && !m.EditHide,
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
		if r, ok := m.GetReactions(); ok {
			out.Reactions, out.PartialReactions = reactions(r), r.Min
		}
		out.File = file(m.Media, out.ChatID, out.ID)
		out.Web = c.webPage(m, out.ChatID)
		c.sender(&out, m.FromID)
		if r, ok := m.ReplyTo.(*tg.MessageReplyHeader); ok && r.ReplyToPeerID == nil {
			// In forums every message "replies" to the start of its topic.
			if !r.ForumTopic || r.ReplyToTopID != 0 {
				out.ReplyTo, out.Quoted = r.ReplyToMsgID, chat.CleanLine(r.QuoteText)
			}
			out.Thread = r.ReplyToTopID
			if out.Thread == 0 {
				out.Thread = r.ReplyToMsgID
			}
		} else if ok {
			c.otherReply(&out, r)
		}
		if r, ok := m.GetReplies(); ok && r.Comments {
			out.CanComment, out.Comments = true, r.Replies
		}
		if f, ok := m.GetFwdFrom(); ok {
			out.Forward = chat.CleanLine(f.FromName)
			if f.FromID != nil {
				out.Forward = c.name(peerID(f.FromID))
				if p, ok := c.peer(peerID(f.FromID)); ok && p.input != nil {
					out.ForwardChat, out.ForwardMsg = peerID(f.FromID), f.ChannelPost
				}
			}
			if out.Forward == "" {
				out.Forward = unknown
			}
		}
		if out.Text == "" && out.Media == "" {
			out.Media = lang.T("unsupported message")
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
	if p, ok := c.peer(m.SenderID); ok && p.input != nil {
		m.SenderPhoto = p.photo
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
		return lang.T("created the group")
	case *tg.MessageActionChannelCreate:
		return lang.T("was created")
	case *tg.MessageActionChatEditTitle:
		return lang.F("renamed the chat to %q", chat.CleanLine(a.Title))
	case *tg.MessageActionChatEditPhoto:
		return lang.T("changed the chat photo")
	case *tg.MessageActionChatDeletePhoto:
		return lang.T("removed the chat photo")
	case *tg.MessageActionChatAddUser:
		names := make([]string, len(a.Users))
		for i, id := range a.Users {
			names[i] = c.name(id)
		}
		return lang.F("added %s", strings.Join(names, ", "))
	case *tg.MessageActionChatDeleteUser:
		return lang.F("removed %s", c.name(a.UserID))
	case *tg.MessageActionChatJoinedByLink, *tg.MessageActionChatJoinedByRequest:
		return lang.T("joined the group")
	case *tg.MessageActionPinMessage:
		return lang.T("pinned a message")
	case *tg.MessageActionPhoneCall:
		if a.Duration > 0 {
			return lang.F("called, %s", (time.Duration(a.Duration) * time.Second).String())
		}
		return lang.T("called, no answer")
	case *tg.MessageActionGroupCall:
		return lang.T("started or ended a call")
	case *tg.MessageActionContactSignUp:
		return lang.T("joined Telegram")
	case *tg.MessageActionHistoryClear:
		return lang.T("cleared the history")
	case *tg.MessageActionTopicCreate:
		return lang.F("created the topic %q", chat.CleanLine(a.Title))
	}
	return lang.T("did something this app can't show yet")
}

func mediaLabel(m tg.MessageMediaClass) string {
	switch m := m.(type) {
	case nil, *tg.MessageMediaEmpty, *tg.MessageMediaWebPage:
		return ""
	case *tg.MessageMediaPhoto:
		return lang.T("photo")
	case *tg.MessageMediaDocument:
		if d, ok := m.Document.(*tg.Document); ok {
			if label := documentLabel(d); m.Round && !strings.HasPrefix(label, lang.T("video message")) {
				dur := 0
				for _, a := range d.Attributes {
					if v, ok := a.(*tg.DocumentAttributeVideo); ok {
						dur = int(v.Duration)
					}
				}
				return lang.T(lang.T("video message")) + " " + clock(dur)
			} else {
				return label
			}
		}
		return lang.T("file")
	case *tg.MessageMediaContact:
		return lang.T("contact") + " " + chat.CleanLine(m.FirstName+" "+m.LastName)
	case *tg.MessageMediaGeo, *tg.MessageMediaGeoLive:
		return lang.T("location")
	case *tg.MessageMediaVenue:
		return lang.T("location") + " " + chat.CleanLine(m.Title)
	case *tg.MessageMediaPoll:
		return lang.T("poll") + " " + chat.CleanLine(m.Poll.Question.Text)
	case *tg.MessageMediaDice:
		return fmt.Sprintf("%s %d", chat.CleanLine(m.Emoticon), m.Value)
	case *tg.MessageMediaStory:
		return lang.T("story")
	case *tg.MessageMediaGame:
		return lang.T("game")
	case *tg.MessageMediaInvoice:
		return lang.T("invoice")
	case *tg.MessageMediaToDo:
		return lang.T("checklist")
	}
	return lang.T("unsupported media")
}

func documentLabel(d *tg.Document) string {
	var name, label string
	for _, attr := range d.Attributes {
		switch a := attr.(type) {
		case *tg.DocumentAttributeSticker:
			return strings.TrimSpace(lang.T("sticker") + " " + chat.CleanLine(a.Alt))
		case *tg.DocumentAttributeAnimated:
			label = lang.T("GIF")
		case *tg.DocumentAttributeVideo:
			if label == "" {
				label = lang.T("video") + " " + clock(int(a.Duration))
				if a.RoundMessage {
					label = lang.T(lang.T("video message")) + " " + clock(int(a.Duration))
				}
			}
		case *tg.DocumentAttributeAudio:
			label = lang.T("audio") + " " + clock(a.Duration)
			if a.Voice {
				label = lang.T("voice") + " " + clock(a.Duration)
			}
		case *tg.DocumentAttributeFilename:
			name = chat.CleanLine(a.FileName)
		}
	}
	if label != "" {
		return label
	}
	return strings.TrimSpace(lang.T("file") + " " + name)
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
