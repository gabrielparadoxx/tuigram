package telegram

import (
	"context"
	"slices"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

// PinChat keeps a chat at the top of the list, or no longer.
func (c *Client) PinChat(ctx context.Context, chatID int64, on bool) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	_, err = c.api.MessagesToggleDialogPin(ctx, &tg.MessagesToggleDialogPinRequest{Pinned: on, Peer: &tg.InputDialogPeer{Peer: in}})
	return friendly(err)
}

// MarkUnread marks a chat as unread by hand, or takes the mark away.
func (c *Client) MarkUnread(ctx context.Context, chatID int64, on bool) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	_, err = c.api.MessagesMarkDialogUnread(ctx, &tg.MessagesMarkDialogUnreadRequest{Unread: on, Peer: &tg.InputDialogPeer{Peer: in}})
	return friendly(err)
}

// Pinned returns the pinned messages of a chat or a topic, newest first.
func (c *Client) Pinned(ctx context.Context, chatID int64, topic, limit int) ([]chat.Message, error) {
	in, err := c.input(chatID)
	if err != nil {
		return nil, err
	}
	req := &tg.MessagesSearchRequest{Peer: in, Filter: &tg.InputMessagesFilterPinned{}, Limit: limit}
	if topic != 0 {
		req.SetTopMsgID(topic)
	}
	res, err := c.api.MessagesSearch(ctx, req)
	if err != nil {
		return nil, friendly(err)
	}
	out := c.page(res)
	slices.Reverse(out)
	return out, nil
}
