package telegram

import (
	"context"
	"errors"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
	"tuigram/internal/secret"
)

// Shared media.

var sharedFilters = map[chat.SharedKind]tg.MessagesFilterClass{
	chat.Photos: &tg.InputMessagesFilterPhotos{},
	chat.Videos: &tg.InputMessagesFilterVideo{},
	chat.Files:  &tg.InputMessagesFilterDocument{},
	chat.Music:  &tg.InputMessagesFilterMusic{},
	chat.Links:  &tg.InputMessagesFilterURL{},
	chat.Voices: &tg.InputMessagesFilterRoundVoice{},
	chat.GIFs:   &tg.InputMessagesFilterGif{},
}

// SharedCounts returns how much of each kind was shared in a chat.
func (c *Client) SharedCounts(ctx context.Context, id int64) (map[chat.SharedKind]int, error) {
	in, err := c.input(id)
	if err != nil {
		return nil, err
	}
	req := &tg.MessagesGetSearchCountersRequest{Peer: in}
	kinds := map[uint32]chat.SharedKind{}
	for kind, f := range sharedFilters {
		req.Filters = append(req.Filters, f)
		kinds[f.TypeID()] = kind
	}
	res, err := c.api.MessagesGetSearchCounters(ctx, req)
	if err != nil {
		return nil, friendly(err)
	}
	out := map[chat.SharedKind]int{}
	for _, n := range res {
		if kind, ok := kinds[n.Filter.TypeID()]; ok {
			out[kind] = n.Count
		}
	}
	if id != c.selfID {
		// Not important enough to fail for.
		if saved, err := c.api.MessagesGetSavedHistory(ctx, &tg.MessagesGetSavedHistoryRequest{Peer: in, Limit: 1}); err == nil {
			switch s := saved.(type) {
			case *tg.MessagesMessages:
				out[chat.SavedMessages] = len(s.Messages)
			case *tg.MessagesMessagesSlice:
				out[chat.SavedMessages] = s.Count
			}
		}
	}
	return out, nil
}

// Shared returns messages of a kind older than before, newest first.
func (c *Client) Shared(ctx context.Context, id int64, kind chat.SharedKind, before, limit int) ([]chat.Message, error) {
	in, err := c.input(id)
	if err != nil {
		return nil, err
	}
	var res tg.MessagesMessagesClass
	if kind == chat.SavedMessages {
		res, err = c.api.MessagesGetSavedHistory(ctx, &tg.MessagesGetSavedHistoryRequest{Peer: in, OffsetID: before, Limit: limit})
	} else {
		res, err = c.api.MessagesSearch(ctx, &tg.MessagesSearchRequest{Peer: in, Filter: sharedFilters[kind], OffsetID: before, Limit: limit})
	}
	if err != nil {
		return nil, friendly(err)
	}
	page, ok := res.AsModified()
	if !ok {
		return nil, nil
	}
	c.remember(tg.EntitiesFrom(page.GetUsers(), page.GetChats()))
	var out []chat.Message
	for _, raw := range page.GetMessages() {
		m, ok := c.message(raw)
		if !ok {
			continue
		}
		if full, ok := raw.(*tg.Message); ok && kind == chat.Links {
			m.Link = linkIn(full)
		}
		out = append(out, m)
	}
	return out, nil
}

// linkIn returns the first web address in a message.
func linkIn(m *tg.Message) string {
	for _, raw := range m.Entities {
		switch e := raw.(type) {
		case *tg.MessageEntityTextURL:
			if l := chat.WebAddress(e.URL); l != "" {
				return l
			}
		case *tg.MessageEntityURL:
			if l := chat.WebAddress(utf16Part(m.Message, e.Offset, e.Length)); l != "" {
				return l
			}
		}
	}
	if w, ok := m.Media.(*tg.MessageMediaWebPage); ok {
		if p, ok := w.Webpage.(*tg.WebPage); ok {
			return chat.WebAddress(p.URL)
		}
	}
	return ""
}

// CommonChats returns the groups we share with someone.
func (c *Client) CommonChats(ctx context.Context, id int64) ([]chat.Chat, error) {
	user, err := c.inputUser(id)
	if err != nil {
		return nil, err
	}
	res, err := c.api.MessagesGetCommonChats(ctx, &tg.MessagesGetCommonChatsRequest{UserID: user, Limit: 100})
	if err != nil {
		return nil, friendly(err)
	}
	c.remember(tg.EntitiesFrom(nil, res.GetChats()))
	var out []chat.Chat
	for _, raw := range res.GetChats() {
		id := raw.GetID()
		if _, ok := raw.(*tg.Channel); ok {
			id = chat.ChannelID(id)
		} else {
			id = chat.GroupID(id)
		}
		if p, ok := c.peer(id); ok {
			out = append(out, chat.Chat{ID: id, Name: p.name, Kind: p.kind, PhotoID: p.photo})
		}
	}
	return out, nil
}

// Contacts.

// SetContact adds or renames a contact.
func (c *Client) SetContact(ctx context.Context, id int64, first, last string) error {
	user, err := c.inputUser(id)
	if err != nil {
		return err
	}
	res, err := c.api.ContactsAddContact(ctx, &tg.ContactsAddContactRequest{ID: user, FirstName: first, LastName: last})
	c.learn(res)
	return friendly(err)
}

// DeleteContact removes someone from our contacts.
func (c *Client) DeleteContact(ctx context.Context, id int64) error {
	user, err := c.inputUser(id)
	if err != nil {
		return err
	}
	res, err := c.api.ContactsDeleteContacts(ctx, []tg.InputUserClass{user})
	c.learn(res)
	return friendly(err)
}

// learn remembers changed names in the answer to a request.
func (c *Client) learn(res tg.UpdatesClass) {
	if u, ok := res.(*tg.Updates); ok {
		c.remember(tg.EntitiesFrom(u.Users, u.Chats))
	}
}

// SetBlocked blocks someone, or unblocks them.
func (c *Client) SetBlocked(ctx context.Context, id int64, blocked bool) error {
	in, err := c.input(id)
	if err != nil {
		return err
	}
	if blocked {
		_, err = c.api.ContactsBlock(ctx, &tg.ContactsBlockRequest{ID: in})
	} else {
		_, err = c.api.ContactsUnblock(ctx, &tg.ContactsUnblockRequest{ID: in})
	}
	return friendly(err)
}

// ShareContact sends the contact id to the chat to.
func (c *Client) ShareContact(ctx context.Context, id, to int64) (chat.Message, error) {
	in, err := c.input(to)
	if err != nil {
		return chat.Message{}, err
	}
	user, err := c.inputUser(id)
	if err != nil {
		return chat.Message{}, err
	}
	res, err := c.api.UsersGetUsers(ctx, []tg.InputUserClass{user})
	if err != nil {
		return chat.Message{}, friendly(err)
	}
	u := usersByID(res)[id]
	if u == nil || u.Phone == "" {
		return chat.Message{}, errors.New("you can't see their phone number")
	}
	random, err := randomID()
	if err != nil {
		return chat.Message{}, err
	}
	sent, err := c.api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{Peer: in, RandomID: random,
		Media: &tg.InputMediaContact{PhoneNumber: u.Phone, FirstName: u.FirstName, LastName: u.LastName}})
	if err != nil {
		return chat.Message{}, friendly(err)
	}
	return c.sent(sent, chat.Message{ChatID: to, SenderID: c.selfID, Sender: lang.T("You"), Media: lang.T("contact"), Date: time.Now(), Out: true})
}

// Clearing and leaving chats.

// deleteHistory repeats the request until the server has nothing left to do.
func (c *Client) deleteHistory(ctx context.Context, in tg.InputPeerClass, keepChat, everyone bool) error {
	for {
		res, err := c.api.MessagesDeleteHistory(ctx, &tg.MessagesDeleteHistoryRequest{Peer: in, JustClear: keepChat, Revoke: everyone})
		if err != nil {
			return friendly(err)
		}
		if res.Offset <= 0 {
			return nil
		}
	}
}

// ClearHistory removes all messages but keeps the chat.
func (c *Client) ClearHistory(ctx context.Context, id int64, everyone bool) error {
	if chat.IsSecret(id) {
		return c.secret.with(ctx, id, func(x *secret.Chat) (secret.News, error) { return x.Clear(everyone), nil })
	}
	in, err := c.input(id)
	if err != nil {
		return err
	}
	ch, ok := channel(in)
	if !ok {
		return c.deleteHistory(ctx, in, true, everyone)
	}
	newest, err := c.api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: in, Limit: 1})
	if err != nil {
		return friendly(err)
	}
	page, ok := newest.AsModified()
	if !ok || len(page.GetMessages()) == 0 {
		return nil
	}
	// Never for everyone: that would wipe the group.
	_, err = c.api.ChannelsDeleteHistory(ctx, &tg.ChannelsDeleteHistoryRequest{Channel: ch, MaxID: page.GetMessages()[0].GetID()})
	return friendly(err)
}

// Leave leaves a group or channel.
func (c *Client) Leave(ctx context.Context, id int64) error {
	in, err := c.input(id)
	if err != nil {
		return err
	}
	if g, ok := in.(*tg.InputPeerChat); ok {
		_, err = c.api.MessagesDeleteChatUser(ctx, &tg.MessagesDeleteChatUserRequest{ChatID: g.ChatID, UserID: &tg.InputUserSelf{}})
	} else if ch, ok := channel(in); ok {
		_, err = c.api.ChannelsLeaveChannel(ctx, ch)
	} else {
		err = errors.New("this isn't a group")
	}
	if tgerr.Is(err, "USER_NOT_PARTICIPANT") {
		return nil // already left
	}
	return friendly(err)
}

// DeleteChat removes the chat too, after leaving it if it's a group.
func (c *Client) DeleteChat(ctx context.Context, id int64, everyone bool) error {
	if chat.IsSecret(id) {
		return c.secret.delete(ctx, id, everyone)
	}
	in, err := c.input(id)
	if err != nil {
		return err
	}
	if id < 0 {
		if err := c.Leave(ctx, id); err != nil {
			return err
		}
		if _, ok := channel(in); ok {
			return nil // leaving removes it
		}
		everyone = false
	}
	return c.deleteHistory(ctx, in, false, everyone)
}
