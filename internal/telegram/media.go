package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
	"tuigram/internal/secret"
)

const (
	// maxImage bounds what we load into memory to show.
	maxImage = 20 << 20
	// Telegram only accepts photos up to this size; bigger ones go as files.
	maxPhoto = 10 << 20
	// previewSide is enough pixels for a picture in the conversation.
	previewSide = 600
)

// fileRef finds the content of a chat.File. One of photo and doc is set.
type fileRef struct {
	owner  int64 // set for profile photos only
	chatID int64
	msgID  int
	photo  *tg.Photo
	doc    *tg.Document
}

func refOf(media tg.MessageMediaClass, chatID int64, msgID int) (fileRef, bool) {
	r := fileRef{chatID: chatID, msgID: msgID}
	switch m := media.(type) {
	case *tg.MessageMediaPhoto:
		r.photo, _ = m.Photo.(*tg.Photo)
	case *tg.MessageMediaDocument:
		r.doc, _ = m.Document.(*tg.Document)
	case *tg.MessageMediaWebPage: // for the picture of the preview
		if p, ok := m.Webpage.(*tg.WebPage); ok {
			r.photo, _ = p.Photo.(*tg.Photo)
		}
	}
	return r, r.photo != nil || r.doc != nil
}

type size struct {
	kind string
	w, h int
}

// pick returns the smallest size with a side of at least min pixels, or the
// biggest there is. A min of 0 means the biggest.
func pick(sizes []tg.PhotoSizeClass, min int) (best size, ok bool) {
	for _, raw := range sizes {
		var s size
		switch p := raw.(type) {
		case *tg.PhotoSize:
			s = size{p.Type, p.W, p.H}
		case *tg.PhotoSizeProgressive:
			s = size{p.Type, p.W, p.H}
		default:
			continue
		}
		side, bestSide := max(s.w, s.h), max(best.w, best.h)
		enough, bestEnough := min > 0 && side >= min, min > 0 && bestSide >= min
		if !ok || (bestEnough && enough && side < bestSide) || (!bestEnough && side > bestSide) {
			best, ok = s, true
		}
	}
	return best, ok
}

// wholeImage reports whether the document itself is a picture we can show.
func wholeImage(d *tg.Document) bool {
	return d.MimeType == "image/webp" && d.Size < 2<<20
}

func file(media tg.MessageMediaClass, chatID int64, msgID int) *chat.File {
	if _, ok := media.(*tg.MessageMediaWebPage); ok {
		return nil // its picture is part of the preview
	}
	ref, ok := refOf(media, chatID, msgID)
	if !ok {
		return nil
	}
	if p := ref.photo; p != nil {
		s, ok := pick(p.Sizes, previewSide)
		return &chat.File{
			Kind: chat.Photo, Key: fmt.Sprint("p", p.ID), Ref: ref,
			W: s.w, H: s.h, HasPreview: ok && s.w > 0 && s.h > 0,
			Name: fmt.Sprintf("photo_%d.jpg", p.ID),
		}
	}

	d := ref.doc
	f := &chat.File{Kind: chat.Document, Key: fmt.Sprint("d", d.ID), Ref: ref, Size: d.Size}
	var title string
	var w, h int
	for _, attr := range d.Attributes {
		switch a := attr.(type) {
		case *tg.DocumentAttributeSticker:
			f.Kind, f.Emoji = chat.Sticker, chat.CleanLine(a.Alt)
		case *tg.DocumentAttributeAnimated:
			f.Motion = map[string]string{"video/mp4": "mp4", "image/gif": "gif"}[d.MimeType]
		case *tg.DocumentAttributeVideo:
			if f.Kind != chat.Sticker {
				f.Kind = chat.Video
			}
			f.Duration, w, h, f.Round = int(a.Duration), a.W, a.H, a.RoundMessage
		case *tg.DocumentAttributeImageSize:
			w, h = a.W, a.H
		case *tg.DocumentAttributeAudio:
			f.Kind, f.Duration = chat.Audio, a.Duration
			if a.Voice {
				f.Kind, f.Wave = chat.Voice, waveform(a.Waveform)
			}
			title = strings.Trim(chat.CleanLine(a.Performer)+" - "+chat.CleanLine(a.Title), " -")
		case *tg.DocumentAttributeFilename:
			f.Name = chat.CleanLine(a.FileName)
		}
	}
	if f.Kind == chat.Audio && title != "" {
		f.Name = title + filepath.Ext(f.Name)
	}
	if f.Name == "" {
		f.Name = fmt.Sprint("file_", d.ID)
		if ext, _ := mime.ExtensionsByType(d.MimeType); len(ext) > 0 {
			f.Name += ext[0]
		}
	}
	// Newer messages say it on the media rather than in the attributes.
	if md, ok := media.(*tg.MessageMediaDocument); ok && md.Round {
		f.Kind, f.Round = chat.Video, true
	}
	if f.Kind == chat.Video {
		f.Container = map[string]string{"video/mp4": "mp4", "video/quicktime": "mp4",
			"video/webm": "webm", "video/x-matroska": "webm"}[d.MimeType]
	}
	if f.Kind == chat.Sticker && d.MimeType == "video/webm" {
		f.Motion = "webm"
	}
	if f.Round && (w <= 0 || h <= 0) {
		w, h = 384, 384
	}
	if f.Kind != chat.Audio && f.Kind != chat.Voice {
		s, ok := pick(d.Thumbs, previewSide)
		if wholeImage(d) && w > 0 && h > 0 {
			s, ok = size{"", w, h}, true
		}
		if f.Motion != "" && w > 0 && h > 0 {
			s, ok = size{"", w, h}, true // there's something to show even without a thumbnail
		}
		if f.Round {
			s, ok = size{s.kind, w, h}, true // the picture comes from the video itself
		}
		f.W, f.H, f.HasPreview = s.w, s.h, ok && s.w > 0 && s.h > 0
	}
	return f
}

// waveform unpacks Telegram's 5-bit samples.
func waveform(b []byte) []byte {
	out := make([]byte, len(b)*8/5)
	for i := range out {
		bit := i * 5
		v := uint16(b[bit/8])
		if bit/8+1 < len(b) {
			v |= uint16(b[bit/8+1]) << 8
		}
		out[i] = byte(v>>(bit%8)) & 31
	}
	return out
}

func (r fileRef) image(large bool) tg.InputFileLocationClass {
	min := previewSide
	if large {
		min = 0
	}
	if r.photo != nil {
		s, _ := pick(r.photo.Sizes, min)
		return r.photoSize(s.kind)
	}
	if wholeImage(r.doc) {
		return r.whole()
	}
	s, _ := pick(r.doc.Thumbs, min)
	return &tg.InputDocumentFileLocation{ID: r.doc.ID, AccessHash: r.doc.AccessHash, FileReference: r.doc.FileReference, ThumbSize: s.kind}
}

func (r fileRef) photoSize(kind string) tg.InputFileLocationClass {
	return &tg.InputPhotoFileLocation{ID: r.photo.ID, AccessHash: r.photo.AccessHash, FileReference: r.photo.FileReference, ThumbSize: kind}
}

func (r fileRef) whole() tg.InputFileLocationClass {
	if r.photo != nil {
		return r.image(true)
	}
	return &tg.InputDocumentFileLocation{ID: r.doc.ID, AccessHash: r.doc.AccessHash, FileReference: r.doc.FileReference}
}

func (r fileRef) dc() int {
	if r.photo != nil {
		return r.photo.DCID
	}
	return r.doc.DCID
}

func (c *Client) from(ctx context.Context, dc int, loc tg.InputFileLocationClass) (*downloader.Builder, error) {
	if dc == 0 {
		return c.td.Download(loc), nil
	}
	server, err := c.td.FileDC(ctx, dc)
	if err != nil {
		return nil, err
	}
	return c.td.DownloadVia(server, loc), nil
}

// open prepares a download. Links to files expire after a while, and are then
// renewed by fetching the message again.
func (c *Client) open(ctx context.Context, m chat.Message, where func(fileRef) tg.InputFileLocationClass) (*downloader.Builder, error) {
	if m.File == nil {
		return nil, errors.New("this message has no file")
	}
	ref, ok := m.File.Ref.(fileRef)
	if !ok {
		return nil, errors.New("this file isn't available yet")
	}
	b, err := c.from(ctx, ref.dc(), where(ref))
	if err != nil {
		return nil, err
	}
	return b.WithRefresh(func(ctx context.Context) (tg.InputFileLocationClass, error) {
		fresh, err := c.refetch(ctx, ref)
		if err != nil {
			return nil, err
		}
		return where(fresh), nil
	}), nil
}

func (c *Client) refetch(ctx context.Context, ref fileRef) (fileRef, error) {
	if ref.owner != 0 {
		return c.refetchPhoto(ctx, ref)
	}
	if ref.msgID == 0 {
		return c.refetchSticker(ctx, ref)
	}
	m, err := c.getMessage(ctx, ref.chatID, ref.msgID)
	if err != nil {
		return ref, err
	}
	if fresh, ok := refOf(m.Media, ref.chatID, ref.msgID); ok {
		return fresh, nil
	}
	return ref, errors.New("the file was deleted")
}

// getMessage fetches one message from the server.
func (c *Client) getMessage(ctx context.Context, chatID int64, msgID int) (*tg.Message, error) {
	in, err := c.input(chatID)
	if err != nil {
		return nil, err
	}
	ids := []tg.InputMessageClass{&tg.InputMessageID{ID: msgID}}
	var res tg.MessagesMessagesClass
	if ch, ok := in.(*tg.InputPeerChannel); ok {
		res, err = c.api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
			Channel: &tg.InputChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}, ID: ids,
		})
	} else {
		res, err = c.api.MessagesGetMessages(ctx, ids)
	}
	if err != nil {
		return nil, err
	}
	if page, ok := res.AsModified(); ok {
		c.remember(tg.EntitiesFrom(page.GetUsers(), page.GetChats()))
		for _, raw := range page.GetMessages() {
			if m, ok := raw.(*tg.Message); ok && m.ID == msgID {
				return m, nil
			}
		}
	}
	return nil, errors.New("the message was deleted")
}

// Image returns the encoded picture of a message, at most maxImage bytes.
func (c *Client) Image(ctx context.Context, m chat.Message, large bool) ([]byte, error) {
	if m.File != nil {
		if ref, ok := m.File.Ref.(secretRef); ok {
			return c.secret.image(ctx, ref, large)
		}
		if ref, ok := m.File.Ref.(webRef); ok {
			return c.webImage(ctx, ref)
		}
		if ref, ok := m.File.Ref.(fileRef); ok && ref.doc != nil && !wholeImage(ref.doc) {
			if _, ok := pick(ref.doc.Thumbs, 0); !ok {
				return nil, errors.New("there is no picture of this file") // rather than all of it
			}
		}
	}
	b, err := c.open(ctx, m, func(r fileRef) tg.InputFileLocationClass { return r.image(large) })
	if err != nil {
		return nil, err
	}
	return load(ctx, b)
}

// Avatar returns the current profile photo.
func (c *Client) Avatar(ctx context.Context, id, _ int64, large bool) ([]byte, error) {
	c.secret.look(id, func(x *secret.Chat) { id = x.User })
	p, ok := c.peer(id)
	if !ok || p.input == nil || p.photo == 0 {
		return nil, errors.New("no profile picture")
	}
	b, err := c.from(ctx, p.photoDC, &tg.InputPeerPhotoFileLocation{Big: large, Peer: p.input, PhotoID: p.photo})
	if err != nil {
		return nil, err
	}
	return load(ctx, b)
}

func load(ctx context.Context, b *downloader.Builder) ([]byte, error) {
	var out limited
	if _, err := b.Stream(ctx, &out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type limited struct{ bytes.Buffer }

func (l *limited) Write(p []byte) (int, error) {
	if l.Len()+len(p) > maxImage {
		return 0, errors.New("the picture is too big to show")
	}
	return l.Buffer.Write(p)
}

// Download writes the whole file of a message.
func (c *Client) Download(ctx context.Context, m chat.Message, to io.WriterAt) error {
	if m.File != nil {
		if ref, ok := m.File.Ref.(secretRef); ok {
			d, err := c.secret.media(ref)
			if err != nil {
				return err
			}
			return c.secret.download(ctx, d, io.NewOffsetWriter(to, 0))
		}
	}
	b, err := c.open(ctx, m, fileRef.whole)
	if err != nil {
		return err
	}
	_, err = b.Parallel(ctx, to)
	return err
}

// Parts returns a function to read any part of a file.
func (c *Client) Parts(m chat.Message) (func(context.Context, int64, int) ([]byte, error), error) {
	if m.File == nil {
		return nil, errors.New("this message has no file")
	}
	ref, ok := m.File.Ref.(fileRef)
	if !ok {
		return nil, errors.New("this file isn't available yet")
	}
	var mu sync.Mutex // for ref, which is renewed when it expires
	return func(ctx context.Context, offset int64, limit int) ([]byte, error) {
		mu.Lock()
		now := ref
		mu.Unlock()
		api := c.api
		if dc := now.dc(); dc != 0 {
			server, err := c.td.FileDC(ctx, dc)
			if err != nil {
				return nil, err
			}
			api = tg.NewClient(server)
		}
		for renewed := false; ; renewed = true {
			res, err := api.UploadGetFile(ctx, &tg.UploadGetFileRequest{Location: now.whole(), Offset: offset, Limit: limit})
			if downloader.IsFileReferenceError(err) && !renewed {
				mu.Lock()
				if bytes.Equal(now.reference(), ref.reference()) { // nobody else did it
					var fresh fileRef
					if fresh, err = c.refetch(ctx, ref); err == nil {
						ref = fresh
					}
				} else {
					err = nil
				}
				now = ref
				mu.Unlock()
				if err != nil {
					return nil, err
				}
				continue
			}
			if err != nil {
				return nil, err
			}
			part, ok := res.(*tg.UploadFile)
			if !ok {
				return nil, errors.New("this file can't be read in parts")
			}
			return part.Bytes, nil
		}
	}, nil
}

func (r fileRef) reference() []byte {
	if r.photo != nil {
		return r.photo.FileReference
	}
	return r.doc.FileReference
}

// stallTimeout ends uploads which stopped moving. Messages are sent in order,
// so a stuck one would hold back everything after it.
const stallTimeout = time.Minute

type progress struct {
	timer *time.Timer
	tell  func(done, total int64)
}

func (p progress) Chunk(_ context.Context, s uploader.ProgressState) error {
	p.timer.Reset(stallTimeout)
	if p.tell != nil {
		p.tell(s.Uploaded, s.Total)
	}
	return nil
}

func (c *Client) upload(ctx context.Context, up chat.Upload) (tg.InputFileClass, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(stallTimeout, func() { cancel(errors.New("the upload got stuck")) })
	defer timer.Stop()
	f, err := c.td.Uploader().WithProgress(progress{timer, up.Progress}).FromPath(ctx, up.Path)
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		return nil, fmt.Errorf("uploading: %w", err)
	}
	return f, nil
}

func isPhoto(ext string, bytes int64) bool {
	return (ext == ".jpg" || ext == ".jpeg" || ext == ".png") && bytes <= maxPhoto
}

func inputMedia(f tg.InputFileClass, up chat.Upload, bytes int64) tg.InputMediaClass {
	if up.Voice {
		return &tg.InputMediaUploadedDocument{File: f, MimeType: "audio/ogg", Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeAudio{Voice: true, Duration: up.Duration},
		}}
	}
	ext := strings.ToLower(filepath.Ext(up.Path))
	if isPhoto(ext, bytes) {
		return &tg.InputMediaUploadedPhoto{File: f}
	}
	kind := mime.TypeByExtension(ext)
	if kind == "" {
		kind = "application/octet-stream"
	}
	attrs := []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: filepath.Base(up.Path)}}
	if strings.HasPrefix(kind, "audio/") {
		attrs = append(attrs, &tg.DocumentAttributeAudio{Duration: up.Duration})
	}
	if up.W > 0 && up.H > 0 {
		attrs = append(attrs, &tg.DocumentAttributeVideo{SupportsStreaming: true, Duration: float64(up.Duration), W: up.W, H: up.H})
	}
	return &tg.InputMediaUploadedDocument{File: f, MimeType: kind, Attributes: attrs}
}
