package telegram

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
)

// Profile returns what is known about a person, group or channel.
func (c *Client) Profile(ctx context.Context, id int64) (chat.Profile, error) {
	in, err := c.input(id)
	if err != nil {
		return chat.Profile{}, err
	}
	out := chat.Profile{ID: id}
	switch in := in.(type) {
	case *tg.InputPeerUser:
		err = c.userProfile(ctx, &out, &tg.InputUser{UserID: in.UserID, AccessHash: in.AccessHash})
	case *tg.InputPeerUserFromMessage:
		err = c.userProfile(ctx, &out, &tg.InputUserFromMessage{Peer: in.Peer, MsgID: in.MsgID, UserID: in.UserID})
	case *tg.InputPeerChat:
		var res *tg.MessagesChatFull
		if res, err = c.api.MessagesGetFullChat(ctx, in.ChatID); err == nil {
			c.chatProfile(&out, res)
		}
	case *tg.InputPeerChannel:
		var res *tg.MessagesChatFull
		res, err = c.api.ChannelsGetFullChannel(ctx, &tg.InputChannel{ChannelID: in.ChannelID, AccessHash: in.AccessHash})
		if err == nil {
			c.chatProfile(&out, res)
		}
	}
	if err != nil {
		return out, err
	}
	p, _ := c.peer(id)
	out.Name, out.Kind, out.PhotoID = p.name, p.kind, p.photo
	if out.Self {
		out.Name = strings.TrimSpace(out.First + " " + out.Last)
	}
	return out, nil
}

func (c *Client) userProfile(ctx context.Context, out *chat.Profile, who tg.InputUserClass) error {
	res, err := c.api.UsersGetFullUser(ctx, who)
	if err != nil {
		return err
	}
	c.remember(tg.EntitiesFrom(res.Users, res.Chats))
	full := res.FullUser
	out.Blocked = full.Blocked
	out.Bio, out.Common = chat.Clean(full.About), full.CommonChatsCount
	if b, ok := full.GetBirthday(); ok && b.Month >= 1 && b.Month <= 12 {
		out.Birthday = fmt.Sprintf("%d %s", b.Day, time.Month(b.Month))
		if b.Year != 0 {
			out.Birthday += fmt.Sprintf(" %d", b.Year)
		}
	}
	for _, raw := range res.Users {
		if u, ok := raw.(*tg.User); ok && u.ID == out.ID {
			out.Username = chat.CleanLine(u.Username)
			out.First, out.Last = chat.CleanLine(u.FirstName), chat.CleanLine(u.LastName)
			out.Contact, out.Self = u.Contact, u.Self
			if u.Phone != "" {
				out.Phone = "+" + chat.CleanLine(u.Phone)
			}
			if !u.Bot && !u.Self {
				out.Status = lastSeen(u.Status, time.Now())
			}
		}
	}
	return nil
}

func (c *Client) chatProfile(out *chat.Profile, res *tg.MessagesChatFull) {
	c.remember(tg.EntitiesFrom(res.Users, res.Chats))
	switch f := res.FullChat.(type) {
	case *tg.ChatFull:
		out.Bio = chat.Clean(f.About)
		if p, ok := f.Participants.(*tg.ChatParticipants); ok {
			out.Members = len(p.Participants)
		}
	case *tg.ChannelFull:
		out.Bio, out.Members, out.Online = chat.Clean(f.About), f.ParticipantsCount, f.OnlineCount
	}
	for _, raw := range res.Chats {
		if ch, ok := raw.(*tg.Channel); ok && chat.ChannelID(ch.ID) == out.ID {
			out.Username = chat.CleanLine(ch.Username)
		}
	}
}

func lastSeen(s tg.UserStatusClass, now time.Time) string {
	switch s := s.(type) {
	case *tg.UserStatusOnline:
		return lang.T("online")
	case *tg.UserStatusOffline:
		t := time.Unix(int64(s.WasOnline), 0)
		switch ago := now.Sub(t); {
		case ago < time.Minute:
			return lang.T("last seen just now")
		case ago < time.Hour:
			return lang.F("last seen %d min ago", int(ago.Minutes()))
		case ago < 20*time.Hour:
			return lang.F("last seen at %s", t.Format("15:04"))
		}
		return lang.F("last seen %s", lang.Date(t, "2 Jan 2006, 15:04"))
	case *tg.UserStatusRecently:
		return lang.T("last seen recently")
	case *tg.UserStatusLastWeek:
		return lang.T("last seen within a week")
	case *tg.UserStatusLastMonth:
		return lang.T("last seen within a month")
	}
	return lang.T("last seen a long time ago")
}
