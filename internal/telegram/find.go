package telegram

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
	"tuigram/internal/secret"
)

// bare describes a chat we know, without what is in it.
func (c *Client) bare(id int64) (chat.Chat, bool) {
	p, ok := c.peer(id)
	if !ok || p.input == nil {
		return chat.Chat{}, false
	}
	return chat.Chat{ID: id, Self: id == c.selfID, Name: p.name, Username: p.username, Kind: p.kind, CanSend: p.canSend, PhotoID: p.photo,
		Owner: p.owner, Rights: p.rights, Forum: p.forum, Outside: p.left, Contact: p.contact}, true
}

// dialog describes a chat from the list.
func (c *Client) dialog(ctx context.Context, d *tg.Dialog, last chat.Message) (chat.Chat, bool) {
	out, ok := c.bare(peerID(d.Peer))
	if !ok {
		return out, false
	}
	out.Pinned, out.Archived = d.Pinned, d.FolderID == archive
	out.Muted = c.isMuted(ctx, out.Kind, d.NotifySettings)
	out.Unread, out.ReadOutbox, out.LastID = d.UnreadCount, d.ReadOutboxMaxID, d.TopMessage
	out.Mentions = d.UnreadMentionsCount
	out.Last, out.Preview = last.Date, last.Preview(out.Kind)
	out.Draft = draft(d.Draft)
	return out, true
}

// Chat returns a single chat, which may not be in the list.
func (c *Client) Chat(ctx context.Context, id int64) (chat.Chat, error) {
	if chat.IsSecret(id) {
		var out chat.Chat
		err := c.secret.look(id, func(x *secret.Chat) { out = c.secret.chat(x) })
		return out, err
	}
	in, err := c.input(id)
	if err != nil {
		return chat.Chat{}, err
	}
	list, err := c.dialogs(ctx, []tg.InputDialogPeerClass{&tg.InputDialogPeer{Peer: in}})
	if err != nil {
		return chat.Chat{}, err
	}
	for _, x := range list {
		if x.ID == id {
			return x, nil
		}
	}
	out, ok := c.bare(id)
	if !ok {
		return out, errors.New("this chat isn't available")
	}
	return out, nil
}

// Notifications.

func notifyPeer(p tg.NotifyPeerClass) (int64, bool) {
	if p, ok := p.(*tg.NotifyPeer); ok {
		return peerID(p.Peer), true
	}
	return 0, false
}

// isMuted looks at the settings of a chat, or at those for all chats of its
// kind if it has none.
func (c *Client) isMuted(ctx context.Context, kind chat.Kind, s tg.PeerNotifySettings) bool {
	if until, ok := s.GetMuteUntil(); ok {
		return int64(until) > time.Now().Unix()
	}
	var group tg.InputNotifyPeerClass = &tg.InputNotifyUsers{}
	switch kind {
	case chat.Group:
		group = &tg.InputNotifyChats{}
	case chat.Channel:
		group = &tg.InputNotifyBroadcasts{}
	case chat.Bot:
		kind = chat.User
	}
	c.mu.Lock()
	muted, known := c.mutedKinds[kind]
	c.mu.Unlock()
	if known {
		return muted
	}
	// Not important enough to fail for.
	if res, err := c.api.AccountGetNotifySettings(ctx, group); err == nil {
		until, _ := res.GetMuteUntil()
		muted = int64(until) > time.Now().Unix()
	}
	c.mu.Lock()
	c.mutedKinds[kind] = muted
	c.mu.Unlock()
	return muted
}

// Mute turns notifications off until a time, or on with a zero time.
func (c *Client) Mute(ctx context.Context, id int64, until time.Time) error {
	if chat.IsSecret(id) {
		return c.secret.mute(ctx, id, until)
	}
	in, err := c.input(id)
	if err != nil {
		return err
	}
	var s tg.InputPeerNotifySettings
	s.SetMuteUntil(when(until)) // 0 is sent too, and means now
	_, err = c.api.AccountUpdateNotifySettings(ctx, &tg.AccountUpdateNotifySettingsRequest{Peer: &tg.InputNotifyPeer{Peer: in}, Settings: s})
	return friendly(err)
}

// Archive moves a chat to the archive, or back.
func (c *Client) Archive(ctx context.Context, id int64, on bool) error {
	in, err := c.input(id)
	if err != nil {
		return err
	}
	folder := 0
	if on {
		folder = archive
	}
	_, err = c.api.FoldersEditPeerFolders(ctx, []tg.InputFolderPeer{{Peer: in, FolderID: folder}})
	return friendly(err)
}

// Topics.

// Topics returns the parts of a forum.
func (c *Client) Topics(ctx context.Context, id int64) ([]chat.Topic, error) {
	in, err := c.input(id)
	if err != nil {
		return nil, err
	}
	var out []chat.Topic
	seen := map[int]bool{}
	req := &tg.MessagesGetForumTopicsRequest{Peer: in, Limit: 100}
	for range 5 {
		res, err := c.api.MessagesGetForumTopics(ctx, req)
		if err != nil {
			return nil, friendly(err)
		}
		c.remember(tg.EntitiesFrom(res.Users, res.Chats))
		last := map[int]chat.Message{}
		for _, raw := range res.Messages {
			if m, ok := c.message(raw); ok {
				last[m.ID] = m
			}
		}
		added := 0
		for _, raw := range res.Topics {
			t, ok := raw.(*tg.ForumTopic)
			if !ok || seen[t.ID] {
				continue
			}
			seen[t.ID] = true
			added++
			top := last[t.TopMessage]
			if !t.Hidden {
				out = append(out, chat.Topic{ID: t.ID, Name: title(t.Title), Unread: t.UnreadCount, LastID: t.TopMessage,
					Closed: t.Closed, Pinned: t.Pinned, Preview: top.Preview(chat.Group)})
			}
			req.OffsetTopic, req.OffsetID, req.OffsetDate = t.ID, t.TopMessage, t.Date
			if !top.Date.IsZero() && !res.OrderByCreateDate {
				req.OffsetDate = int(top.Date.Unix())
			}
		}
		if added == 0 || len(seen) >= res.Count {
			break
		}
	}
	return out, nil
}

// Searching.

// Search finds messages, newest first. A chat of 0 searches everywhere.
func (c *Client) Search(ctx context.Context, id int64, topic int, query string, before, limit int) ([]chat.Message, error) {
	if chat.IsSecret(id) {
		return c.secret.search(id, query, before, limit)
	}
	var res tg.MessagesMessagesClass
	var err error
	if id == 0 {
		res, err = c.api.MessagesSearchGlobal(ctx, &tg.MessagesSearchGlobalRequest{Q: query, Filter: &tg.InputMessagesFilterEmpty{},
			OffsetPeer: &tg.InputPeerEmpty{}, Limit: limit})
	} else {
		var in tg.InputPeerClass
		if in, err = c.input(id); err != nil {
			return nil, err
		}
		res, err = c.api.MessagesSearch(ctx, &tg.MessagesSearchRequest{Peer: in, Q: query, TopMsgID: topic,
			Filter: &tg.InputMessagesFilterEmpty{}, OffsetID: before, Limit: limit})
	}
	if err != nil {
		return nil, friendly(err)
	}
	out := c.page(res)
	slices.Reverse(out)
	return out, nil
}

// FindChats looks for people, groups and channels by name.
func (c *Client) FindChats(ctx context.Context, query string) ([]chat.Chat, error) {
	res, err := c.api.ContactsSearch(ctx, &tg.ContactsSearchRequest{Q: strings.TrimPrefix(query, "@"), Limit: 30})
	if err != nil {
		return nil, friendly(err)
	}
	c.remember(tg.EntitiesFrom(res.Users, res.Chats))
	var out []chat.Chat
	seen := map[int64]bool{}
	for _, p := range append(res.MyResults, res.Results...) {
		id := peerID(p)
		if found, ok := c.bare(id); ok && !seen[id] {
			seen[id] = true
			out = append(out, found)
		}
	}
	return out, nil
}

// Contacts returns the people in our contacts.
func (c *Client) Contacts(ctx context.Context) ([]chat.Chat, error) {
	res, err := c.api.ContactsGetContacts(ctx, 0)
	if err != nil {
		return nil, friendly(err)
	}
	list, ok := res.(*tg.ContactsContacts)
	if !ok {
		return nil, nil
	}
	c.remember(tg.EntitiesFrom(list.Users, nil))
	var out []chat.Chat
	for _, raw := range list.Users {
		if u, ok := c.bare(raw.GetID()); ok && !u.Self {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b chat.Chat) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// Links.

type link struct {
	name, hash, start string
	channel           int64 // of a private one
	message           int
}

var (
	username   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{3,31}$`)
	inviteHash = regexp.MustCompile(`^[A-Za-z0-9_-]{6,64}$`)
	// These are pages of t.me, not names.
	reserved = []string{"addstickers", "addemoji", "addtheme", "addlist", "share", "proxy", "socks", "login", "confirmphone",
		"setlanguage", "invoice", "boost", "giftcode", "contact", "iv", "bg", "nft"}
)

// parseLink understands @name, t.me and tg:// links.
func parseLink(s string) (l link, ok bool) {
	s = strings.TrimSpace(s)
	if name, found := strings.CutPrefix(s, "@"); found {
		return link{name: name}, username.MatchString(name)
	}
	if !strings.Contains(s, "://") {
		if username.MatchString(s) {
			return link{name: s}, true
		}
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return l, false
	}
	q := u.Query()
	switch host := strings.TrimPrefix(strings.ToLower(u.Host), "www."); {
	case u.Scheme == "tg" && host == "resolve":
		l.name, l.start = q.Get("domain"), q.Get("start")
		l.message, _ = strconv.Atoi(q.Get("post"))
		return l, username.MatchString(l.name)
	case u.Scheme == "tg" && host == "join":
		l.hash = q.Get("invite")
		return l, inviteHash.MatchString(l.hash)
	case (u.Scheme != "http" && u.Scheme != "https") || !slices.Contains([]string{"t.me", "telegram.me", "telegram.dog"}, host):
		return l, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	last := func() int { // after the topic, if there is one
		n, _ := strconv.Atoi(parts[len(parts)-1])
		return n
	}
	switch {
	case strings.HasPrefix(parts[0], "+"):
		l.hash = parts[0][1:]
		return l, inviteHash.MatchString(l.hash)
	case parts[0] == "joinchat" && len(parts) == 2:
		l.hash = parts[1]
		return l, inviteHash.MatchString(l.hash)
	case parts[0] == "c" && len(parts) >= 3:
		l.channel, err = strconv.ParseInt(parts[1], 10, 64)
		l.message = last()
		return l, err == nil && l.channel > 0
	case parts[0] == "s" && len(parts) >= 2: // the web preview
		parts = parts[1:]
	}
	if slices.Contains(reserved, strings.ToLower(parts[0])) || !username.MatchString(parts[0]) {
		return l, false
	}
	l.name, l.start = parts[0], q.Get("start")
	if len(parts) > 1 {
		l.message = last()
	}
	return l, true
}

// Resolve finds out what a t.me link or a @name leads to.
func (c *Client) Resolve(ctx context.Context, s string) (chat.Invite, error) {
	l, ok := parseLink(s)
	if !ok {
		return chat.Invite{}, chat.ErrNoChat
	}
	known := func(id int64) (chat.Invite, error) {
		found, ok := c.bare(id)
		if !ok {
			return chat.Invite{}, errors.New("this chat isn't available")
		}
		return chat.Invite{Chat: &found, Joined: !found.Outside, Name: found.Name, Kind: found.Kind, Message: l.message, Start: l.start}, nil
	}
	if l.channel != 0 {
		out, err := known(chat.ChannelID(l.channel))
		if err != nil {
			return out, errors.New("this link is to a private chat you aren't in, or one I haven't loaded yet")
		}
		return out, nil
	}
	if l.hash == "" {
		res, err := c.api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: l.name})
		if err != nil {
			return chat.Invite{}, friendly(err)
		}
		c.remember(tg.EntitiesFrom(res.Users, res.Chats))
		return known(peerID(res.Peer))
	}
	res, err := c.api.MessagesCheckChatInvite(ctx, l.hash)
	if err != nil {
		return chat.Invite{}, friendly(err)
	}
	switch r := res.(type) {
	case *tg.ChatInviteAlready:
		return known(c.meet(r.Chat))
	case *tg.ChatInvitePeek:
		out, err := known(c.meet(r.Chat))
		out.Joined, out.Ref = false, l.hash
		return out, err
	case *tg.ChatInvite:
		out := chat.Invite{Name: title(r.Title), About: chat.Clean(r.About), Members: r.ParticipantsCount, Approval: r.RequestNeeded, Kind: chat.Group, Ref: l.hash}
		if r.Broadcast {
			out.Kind = chat.Channel
		}
		if r.SubscriptionFormID != 0 || r.SubscriptionPricing.Amount != 0 {
			return out, errors.New("joining this channel costs Telegram Stars, use an official app for it")
		}
		return out, nil
	}
	return chat.Invite{}, errors.New("that link doesn't work")
}

// meet remembers a group or channel and returns its ID.
func (c *Client) meet(raw tg.ChatClass) int64 {
	c.remember(tg.EntitiesFrom(nil, []tg.ChatClass{raw}))
	if _, ok := raw.(*tg.Channel); ok {
		return chat.ChannelID(raw.GetID())
	}
	return chat.GroupID(raw.GetID())
}

// created finds the group or channel in the answer about a new one.
func (c *Client) created(res tg.UpdatesClass) (chat.Chat, error) {
	c.list(res)
	var chats []tg.ChatClass
	switch r := res.(type) {
	case *tg.Updates:
		chats = r.Chats
	case *tg.UpdatesCombined:
		chats = r.Chats
	}
	for _, raw := range chats {
		if out, ok := c.bare(c.meet(raw)); ok {
			return out, nil
		}
	}
	return chat.Chat{}, errors.New("Telegram didn't say where it is; it will show up in the list")
}

// Join enters a group or channel. It returns no chat if an admin has to agree
// first.
func (c *Client) Join(ctx context.Context, i chat.Invite) (*chat.Chat, error) {
	var res tg.MessagesChatInviteJoinResultClass
	var err error
	if hash, ok := i.Ref.(string); ok {
		res, err = c.api.MessagesImportChatInvite(ctx, hash)
	} else {
		if i.Chat == nil {
			return nil, errors.New("there's nothing to join")
		}
		in, inErr := c.input(i.Chat.ID)
		if inErr != nil {
			return nil, inErr
		}
		ch, ok := channel(in)
		if !ok {
			return nil, errors.New("you need a link to join this")
		}
		res, err = c.api.ChannelsJoinChannel(ctx, &tg.ChannelsJoinChannelRequest{Channel: ch})
	}
	if tgerr.Is(err, "INVITE_REQUEST_SENT") {
		return nil, nil
	}
	if err != nil && !tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
		return nil, friendly(err)
	}
	if ok, is := res.(*tg.MessagesChatInviteJoinResultOk); is && err == nil {
		c.list(ok.Updates)
		if i.Chat == nil {
			out, err := c.created(ok.Updates)
			return &out, err
		}
	} else if err == nil {
		return nil, errors.New("an official app is needed to join this one")
	}
	if i.Chat == nil {
		return nil, errors.New("you're in already, look for it in the list")
	}
	out, _ := c.bare(i.Chat.ID)
	return &out, nil
}

// CreateGroup also returns who couldn't be added.
func (c *Client) CreateGroup(ctx context.Context, name string, members []int64) (chat.Chat, []string, error) {
	if len(members) == 0 { // small groups can't be empty
		res, err := c.api.ChannelsCreateChannel(ctx, &tg.ChannelsCreateChannelRequest{Megagroup: true, Title: name})
		if err != nil {
			return chat.Chat{}, nil, friendly(err)
		}
		out, err := c.created(res)
		return out, nil, err
	}
	req := &tg.MessagesCreateChatRequest{Title: name}
	for _, id := range members {
		user, err := c.inputUser(id)
		if err != nil {
			return chat.Chat{}, nil, err
		}
		req.Users = append(req.Users, user)
	}
	res, err := c.api.MessagesCreateChat(ctx, req)
	if err != nil {
		return chat.Chat{}, nil, friendly(err)
	}
	var missing []string
	for _, m := range res.MissingInvitees {
		missing = append(missing, c.name(m.UserID))
	}
	out, err := c.created(res.Updates)
	return out, missing, err
}

// CreateChannel creates a channel with a description.
func (c *Client) CreateChannel(ctx context.Context, name, about string) (chat.Chat, error) {
	res, err := c.api.ChannelsCreateChannel(ctx, &tg.ChannelsCreateChannelRequest{Broadcast: true, Title: name, About: about})
	if err != nil {
		return chat.Chat{}, friendly(err)
	}
	return c.created(res)
}
