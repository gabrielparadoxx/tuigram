package telegram

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
	"tuigram/internal/video"
)

// maxAlbum is how many files Telegram groups at most.
const maxAlbum = 10

func (c *Client) replyTo(to chat.Target) tg.InputReplyToClass {
	topic := to.Topic
	if topic == 1 {
		topic = 0 // "General" is where messages go without a topic
	}
	switch {
	case to.ReplyTo != 0:
		r := &tg.InputReplyToMessage{ReplyToMsgID: to.ReplyTo, TopMsgID: topic}
		if q := to.Quote; q != nil {
			r.SetQuoteText(q.Text)
			r.SetQuoteOffset(q.At)
			// Telegram compares these too, and knows no others in quotes.
			ents := slices.DeleteFunc(slices.Clone(q.Entities), func(e chat.Entity) bool {
				return !slices.Contains([]chat.Style{chat.Bold, chat.Italic, chat.Underline, chat.Strike, chat.Spoiler, chat.Custom}, e.Style)
			})
			if raw := c.entities(q.Text, ents); len(raw) > 0 {
				r.SetQuoteEntities(raw)
			}
		}
		return r
	case topic != 0:
		return &tg.InputReplyToMessage{ReplyToMsgID: topic, TopMsgID: topic}
	}
	return nil
}

func when(t time.Time) int {
	if t.IsZero() {
		return 0
	}
	return int(t.Unix())
}

// ours is our message as far as we know it before the server answers.
func (c *Client) ours(to chat.Target, text string, ents []chat.Entity) chat.Message {
	m := chat.Message{ChatID: to.Chat, Topic: to.Topic, SenderID: c.selfID, Sender: lang.T("You"), ReplyTo: to.ReplyTo, Date: time.Now(), Out: true}
	m.Text, m.Entities = text, ents
	if to.Quote != nil {
		m.Quoted = chat.CleanLine(to.Quote.Text)
	}
	if clean := chat.CleanText(text); clean != text {
		m.Text, m.Entities = clean, nil
	}
	return m
}

// Send sends a text and returns the message as Telegram stored it.
func (c *Client) Send(ctx context.Context, to chat.Target, text string, ents []chat.Entity) (chat.Message, error) {
	if chat.IsSecret(to.Chat) {
		return c.secret.sendText(ctx, to, text, ents)
	}
	in, err := c.input(to.Chat)
	if err != nil {
		return chat.Message{}, err
	}
	id, err := randomID()
	if err != nil {
		return chat.Message{}, err
	}
	res, err := c.api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{Peer: in, Message: text, Entities: c.entities(text, ents),
		RandomID: id, ReplyTo: c.replyTo(to), Silent: to.Silent, ScheduleDate: when(to.At)})
	if err != nil {
		return chat.Message{}, friendly(err)
	}
	return c.sent(res, c.ours(to, text, ents))
}

// sendMedia sends something which isn't only text.
func (c *Client) sendMedia(ctx context.Context, to chat.Target, media tg.InputMediaClass, caption string, ents []chat.Entity) (tg.UpdatesClass, error) {
	in, err := c.input(to.Chat)
	if err != nil {
		return nil, err
	}
	id, err := randomID()
	if err != nil {
		return nil, err
	}
	return c.api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{Peer: in, Media: media, Message: caption, Entities: c.entities(caption, ents),
		RandomID: id, ReplyTo: c.replyTo(to), Silent: to.Silent, ScheduleDate: when(to.At)})
}

// albums splits files into groups which Telegram accepts together: pictures
// and videos, sounds, or other files.
func albums(files []chat.Upload) [][]chat.Upload {
	var out [][]chat.Upload
	last := ""
	for _, f := range files {
		kind := "file"
		switch ext := strings.ToLower(filepath.Ext(f.Path)); {
		case f.Voice:
			kind = "voice" // never grouped
		case isPhoto(ext, 0) || ext == ".mp4":
			kind = "picture"
		case ext == ".mp3" || ext == ".m4a" || ext == ".flac" || ext == ".ogg" || ext == ".opus" || ext == ".wav":
			kind = "sound"
		}
		if n := len(out); n > 0 && kind == last && kind != "voice" && len(out[n-1]) < maxAlbum {
			out[n-1] = append(out[n-1], f)
		} else {
			out = append(out, []chat.Upload{f})
		}
		last = kind
	}
	return out
}

// SendFiles sends files, grouped into albums where Telegram allows it. After an
// error it also returns those which did arrive.
func (c *Client) SendFiles(ctx context.Context, to chat.Target, files []chat.Upload, caption string, ents []chat.Entity) ([]chat.Message, error) {
	if chat.IsSecret(to.Chat) {
		return c.secret.sendFiles(ctx, to, files, caption, ents)
	}
	var out []chat.Message
	for _, group := range albums(files) {
		var sent []chat.Message
		var err error
		if len(group) == 1 {
			var m chat.Message
			if m, err = c.sendFile(ctx, to, group[0], caption, ents); err == nil {
				sent = []chat.Message{m}
			}
		} else {
			sent, err = c.sendAlbum(ctx, to, group, caption, ents)
		}
		out = append(out, sent...)
		if err != nil {
			return out, err
		}
		caption, ents = "", nil
	}
	return out, nil
}

// prepare uploads a file and describes it.
func (c *Client) prepare(ctx context.Context, up chat.Upload) (tg.InputMediaClass, error) {
	info, err := os.Stat(up.Path)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(filepath.Ext(up.Path), ".mp4") {
		// Without its size Telegram would treat it as a plain file.
		if v, err := video.Probe(ctx, up.Path); err == nil {
			up.W, up.H, up.Duration = v.W, v.H, v.Seconds
		}
	}
	uploaded, err := c.upload(ctx, up)
	if err != nil {
		return nil, err
	}
	return inputMedia(uploaded, up, info.Size()), nil
}

func (c *Client) sendFile(ctx context.Context, to chat.Target, up chat.Upload, caption string, ents []chat.Entity) (chat.Message, error) {
	if _, err := c.input(to.Chat); err != nil {
		return chat.Message{}, err
	}
	media, err := c.prepare(ctx, up)
	if err != nil {
		return chat.Message{}, err
	}
	res, err := c.sendMedia(ctx, to, media, caption, ents)
	if err != nil {
		return chat.Message{}, friendly(err)
	}
	guess := c.ours(to, caption, ents)
	guess.Media = lang.T("file") + " " + chat.CleanLine(filepath.Base(up.Path))
	m, err := c.sent(res, guess)
	// The answer shows what Telegram really stored. Never lose the text
	// quietly: if it's missing, add it to the message.
	if err == nil && caption != "" && m.Text == "" && to.At.IsZero() {
		if c.Edit(ctx, to.Chat, m.ID, caption, ents) == nil {
			m.Text, m.Entities = guess.Text, guess.Entities
			return m, nil
		}
		to.ReplyTo, to.Quote = m.ID, nil
		return c.Send(ctx, to, caption, ents)
	}
	return m, err
}

func (c *Client) sendAlbum(ctx context.Context, to chat.Target, files []chat.Upload, caption string, ents []chat.Entity) ([]chat.Message, error) {
	in, err := c.input(to.Chat)
	if err != nil {
		return nil, err
	}
	req := &tg.MessagesSendMultiMediaRequest{Peer: in, ReplyTo: c.replyTo(to), Silent: to.Silent, ScheduleDate: when(to.At)}
	for _, up := range files {
		media, err := c.prepare(ctx, up)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", chat.CleanLine(filepath.Base(up.Path)), err)
		}
		stored, err := c.api.MessagesUploadMedia(ctx, &tg.MessagesUploadMediaRequest{Peer: in, Media: media})
		if err != nil {
			return nil, friendly(err)
		}
		ref, ok := refOf(stored, 0, 0)
		if !ok {
			return nil, errors.New("Telegram didn't accept " + chat.CleanLine(filepath.Base(up.Path)))
		}
		one := tg.InputSingleMedia{}
		if ref.photo != nil {
			one.Media = &tg.InputMediaPhoto{ID: &tg.InputPhoto{ID: ref.photo.ID, AccessHash: ref.photo.AccessHash, FileReference: ref.photo.FileReference}}
		} else {
			one.Media = &tg.InputMediaDocument{ID: document(ref.doc)}
		}
		if one.RandomID, err = randomID(); err != nil {
			return nil, err
		}
		if len(req.MultiMedia) == 0 {
			one.Message, one.Entities = caption, c.entities(caption, ents)
		}
		req.MultiMedia = append(req.MultiMedia, one)
	}
	res, err := c.api.MessagesSendMultiMedia(ctx, req)
	if err != nil {
		return nil, friendly(err)
	}
	out := c.messagesIn(res, to.Chat)
	if len(out) == 0 {
		return nil, errors.New("Telegram didn't confirm the message")
	}
	return out, nil
}

// messagesIn returns the new messages for a chat in an answer, oldest first.
func (c *Client) messagesIn(res tg.UpdatesClass, chatID int64) []chat.Message {
	var out []chat.Message
	for _, u := range c.list(res) {
		var raw tg.MessageClass
		switch u := u.(type) {
		case *tg.UpdateNewMessage:
			raw = u.Message
		case *tg.UpdateNewChannelMessage:
			raw = u.Message
		case *tg.UpdateNewScheduledMessage:
			raw = u.Message
		default:
			continue
		}
		if m, ok := c.message(raw); ok && m.ChatID == chatID {
			out = append(out, m)
		}
	}
	return out
}

// list remembers who is in an answer and returns what happened.
func (c *Client) list(res tg.UpdatesClass) []tg.UpdateClass {
	switch r := res.(type) {
	case *tg.Updates:
		c.remember(tg.EntitiesFrom(r.Users, r.Chats))
		return r.Updates
	case *tg.UpdatesCombined:
		c.remember(tg.EntitiesFrom(r.Users, r.Chats))
		return r.Updates
	}
	return nil
}

// sent fills in the message we sent from the server's answer.
func (c *Client) sent(res tg.UpdatesClass, m chat.Message) (chat.Message, error) {
	if r, ok := res.(*tg.UpdateShortSentMessage); ok {
		m.ID, m.Date = r.ID, time.Unix(int64(r.Date), 0)
		if ents, ok := r.GetEntities(); ok {
			m.Text, m.Entities = formatted(m.Text, ents)
		}
		return m, nil
	}
	if got := c.messagesIn(res, m.ChatID); len(got) > 0 {
		return got[0], nil
	}
	for _, u := range c.list(res) {
		if u, ok := u.(*tg.UpdateMessageID); ok {
			m.ID = u.ID
		}
	}
	if m.ID == 0 {
		return m, errors.New("Telegram didn't confirm the message")
	}
	return m, nil
}

// Forward sends messages on, with or without saying who wrote them.
func (c *Client) Forward(ctx context.Context, from int64, ids []int, to chat.Target, hideAuthor bool) ([]chat.Message, error) {
	source, err := c.input(from)
	if err != nil {
		return nil, err
	}
	target, err := c.input(to.Chat)
	if err != nil {
		return nil, err
	}
	req := &tg.MessagesForwardMessagesRequest{FromPeer: source, ToPeer: target, ID: ids, DropAuthor: hideAuthor, Silent: to.Silent, ScheduleDate: when(to.At)}
	if to.Topic > 1 {
		req.TopMsgID = to.Topic
	}
	for range ids {
		id, err := randomID()
		if err != nil {
			return nil, err
		}
		req.RandomID = append(req.RandomID, id)
	}
	res, err := c.api.MessagesForwardMessages(ctx, req)
	if err != nil {
		return nil, friendly(err)
	}
	return c.messagesIn(res, to.Chat), nil
}

// Polls.

// SendPoll creates a poll.
func (c *Client) SendPoll(ctx context.Context, to chat.Target, p chat.Poll) (chat.Message, error) {
	media := &tg.InputMediaPoll{Poll: tg.Poll{Question: tg.TextWithEntities{Text: p.Question}, MultipleChoice: p.Multiple, Quiz: p.Quiz, PublicVoters: p.Public}}
	for i, o := range p.Options {
		media.Poll.Answers = append(media.Poll.Answers, &tg.InputPollAnswer{Text: tg.TextWithEntities{Text: o.Text}})
		if p.Quiz && o.Correct {
			media.CorrectAnswers = append(media.CorrectAnswers, i)
		}
	}
	res, err := c.sendMedia(ctx, to, media, "", nil)
	if err != nil {
		return chat.Message{}, friendly(err)
	}
	guess := c.ours(to, "", nil)
	guess.Media, guess.Poll = lang.T("poll")+" "+chat.CleanLine(p.Question), &p
	return c.sent(res, guess)
}

// Vote answers a poll. No options take the vote back.
func (c *Client) Vote(ctx context.Context, chatID int64, id int, options [][]byte) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	res, err := c.api.MessagesSendVote(ctx, &tg.MessagesSendVoteRequest{Peer: in, MsgID: id, Options: options})
	if err != nil {
		return friendly(err)
	}
	for _, u := range c.list(res) {
		if u, ok := u.(*tg.UpdateMessagePoll); ok {
			c.emit(ctx, pollChange(u))
		}
	}
	return nil
}

func pollChange(u *tg.UpdateMessagePoll) chat.PollChanged {
	p := poll(u.Poll, u.Results)
	p.ID = u.PollID
	return chat.PollChanged{Poll: p, Partial: u.Results.Min}
}

func poll(p tg.Poll, r tg.PollResults) chat.Poll {
	out := chat.Poll{
		ID: p.ID, Question: chat.CleanLine(p.Question.Text), Total: r.TotalVoters, Solution: chat.CleanLine(r.Solution),
		Multiple: p.MultipleChoice, Quiz: p.Quiz, Public: p.PublicVoters, Closed: p.Closed, Final: p.Quiz || p.RevotingDisabled,
	}
	at := map[string]int{}
	for _, raw := range p.Answers {
		if a, ok := raw.(*tg.PollAnswer); ok {
			at[string(a.Option)] = len(out.Options)
			out.Options = append(out.Options, chat.PollOption{Text: chat.CleanLine(a.Text.Text), Data: a.Option})
		}
	}
	for _, v := range r.Results {
		i, ok := at[string(v.Option)]
		if !ok { // an update without the poll itself
			i = len(out.Options)
			out.Options = append(out.Options, chat.PollOption{Data: v.Option})
		}
		o := &out.Options[i]
		o.Votes, o.Chosen, o.Correct = v.Voters, v.Chosen, v.Correct
	}
	return out
}

// Scheduled messages.

// Scheduled returns our messages which are sent later.
func (c *Client) Scheduled(ctx context.Context, chatID int64) ([]chat.Message, error) {
	in, err := c.input(chatID)
	if err != nil {
		return nil, err
	}
	res, err := c.api.MessagesGetScheduledHistory(ctx, &tg.MessagesGetScheduledHistoryRequest{Peer: in})
	if err != nil {
		return nil, friendly(err)
	}
	return c.page(res), nil
}

// SendScheduled sends messages now which were planned for later.
func (c *Client) SendScheduled(ctx context.Context, chatID int64, ids []int) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	res, err := c.api.MessagesSendScheduledMessages(ctx, &tg.MessagesSendScheduledMessagesRequest{Peer: in, ID: ids})
	if err != nil {
		return friendly(err)
	}
	for _, m := range c.messagesIn(res, chatID) {
		c.emit(ctx, chat.NewMessage{Message: m})
	}
	return nil
}

// DeleteScheduled drops messages which were planned for later.
func (c *Client) DeleteScheduled(ctx context.Context, chatID int64, ids []int) error {
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	_, err = c.api.MessagesDeleteScheduledMessages(ctx, &tg.MessagesDeleteScheduledMessagesRequest{Peer: in, ID: ids})
	return friendly(err)
}

// Bots.

// buttons translates the buttons of a message.
func buttons(raw tg.ReplyMarkupClass) (rows [][]chat.Button, keyboard, end bool) {
	switch m := raw.(type) {
	case *tg.ReplyInlineMarkup:
		for _, r := range m.Rows {
			var row []chat.Button
			for _, raw := range r.Buttons {
				b := chat.Button{Text: chat.CleanLine(raw.Text), Kind: chat.OtherButton}
				link := ""
				switch t := raw.Type.(type) {
				case *tg.InlineButtonTypeCallback:
					if !t.RequiresPassword {
						b.Kind, b.Data = chat.CallbackButton, t.Data
					}
				case *tg.InlineButtonTypeURL:
					link = t.URL
				case *tg.InlineButtonTypeURLAuth:
					link = t.URL // without logging in there
				case *tg.InlineButtonTypeCopy:
					b.Kind, b.Value = chat.CopyButton, chat.CleanText(t.CopyText)
				case *tg.InlineButtonTypeUserProfile:
					b.Kind, b.User = chat.ProfileButton, t.UserID
				}
				if link = chat.CleanLine(link); strings.HasPrefix(link, "tg://") {
					b.Kind, b.Value = chat.LinkButton, link
				} else if link = chat.WebAddress(link); link != "" {
					b.Kind, b.Value = chat.LinkButton, link
				}
				row = append(row, b)
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
		}
		return rows, false, false
	case *tg.ReplyKeyboardMarkup:
		for _, r := range m.Rows {
			var row []chat.Button
			for _, raw := range r.Buttons {
				b := chat.Button{Text: chat.CleanLine(raw.Text), Value: raw.Text, Kind: chat.OtherButton}
				switch raw.Type.(type) {
				case nil, *tg.ButtonTypeDefault:
					b.Kind = chat.TextButton
				case *tg.ButtonTypeRequestPhone:
					b.Kind = chat.PhoneButton
				case *tg.ButtonTypeRequestPoll:
					b.Kind = chat.PollButton
				}
				row = append(row, b)
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
		}
		return rows, true, false
	case *tg.ReplyKeyboardHide:
		return nil, false, true
	}
	return nil, false, false
}

// Press presses a button of a bot.
func (c *Client) Press(ctx context.Context, chatID int64, id int, b chat.Button) (chat.Answer, error) {
	in, err := c.input(chatID)
	if err != nil {
		return chat.Answer{}, err
	}
	req := &tg.MessagesGetBotCallbackAnswerRequest{Peer: in, MsgID: id}
	req.SetData(b.Data)
	res, err := c.api.MessagesGetBotCallbackAnswer(ctx, req)
	if err != nil {
		return chat.Answer{}, friendly(err)
	}
	return chat.Answer{Text: chat.Clean(res.Message), Alert: res.Alert, URL: chat.WebAddress(res.URL)}, nil
}

// StartBot sends the hidden start message of a link to a bot.
func (c *Client) StartBot(ctx context.Context, id int64, start string) error {
	user, err := c.inputUser(id)
	if err != nil {
		return err
	}
	in, err := c.input(id)
	if err != nil {
		return err
	}
	random, err := randomID()
	if err != nil {
		return err
	}
	res, err := c.api.MessagesStartBot(ctx, &tg.MessagesStartBotRequest{Bot: user, Peer: in, RandomID: random, StartParam: start})
	if err != nil {
		return friendly(err)
	}
	for _, m := range c.messagesIn(res, id) {
		c.emit(ctx, chat.NewMessage{Message: m})
	}
	return nil
}

// Typing.

// SetTyping tells the others that we are writing.
func (c *Client) SetTyping(ctx context.Context, to chat.Target) error {
	if chat.IsSecret(to.Chat) {
		return c.secret.typing(ctx, to.Chat)
	}
	in, err := c.input(to.Chat)
	if err != nil {
		return err
	}
	req := &tg.MessagesSetTypingRequest{Peer: in, Action: &tg.SendMessageTypingAction{}}
	if to.Topic > 1 {
		req.TopMsgID = to.Topic
	}
	_, err = c.api.MessagesSetTyping(ctx, req)
	return err
}

// doing describes what someone does, or is empty when they stopped.
func doing(a tg.SendMessageActionClass) string {
	switch a.(type) {
	case *tg.SendMessageTypingAction:
		return lang.T("typing")
	case *tg.SendMessageRecordAudioAction:
		return lang.T("recording a voice message")
	case *tg.SendMessageRecordVideoAction, *tg.SendMessageRecordRoundAction:
		return lang.T("recording a video")
	case *tg.SendMessageUploadPhotoAction:
		return lang.T("sending a photo")
	case *tg.SendMessageUploadVideoAction, *tg.SendMessageUploadRoundAction:
		return lang.T("sending a video")
	case *tg.SendMessageUploadAudioAction:
		return lang.T("sending a sound")
	case *tg.SendMessageUploadDocumentAction:
		return lang.T("sending a file")
	case *tg.SendMessageChooseStickerAction:
		return lang.T("choosing a sticker")
	}
	return ""
}
