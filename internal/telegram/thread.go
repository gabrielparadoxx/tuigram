package telegram

import (
	"context"
	"errors"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

// otherReply describes a reply to a message in another chat, such as a channel
// post which answers one of another channel.
func (c *Client) otherReply(out *chat.Message, r *tg.MessageReplyHeader) {
	from := peerID(r.ReplyToPeerID)
	out.ReplyChat, out.ReplyTo = from, r.ReplyToMsgID
	what := chat.CleanLine(r.QuoteText)
	if what == "" && r.ReplyMedia != nil {
		what = "[" + mediaLabel(r.ReplyMedia) + "]"
	}
	if what == "" {
		what = "a message"
	}
	out.ReplyQuote = c.name(from) + ": " + what
	if _, ok := c.peer(from); !ok {
		out.ReplyChat = 0 // we can't open it
	}
}

// Discussion returns the group with the comments on a channel post, and its copy of
// the post there.
func (c *Client) Discussion(ctx context.Context, channelID int64, postID int) (chat.Chat, chat.Message, error) {
	in, err := c.input(channelID)
	if err != nil {
		return chat.Chat{}, chat.Message{}, err
	}
	res, err := c.api.MessagesGetDiscussionMessage(ctx, &tg.MessagesGetDiscussionMessageRequest{Peer: in, MsgID: postID})
	if err != nil {
		return chat.Chat{}, chat.Message{}, friendly(err)
	}
	c.remember(tg.EntitiesFrom(res.Users, res.Chats))
	// An album has a copy of each picture; the comments go to the first.
	var root chat.Message
	for _, raw := range res.Messages {
		if m, ok := c.message(raw); ok && (root.ID == 0 || m.ID < root.ID) {
			root = m
		}
	}
	if root.ID == 0 {
		return chat.Chat{}, chat.Message{}, errors.New("this post has no comments")
	}
	group, ok := c.bare(root.ChatID)
	if !ok {
		return chat.Chat{}, chat.Message{}, errors.New("the comments aren't available")
	}
	return group, root, nil
}
