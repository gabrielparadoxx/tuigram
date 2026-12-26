// Package telegram connects to Telegram as a normal user account.
package telegram

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/telegram/updates/hook"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
)

const (
	dialogPage = 100
	// archive is the folder of archived chats.
	archive = 1
	// Longer rate limits are reported instead of silently waited for.
	maxFloodWait = 30 * time.Second
)

type Client struct {
	td     *telegram.Client
	api    *tg.Client
	gaps   *updates.Manager
	events chan chat.Event
	done   chan struct{}
	selfID int64
	// appID and appHash are also needed to log in with a QR code, and scanned
	// says that it was accepted.
	appID   int
	appHash string
	scanned chan struct{}

	mu    sync.Mutex
	peers map[int64]peer
	// mutedKinds are the settings for chats without their own.
	mutedKinds map[chat.Kind]bool
	// bots are those which answer inside of messages by username, 0 for names
	// which aren't one.
	bots map[string]int64
	// calls are those coming in, with their access hashes.
	calls map[int64]int64
	// waiting are the messages with a preview which isn't ready yet, by its ID.
	waiting map[int64][]msgAt
	// inFolders is how to ask for chats we only know from a folder.
	inFolders map[int64]tg.InputPeerClass

	stickers stickerIndex

	secret *secrets
	place  *state
	// running ends with Run.
	running context.Context
}

var _ chat.Backend = (*Client)(nil)

// Version is that of tuigram. People see it in the list of their devices.
const Version = "0.1.0"

// New prepares a client. Nothing is sent before Run. The login is kept in the file
// at sessionPath. All connections take the route, or the direct way if it's nil.
func New(appID int, appHash, sessionPath string, via Route) *Client {
	c := &Client{
		events: make(chan chat.Event, 256),
		done:   make(chan struct{}),
		peers:  map[int64]peer{}, mutedKinds: map[chat.Kind]bool{}, bots: map[string]int64{}, calls: map[int64]int64{},
		waiting: map[int64][]msgAt{}, inFolders: map[int64]tg.InputPeerClass{},
		appID: appID, appHash: appHash, scanned: make(chan struct{}, 1), running: context.Background(),
	}
	c.secret = newSecrets(c)
	c.place = &state{hold: func() bool { return c.secret.dir == "" || c.secret.holds() }}
	d := tg.NewUpdateDispatcher()
	c.gaps = updates.New(updates.Config{Handler: d, AccessHasher: hasher{c}, Storage: c.place})
	c.td = telegram.NewClient(appID, appHash, telegram.Options{
		SessionStorage: &sessionFile{path: sessionPath},
		Resolver:       via,
		UpdateHandler: telegram.UpdateHandlerFunc(func(ctx context.Context, u tg.UpdatesClass) error {
			c.noticeScan(u)
			return c.gaps.Handle(ctx, u)
		}),
		Middlewares: []telegram.Middleware{
			telegram.MiddlewareFunc(floodWait),
			hook.UpdateHook(c.gaps.Handle),
			hook.AffectedHook(c.gaps),
		},
		Device: telegram.DeviceConfig{DeviceModel: "tuigram", AppVersion: Version},
		OnConnectionState: func(s telegram.ConnectionState) {
			// Must not block, and only the latest state matters.
			select {
			case c.events <- chat.Connection{Online: s == telegram.ConnectionStateReady}:
			default:
			}
		},
		OnAuthLost: func(context.Context, error) error {
			return errors.New("this session was logged out; start tuigram again to log in")
		},
	})
	c.api = c.td.API()
	c.handle(d)
	c.handleSecrets(d)
	return c
}

// connect calls f while connected. Telegram can already refuse the api_id before f.
func (c *Client) connect(ctx context.Context, f func(ctx context.Context) error) error {
	err := c.td.Run(ctx, f)
	if problem := apiProblem(err); problem != nil {
		return problem
	}
	return err
}

// Run connects, logs in if needed, and calls f while receiving updates.
func (c *Client) Run(ctx context.Context, login Prompter, f func(ctx context.Context) error) error {
	defer close(c.done)
	return c.connect(ctx, func(ctx context.Context) error {
		if err := c.login(ctx, login); err != nil {
			return err
		}
		self, err := c.td.Self(ctx)
		if err != nil {
			return err
		}
		c.selfID = self.ID
		c.remember(tg.EntitiesFrom([]tg.UserClass{self}, nil))

		ctx, cancel := context.WithCancelCause(ctx)
		defer cancel(nil)
		c.running = ctx
		c.secret.start(ctx)
		// The chat list is loaded fresh on start, so there is no need to replay
		// what happened while the app was closed, except in secret chats.
		if err := c.place.begin(ctx, c.api, self.ID); err != nil {
			return fmt.Errorf("receiving updates: %w", err)
		}
		if c.secret.dir != "" {
			go c.secret.run(ctx)
		}
		go func() {
			err := c.gaps.Run(ctx, c.api, self.ID, updates.AuthOptions{})
			if err != nil && ctx.Err() == nil {
				cancel(fmt.Errorf("receiving updates: %w", err))
			}
		}()
		err = f(ctx)
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
			return cause
		}
		return err
	})
}

// Events is where news from Telegram arrives. Someone has to keep reading it.
func (c *Client) Events() <-chan chat.Event { return c.events }

func (c *Client) emit(ctx context.Context, e chat.Event) error {
	select {
	case c.events <- e:
	case <-ctx.Done():
	case <-c.done:
	}
	return nil
}

func (c *Client) handle(d tg.UpdateDispatcher) {
	added := func(ctx context.Context, e tg.Entities, raw tg.MessageClass) error {
		c.remember(e)
		if m, ok := c.message(raw); ok {
			return c.emit(ctx, chat.NewMessage{Message: m})
		}
		return nil
	}
	edited := func(ctx context.Context, e tg.Entities, raw tg.MessageClass) error {
		c.remember(e)
		if m, ok := c.message(raw); ok {
			return c.emit(ctx, chat.EditedMessage{Message: m})
		}
		return nil
	}
	d.OnNewMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateNewMessage) error {
		return added(ctx, e, u.Message)
	})
	d.OnNewChannelMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateNewChannelMessage) error {
		return added(ctx, e, u.Message)
	})
	d.OnEditMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateEditMessage) error {
		return edited(ctx, e, u.Message)
	})
	d.OnEditChannelMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateEditChannelMessage) error {
		return edited(ctx, e, u.Message)
	})
	d.OnDeleteMessages(func(ctx context.Context, _ tg.Entities, u *tg.UpdateDeleteMessages) error {
		return c.emit(ctx, chat.Deleted{IDs: u.Messages})
	})
	d.OnDeleteChannelMessages(func(ctx context.Context, _ tg.Entities, u *tg.UpdateDeleteChannelMessages) error {
		return c.emit(ctx, chat.Deleted{ChatID: chat.ChannelID(u.ChannelID), IDs: u.Messages})
	})
	d.OnReadHistoryInbox(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadHistoryInbox) error {
		return c.emit(ctx, chat.ReadInbox{ChatID: peerID(u.Peer), MaxID: u.MaxID, Unread: u.StillUnreadCount})
	})
	d.OnReadChannelInbox(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadChannelInbox) error {
		return c.emit(ctx, chat.ReadInbox{ChatID: chat.ChannelID(u.ChannelID), MaxID: u.MaxID, Unread: u.StillUnreadCount})
	})
	d.OnReadHistoryOutbox(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadHistoryOutbox) error {
		return c.emit(ctx, chat.ReadOutbox{ChatID: peerID(u.Peer), MaxID: u.MaxID})
	})
	d.OnReadChannelOutbox(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadChannelOutbox) error {
		return c.emit(ctx, chat.ReadOutbox{ChatID: chat.ChannelID(u.ChannelID), MaxID: u.MaxID})
	})
	d.OnReadMessagesContents(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadMessagesContents) error {
		return c.emit(ctx, chat.MentionsRead{IDs: u.Messages})
	})
	d.OnChannelReadMessagesContents(func(ctx context.Context, _ tg.Entities, u *tg.UpdateChannelReadMessagesContents) error {
		return c.emit(ctx, chat.MentionsRead{ChatID: chat.ChannelID(u.ChannelID), IDs: u.Messages})
	})
	typing := func(ctx context.Context, e tg.Entities, where int64, topic int, who tg.PeerClass, a tg.SendMessageActionClass) error {
		c.remember(e)
		t := chat.Typing{ChatID: where, Topic: topic, Action: doing(a)}
		if who != nil {
			if t.Who = c.name(peerID(who)); peerID(who) == c.selfID {
				return nil // on another device
			}
		}
		return c.emit(ctx, t)
	}
	d.OnUserTyping(func(ctx context.Context, e tg.Entities, u *tg.UpdateUserTyping) error {
		return typing(ctx, e, u.UserID, u.TopMsgID, nil, u.Action)
	})
	d.OnChatUserTyping(func(ctx context.Context, e tg.Entities, u *tg.UpdateChatUserTyping) error {
		return typing(ctx, e, chat.GroupID(u.ChatID), 0, u.FromID, u.Action)
	})
	d.OnChannelUserTyping(func(ctx context.Context, e tg.Entities, u *tg.UpdateChannelUserTyping) error {
		return typing(ctx, e, chat.ChannelID(u.ChannelID), u.TopMsgID, u.FromID, u.Action)
	})
	d.OnNotifySettings(func(ctx context.Context, _ tg.Entities, u *tg.UpdateNotifySettings) error {
		id, ok := notifyPeer(u.Peer)
		if !ok { // for all chats of a kind
			c.mu.Lock()
			clear(c.mutedKinds)
			c.mu.Unlock()
			return c.emit(ctx, chat.ChatsChanged{})
		}
		p, _ := c.peer(id)
		return c.emit(ctx, chat.MuteChanged{ChatID: id, Muted: c.isMuted(ctx, p.kind, u.NotifySettings)})
	})
	d.OnFolderPeers(func(ctx context.Context, _ tg.Entities, _ *tg.UpdateFolderPeers) error {
		return c.emit(ctx, chat.ChatsChanged{})
	})
	changed := func(ctx context.Context) error { return c.emit(ctx, chat.ChatsChanged{}) }
	d.OnDialogPinned(func(ctx context.Context, _ tg.Entities, _ *tg.UpdateDialogPinned) error { return changed(ctx) })
	d.OnPinnedDialogs(func(ctx context.Context, _ tg.Entities, _ *tg.UpdatePinnedDialogs) error { return changed(ctx) })
	d.OnDialogUnreadMark(func(ctx context.Context, _ tg.Entities, u *tg.UpdateDialogUnreadMark) error {
		p, ok := u.Peer.(*tg.DialogPeer)
		if !ok || u.SavedPeerID != nil {
			return nil // a folder, or a part of a chat
		}
		return c.emit(ctx, chat.MarkChanged{ChatID: peerID(p.Peer), Marked: u.Unread})
	})
	d.OnPinnedMessages(func(ctx context.Context, _ tg.Entities, u *tg.UpdatePinnedMessages) error {
		return c.emit(ctx, chat.PinsChanged{ChatID: peerID(u.Peer), IDs: u.Messages, Pinned: u.Pinned})
	})
	d.OnPinnedChannelMessages(func(ctx context.Context, _ tg.Entities, u *tg.UpdatePinnedChannelMessages) error {
		return c.emit(ctx, chat.PinsChanged{ChatID: chat.ChannelID(u.ChannelID), IDs: u.Messages, Pinned: u.Pinned})
	})
	d.OnDialogFilter(func(ctx context.Context, _ tg.Entities, _ *tg.UpdateDialogFilter) error { return changed(ctx) })
	d.OnDialogFilters(func(ctx context.Context, _ tg.Entities, _ *tg.UpdateDialogFilters) error { return changed(ctx) })
	d.OnDialogFilterOrder(func(ctx context.Context, _ tg.Entities, _ *tg.UpdateDialogFilterOrder) error { return changed(ctx) })
	d.OnDraftMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateDraftMessage) error {
		c.remember(e)
		if u.TopMsgID != 0 || u.SavedPeerID != nil {
			return nil // in a topic
		}
		return c.emit(ctx, chat.DraftChanged{ChatID: peerID(u.Peer), Text: draft(u.Draft)})
	})
	d.OnMessageReactions(func(ctx context.Context, e tg.Entities, u *tg.UpdateMessageReactions) error {
		c.remember(e)
		return c.emit(ctx, chat.ReactionsChanged{ChatID: peerID(u.Peer), ID: u.MsgID, Reactions: reactions(u.Reactions), Partial: u.Reactions.Min})
	})
	d.OnChannel(func(ctx context.Context, e tg.Entities, _ *tg.UpdateChannel) error { // joined, left or new rights
		c.remember(e)
		return c.emit(ctx, chat.ChatsChanged{})
	})
	d.OnPhoneCall(func(ctx context.Context, e tg.Entities, u *tg.UpdatePhoneCall) error {
		return c.phoneCall(ctx, e, u.PhoneCall)
	})
	d.OnWebPage(func(_ context.Context, e tg.Entities, u *tg.UpdateWebPage) error {
		c.remember(e)
		c.webPageReady(u.Webpage)
		return nil
	})
	d.OnChannelWebPage(func(_ context.Context, e tg.Entities, u *tg.UpdateChannelWebPage) error {
		c.remember(e)
		c.webPageReady(u.Webpage)
		return nil
	})
	d.OnMessagePoll(func(ctx context.Context, e tg.Entities, u *tg.UpdateMessagePoll) error {
		c.remember(e)
		return c.emit(ctx, pollChange(u))
	})
}

// Chats returns the newest chats page by page, or the archived ones.
func (c *Client) Chats(ctx context.Context, archived bool, limit int) (out []chat.Chat, err error) {
	seen := map[int64]bool{}
	req := &tg.MessagesGetDialogsRequest{OffsetPeer: &tg.InputPeerEmpty{}, Limit: dialogPage}
	req.SetFolderID(0) // without it both kinds may come mixed
	if archived {
		req.SetFolderID(archive)
	}
	if !archived {
		// These come on top, as they aren't on the server.
		if private := c.secret.list(); len(private) > 0 {
			defer func() { out = append(out, private...) }()
		}
	}
	for len(out) < limit {
		res, err := c.api.MessagesGetDialogs(ctx, req)
		if err != nil {
			return nil, err
		}
		page, ok := res.AsModified()
		if !ok {
			break
		}
		c.remember(tg.EntitiesFrom(page.GetUsers(), page.GetChats()))

		type key struct {
			chat int64
			id   int
		}
		top := map[key]chat.Message{}
		for _, raw := range page.GetMessages() {
			if m, ok := c.message(raw); ok {
				top[key{m.ChatID, m.ID}] = m
			}
		}
		added := 0
		for _, raw := range page.GetDialogs() {
			d, ok := raw.(*tg.Dialog)
			if !ok {
				continue // the archive as a whole
			}
			id := peerID(d.Peer)
			if seen[id] {
				continue
			}
			last := top[key{id, d.TopMessage}]
			item, ok := c.dialog(ctx, d, last)
			if !ok {
				continue
			}
			seen[id] = true
			added++
			item.Archived = archived
			out = append(out, item)
			if p, ok := c.peer(id); ok && !last.Date.IsZero() {
				req.OffsetDate, req.OffsetID, req.OffsetPeer = int(last.Date.Unix()), last.ID, p.input
			}
		}
		if _, more := res.(*tg.MessagesDialogsSlice); !more || added == 0 {
			break
		}
		req.ExcludePinned = true
	}
	return out, nil
}

func (c *Client) input(chatID int64) (tg.InputPeerClass, error) {
	if p, ok := c.peer(chatID); ok && p.input != nil {
		return p.input, nil
	}
	if chat.IsSecret(chatID) { // whatever has no way of its own must not go out in the open
		return nil, errNotSecret
	}
	return nil, errors.New("this chat isn't available")
}

// History returns messages, oldest first.
func (c *Client) History(ctx context.Context, q chat.HistoryQuery) ([]chat.Message, error) {
	if chat.IsSecret(q.Chat) {
		return c.secret.history(q)
	}
	in, err := c.input(q.Chat)
	if err != nil {
		return nil, err
	}
	// The server goes from newer to older, starting below the offset ID. A
	// negative number moves the start up again.
	offset, add := q.Before, 0
	switch {
	case q.After != 0:
		offset, add = q.After+1, -q.Limit
	case q.Around != 0:
		offset, add = q.Around+1, -q.Limit/2
	}
	var res tg.MessagesMessagesClass
	if q.Topic != 0 {
		res, err = c.api.MessagesGetReplies(ctx, &tg.MessagesGetRepliesRequest{Peer: in, MsgID: q.Topic, OffsetID: offset, AddOffset: add, Limit: q.Limit})
	} else {
		res, err = c.api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: in, OffsetID: offset, AddOffset: add, Limit: q.Limit})
	}
	if err != nil {
		return nil, friendly(err)
	}
	out := c.page(res)
	if q.After != 0 { // near the end the server fills up with older ones
		out = slices.DeleteFunc(out, func(m chat.Message) bool { return m.ID <= q.After })
	}
	return out, nil
}

// page translates messages, oldest first.
func (c *Client) page(res tg.MessagesMessagesClass) []chat.Message {
	page, ok := res.AsModified()
	if !ok {
		return nil
	}
	c.remember(tg.EntitiesFrom(page.GetUsers(), page.GetChats()))
	raw := page.GetMessages()
	out := make([]chat.Message, 0, len(raw))
	for i := len(raw) - 1; i >= 0; i-- { // the server sends the newest first
		if m, ok := c.message(raw[i]); ok {
			out = append(out, m)
		}
	}
	return out
}

func randomID() (int64, error) {
	var b [8]byte
	_, err := rand.Read(b[:])
	return int64(binary.LittleEndian.Uint64(b[:])), err
}

// MarkRead tells Telegram that we saw everything up to maxID.
func (c *Client) MarkRead(ctx context.Context, chatID int64, topic, maxID int) error {
	if chat.IsSecret(chatID) {
		return c.secret.markRead(ctx, chatID, maxID)
	}
	in, err := c.input(chatID)
	if err != nil {
		return err
	}
	if topic != 0 {
		_, err = c.api.MessagesReadDiscussion(ctx, &tg.MessagesReadDiscussionRequest{Peer: in, MsgID: topic, ReadMaxID: maxID})
		return err
	}
	if ch, ok := in.(*tg.InputPeerChannel); ok {
		_, err = c.api.ChannelsReadHistory(ctx, &tg.ChannelsReadHistoryRequest{
			Channel: &tg.InputChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash},
			MaxID:   maxID,
		})
		return err
	}
	_, err = c.api.MessagesReadHistory(ctx, &tg.MessagesReadHistoryRequest{Peer: in, MaxID: maxID})
	return err
}

func floodWait(next tg.Invoker) telegram.InvokeFunc {
	return func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		for attempt := 0; ; attempt++ {
			err := next.Invoke(ctx, in, out)
			d, limited := tgerr.AsFloodWait(err)
			if !limited || attempt == 2 {
				return err
			}
			if d > maxFloodWait {
				return fmt.Errorf("Telegram asks to slow down, try again in %s", d)
			}
			select {
			case <-time.After(d + time.Second):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}

// hasher lets the updates manager use the channels we already know about.
type hasher struct{ c *Client }

func (h hasher) GetChannelAccessHash(_ context.Context, _, id int64) (int64, bool, error) {
	if p, ok := h.c.peer(chat.ChannelID(id)); ok {
		if in, ok := p.input.(*tg.InputPeerChannel); ok {
			return in.AccessHash, true, nil
		}
	}
	return 0, false, nil
}

// SetChannelAccessHash keeps hashes the manager learns before our handlers do.
func (h hasher) SetChannelAccessHash(_ context.Context, _, id, hash int64) error {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	key := chat.ChannelID(id)
	p, known := h.c.peers[key]
	if !known {
		p = peer{name: unknown, kind: chat.Group}
	}
	p.input = &tg.InputPeerChannel{ChannelID: id, AccessHash: hash}
	h.c.peers[key] = p
	return nil
}
