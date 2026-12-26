package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
	"tuigram/internal/secret"
)

const memberPage = 100

// rightFields connects our rights to Telegram's.
func rightFields(r *tg.ChatAdminRights) map[chat.Right]*bool {
	return map[chat.Right]*bool{
		chat.ChangeInfo: &r.ChangeInfo, chat.DeleteMessages: &r.DeleteMessages, chat.BanUsers: &r.BanUsers,
		chat.InviteUsers: &r.InviteUsers, chat.PinMessages: &r.PinMessages, chat.AddAdmins: &r.AddAdmins,
		chat.ManageCalls: &r.ManageCall, chat.ManageTopics: &r.ManageTopics, chat.ManageTitles: &r.ManageRanks,
		chat.Anonymous: &r.Anonymous, chat.PostMessages: &r.PostMessages, chat.EditMessages: &r.EditMessages,
	}
}

func fromRights(r tg.ChatAdminRights) (out chat.Right) {
	for right, on := range rightFields(&r) {
		if *on {
			out |= right
		}
	}
	return out
}

// toRights starts from what the admin had, to keep rights we don't know.
func toRights(base tg.ChatAdminRights, want chat.Right) tg.ChatAdminRights {
	base.Flags = 0
	for right, on := range rightFields(&base) {
		*on = want&right != 0
	}
	base.Other = true // makes someone an admin even without other rights
	return base
}

// friendly explains common refusals. Others keep Telegram's wording.
func friendly(err error) error {
	for code, text := range map[string]string{
		"QUOTE_TEXT_INVALID":                "Telegram can't find the quoted part, reply to the whole message instead",
		"PINNED_DIALOGS_TOO_MUCH":           "you can't pin any more chats",
		"CHAT_ADMIN_REQUIRED":               "only admins can do that here",
		"USER_ADMIN_INVALID":                "you can't change this admin, someone else made them one",
		"RIGHT_FORBIDDEN":                   "you can't give rights you don't have yourself",
		"USER_CREATOR":                      "you can't change the owner",
		"USER_NOT_PARTICIPANT":              "they aren't in this group",
		"CHAT_WRITE_FORBIDDEN":              "you can't write here",
		"MESSAGE_EDIT_TIME_EXPIRED":         "it's too old to edit",
		"MESSAGE_NOT_MODIFIED":              "nothing changed",
		"MESSAGE_DELETE_FORBIDDEN":          "you can't delete this message",
		"MESSAGE_AUTHOR_REQUIRED":           "only the author can edit it",
		"ADMIN_RANK_INVALID":                "that title isn't allowed",
		"ADMIN_RANK_EMOJI_NOT_ALLOWED":      "titles can't have emojis",
		"CHAT_NOT_MODIFIED":                 "nothing changed",
		"CHAT_SEND_STICKERS_FORBIDDEN":      "stickers aren't allowed here",
		"CHAT_SEND_GIFS_FORBIDDEN":          "GIFs aren't allowed here",
		"CHAT_SEND_PHOTOS_FORBIDDEN":        "photos aren't allowed here",
		"CHAT_SEND_VOICES_FORBIDDEN":        "voice messages aren't allowed here",
		"CHAT_SEND_DOCS_FORBIDDEN":          "files aren't allowed here",
		"VOICE_MESSAGES_FORBIDDEN":          "they don't accept voice messages",
		"MEDIA_CAPTION_TOO_LONG":            "the text is too long to go with a file",
		"PHOTO_INVALID_DIMENSIONS":          "Telegram doesn't accept photos of this shape",
		"FRESH_CHANGE_ADMINS_FORBIDDEN":     "this login is too new to change admins, try again in a day",
		"REACTION_INVALID":                  "this reaction isn't allowed here",
		"REACTIONS_TOO_MANY":                "this message has too many different reactions",
		"USER_RESTRICTED":                   "Telegram has restricted your account",
		"USER_PRIVACY_RESTRICTED":           "their privacy settings don't allow it",
		"CHANNELS_ADMIN_PUBLIC_TOO_MUCH":    "they are admin in too many groups",
		"PREMIUM_ACCOUNT_REQUIRED":          "this one needs Telegram Premium",
		"STICKERSETS_TOO_MUCH":              "you have too many sticker packs",
		"STICKERSET_INVALID":                "this sticker pack doesn't exist any more",
		"USERNAME_OCCUPIED":                 "someone else has that username",
		"USERNAME_INVALID":                  "a username needs 5 to 32 letters, digits or _, and starts with a letter",
		"USERNAME_PURCHASE_AVAILABLE":       "that username is for sale and can't be taken here",
		"USERNAME_NOT_MODIFIED":             "nothing changed",
		"ABOUT_TOO_LONG":                    "that's too long for your bio",
		"CHAT_ABOUT_NOT_MODIFIED":           "nothing changed",
		"FIRSTNAME_INVALID":                 "that first name isn't allowed",
		"BIRTHDAY_INVALID":                  "that isn't a possible birthday",
		"PHOTO_CROP_SIZE_SMALL":             "the picture is too small",
		"CHAT_FORWARDS_RESTRICTED":          "messages from this chat can't be forwarded",
		"CHAT_SEND_POLL_FORBIDDEN":          "polls aren't allowed here",
		"BROADCAST_PUBLIC_VOTERS_FORBIDDEN": "polls in channels are always anonymous",
		"REVOTE_NOT_ALLOWED":                "votes in this poll can't be changed",
		"MESSAGE_POLL_CLOSED":               "this poll is closed",
		"BOT_INLINE_DISABLED":               "this bot can't be used inside of messages",
		"QUERY_ID_INVALID":                  "these results are too old, search again",
		"RESULT_ID_INVALID":                 "these results are too old, search again",
		"INLINE_RESULT_EXPIRED":             "these results are too old, search again",
		"CHAT_SEND_INLINE_FORBIDDEN":        "bots can't be used inside of messages here",
		"BOT_RESPONSE_TIMEOUT":              "the bot didn't answer",
		"DATA_INVALID":                      "this button doesn't work any more",
		"MESSAGE_ID_INVALID":                "that message is gone",
		"MSG_ID_INVALID":                    "that message is gone",
		"CHAT_TOO_BIG":                      "Telegram only tells this in small groups",
		"MSG_TOO_OLD":                       "it's too old, Telegram only remembers this for a while",
		"MESSAGE_TOO_OLD":                   "it's too old, Telegram only remembers this for a while",
		"YOUR_PRIVACY_RESTRICTED":           "you hide when you were last online, so Telegram doesn't show you this either",
		"INVITE_HASH_EXPIRED":               "this invite link has expired",
		"INVITE_HASH_INVALID":               "this invite link doesn't work",
		"CHANNELS_TOO_MUCH":                 "you're in too many groups and channels",
		"USERS_TOO_MUCH":                    "the group is full",
		"USER_BANNED_IN_CHANNEL":            "you're limited from doing this in public groups",
		"USERNAME_NOT_OCCUPIED":             "nobody has that name",
		"SCHEDULE_DATE_TOO_LATE":            "that's more than a year away",
		"SCHEDULE_TOO_MUCH":                 "there are too many scheduled messages in this chat",
		"SCHEDULE_STATUS_PRIVATE":           "you can't see when they are online",
		"TOPIC_CLOSED":                      "this topic is closed",
		"CHAT_TITLE_EMPTY":                  "it needs a name",
		"USERS_TOO_FEW":                     "none of them can be added, they can join with a link",
		"ENTITY_BOUNDS_INVALID":             "Telegram didn't accept the formatting",
		"ADMINS_TOO_MUCH":                   "there are too many admins already",
	} {
		if tgerr.Is(err, code) {
			return errors.New(lang.T(text))
		}
	}
	if rpc, ok := tgerr.As(err); ok && rpc.Type == "SLOWMODE_WAIT" {
		return errors.New(lang.F("slow mode is on, wait %d seconds", rpc.Argument))
	}
	return err
}

// channel returns the request form of a channel or supergroup, or false for
// other chats.
func channel(in tg.InputPeerClass) (*tg.InputChannel, bool) {
	ch, ok := in.(*tg.InputPeerChannel)
	if !ok {
		return nil, false
	}
	return &tg.InputChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}, true
}

func (c *Client) inputUser(id int64) (tg.InputUserClass, error) {
	in, err := c.input(id)
	if err != nil {
		return nil, errors.New("this person isn't available")
	}
	switch in := in.(type) {
	case *tg.InputPeerUser:
		return &tg.InputUser{UserID: in.UserID, AccessHash: in.AccessHash}, nil
	case *tg.InputPeerUserFromMessage:
		return &tg.InputUserFromMessage{Peer: in.Peer, MsgID: in.MsgID, UserID: in.UserID}, nil
	}
	return nil, errors.New("this isn't a person")
}

// Members returns a page of members and how many there are in total.
func (c *Client) Members(ctx context.Context, chatID int64, filter chat.MemberFilter, query string, offset int) ([]chat.Member, int, error) {
	in, err := c.input(chatID)
	if err != nil {
		return nil, 0, err
	}
	if g, ok := in.(*tg.InputPeerChat); ok {
		if offset > 0 {
			return nil, 0, nil
		}
		return c.basicMembers(ctx, g.ChatID, filter, query)
	}
	ch, ok := channel(in)
	if !ok {
		return nil, 0, errors.New("this isn't a group")
	}

	page := func(f tg.ChannelParticipantsFilterClass, offset int) ([]chat.Member, int, error) {
		res, err := c.api.ChannelsGetParticipants(ctx, &tg.ChannelsGetParticipantsRequest{
			Channel: ch, Filter: f, Offset: offset, Limit: memberPage,
		})
		if err != nil {
			return nil, 0, friendly(err)
		}
		list, ok := res.(*tg.ChannelsChannelParticipants)
		if !ok {
			return nil, 0, nil
		}
		c.remember(tg.EntitiesFrom(list.Users, list.Chats))
		users := usersByID(list.Users)
		var out []chat.Member
		for _, p := range list.Participants {
			if m, ok := participant(p); ok {
				c.describe(&m, users)
				out = append(out, m)
			}
		}
		return out, list.Count, nil
	}

	switch filter {
	case chat.Admins:
		out, total, err := page(&tg.ChannelParticipantsAdmins{}, offset)
		return matching(out, query), total, err
	case chat.MutedMembers:
		return page(&tg.ChannelParticipantsBanned{Q: query}, offset)
	case chat.BannedMembers:
		return page(&tg.ChannelParticipantsKicked{Q: query}, offset)
	}
	if query != "" {
		return page(&tg.ChannelParticipantsSearch{Q: query}, offset)
	}
	out, total, err := page(&tg.ChannelParticipantsRecent{}, offset)
	if err != nil || offset > 0 {
		return out, total, err
	}
	// Admins come first.
	if admins, _, err := page(&tg.ChannelParticipantsAdmins{}, 0); err == nil {
		seen := map[int64]bool{}
		for _, m := range admins {
			seen[m.ID] = true
		}
		for _, m := range out {
			if !seen[m.ID] {
				admins = append(admins, m)
			}
		}
		out = admins
	}
	return out, total, nil
}

func usersByID(list []tg.UserClass) map[int64]*tg.User {
	out := map[int64]*tg.User{}
	for _, raw := range list {
		if u, ok := raw.(*tg.User); ok {
			out[u.ID] = u
		}
	}
	return out
}

func participant(raw tg.ChannelParticipantClass) (chat.Member, bool) {
	switch p := raw.(type) {
	case *tg.ChannelParticipant:
		return chat.Member{ID: p.UserID, Title: p.Rank}, true
	case *tg.ChannelParticipantSelf:
		return chat.Member{ID: p.UserID, Title: p.Rank}, true
	case *tg.ChannelParticipantAdmin:
		return chat.Member{ID: p.UserID, Role: chat.Admin, Title: p.Rank, CanEdit: p.CanEdit,
			Rights: fromRights(p.AdminRights), Ref: p.AdminRights}, true
	case *tg.ChannelParticipantCreator:
		return chat.Member{ID: p.UserID, Role: chat.Owner, Title: p.Rank, Rights: fromRights(p.AdminRights), Ref: p.AdminRights}, true
	case *tg.ChannelParticipantBanned:
		role := chat.Muted
		if p.BannedRights.ViewMessages {
			role = chat.Banned
		}
		return chat.Member{ID: peerID(p.Peer), Role: role, Title: p.Rank}, true
	}
	return chat.Member{}, false
}

func (c *Client) describe(m *chat.Member, users map[int64]*tg.User) {
	m.Name, m.Self, m.Title = c.name(m.ID), m.ID == c.selfID, chat.CleanLine(m.Title)
	if u := users[m.ID]; u != nil {
		m.Username = publicName(u.Username, u.Usernames)
		if u.Bot {
			m.Status = "bot"
		} else {
			m.Status = lastSeen(u.Status, time.Now())
		}
		_, m.Online = u.Status.(*tg.UserStatusOnline)
	}
}

func matching(list []chat.Member, query string) []chat.Member {
	if query == "" {
		return list
	}
	query = strings.ToLower(strings.TrimPrefix(query, "@"))
	var out []chat.Member
	for _, m := range list {
		if strings.Contains(strings.ToLower(m.Name+" "+m.Username+" "+m.Title), query) {
			out = append(out, m)
		}
	}
	return out
}

func (c *Client) basicMembers(ctx context.Context, id int64, filter chat.MemberFilter, query string) ([]chat.Member, int, error) {
	res, err := c.api.MessagesGetFullChat(ctx, id)
	if err != nil {
		return nil, 0, friendly(err)
	}
	c.remember(tg.EntitiesFrom(res.Users, res.Chats))
	full, _ := res.FullChat.(*tg.ChatFull)
	if full == nil {
		return nil, 0, nil
	}
	list, ok := full.Participants.(*tg.ChatParticipants)
	if !ok {
		return nil, 0, errors.New("you can't see the members of this group")
	}
	me, _ := c.peer(chat.GroupID(id))
	users := usersByID(res.Users)
	var admins, others []chat.Member
	for _, raw := range list.Participants {
		var m chat.Member
		switch p := raw.(type) {
		case *tg.ChatParticipant:
			m = chat.Member{ID: p.UserID, Title: p.Rank}
		case *tg.ChatParticipantAdmin:
			m = chat.Member{ID: p.UserID, Title: p.Rank, Role: chat.Admin, CanEdit: me.owner}
		case *tg.ChatParticipantCreator:
			m = chat.Member{ID: p.UserID, Title: p.Rank, Role: chat.Owner}
		}
		c.describe(&m, users)
		if m.Role == chat.Regular {
			others = append(others, m)
		} else {
			admins = append(admins, m)
		}
	}
	switch filter {
	case chat.AllMembers:
		admins = append(admins, others...)
	case chat.MutedMembers, chat.BannedMembers:
		return nil, 0, nil // small groups have neither
	}
	return matching(admins, query), len(admins), nil
}

// SetAdmin changes the rights of a member. No rights means no admin.
func (c *Client) SetAdmin(ctx context.Context, chatID int64, who chat.Member, rights chat.Right, title string) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	user, err := c.inputUser(who.ID)
	if err != nil {
		return err
	}
	if g, ok := in.(*tg.InputPeerChat); ok {
		_, err := c.api.MessagesEditChatAdmin(ctx, &tg.MessagesEditChatAdminRequest{ChatID: g.ChatID, UserID: user, IsAdmin: rights != 0})
		return friendly(err)
	}
	ch, ok := channel(in)
	if !ok {
		return errors.New("this isn't a group")
	}
	req := &tg.ChannelsEditAdminRequest{Channel: ch, UserID: user, Rank: title}
	if rights != 0 {
		base, _ := who.Ref.(tg.ChatAdminRights)
		req.AdminRights = toRights(base, rights)
	}
	_, err = c.api.ChannelsEditAdmin(ctx, req)
	return friendly(err)
}

// SetTitle changes what is shown next to the name of a member.
func (c *Client) SetTitle(ctx context.Context, chatID int64, who chat.Member, title string) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	if ch, ok := channel(in); ok && who.Role != chat.Regular {
		user, err := c.inputUser(who.ID)
		if err != nil {
			return err
		}
		rights, _ := who.Ref.(tg.ChatAdminRights)
		_, err = c.api.ChannelsEditAdmin(ctx, &tg.ChannelsEditAdminRequest{Channel: ch, UserID: user, AdminRights: rights, Rank: title})
		return friendly(err)
	}
	person, err := c.input(who.ID)
	if err != nil {
		return err
	}
	_, err = c.api.MessagesEditChatParticipantRank(ctx, &tg.MessagesEditChatParticipantRankRequest{Peer: in, Participant: person, Rank: title})
	return friendly(err)
}

// Restrict mutes a member until a time, removes or bans them, or lifts all of it.
func (c *Client) Restrict(ctx context.Context, chatID int64, userID int64, what chat.Restriction, until time.Time) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	if g, ok := in.(*tg.InputPeerChat); ok {
		if what != chat.Kick {
			return errors.New("small groups only allow removing people")
		}
		user, err := c.inputUser(userID)
		if err != nil {
			return err
		}
		_, err = c.api.MessagesDeleteChatUser(ctx, &tg.MessagesDeleteChatUserRequest{ChatID: g.ChatID, UserID: user})
		return friendly(err)
	}
	ch, ok := channel(in)
	if !ok {
		return errors.New("this isn't a group")
	}
	person, err := c.input(userID)
	if err != nil {
		return err
	}
	set := func(r tg.ChatBannedRights) error {
		_, err := c.api.ChannelsEditBanned(ctx, &tg.ChannelsEditBannedRequest{Channel: ch, Participant: person, BannedRights: r})
		return friendly(err)
	}
	switch what {
	case chat.Mute:
		return set(muted(until))
	case chat.Ban:
		return set(tg.ChatBannedRights{ViewMessages: true})
	case chat.Kick:
		// Removing someone is a ban which is lifted again right away.
		if err := set(tg.ChatBannedRights{ViewMessages: true}); err != nil {
			return err
		}
		if err := set(tg.ChatBannedRights{}); err != nil {
			return fmt.Errorf("removed, but they are still banned: %w", err)
		}
		return nil
	}
	return set(tg.ChatBannedRights{})
}

func muted(until time.Time) tg.ChatBannedRights {
	r := tg.ChatBannedRights{
		SendMessages: true, SendMedia: true, SendStickers: true, SendGifs: true, SendGames: true, SendInline: true,
		EmbedLinks: true, SendPolls: true, SendPhotos: true, SendVideos: true, SendRoundvideos: true,
		SendAudios: true, SendVoices: true, SendDocs: true, SendPlain: true,
	}
	if !until.IsZero() {
		r.UntilDate = int(until.Unix())
	}
	return r
}

// InviteLink returns the link to join a group or channel.
func (c *Client) InviteLink(ctx context.Context, chatID int64) (string, error) {
	in, err := c.input(chatID)
	if err != nil {
		return "", err
	}
	res, err := c.api.MessagesExportChatInvite(ctx, &tg.MessagesExportChatInviteRequest{Peer: in})
	if err != nil {
		return "", friendly(err)
	}
	link, ok := res.(*tg.ChatInviteExported)
	if !ok {
		return "", errors.New("this group has no invite links")
	}
	return chat.CleanLine(link.Link), nil
}

// Rename changes the name of a group or channel.
func (c *Client) Rename(ctx context.Context, chatID int64, name string) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	if g, ok := in.(*tg.InputPeerChat); ok {
		_, err = c.api.MessagesEditChatTitle(ctx, &tg.MessagesEditChatTitleRequest{ChatID: g.ChatID, Title: name})
	} else if ch, ok := channel(in); ok {
		_, err = c.api.ChannelsEditTitle(ctx, &tg.ChannelsEditTitleRequest{Channel: ch, Title: name})
	} else {
		err = errors.New("this isn't a group")
	}
	return friendly(err)
}

// SetAbout changes the description of a group or channel.
func (c *Client) SetAbout(ctx context.Context, chatID int64, about string) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	_, err = c.api.MessagesEditChatAbout(ctx, &tg.MessagesEditChatAboutRequest{Peer: in, About: about})
	return friendly(err)
}

// SetSlowMode sets the seconds members wait between messages. 0 turns it off.
func (c *Client) SetSlowMode(ctx context.Context, chatID int64, seconds int) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	ch, ok := channel(in)
	if !ok {
		return errors.New("small groups don't have slow mode")
	}
	_, err = c.api.ChannelsToggleSlowMode(ctx, &tg.ChannelsToggleSlowModeRequest{Channel: ch, Seconds: seconds})
	return friendly(err)
}

// Messages.

// Edit changes the text of one of our messages.
func (c *Client) Edit(ctx context.Context, chatID int64, id int, text string, ents []chat.Entity) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	req := &tg.MessagesEditMessageRequest{Peer: in, ID: id}
	req.SetMessage(text)                    // also when empty, which removes a caption
	req.SetEntities(c.entities(text, ents)) // also without any, or the old ones stay
	_, err = c.api.MessagesEditMessage(ctx, req)
	return friendly(err)
}

// Delete removes messages for us, or for everyone.
func (c *Client) Delete(ctx context.Context, chatID int64, ids []int, everyone bool) error {
	if chat.IsSecret(chatID) { // always on both sides
		return c.secret.with(ctx, chatID, func(x *secret.Chat) (secret.News, error) { return x.Delete(ids), nil })
	}
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	if ch, ok := channel(in); ok {
		_, err = c.api.ChannelsDeleteMessages(ctx, &tg.ChannelsDeleteMessagesRequest{Channel: ch, ID: ids})
	} else {
		_, err = c.api.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{Revoke: everyone, ID: ids})
	}
	return friendly(err)
}

// Pin pins a message, or unpins it.
func (c *Client) Pin(ctx context.Context, chatID int64, id int, pin bool) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	_, err = c.api.MessagesUpdatePinnedMessage(ctx, &tg.MessagesUpdatePinnedMessageRequest{Silent: true, Unpin: !pin, Peer: in, ID: id})
	return friendly(err)
}
