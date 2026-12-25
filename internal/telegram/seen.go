package telegram

import (
	"context"
	"slices"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
)

// NextMention returns the oldest unseen message after a message ID which
// mentions or answers us, or false if there is none.
func (c *Client) NextMention(ctx context.Context, chatID int64, after int) (chat.Message, bool, error) {
	in, err := c.input(chatID)
	if err != nil {
		return chat.Message{}, false, err
	}
	const page = 10
	res, err := c.api.MessagesGetUnreadMentions(ctx, &tg.MessagesGetUnreadMentionsRequest{Peer: in, OffsetID: after + 1, AddOffset: -page, Limit: page})
	if err != nil {
		return chat.Message{}, false, friendly(err)
	}
	for _, m := range c.page(res) { // near the end the server fills up with older ones
		if m.ID > after {
			return m, true, nil
		}
	}
	return chat.Message{}, false, nil
}

// ReadMentions says that we saw messages which mention us.
func (c *Client) ReadMentions(ctx context.Context, chatID int64, ids []int) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	if ch, ok := channel(in); ok {
		_, err = c.api.ChannelsReadMessageContents(ctx, &tg.ChannelsReadMessageContentsRequest{Channel: ch, ID: ids})
	} else {
		_, err = c.api.MessagesReadMessageContents(ctx, ids)
	}
	return friendly(err)
}

// Readers returns who saw a message of ours, the latest first.
func (c *Client) Readers(ctx context.Context, chatID int64, id int) ([]chat.Reader, error) {
	in, err := c.input(chatID)
	if err != nil {
		return nil, err
	}
	reader := func(who int64, date int) chat.Reader {
		p, _ := c.peer(who)
		return chat.Reader{ID: who, Name: c.name(who), PhotoID: p.photo, When: time.Unix(int64(date), 0)}
	}
	if chatID > 0 { // one person
		res, err := c.api.MessagesGetOutboxReadDate(ctx, &tg.MessagesGetOutboxReadDateRequest{Peer: in, MsgID: id})
		if tgerr.Is(err, "MESSAGE_NOT_READ_YET") {
			return nil, nil
		}
		if err != nil {
			return nil, friendly(err)
		}
		return []chat.Reader{reader(chatID, res.Date)}, nil
	}
	list, err := c.api.MessagesGetMessageReadParticipants(ctx, &tg.MessagesGetMessageReadParticipantsRequest{Peer: in, MsgID: id})
	if err != nil {
		return nil, friendly(err)
	}
	// Only IDs come back. Whoever never wrote here isn't known yet.
	if slices.ContainsFunc(list, func(r tg.ReadParticipantDate) bool { _, ok := c.peer(r.UserID); return !ok }) {
		c.Members(ctx, chatID, chat.AllMembers, "", 0) // without it, some stay unknown
	}
	slices.SortStableFunc(list, func(a, b tg.ReadParticipantDate) int { return b.Date - a.Date })
	var out []chat.Reader
	for _, r := range list {
		if r.UserID != c.selfID {
			out = append(out, reader(r.UserID, r.Date))
		}
	}
	return out, nil
}
