package telegram

import (
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

func tgPhoto(id int64, ref string) *tg.Photo {
	return &tg.Photo{ID: id, FileReference: []byte(ref), Sizes: []tg.PhotoSizeClass{&tg.PhotoSize{Type: "c", W: 640, H: 640, Size: 9}}}
}

func TestPhotosOfAGroup(t *testing.T) {
	c, _ := group(func(req bin.Encoder) (bin.Encoder, error) {
		switch req.(type) {
		case *tg.ChannelsGetFullChannelRequest:
			return &tg.MessagesChatFull{FullChat: &tg.ChannelFull{ID: 7, ChatPhoto: tgPhoto(3, "a"), NotifySettings: tg.PeerNotifySettings{}}}, nil
		case *tg.MessagesSearchRequest:
			var list []tg.MessageClass
			for id := int64(3); id > 0; id-- {
				list = append(list, &tg.MessageService{ID: int(id), PeerID: &tg.PeerChannel{ChannelID: 7}, Action: &tg.MessageActionChatEditPhoto{Photo: tgPhoto(id, "a")}})
			}
			return &tg.MessagesMessages{Messages: list}, nil
		}
		return &tg.Updates{}, nil
	})
	list, err := c.ProfilePhotos(t.Context(), chat.ChannelID(7))
	if err != nil || len(list) != 3 || list[0].File.Key != "p3" || list[2].File.Key != "p1" {
		t.Fatalf("%+v %v", list, err)
	}
	fresh, err := c.refetch(t.Context(), list[2].File.Ref.(fileRef))
	if err != nil || fresh.photo.ID != 1 {
		t.Errorf("%+v %v", fresh, err)
	}
}

func TestEditingTheProfile(t *testing.T) {
	c, asked := group(func(req bin.Encoder) (bin.Encoder, error) {
		switch req.(type) {
		case *tg.PhotosDeletePhotosRequest:
			return &tg.LongVector{Elems: []int64{4}}, nil
		case *tg.AccountUpdateBirthdayRequest:
			return &tg.BoolTrue{}, nil
		case *tg.ChannelsEditPhotoRequest:
			return &tg.Updates{}, nil
		}
		return &tg.User{ID: 1, Self: true, FirstName: "New"}, nil
	})
	ctx := t.Context()
	if err := c.SetName(ctx, "New", ""); err != nil {
		t.Fatal(err)
	}
	// An empty last name has to be sent, or the old one would stay. The bio
	// must not be touched.
	r := (*asked)[0].(*tg.AccountUpdateProfileRequest)
	if _, ok := r.GetLastName(); !ok {
		t.Error("last name isn't removed")
	}
	if _, ok := r.GetAbout(); ok {
		t.Error("the bio would be removed")
	}
	c.SetBio(ctx, "")
	r = (*asked)[1].(*tg.AccountUpdateProfileRequest)
	if _, ok := r.GetAbout(); !ok {
		t.Error("bio isn't removed")
	}
	if _, ok := r.GetFirstName(); ok {
		t.Error("the name would be removed")
	}

	mine := chat.Message{File: &chat.File{Ref: fileRef{owner: c.selfID, photo: tgPhoto(4, "a")}}}
	if err := c.DeletePhoto(ctx, mine); err != nil {
		t.Error(err)
	}
	before := len(*asked)
	theirs := chat.Message{File: &chat.File{Ref: fileRef{owner: 5, photo: tgPhoto(4, "a")}}}
	if c.DeletePhoto(ctx, theirs) == nil || c.UsePhoto(ctx, theirs) == nil || len(*asked) != before {
		t.Error("that photo isn't ours")
	}
	if err := c.RemovePhoto(ctx, chat.ChannelID(7)); err != nil {
		t.Error(err)
	}
	if _, ok := (*asked)[len(*asked)-1].(*tg.ChannelsEditPhotoRequest); !ok {
		t.Error("wrong request")
	}
	if c.RemovePhoto(ctx, 5) == nil {
		t.Error("people's photos can't be removed")
	}
}
