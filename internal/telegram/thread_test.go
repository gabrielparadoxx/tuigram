package telegram

import (
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

func TestForwardsRepliesAndComments(t *testing.T) {
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		r, ok := req.(*tg.MessagesGetDiscussionMessageRequest)
		if !ok || r.MsgID != 40 {
			t.Errorf("%T %+v", req, req)
		}
		return &tg.MessagesDiscussionMessage{
			Messages: []tg.MessageClass{&tg.Message{ID: 900, PeerID: &tg.PeerChannel{ChannelID: 9}, Message: "the post"}},
			Chats:    []tg.ChatClass{&tg.Channel{ID: 9, AccessHash: 99, Title: "News Chat", Megagroup: true, Photo: &tg.ChatPhotoEmpty{}}},
		}, nil
	})
	c.remember(tg.EntitiesFrom(nil, []tg.ChatClass{
		&tg.Channel{ID: 7, AccessHash: 77, Title: "News", Broadcast: true, Photo: &tg.ChatPhotoEmpty{}},
		&tg.Channel{ID: 8, AccessHash: 88, Title: "Other", Broadcast: true, Photo: &tg.ChatPhotoEmpty{}}}))

	post := &tg.Message{ID: 40, PeerID: &tg.PeerChannel{ChannelID: 7}, Message: "look",
		FwdFrom: tg.MessageFwdHeader{FromID: &tg.PeerChannel{ChannelID: 8}, ChannelPost: 5},
		Replies: tg.MessageReplies{Comments: true, Replies: 3}}
	post.SetFlags()
	m, _ := c.message(post)
	if m.Forward != "Other" || m.ForwardChat != chat.ChannelID(8) || m.ForwardMsg != 5 || !m.CanComment || m.Comments != 3 {
		t.Errorf("%+v", m)
	}

	reply := &tg.Message{ID: 41, PeerID: &tg.PeerChannel{ChannelID: 7}, Message: "over there",
		ReplyTo: &tg.MessageReplyHeader{ReplyToPeerID: &tg.PeerChannel{ChannelID: 8}, ReplyToMsgID: 6, QuoteText: "free GPUs"}}
	reply.SetFlags()
	m, _ = c.message(reply)
	if m.ReplyChat != chat.ChannelID(8) || m.ReplyTo != 6 || m.ReplyQuote != "Other: free GPUs" {
		t.Errorf("%+v", m)
	}

	comment := &tg.Message{ID: 902, PeerID: &tg.PeerChannel{ChannelID: 9}, Message: "agreed",
		ReplyTo: &tg.MessageReplyHeader{ReplyToMsgID: 901, ReplyToTopID: 900}}
	comment.SetFlags()
	if m, _ = c.message(comment); m.Thread != 900 || m.ReplyTo != 901 {
		t.Errorf("%+v", m)
	}

	group, root, err := c.Discussion(t.Context(), chat.ChannelID(7), 40)
	if err != nil || group.ID != chat.ChannelID(9) || group.Name != "News Chat" || root.ID != 900 {
		t.Error(group, root, err)
	}
}
