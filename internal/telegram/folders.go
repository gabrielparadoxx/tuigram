package telegram

import (
	"context"
	"slices"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

// Folders returns those the person made in Telegram's apps.
func (c *Client) Folders(ctx context.Context) ([]chat.Folder, error) {
	res, err := c.api.MessagesGetDialogFilters(ctx)
	if err != nil {
		return nil, friendly(err)
	}
	var out []chat.Folder
	for _, raw := range res.Filters {
		var f chat.Folder
		switch x := raw.(type) {
		case *tg.DialogFilter:
			f = chat.Folder{ID: x.ID, Name: x.Title.Text, Contacts: x.Contacts, Others: x.NonContacts, Groups: x.Groups,
				Channels: x.Broadcasts, Bots: x.Bots, NoMuted: x.ExcludeMuted, NoRead: x.ExcludeRead, NoArchived: x.ExcludeArchived,
				Pinned: c.folderPeers(x.PinnedPeers), Include: c.folderPeers(x.IncludePeers), Exclude: c.folderPeers(x.ExcludePeers)}
		case *tg.DialogFilterChatlist: // shared with a link
			f = chat.Folder{ID: x.ID, Name: x.Title.Text, Pinned: c.folderPeers(x.PinnedPeers), Include: c.folderPeers(x.IncludePeers)}
		default:
			continue // all chats
		}
		if f.Name = chat.CleanLine(f.Name); f.Name == "" {
			f.Name = "folder"
		}
		out = append(out, f)
	}
	return out, nil
}

// folderPeers returns the IDs of chats, and keeps how to ask for them.
func (c *Client) folderPeers(list []tg.InputPeerClass) []int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []int64
	for _, in := range list {
		var id int64
		switch p := in.(type) {
		case *tg.InputPeerSelf:
			id = c.selfID
		case *tg.InputPeerUser:
			id = p.UserID
		case *tg.InputPeerChat:
			id = chat.GroupID(p.ChatID)
		case *tg.InputPeerChannel:
			id = chat.ChannelID(p.ChannelID)
		default:
			continue
		}
		c.inFolders[id] = in
		out = append(out, id)
	}
	return out
}

// ChatsOf returns the chats with these IDs, leaving out those which aren't available.
func (c *Client) ChatsOf(ctx context.Context, ids []int64) ([]chat.Chat, error) {
	var out []chat.Chat
	for part := range slices.Chunk(ids, dialogPage) {
		var peers []tg.InputDialogPeerClass
		for _, id := range part {
			in, err := c.input(id)
			if err != nil {
				c.mu.Lock()
				in = c.inFolders[id]
				c.mu.Unlock()
			}
			if in != nil {
				peers = append(peers, &tg.InputDialogPeer{Peer: in})
			}
		}
		if len(peers) == 0 {
			continue
		}
		list, err := c.dialogs(ctx, peers)
		if err != nil {
			return out, err
		}
		out = append(out, list...)
	}
	return out, nil
}

func (c *Client) dialogs(ctx context.Context, peers []tg.InputDialogPeerClass) ([]chat.Chat, error) {
	res, err := c.api.MessagesGetPeerDialogs(ctx, peers)
	if err != nil {
		return nil, friendly(err)
	}
	c.remember(tg.EntitiesFrom(res.Users, res.Chats))
	last := map[int64]chat.Message{}
	for _, raw := range res.Messages {
		if m, ok := c.message(raw); ok {
			last[m.ChatID] = m
		}
	}
	var out []chat.Chat
	for _, raw := range res.Dialogs {
		if d, ok := raw.(*tg.Dialog); ok {
			if item, ok := c.dialog(ctx, d, last[peerID(d.Peer)]); ok {
				out = append(out, item)
			}
		}
	}
	return out, nil
}

// draft returns an unsent text the way it's written here.
func draft(raw tg.DraftMessageClass) string {
	d, ok := raw.(*tg.DraftMessage)
	if !ok {
		return ""
	}
	return chat.ToMarkdown(formatted(d.Message, d.Entities))
}

// SaveDraft keeps an unsent text for the other devices. An empty one removes it.
func (c *Client) SaveDraft(ctx context.Context, chatID int64, text string, ents []chat.Entity) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	_, err = c.api.MessagesSaveDraft(ctx, &tg.MessagesSaveDraftRequest{Peer: in, Message: text, Entities: c.entities(text, ents)})
	return friendly(err)
}
