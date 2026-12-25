package telegram

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
	"tuigram/internal/photo"
)

const maxPhotos = 100

// Self is the ID of our own account.
func (c *Client) Self() int64 { return c.selfID }

// photos returns the profile photos of a person, group or channel, newest
// first.
func (c *Client) photos(ctx context.Context, id int64) ([]*tg.Photo, error) {
	in, err := c.input(id)
	if err != nil {
		return nil, err
	}
	var out []*tg.Photo
	seen := map[int64]bool{}
	add := func(raw tg.PhotoClass) {
		if p, ok := raw.(*tg.Photo); ok && !seen[p.ID] {
			seen[p.ID] = true
			out = append(out, p)
		}
	}
	if id > 0 {
		user, err := c.inputUser(id)
		if err != nil {
			return nil, err
		}
		res, err := c.api.PhotosGetUserPhotos(ctx, &tg.PhotosGetUserPhotosRequest{UserID: user, Limit: maxPhotos})
		if err != nil {
			return nil, friendly(err)
		}
		for _, p := range res.GetPhotos() {
			add(p)
		}
		return out, nil
	}

	// For groups there is the current one, and the notices about changes.
	var full *tg.MessagesChatFull
	if g, ok := in.(*tg.InputPeerChat); ok {
		full, err = c.api.MessagesGetFullChat(ctx, g.ChatID)
	} else if ch, ok := channel(in); ok {
		full, err = c.api.ChannelsGetFullChannel(ctx, ch)
	}
	if err != nil {
		return nil, friendly(err)
	}
	if full != nil {
		switch f := full.FullChat.(type) {
		case *tg.ChatFull:
			add(f.ChatPhoto)
		case *tg.ChannelFull:
			add(f.ChatPhoto)
		}
	}
	if len(out) == 0 {
		return nil, nil // it was removed, so the old ones aren't shown either
	}
	res, err := c.api.MessagesSearch(ctx, &tg.MessagesSearchRequest{Peer: in, Filter: &tg.InputMessagesFilterChatPhotos{}, Limit: maxPhotos})
	if err != nil {
		return out, nil // the current one is still something
	}
	if page, ok := res.AsModified(); ok {
		for _, raw := range page.GetMessages() {
			if m, ok := raw.(*tg.MessageService); ok {
				if a, ok := m.Action.(*tg.MessageActionChatEditPhoto); ok {
					add(a.Photo)
				}
			}
		}
	}
	return out, nil
}

// ProfilePhotos returns profile photos as messages with a file, the current one first.
func (c *Client) ProfilePhotos(ctx context.Context, id int64) ([]chat.Message, error) {
	list, err := c.photos(ctx, id)
	if err != nil {
		return nil, err
	}
	var out []chat.Message
	for _, p := range list {
		s, ok := pick(p.Sizes, previewSide)
		if !ok || s.w <= 0 || s.h <= 0 {
			continue
		}
		out = append(out, chat.Message{ChatID: id, Date: time.Unix(int64(p.Date), 0), Media: "photo", File: &chat.File{
			Kind: chat.Photo, Key: fmt.Sprint("p", p.ID), Ref: fileRef{owner: id, photo: p},
			W: s.w, H: s.h, HasPreview: true, Name: fmt.Sprintf("photo_%d.jpg", p.ID),
		}})
	}
	return out, nil
}

// refetchPhoto renews the link to a profile photo.
func (c *Client) refetchPhoto(ctx context.Context, ref fileRef) (fileRef, error) {
	list, err := c.photos(ctx, ref.owner)
	if err != nil {
		return ref, err
	}
	for _, p := range list {
		if p.ID == ref.photo.ID {
			return fileRef{owner: ref.owner, photo: p}, nil
		}
	}
	return ref, errors.New("the photo was deleted")
}

// SetPhoto uses the middle of a picture as the new photo of ourselves, a group or a
// channel.
func (c *Client) SetPhoto(ctx context.Context, id int64, path string) error {
	in, err := c.input(id)
	if err != nil {
		return err
	}
	data, err := photo.Square(path)
	if err != nil {
		return err
	}
	file, err := c.td.Uploader().FromBytes(ctx, "photo.jpg", data)
	if err != nil {
		return fmt.Errorf("uploading: %w", err)
	}
	if id == c.selfID {
		req := &tg.PhotosUploadProfilePhotoRequest{}
		req.SetFile(file)
		res, err := c.api.PhotosUploadProfilePhoto(ctx, req)
		if err != nil {
			return friendly(err)
		}
		c.remember(tg.EntitiesFrom(res.Users, nil))
		return nil
	}
	up := &tg.InputChatUploadedPhoto{}
	up.SetFile(file)
	return c.editPhoto(ctx, in, up)
}

// RemovePhoto leaves a group or channel without a photo.
func (c *Client) RemovePhoto(ctx context.Context, id int64) error {
	in, err := c.input(id)
	if err != nil {
		return err
	}
	return c.editPhoto(ctx, in, &tg.InputChatPhotoEmpty{})
}

func (c *Client) editPhoto(ctx context.Context, in tg.InputPeerClass, p tg.InputChatPhotoClass) (err error) {
	var res tg.UpdatesClass
	if g, ok := in.(*tg.InputPeerChat); ok {
		res, err = c.api.MessagesEditChatPhoto(ctx, &tg.MessagesEditChatPhotoRequest{ChatID: g.ChatID, Photo: p})
	} else if ch, ok := channel(in); ok {
		res, err = c.api.ChannelsEditPhoto(ctx, &tg.ChannelsEditPhotoRequest{Channel: ch, Photo: p})
	} else {
		err = errors.New("you can't change this photo")
	}
	if err == nil {
		c.learn(res)
	}
	return friendly(err)
}

// own returns one of our own profile photos for a request.
func (c *Client) own(m chat.Message) (tg.InputPhotoClass, error) {
	if m.File != nil {
		if ref, ok := m.File.Ref.(fileRef); ok && ref.photo != nil && ref.owner == c.selfID {
			return &tg.InputPhoto{ID: ref.photo.ID, AccessHash: ref.photo.AccessHash, FileReference: ref.photo.FileReference}, nil
		}
	}
	return nil, errors.New("this isn't one of your photos")
}

// UsePhoto makes an older photo of ourselves the current one.
func (c *Client) UsePhoto(ctx context.Context, m chat.Message) error {
	in, err := c.own(m)
	if err != nil {
		return err
	}
	res, err := c.api.PhotosUpdateProfilePhoto(ctx, &tg.PhotosUpdateProfilePhotoRequest{ID: in})
	if err != nil {
		return friendly(err)
	}
	c.remember(tg.EntitiesFrom(res.Users, nil))
	return nil
}

// DeletePhoto deletes a photo of ourselves.
func (c *Client) DeletePhoto(ctx context.Context, m chat.Message) error {
	in, err := c.own(m)
	if err != nil {
		return err
	}
	done, err := c.api.PhotosDeletePhotos(ctx, []tg.InputPhotoClass{in})
	if err == nil && len(done) == 0 {
		err = errors.New("Telegram didn't delete it")
	}
	return friendly(err)
}

// Our own profile.

// SetName changes our own name.
func (c *Client) SetName(ctx context.Context, first, last string) error {
	req := &tg.AccountUpdateProfileRequest{}
	req.SetFirstName(first)
	req.SetLastName(last) // sent even if empty, which removes it
	u, err := c.api.AccountUpdateProfile(ctx, req)
	return c.changed(u, err)
}

// SetBio changes the text on our own profile.
func (c *Client) SetBio(ctx context.Context, bio string) error {
	req := &tg.AccountUpdateProfileRequest{}
	req.SetAbout(bio)
	u, err := c.api.AccountUpdateProfile(ctx, req)
	return c.changed(u, err)
}

// SetUsername changes our public name. An empty one removes it.
func (c *Client) SetUsername(ctx context.Context, name string) error {
	u, err := c.api.AccountUpdateUsername(ctx, name)
	return c.changed(u, err)
}

func (c *Client) changed(u tg.UserClass, err error) error {
	if err != nil {
		return friendly(err)
	}
	c.remember(tg.EntitiesFrom([]tg.UserClass{u}, nil))
	return nil
}

// SetBirthday takes a year of 0 to hide it, and a day of 0 to remove the birthday.
func (c *Client) SetBirthday(ctx context.Context, day, month, year int) error {
	req := &tg.AccountUpdateBirthdayRequest{}
	if day != 0 {
		b := tg.Birthday{Day: day, Month: month}
		if year != 0 {
			b.SetYear(year)
		}
		req.SetBirthday(b)
	}
	_, err := c.api.AccountUpdateBirthday(ctx, req)
	return friendly(err)
}
