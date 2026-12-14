package telegram

import (
	"fmt"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
)

// group is a client which knows supergroup 7 and person 5, and records what
// it asks for.
func group(answer func(bin.Encoder) (bin.Encoder, error)) (*Client, *[]bin.Encoder) {
	var asked []bin.Encoder
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		asked = append(asked, req)
		if answer != nil {
			return answer(req)
		}
		return &tg.Updates{}, nil
	})
	c.remember(tg.EntitiesFrom(
		[]tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Hana"}},
		[]tg.ChatClass{&tg.Channel{ID: 7, AccessHash: 77, Title: "Nerds", Megagroup: true, Photo: &tg.ChatPhotoEmpty{}}}))
	return c, &asked
}

func TestKickIsABanWhichIsLifted(t *testing.T) {
	c, asked := group(nil)
	if err := c.Restrict(t.Context(), chat.ChannelID(7), 5, chat.Kick, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 2 {
		t.Fatal(*asked)
	}
	first, second := (*asked)[0].(*tg.ChannelsEditBannedRequest), (*asked)[1].(*tg.ChannelsEditBannedRequest)
	if !first.BannedRights.ViewMessages || second.BannedRights.ViewMessages {
		t.Error("wrong order")
	}
}

func TestMuteDoesNotRemove(t *testing.T) {
	c, asked := group(nil)
	until := time.Now().Add(time.Hour)
	if err := c.Restrict(t.Context(), chat.ChannelID(7), 5, chat.Mute, until); err != nil {
		t.Fatal(err)
	}
	r := (*asked)[0].(*tg.ChannelsEditBannedRequest).BannedRights
	if r.ViewMessages || !r.SendMessages || r.UntilDate != int(until.Unix()) {
		t.Errorf("%+v", r)
	}
}

func TestChangingRightsKeepsUnknownOnes(t *testing.T) {
	c, asked := group(nil)
	had := tg.ChatAdminRights{PostStories: true, DeleteMessages: true}
	who := chat.Member{ID: 5, Role: chat.Admin, Ref: had}
	if err := c.SetAdmin(t.Context(), chat.ChannelID(7), who, chat.PinMessages, "boss"); err != nil {
		t.Fatal(err)
	}
	r := (*asked)[0].(*tg.ChannelsEditAdminRequest)
	if !r.AdminRights.PostStories || r.AdminRights.DeleteMessages || !r.AdminRights.PinMessages || r.Rank != "boss" {
		t.Errorf("%+v", r)
	}
	c.SetAdmin(t.Context(), chat.ChannelID(7), who, 0, "")
	if r := (*asked)[1].(*tg.ChannelsEditAdminRequest); !r.AdminRights.Zero() {
		t.Errorf("still an admin: %+v", r)
	}
}

func TestMembers(t *testing.T) {
	users := []tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Hana", Username: "hana"}, &tg.User{ID: 6, AccessHash: 66, FirstName: "Lia"}}
	c, _ := group(func(req bin.Encoder) (bin.Encoder, error) {
		admin := &tg.ChannelParticipantAdmin{UserID: 5, CanEdit: true, Rank: "mod\x1b[2J", AdminRights: tg.ChatAdminRights{BanUsers: true}}
		switch req.(*tg.ChannelsGetParticipantsRequest).Filter.(type) {
		case *tg.ChannelParticipantsAdmins:
			return &tg.ChannelsChannelParticipants{Count: 1, Participants: []tg.ChannelParticipantClass{admin}, Users: users}, nil
		case *tg.ChannelParticipantsRecent:
			return &tg.ChannelsChannelParticipants{Count: 2, Participants: []tg.ChannelParticipantClass{&tg.ChannelParticipant{UserID: 6}, admin}, Users: users}, nil
		}
		return nil, tgerr.New(400, "CHAT_ADMIN_REQUIRED")
	})
	l, total, err := c.Members(t.Context(), chat.ChannelID(7), chat.AllMembers, "", 0)
	if err != nil || total != 2 || len(l) != 2 {
		t.Fatal(l, total, err)
	}
	if a := l[0]; a.Name != "Hana" || a.Role != chat.Admin || a.Title != "mod" || a.Rights != chat.BanUsers || !a.CanEdit {
		t.Errorf("%+v", a)
	}
	if _, _, err := c.Members(t.Context(), chat.ChannelID(7), chat.BannedMembers, "", 0); err == nil || err.Error() != "only admins can do that here" {
		t.Error(err)
	}
}

func TestCaptionReachesTheServer(t *testing.T) {
	req := &tg.MessagesSendMediaRequest{Peer: &tg.InputPeerSelf{}, Message: "under the image", RandomID: 1,
		Media: inputMedia(&tg.InputFile{ID: 1, Parts: 1, Name: "a.png"}, chat.Upload{Path: "a.png"}, 10)}
	var b bin.Buffer
	if err := req.Encode(&b); err != nil {
		t.Fatal(err)
	}
	var got tg.MessagesSendMediaRequest
	if err := got.Decode(&b); err != nil || got.Message != "under the image" {
		t.Errorf("%q %v", got.Message, err)
	}
}

func TestDeleteAndEdit(t *testing.T) {
	c, asked := group(func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.ChannelsDeleteMessagesRequest, *tg.MessagesDeleteMessagesRequest:
			return &tg.MessagesAffectedMessages{}, nil
		case *tg.MessagesEditMessageRequest:
			if r.Message != "new" {
				return nil, fmt.Errorf("text is %q", r.Message)
			}
			return nil, tgerr.New(400, "MESSAGE_EDIT_TIME_EXPIRED")
		}
		return nil, fmt.Errorf("unexpected %T", req)
	})
	if err := c.Delete(t.Context(), chat.ChannelID(7), []int{1}, true); err != nil {
		t.Error(err)
	}
	if err := c.Delete(t.Context(), 5, []int{2}, false); err != nil {
		t.Error(err)
	}
	if r := (*asked)[1].(*tg.MessagesDeleteMessagesRequest); r.Revoke {
		t.Error("deleted for everyone")
	}
	if err := c.Edit(t.Context(), 5, 1, "new", nil); err == nil || err.Error() != "it's too old to edit" {
		t.Error(err)
	}
}
