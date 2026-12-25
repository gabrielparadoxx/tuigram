package demo

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"tuigram/internal/chat"
)

func (b *Backend) Commands(_ context.Context, id int64) ([]chat.Command, error) {
	out := []chat.Command{{Name: "start", About: "begin"}, {Name: "status", About: "how the last build went"},
		{Name: "deploy", About: "deploy a build"}, {Name: "help", About: "what I can do"}}
	if id < 0 {
		for i := range out {
			out[i].Bot = "demo_build_bot"
		}
	}
	return out, nil
}

func (b *Backend) Mentions(_ context.Context, id int64, _ int, query string) ([]chat.Member, bool, error) {
	if id > 0 {
		return []chat.Member{{ID: id, Name: b.name(id), Username: "demo_account"}}, true, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []chat.Member
	for _, m := range b.members {
		if len(out) < 50 && strings.Contains(strings.ToLower(m.Name+" "+m.Username), strings.ToLower(query)) {
			out = append(out, m)
		}
	}
	return out, false, nil
}

func (b *Backend) AskInline(_ context.Context, _ int64, bot, query, offset string) (chat.Inline, error) {
	from, _ := strconv.Atoi(offset)
	out := chat.Inline{Bot: true}
	if query == "" {
		return out, nil
	}
	switch strings.ToLower(bot) {
	case "pic", "gif":
		out.Gallery = true
		for i := from; i < from+20; i++ {
			f := &chat.File{Kind: chat.Photo, Key: fmt.Sprint("inline", query, i), W: 800, H: 500, HasPreview: true, Name: "photo.jpg"}
			if strings.ToLower(bot) == "gif" {
				f = gifFile(fmt.Sprint("found-", query, "-", i))
			}
			out.Results = append(out.Results, chat.InlineResult{File: f})
		}
		if from < 40 {
			out.Next = strconv.Itoa(from + 20)
		}
	case "wiki":
		for _, s := range []string{"", " (disambiguation)", " in popular culture"} {
			out.Results = append(out.Results, chat.InlineResult{Title: query + s, About: "an article which doesn't exist"})
		}
	default:
		return chat.Inline{}, nil
	}
	return out, nil
}

func (b *Backend) SendInline(_ context.Context, to chat.Target, r chat.InlineResult) (chat.Message, error) {
	m := chat.Message{Text: r.Title, File: r.File}
	if r.File != nil {
		m.Media = "photo"
	}
	return b.put(to, m), nil
}

// ring is what "call me" leads to.
func (b *Backend) ring(id int64) chat.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.index(id)
	return chat.Call{ID: time.Now().UnixNano(), From: chat.Profile{ID: id, Name: b.chats[i].Name, PhotoID: b.chats[i].PhotoID}}
}

func (b *Backend) Decline(context.Context, int64) error { return nil }

func (b *Backend) Discussion(_ context.Context, channelID int64, postID int) (chat.Chat, chat.Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if channelID != chat.ChannelID(8) || postID != b.thread[0] {
		return chat.Chat{}, chat.Message{}, errors.New("this post has no comments")
	}
	for _, m := range b.msgs[discussion.ID] {
		if m.ID == b.thread[1] {
			return discussion, m, nil
		}
	}
	return chat.Chat{}, chat.Message{}, errors.New("the comments aren't available")
}
