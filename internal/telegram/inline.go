package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
)

// webFileDC is the server for files from the web, if Telegram doesn't say.
const webFileDC = 4

// inlineRef finds a result again to send it.
type inlineRef struct {
	query int64
	id    string
}

// webRef is a picture from the web, which Telegram fetches for us. So its
// owner doesn't see our address.
type webRef struct {
	url  string
	hash int64
}

// Commands lists what the bots of a chat understand.
func (c *Client) Commands(ctx context.Context, chatID int64) ([]chat.Command, error) {
	in, err := c.input(chatID)
	if err != nil {
		return nil, err
	}
	var infos []tg.BotInfo
	group := true
	full := func(res *tg.MessagesChatFull, err error) error {
		if err != nil {
			return friendly(err)
		}
		c.remember(tg.EntitiesFrom(res.Users, res.Chats))
		switch f := res.FullChat.(type) {
		case *tg.ChatFull:
			infos = f.BotInfo
		case *tg.ChannelFull:
			infos = f.BotInfo
		}
		return nil
	}
	switch in := in.(type) {
	case *tg.InputPeerChat:
		err = full(c.api.MessagesGetFullChat(ctx, in.ChatID))
	case *tg.InputPeerChannel:
		err = full(c.api.ChannelsGetFullChannel(ctx, &tg.InputChannel{ChannelID: in.ChannelID, AccessHash: in.AccessHash}))
	default:
		group = false
		who, err := c.inputUser(chatID)
		if err != nil {
			return nil, err
		}
		res, err := c.api.UsersGetFullUser(ctx, who)
		if err != nil {
			return nil, friendly(err)
		}
		c.remember(tg.EntitiesFrom(res.Users, res.Chats))
		if info, ok := res.FullUser.GetBotInfo(); ok {
			infos = []tg.BotInfo{info}
		}
	}
	if err != nil {
		return nil, err
	}
	var out []chat.Command
	for _, info := range infos {
		bot := ""
		if group {
			p, _ := c.peer(info.UserID)
			bot = p.username
		}
		for _, x := range info.Commands {
			if name := chat.CleanLine(x.Command); name != "" {
				out = append(out, chat.Command{Name: name, About: chat.CleanLine(x.Description), Bot: bot})
			}
		}
	}
	return out, nil
}

// Mentions finds people in a chat to mention.
func (c *Client) Mentions(ctx context.Context, chatID int64, topic int, query string) ([]chat.Member, bool, error) {
	in, err := c.input(chatID)
	if err != nil {
		return nil, false, err
	}
	p, _ := c.peer(chatID)
	if p.kind == chat.Channel {
		return nil, true, nil
	}
	if g, ok := in.(*tg.InputPeerChat); ok {
		out, _, err := c.basicMembers(ctx, g.ChatID, chat.AllMembers, "")
		return out, true, err
	}
	ch, ok := channel(in)
	if !ok {
		return []chat.Member{{ID: chatID, Name: p.name, Username: p.username, Self: chatID == c.selfID}}, true, nil
	}
	filter := &tg.ChannelParticipantsMentions{Q: query}
	if topic > 1 {
		filter.TopMsgID = topic
	}
	res, err := c.api.ChannelsGetParticipants(ctx, &tg.ChannelsGetParticipantsRequest{Channel: ch, Filter: filter, Limit: 50})
	if err != nil {
		return nil, false, friendly(err)
	}
	list, ok := res.(*tg.ChannelsChannelParticipants)
	if !ok {
		return nil, false, nil
	}
	c.remember(tg.EntitiesFrom(list.Users, list.Chats))
	users := usersByID(list.Users)
	var out []chat.Member
	for _, raw := range list.Participants {
		if m, ok := participant(raw); ok && m.ID > 0 {
			c.describe(&m, users)
			out = append(out, m)
		}
	}
	return out, false, nil
}

// inlineBot returns the ID of a bot which answers inside of messages, or 0.
// Looking up names is limited strictly, so each is only asked for once.
func (c *Client) inlineBot(ctx context.Context, name string) (int64, error) {
	name = strings.ToLower(name)
	c.mu.Lock()
	id, known := c.bots[name]
	c.mu.Unlock()
	if known {
		return id, nil
	}
	res, err := c.api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: name})
	if err != nil && !tgerr.Is(err, "USERNAME_NOT_OCCUPIED", "USERNAME_INVALID") {
		return 0, friendly(err)
	}
	if err == nil {
		c.remember(tg.EntitiesFrom(res.Users, res.Chats))
		if p, ok := c.peer(peerID(res.Peer)); ok && p.inline {
			id = peerID(res.Peer)
		}
	}
	c.mu.Lock()
	c.bots[name] = id
	c.mu.Unlock()
	return id, nil
}

// AskInline asks a bot for things to send.
func (c *Client) AskInline(ctx context.Context, chatID int64, bot, query, offset string) (chat.Inline, error) {
	in, err := c.input(chatID)
	if err != nil {
		return chat.Inline{}, err
	}
	id, err := c.inlineBot(ctx, bot)
	if err != nil || id == 0 {
		return chat.Inline{}, err
	}
	who, err := c.inputUser(id)
	if err != nil {
		return chat.Inline{}, err
	}
	out := chat.Inline{Bot: true}
	res, err := c.api.MessagesGetInlineBotResults(ctx, &tg.MessagesGetInlineBotResultsRequest{Bot: who, Peer: in, Query: query, Offset: offset})
	if err != nil {
		return out, friendly(err)
	}
	c.remember(tg.EntitiesFrom(res.Users, nil))
	out.Gallery, out.Next = res.Gallery, res.NextOffset
	for _, raw := range res.Results {
		r := chat.InlineResult{}
		ref := inlineRef{query: res.QueryID}
		switch x := raw.(type) {
		case *tg.BotInlineMediaResult:
			ref.id, r.Title, r.About = x.ID, x.Title, x.Description
			if x.Document != nil {
				r.File = file(&tg.MessageMediaDocument{Document: x.Document}, 0, 0)
			} else if x.Photo != nil {
				r.File = file(&tg.MessageMediaPhoto{Photo: x.Photo}, 0, 0)
			}
		case *tg.BotInlineResult:
			ref.id, r.Title, r.About = x.ID, x.Title, x.Description
			r.File = webPicture(x.Thumb, x.Content)
			if r.Title == "" && r.About == "" {
				r.Title = x.URL
			}
		default:
			continue
		}
		r.Title, r.About, r.Ref = chat.CleanLine(r.Title), chat.CleanLine(r.About), ref
		out.Results = append(out.Results, r)
	}
	return out, nil
}

// webPicture describes the preview of a result. Those which Telegram doesn't
// fetch for us are left out.
func webPicture(thumb, content tg.WebDocumentClass) *chat.File {
	for _, raw := range []tg.WebDocumentClass{thumb, content} {
		d, ok := raw.(*tg.WebDocument)
		if !ok || !strings.HasPrefix(d.MimeType, "image/") {
			continue
		}
		w, h := webSize(d)
		if w == 0 {
			w, h = webSize(content)
		}
		if w == 0 {
			w, h = 100, 100
		}
		return &chat.File{Kind: chat.Photo, Key: "w" + d.URL, W: w, H: h, HasPreview: true, Ref: webRef{d.URL, d.AccessHash}}
	}
	return nil
}

func webSize(raw tg.WebDocumentClass) (w, h int) {
	if raw == nil {
		return 0, 0
	}
	for _, a := range raw.GetAttributes() {
		switch a := a.(type) {
		case *tg.DocumentAttributeImageSize:
			w, h = a.W, a.H
		case *tg.DocumentAttributeVideo:
			w, h = a.W, a.H
		}
	}
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	return w, h
}

func (c *Client) webImage(ctx context.Context, ref webRef) ([]byte, error) {
	dc := c.td.Config().WebfileDCID
	if dc == 0 {
		dc = webFileDC
	}
	server, err := c.td.FileDC(ctx, dc)
	if err != nil {
		return nil, fmt.Errorf("pictures from the web: %w", err)
	}
	return load(ctx, c.td.DownloadWebVia(server, &tg.InputWebFileLocation{URL: ref.url, AccessHash: ref.hash}))
}

// SendInline sends what a bot found.
func (c *Client) SendInline(ctx context.Context, to chat.Target, r chat.InlineResult) (chat.Message, error) {
	ref, ok := r.Ref.(inlineRef)
	if !ok {
		return chat.Message{}, errors.New("this can't be sent")
	}
	in, err := c.input(to.Chat)
	if err != nil {
		return chat.Message{}, err
	}
	id, err := randomID()
	if err != nil {
		return chat.Message{}, err
	}
	res, err := c.api.MessagesSendInlineBotResult(ctx, &tg.MessagesSendInlineBotResultRequest{Peer: in, ReplyTo: c.replyTo(to),
		RandomID: id, QueryID: ref.query, ID: ref.id, Silent: to.Silent, ScheduleDate: when(to.At), ClearDraft: true})
	if err != nil {
		return chat.Message{}, friendly(err)
	}
	guess := c.ours(to, r.Title, nil)
	return c.sent(res, guess)
}
