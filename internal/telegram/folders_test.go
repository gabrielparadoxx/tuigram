package telegram

import (
	"fmt"
	"slices"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

func TestFoldersAndTheirChats(t *testing.T) {
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.MessagesGetDialogFiltersRequest:
			return &tg.MessagesDialogFilters{Filters: []tg.DialogFilterClass{&tg.DialogFilterDefault{},
				&tg.DialogFilter{ID: 2, Title: tg.TextWithEntities{Text: "Wo\x1b[2Jrk"}, Groups: true, ExcludeMuted: true,
					PinnedPeers: []tg.InputPeerClass{&tg.InputPeerSelf{}}, IncludePeers: []tg.InputPeerClass{&tg.InputPeerUser{UserID: 5, AccessHash: 55}},
					ExcludePeers: []tg.InputPeerClass{&tg.InputPeerChannel{ChannelID: 7, AccessHash: 77}}},
				&tg.DialogFilterChatlist{ID: 3, Title: tg.TextWithEntities{Text: "Shared"}, IncludePeers: []tg.InputPeerClass{&tg.InputPeerChat{ChatID: 9}}}}}, nil
		case *tg.MessagesGetPeerDialogsRequest:
			in, ok := r.Peers[0].(*tg.InputDialogPeer).Peer.(*tg.InputPeerUser)
			if len(r.Peers) != 1 || !ok || in.AccessHash != 55 {
				return nil, fmt.Errorf("bad request %v", r)
			}
			peer := &tg.PeerUser{UserID: 5}
			d := &tg.Dialog{Peer: peer, TopMessage: 3}
			d.SetDraft(&tg.DraftMessage{Message: "see **you** at\x1b[2J 5", Date: 1, Entities: []tg.MessageEntityClass{&tg.MessageEntityBold{Offset: 0, Length: 3}}})
			return &tg.MessagesPeerDialogs{Dialogs: []tg.DialogClass{d}, Messages: []tg.MessageClass{&tg.Message{ID: 3, PeerID: peer, Date: 9, Message: "hi"}},
				Users: []tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Hana", Contact: true}}}, nil
		}
		return nil, fmt.Errorf("unexpected %T", req)
	})
	list, err := c.Folders(t.Context())
	if err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	work := list[0]
	if work.Name != chat.CleanLine("Wo\x1b[2Jrk") || !work.Groups || !work.NoMuted || !slices.Equal(work.Pinned, []int64{1}) ||
		!slices.Equal(work.Include, []int64{5}) || !slices.Equal(work.Exclude, []int64{chat.ChannelID(7)}) || !slices.Equal(list[1].Include, []int64{chat.GroupID(9)}) {
		t.Errorf("%+v", list)
	}
	// Someone we only know from the folder. Unknown ones are left out.
	chats, err := c.ChatsOf(t.Context(), []int64{5, 404})
	if err != nil || len(chats) != 1 || chats[0].Name != "Hana" || !chats[0].Contact || chats[0].Preview != "hi" {
		t.Fatalf("%+v %v", chats, err)
	}
	text, ents := chat.ParseMarkdown(chats[0].Draft)
	if text != chat.CleanText("see **you** at\x1b[2J 5") || len(ents) != 1 || ents[0].Style != chat.Bold {
		t.Errorf("%q %q %v", chats[0].Draft, text, ents)
	}
}

func TestSaveDraft(t *testing.T) {
	var got *tg.MessagesSaveDraftRequest
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		got = req.(*tg.MessagesSaveDraftRequest)
		return &tg.BoolTrue{}, nil
	})
	c.remember(tg.EntitiesFrom([]tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Hana"}}, nil))
	if err := c.SaveDraft(t.Context(), 5, "hey you", []chat.Entity{{Style: chat.Bold, To: 3}}); err != nil || got.Message != "hey you" || len(got.Entities) != 1 {
		t.Error(got, err)
	}
	if err := c.SaveDraft(t.Context(), 5, "", nil); err != nil || got.Message != "" {
		t.Error(got, err)
	}
	if c.SaveDraft(t.Context(), 6, "x", nil) == nil {
		t.Error("saved for someone unknown")
	}
}
