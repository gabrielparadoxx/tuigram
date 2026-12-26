// Package ui is the terminal interface.
package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"tuigram/internal/audio"
	"tuigram/internal/cache"
	"tuigram/internal/chat"
	"tuigram/internal/emoji"
	"tuigram/internal/notify"
	"tuigram/internal/rtl"
)

const (
	pageSize = 50
	// chatPage is how many chats are loaded at first, and more at a time.
	chatPage = 300
	// Telegram counts message length in UTF-16 units.
	maxMessage = 4096
	maxCaption = 1024
	// Messages we are sending get IDs above any real one, so they sort last.
	firstPendingID = 1 << 40
	requestTimeout = 45 * time.Second
)

type focus int

const (
	onSidebar focus = iota
	onSearch
	onMessages
	onComposer
	onPath
	onPicker
)

type outgoing struct {
	chatID   int64
	id       int
	topic    int
	text     string // as plain text
	ents     []chat.Entity
	typed    string // with the marks for formatting, to give it back
	replyTo  int
	quote    *chat.Excerpt // the part it answers, or nil
	silent   bool
	notified bool      // written in a notification
	at       time.Time // zero for now
	files    []chat.Upload
	resend   *chat.File // a sticker or GIF
	inline   *chat.InlineResult
	percent  *atomic.Int32
}

type Model struct {
	ctx     context.Context
	backend chat.Backend
	opts    Options

	width, height int
	focus         focus
	playerOn      bool // the player has the keys, over what has the focus
	hideSidebar   bool
	hideFolders   bool
	help          bool
	termFocused   bool
	online        bool

	chats       []*chat.Chat
	chatsLoaded bool
	chatLimit   int                         // how many to ask for
	allChats    bool                        // there are no more
	typing      map[int64]map[string]typist // by chat and name
	toldTyping  int64
	toldAt      time.Time
	finder      *finder
	calls       []chat.Call // ringing now
	// reload states: one request at a time, with at most one more to follow.
	reloading, reloadAgain bool
	// Chats which sent something but aren't in the list, such as archived ones.
	missing, ignored map[int64]bool
	// aside are chats which are only open to look at, or for the comments on a
	// post. They aren't in the list until we write there or join.
	aside map[int64]bool

	folders    []folder
	folder     int
	cursor     int64 // highlighted chat in the sidebar
	bars       []scrollbar
	drag       *drag
	helpTop    int
	listTop    int   // first visible chat in the sidebar
	lastCursor int64 // to scroll only when the cursor moved
	search     textinput.Model

	conv     conversation
	open     int // counts opened chats, to drop answers for a previous one
	composer textarea.Model
	replyTo  int
	quote    *chat.Excerpt // set together with replyTo
	held     *heldText
	writing  *place // the mouse is selecting in the text field
	drafts   map[int64]string
	// topicDrafts are those in topics and comments, sync is for the others.
	topicDrafts map[draftSpot]string
	sync        draftSync

	// Files waiting to be sent with the next message, by chat.
	attachments map[int64][]chat.Upload
	path        textinput.Model
	browsing    bool   // a file window is open
	browseDir   string // where the last file was picked
	record      *recording
	play        *playing
	sound       audio.Settings
	profile     *profileView
	viewer      *chat.Message
	members     *membersView
	shared      *sharedView
	packs       *packsView
	hint        *suggestion
	assist      *assist
	known       known
	pickTab     int // the one to open next
	keyShown    *keyView
	menu        *menu
	prompt      *prompt
	zones       []zone
	editing     int    // the message being edited
	beforeEdit  string // the draft to go back to
	// The chat a pasted picture is on its way to, and whether to send it then.
	pasting        int64
	sendAfterPaste bool

	pick       *picker
	sets       []chat.StickerSet
	usedEmojis []emoji.Emoji
	// choices are the reactions allowed in the chats where we asked.
	choices       map[int64][]chat.ReactionChoice
	usedReactions []string

	clips         map[string]*clip
	ticking       bool
	joined        bool // the terminal shows joined emojis as one
	joinedLetters bool // and letters of several characters
	noMotion      bool
	tempDir       string
	privateDir    string
	tempCount     int

	palette  palette
	keyboard keyboard
	// ownDirection is what the terminal needs for text from right to left.
	ownDirection rtl.Mode
	cell         shape
	sharp        bool // the terminal can show real pictures
	pictures     map[string]*picture
	memory       *cache.Memory[image.Image]
	fetching     int
	tick         int
	// mentionAt is the mention we went to last.
	mentionAt struct {
		chat int64
		id   int
	}

	outbox      []outgoing
	nextPending int

	notice      string
	noticeIsErr bool
	noticeID    int
	quitting    bool
}

type (
	chatsMsg struct {
		chats []chat.Chat
		all   bool
		err   error
		// foldersErr is apart, as the chats are fine without them.
		folders    []chat.Folder
		foldersErr error
	}
	historyMsg struct {
		open int
		q    chat.HistoryQuery
		msgs []chat.Message
		err  error
	}
	sentMsg struct {
		msgs []chat.Message
		err  error
	}
	readMsg        struct{ err error }
	eventMsg       struct{ event chat.Event }
	clearNoticeMsg int
)

// New makes the interface for a backend. Run also starts it.
func New(ctx context.Context, b chat.Backend) *Model {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 0
	ta.DynamicHeight = true
	ta.MinHeight, ta.MaxHeight = 1, 8
	ta.SetHeight(1)
	ta.SetVirtualCursor(false)
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("shift+enter", "alt+enter", "ctrl+j"))
	si := textinput.New()
	si.Prompt = "/ "
	si.SetVirtualCursor(false)

	pi := textinput.New()
	pi.SetVirtualCursor(false)

	m := &Model{
		ctx: ctx, backend: b, composer: ta, search: si, path: pi,
		termFocused: true, online: true,
		attachments: map[int64][]chat.Upload{}, typing: map[int64]map[string]typist{}, hideFolders: true, chatLimit: chatPage, pictures: map[string]*picture{}, memory: cache.NewMemory[image.Image](DefaultMemoryMB * 1_000_000), clips: map[string]*clip{},
		cell:    shape{10, 20},
		sound:   audio.Settings{Speed: 1, Volume: 100},
		missing: map[int64]bool{}, ignored: map[int64]bool{}, aside: map[int64]bool{}, drafts: map[int64]string{},
		folders: folders, topicDrafts: map[draftSpot]string{}, sync: newDraftSync(),
		choices:     map[int64][]chat.ReactionChoice{},
		nextPending: firstPendingID,
	}
	m.applyTheme()
	m.fieldNames()
	return m
}

// Run shows the interface until the person quits or ctx ends.
func Run(ctx context.Context, b chat.Backend, opts Options) error {
	m := New(ctx, b)
	m.opts = opts
	m.palette.accent = opts.Settings.Accent
	m.applyTheme()
	m.memory.SetLimit(int64(opts.Settings.MemoryMB) * 1_000_000)
	sweepPrivate(privateRoot)
	defer m.cleanup()
	m.useDirection()
	m.joined, m.joinedLetters = joins()
	_, err := tea.NewProgram(m, tea.WithContext(ctx), tea.WithImageProtocol(opts.Images)).Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// Init returns the first commands, as Bubble Tea asks for.
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.reload(), m.listen(), m.responses(), askColors(), tea.RequestImageSupport, tea.RequestTerminalVersion}
	if m.joined {
		cmds = append(cmds, countJoined)
	}
	return tea.Batch(cmds...)
}

// Requests.

func (m *Model) reload() tea.Cmd {
	if m.reloading {
		m.reloadAgain = true
		return nil
	}
	m.reloading = true
	limit := m.chatLimit
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		chats, err := m.backend.Chats(ctx, false, limit)
		if err != nil {
			return chatsMsg{err: err}
		}
		archived, err := m.backend.Chats(ctx, true, limit)
		if err != nil {
			return chatsMsg{err: err}
		}
		return m.withFolders(ctx, chatsMsg{chats: append(chats, archived...), all: len(chats) < limit && len(archived) < limit})
	}
}

// moreChats loads more once the end of the list is near.
func (m *Model) moreChats() tea.Cmd {
	if m.allChats || m.reloading || !m.chatsLoaded || m.search.Value() != "" || m.folder == unreadFolder {
		return nil
	}
	if f := m.folders[m.folder].from; f != nil && !f.ByKind() {
		return nil // it's complete
	}
	l := m.listed()
	if i := slices.IndexFunc(l, func(c *chat.Chat) bool { return c.ID == m.cursor }); i < len(l)-5 && m.listTop+m.listRows() < len(l)-5 {
		return nil
	}
	m.chatLimit += chatPage
	return tea.Batch(m.say(tr("Loading more chats…"), false), m.reload())
}

func (m *Model) listen() tea.Cmd {
	return func() tea.Msg {
		select {
		case e := <-m.backend.Events():
			return eventMsg{e}
		case <-m.ctx.Done():
			return nil
		}
	}
}

func (m *Model) history(q chat.HistoryQuery) tea.Cmd {
	if m.conv.chat == nil || m.conv.loading {
		return nil
	}
	m.conv.loading = true
	open := m.open
	q.Chat, q.Topic, q.Limit = m.conv.chat.ID, m.conv.topic, pageSize
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		msgs, err := m.backend.History(ctx, q)
		return historyMsg{open, q, msgs, err}
	}
}

// older loads more messages at either end of what we have.
func (m *Model) older() tea.Cmd {
	c := &m.conv
	if c.chat != nil && c.gap && c.offset == c.maxOffset() && len(c.msgs) > 0 {
		return m.history(chat.HistoryQuery{After: c.msgs[len(c.msgs)-1].ID})
	}
	if c.chat == nil || c.offset > 0 || c.exhausted || len(c.msgs) == 0 || c.msgs[0].Pending {
		return nil
	}
	return m.history(chat.HistoryQuery{Before: c.msgs[0].ID})
}

// sendNext sends one message at a time, so they arrive in order.
func (m *Model) sendNext() tea.Cmd {
	if len(m.outbox) == 0 {
		return nil
	}
	o := m.outbox[0]
	to := chat.Target{Chat: o.chatID, Topic: o.topic, ReplyTo: o.replyTo, Quote: o.quote, Silent: o.silent, At: o.at}
	return func() tea.Msg {
		if o.inline != nil {
			ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
			defer cancel()
			msg, err := m.backend.SendInline(ctx, to, *o.inline)
			return sentMsg{[]chat.Message{msg}, err}
		}
		if o.resend != nil {
			ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
			defer cancel()
			msg, err := m.backend.Resend(ctx, to, *o.resend)
			return sentMsg{[]chat.Message{msg}, err}
		}
		if len(o.files) > 0 {
			ctx, cancel := context.WithTimeout(m.ctx, transferTimeout)
			defer cancel()
			msgs, err := m.backend.SendFiles(ctx, to, o.files, o.text, o.ents)
			return sentMsg{msgs, err}
		}
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		msg, err := m.backend.Send(ctx, to, o.text, o.ents)
		return sentMsg{[]chat.Message{msg}, err}
	}
}

// markRead tells the server we saw the open chat, if we really are looking at
// its newest message.
func (m *Model) markRead() tea.Cmd {
	c := m.conv.chat
	topic := m.conv.topic
	unmark := c != nil && topic == 0 && c.Marked && !m.conv.keepMark
	if c == nil || c.Outside || (topic == 0 && c.Unread == 0 && !unmark) || m.conv.landing || !m.termFocused || !m.conv.follow || m.conv.gap || m.covered() || !m.paneVisible() {
		return nil
	}
	last := 0
	for _, msg := range m.conv.msgs {
		if !msg.Pending {
			last = msg.ID
		}
	}
	if last == 0 {
		return nil
	}
	if topic != 0 {
		if last <= m.conv.readTo {
			return nil
		}
		m.conv.readTo = last
	} else {
		c.Unread, c.ReadInbox = 0, max(c.ReadInbox, last)
		if unmark {
			c.Marked = false
		}
	}
	id := c.ID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		if m.opts.Notify != nil {
			m.opts.Notify.Clear(id, last)
		}
		if unmark {
			if err := m.backend.MarkUnread(ctx, id, false); err != nil {
				return readMsg{err}
			}
		}
		return readMsg{m.backend.MarkRead(ctx, id, topic, last)}
	}
}

func (m *Model) say(text string, isErr bool) tea.Cmd {
	m.notice, m.noticeIsErr = chat.CleanLine(text), isErr
	m.noticeID++
	id := m.noticeID
	return tea.Tick(8*time.Second, func(time.Time) tea.Msg { return clearNoticeMsg(id) })
}

func (m *Model) fail(what string, err error) tea.Cmd {
	if m.ctx.Err() != nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		err = errors.New(tr("Telegram didn't answer in time"))
	}
	return m.say(what+": "+tr(err.Error()), true)
}

// Updates.

// Update handles one message. It must never wait: anything slow goes into a
// tea.Cmd, whose result comes back here as another message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.FocusMsg:
		m.termFocused = true
		cmd = askColors() // the theme may have changed
	case tea.BackgroundColorMsg:
		m.palette.bg = msg.Color
		m.applyTheme()
	case tea.ForegroundColorMsg:
		m.palette.fg = msg.Color
		m.applyTheme()
	case tea.CursorColorMsg:
		m.palette.cursor = msg.Color
		m.applyTheme()
	case tea.TerminalVersionMsg:
		m.gotTerminal(msg.Name)
	case tea.ImageSupportMsg:
		m.sharp = msg.Protocol != tea.ImageProtocolHalfBlocks
		if msg.CellWidth > 0 && msg.CellHeight > 0 {
			m.cell = shape{msg.CellWidth, msg.CellHeight}
		}
		m.conv.cell, m.conv.sharp, m.conv.previews = m.cell, m.sharp, m.opts.Settings.Previews
		if m.conv.chat != nil {
			m.conv.layout()
		}
	case pictureMsg:
		cmd = m.gotPicture(msg)
	case profileMsg:
		m.gotProfile(msg)
	case playMsg:
		cmd = m.gotSound(msg)
	case playTickMsg:
		if msg.play == m.play {
			cmd = pollSound(m.play)
		}
	case movieTickMsg:
		msg.movie.ticking = false
	case playStateMsg:
		cmd = m.gotSoundState(msg)
	case recordTickMsg:
		if msg.rec == m.record {
			cmd = recordTick(m.record)
		}
	case recordedMsg:
		cmd = m.gotRecording(msg)
	case savedMsg:
		if msg.err != nil {
			cmd = m.fail(tr("Couldn't save the file"), msg.err)
		} else {
			cmd = m.say(trf("Saved to %s", msg.path), false)
		}
	case browsedMsg:
		cmd = m.gotBrowsed(msg)
	case pastedMsg:
		cmd = m.gotPasted(msg)
	case sendersMsg:
		cmd = m.gotSenders(msg)
	case pinsMsg:
		m.gotPins(msg)
	case doneMsg:
		cmd = m.gotDone(msg)
	case editedMsg:
		cmd = m.gotEdited(msg)
	case searchTickMsg:
		cmd = m.searchNow(msg.view)
	case foundMsg:
		m.gotFound(msg)
	case suggestTickMsg:
		cmd = m.findSuggestions(msg.view)
	case suggestedMsg:
		msg.view.files = merge(msg.view.files, msg.files)
	case callerMsg:
		m.gotCaller(msg)
	case callOverMsg:
		m.endCall(int64(msg))
	case commandsMsg:
		cmd = m.gotCommands(msg)
	case peopleTickMsg:
		cmd = m.findPeople(msg.view)
	case peopleMsg:
		cmd = m.gotPeople(msg)
	case inlineTickMsg:
		cmd = m.askInline(msg.view, "")
	case inlineMsg:
		m.gotInline(msg)
	case packsMsg:
		msg.view.loading, msg.view.sets, msg.view.err = false, msg.sets, msg.err
	case packMsg:
		m.gotPack(msg)
	case sharedMsg:
		m.gotShared(msg)
	case photosMsg:
		m.gotPhotos(msg)
	case finderMsg:
		m.gotFinder(msg)
	case answerMsg:
		cmd = m.gotAnswer(msg)
	case typingTickMsg:
	case countsMsg:
		msg.view.counts = msg.counts
	case membersMsg:
		m.gotMembers(msg)
	case setsMsg:
		cmd = m.gotSets(msg)
	case filesMsg:
		msg.view.loading, msg.view.files, msg.view.err = false, msg.files, msg.err
	case clipMsg:
		m.gotClip(msg)
	case clipTickMsg:
		m.ticking = false
	case uploadTickMsg:
		cmd = m.uploadTick()
	case tea.BlurMsg:
		m.termFocused = false
	case tea.KeyPressMsg:
		if k, ok := m.usual(msg); ok {
			cmd = m.key(k)
		}
	case tea.MouseWheelMsg:
		cmd = m.wheel(msg.Mouse())
	case tea.MouseClickMsg:
		m.drag, m.writing = nil, nil // in case the release got lost
		m.letGo()
		if msg.Button == tea.MouseLeft && (m.ringing() == nil || msg.Y >= callHeight) {
			if c, ok := m.grab(msg.X, msg.Y); ok {
				cmd = c
				break
			}
			m.composer.ClearSelection()
			if m.hold(msg.Mouse()) {
				break
			}
		}
		cmd = m.click(msg.Mouse())
	case tea.MouseMotionMsg:
		if s := m.spectrum(); s != nil && s.drag != noPart {
			m.dragSpectrum(msg.Mouse())
		} else if m.drag != nil {
			cmd = m.dragTo(msg.Y)
		} else {
			cmd = m.stretch(msg.Mouse())
		}
	case tea.MouseReleaseMsg:
		m.drag = nil
		if s := m.spectrum(); s != nil {
			s.drag = noPart
		}
		cmd = m.release()
	case chatsMsg:
		cmd = m.gotChats(msg)
	case historyMsg:
		cmd = m.gotHistory(msg)
	case sentMsg:
		cmd = m.gotSent(msg)
	case responseMsg:
		cmd = tea.Batch(m.respond(notify.Response(msg)), m.responses())
	case readMsg:
		if msg.err != nil {
			cmd = m.fail(tr("Couldn't mark the chat as read"), msg.err)
		}
	case draftTickMsg:
		cmd = m.draftTick(msg)
	case draftSavedMsg:
		cmd = m.draftSaved(msg)
	case eventMsg:
		cmd = tea.Batch(m.event(msg.event), m.listen())
	case clearNoticeMsg:
		if int(msg) == m.noticeID {
			m.notice = ""
		}
	default: // pastes and cursor blinks
		cmd = m.input(msg)
	}
	m.dropPreview()
	hint := tea.Batch(m.suggest(), m.updateAssist())
	m.resize()
	m.noteSeen()
	return m, tea.Batch(cmd, hint, m.watchDraft(), m.markRead(), m.markMentions(), m.project(), m.fetch(), m.animate())
}

func (m *Model) gotChats(msg chatsMsg) tea.Cmd {
	m.reloading = false
	again := m.reloadAgain
	m.reloadAgain = false
	if msg.err != nil {
		return m.fail(tr("Couldn't load the chats"), msg.err)
	}
	m.chatsLoaded, m.allChats = true, msg.all
	var start tea.Cmd
	if msg.foldersErr != nil {
		start = m.fail(tr("Couldn't load your folders"), msg.foldersErr)
	} else {
		m.setFolders(msg.folders)
	}
	m.chats = m.chats[:0]
	listed := false
	for _, c := range msg.chats {
		delete(m.missing, c.ID)
		delete(m.ignored, c.ID)
		delete(m.aside, c.ID) // we are in it
		p := &c
		if m.conv.chat != nil && m.conv.chat.ID == c.ID {
			*m.conv.chat = c // the conversation keeps its pointer
			p = m.conv.chat
			listed = true
		}
		m.chats = append(m.chats, p)
	}
	if m.conv.chat != nil && !listed {
		m.chats = append(m.chats, m.conv.chat)
	}
	for id := range m.missing {
		m.ignored[id] = true
	}
	clear(m.missing)
	m.sortChats()
	m.firstDrafts(msg.chats)
	if m.cursor == 0 && len(m.chats) > 0 {
		m.cursor = m.chats[0].ID
	}
	if r := m.opts.Open; r.Chat != 0 {
		m.opts.Open = notify.Response{}
		start = tea.Batch(start, m.openNotified(r))
	}
	if again {
		return tea.Batch(start, m.reload())
	}
	return start
}

func (m *Model) gotHistory(msg historyMsg) tea.Cmd {
	if msg.open != m.open {
		return nil
	}
	c := &m.conv
	c.loading = false
	if msg.err != nil {
		return m.fail(tr("Couldn't load messages"), msg.err)
	}
	switch q := msg.q; {
	case q.Around != 0:
		c.msgs, c.follow, c.offset = msg.msgs, false, 0
		c.gap = len(msg.msgs) == 0 || msg.msgs[len(msg.msgs)-1].ID < c.chat.LastID
		m.resize()
		c.layout()
		if c.landing {
			if len(c.msgs) == 0 {
				return m.toNewest()
			}
			c.land()
			if len(c.lines) < c.height {
				return m.older()
			}
			return nil
		}
		at := c.goTo
		c.goTo = 0
		if _, ok := c.find(at); !ok {
			if len(c.msgs) == 0 {
				return tea.Batch(m.say(tr("That message is gone"), true), m.toNewest())
			}
			return m.say(tr("That message is gone"), true)
		}
		c.choose(at)
		// In the middle, to see what was around it.
		s := c.spans[at]
		c.scroll(s.from - max(0, (c.height-(s.to-s.from))/2) - c.offset)
		if len(c.lines) < c.height {
			return m.older()
		}
		return nil
	case q.After != 0:
		c.follow = false
		for _, x := range msg.msgs {
			c.put(x)
		}
		if n := len(msg.msgs); n == 0 || msg.msgs[n-1].ID >= c.chat.LastID {
			c.gap = false
		}
		c.layout()
		c.scroll(0)
		return nil
	case q.Before == 0:
		c.gap = false
		c.refresh(msg.msgs)
		if len(c.msgs) == len(msg.msgs) {
			c.exhausted = len(msg.msgs) == 0
		}
	default:
		for _, x := range msg.msgs {
			c.put(x)
		}
		c.exhausted = len(msg.msgs) == 0
	}
	if c.chat.Kind == chat.Bot && c.exhausted && len(c.msgs) == 0 && m.composer.Value() == "" && c.chat.CanSend {
		m.composer.SetValue("/start") // how every bot begins
		m.composer.MoveToEnd()
	}
	m.resize()
	c.layout()
	if c.landing {
		c.land()
	}
	if !c.exhausted && len(c.lines) < c.height {
		return m.older() // fill the screen
	}
	return nil
}

func (m *Model) gotSent(msg sentMsg) tea.Cmd {
	o := m.outbox[0]
	m.outbox = m.outbox[1:]
	current := m.conv.chat != nil && m.conv.chat.ID == o.chatID
	if current {
		m.conv.remove(o.id)
	}
	var cmd tea.Cmd
	if msg.err != nil {
		// Give the text and files back rather than losing them, except for
		// those which did arrive.
		typed := o.typed
		for _, x := range msg.msgs {
			if x.ID != 0 && len(o.files) > 0 {
				m.added(x)
				o.files, typed = o.files[1:], ""
			}
		}
		if len(o.files) > 0 && len(m.attachments[o.chatID]) == 0 {
			m.attachments[o.chatID] = o.files
		}
		if current && m.editing == 0 {
			m.composer.SetValue(joinDraft(typed, m.composer.Value()))
			m.composer.MoveToEnd()
			if m.replyTo == 0 {
				m.replyTo, m.quote = o.replyTo, o.quote
			}
		} else {
			m.keepDraft(o.chatID, o.topic, joinDraft(typed, m.draftOf(o.chatID, o.topic)))
		}
		m.quitting = false
		cmd = m.fail(tr("Message not confirmed, check before resending"), msg.err)
		if o.notified && m.opts.Notify != nil { // nobody may be looking here
			name, notifier := tr("the chat"), m.opts.Notify
			if c := m.chat(o.chatID); c != nil {
				name = c.Name
			}
			cmd = tea.Batch(cmd, func() tea.Msg {
				notifier.Tell("tuigram", trf("Your reply to %s may not have arrived. Its text is in the chat.", name))
				return nil
			})
		}
	} else if !o.at.IsZero() {
		cmd = m.say(trf("It will be sent %s; ctrl+t shows what is waiting", momentName(o.at)), false)
	} else {
		for _, x := range msg.msgs {
			m.added(x)
		}
	}
	if current {
		m.conv.layout()
	}
	if m.quitting && len(m.outbox) == 0 {
		return m.leave()
	}
	return tea.Batch(cmd, m.sendNext())
}

func joinDraft(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "\n" + b
}

// added records a message which is new, or which we may have seen already: our
// own messages arrive both as an answer and as an event.
func (m *Model) added(msg chat.Message) (known bool) {
	c := m.chat(msg.ChatID)
	if c == nil {
		return false
	}
	// Something was said: the chat goes into the list, unless we only look at
	// the comments in it.
	if m.conv.post == nil || m.conv.chat != c {
		delete(m.aside, c.ID)
	}
	if msg.ID > c.LastID {
		c.LastID, c.Last, c.Preview = msg.ID, msg.Date, msg.Preview(c.Kind)
		if !msg.Out {
			c.Unread++
		}
		if msg.Mention {
			c.Mentions++
		}
		m.sortChats()
	}
	if m.conv.chat == c && !m.conv.gap && (m.conv.topic == 0 || m.conv.topic == msg.Topic || m.conv.post != nil && msg.Thread == m.conv.topic) {
		m.conv.put(msg)
		m.conv.layout()
	}
	return true
}

func (m *Model) event(e chat.Event) tea.Cmd {
	c := &m.conv
	switch e := e.(type) {
	case chat.NewMessage:
		id := e.Message.ChatID
		delete(m.typing[id], "")
		delete(m.typing[id], e.Message.Sender)
		if !m.added(e.Message) && !m.ignored[id] {
			m.missing[id] = true
			return m.reload()
		}
		return m.notify(e.Message)
	case chat.Typing:
		return m.gotTyping(e)
	case chat.Call:
		return m.gotCall(e)
	case chat.CallEnded:
		m.endCall(e.ID)
	case chat.MuteChanged:
		if ch := m.chat(e.ChatID); ch != nil {
			ch.Muted = e.Muted
		}
	case chat.ReactionsChanged:
		m.gotReactions(e)
	case chat.MarkChanged:
		if ch := m.chat(e.ChatID); ch != nil {
			ch.Marked = e.Marked
			if c.chat == ch {
				c.keepMark = e.Marked
			}
		}
	case chat.PinsChanged:
		return m.gotPinsChanged(e)
	case chat.MentionsRead:
		return m.gotMentionsRead(e)
	case chat.DraftChanged:
		m.gotDraft(e.ChatID, e.Text)
	case chat.Notice:
		return m.say(e.Text, true)
	case chat.ChatsChanged:
		return m.reload()
	case chat.PollChanged:
		for i := range c.msgs {
			if p := c.msgs[i].Poll; p != nil && p.ID == e.Poll.ID {
				now := p.Update(e.Poll, e.Partial)
				c.msgs[i].Poll = &now
				c.layout()
			}
		}
	case chat.EditedMessage:
		ch := m.chat(e.Message.ChatID)
		if ch == nil {
			return nil
		}
		if e.Message.ID == ch.LastID {
			ch.Preview = e.Message.Preview(ch.Kind)
		}
		if c.chat == ch {
			if i, ok := c.find(e.Message.ID); ok {
				if e.Message.PartialReactions {
					e.Message.Reactions = chat.KeepMine(e.Message.Reactions, c.msgs[i].Reactions)
				}
				c.put(e.Message)
				c.layout()
			}
		}
	case chat.Deleted:
		affects := func(id int64) bool {
			return id == e.ChatID || (e.ChatID == 0 && !chat.OwnIDSpace(id))
		}
		if c.chat != nil && affects(c.chat.ID) {
			for _, id := range e.IDs {
				if i, ok := c.find(id); ok && c.msgs[i].Mention {
					m.sawMention(&c.msgs[i])
				}
				c.remove(id)
				if id == m.replyTo {
					m.replyTo = 0
				}
				if id == m.editing {
					m.stopEdit()
				}
			}
			c.layout()
		}
		for _, ch := range m.chats {
			if affects(ch.ID) && slices.Contains(e.IDs, ch.LastID) {
				return m.reload() // for the new preview
			}
		}
	case chat.ReadInbox:
		if ch := m.chat(e.ChatID); ch != nil {
			ch.Unread, ch.ReadInbox = e.Unread, max(ch.ReadInbox, e.MaxID)
		}
		if e.Unread == 0 {
			return m.unnotify(e.ChatID, 0)
		}
	case chat.ReadOutbox:
		if ch := m.chat(e.ChatID); ch != nil {
			ch.ReadOutbox = max(ch.ReadOutbox, e.MaxID)
			if c.chat == ch {
				c.layout()
			}
		}
	case chat.Connection:
		back := e.Online && !m.online
		m.online = e.Online
		if back { // catch up on what we may have missed
			if c.gap {
				return m.reload()
			}
			return tea.Batch(m.reload(), m.history(chat.HistoryQuery{}))
		}
	}
	return nil
}

func (m *Model) chat(id int64) *chat.Chat {
	for _, c := range m.chats {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// sortChats keeps pinned chats in the order the server gave.
func (m *Model) sortChats() {
	slices.SortStableFunc(m.chats, func(a, b *chat.Chat) int {
		switch {
		case a.Pinned && b.Pinned:
			return 0
		case a.Pinned:
			return -1
		case b.Pinned:
			return 1
		}
		return b.Last.Compare(a.Last)
	})
}

// listed returns the chats the sidebar shows.
func (m *Model) listed() []*chat.Chat {
	query := strings.ToLower(strings.TrimSpace(m.search.Value()))
	var out []*chat.Chat
	for _, c := range m.chats {
		if m.aside[c.ID] || c.Outside { // only looked at, not joined
			continue
		}
		if query != "" {
			if strings.Contains(strings.ToLower(c.Name), query) || strings.Contains(strings.ToLower(at(c.Username)), query) {
				out = append(out, c)
			}
			continue // a search looks in all folders
		}
		if m.shows(c) {
			out = append(out, c)
		}
	}
	if query == "" {
		m.inFolderOrder(out)
	}
	return out
}

// Actions.

func (m *Model) openChat(id int64) tea.Cmd {
	c := m.chat(id)
	if c == nil {
		return nil
	}
	m.uncover()
	m.cursor = id
	if c == m.conv.chat {
		m.conv.keepMark = false
		return m.compose()
	}
	cmd := m.show(c, nil, 0)
	if c.Secret != nil && c.Secret.State == chat.SecretAsked {
		return tea.Batch(cmd, m.secretMenu(c))
	}
	if c.Forum {
		return tea.Batch(cmd, m.openTopics())
	}
	return cmd
}

func (o outgoing) message() chat.Message {
	m := chat.Message{ID: o.id, ChatID: o.chatID, Sender: tr("You"), SenderID: -1, Text: o.text, Entities: o.ents, Topic: o.topic,
		ReplyTo: o.replyTo, Date: time.Now(), Out: true, Pending: true}
	if o.quote != nil {
		m.Quoted = chat.CleanLine(o.quote.Text)
	}
	if len(o.files) > 0 {
		m.Media = trf("sending %s", uploadNames(o.files))
		if o.percent != nil && o.percent.Load() > 0 {
			m.Media += fmt.Sprintf(" %d%%", o.percent.Load())
		}
	}
	if o.resend != nil || o.inline != nil {
		m.Media = tr("sending")
	}
	return m
}

func uploadNames(files []chat.Upload) string {
	if len(files) == 1 {
		return uploadName(files[0])
	}
	return plural(len(files), "file")
}

func uploadName(up chat.Upload) string {
	if up.Voice {
		return trf("voice message %s", clock(up.Duration))
	}
	return chat.CleanLine(filepath.Base(up.Path))
}

func (m *Model) setFocus(f focus) tea.Cmd {
	m.focus = f
	if f != onPicker {
		m.pick = nil
	}
	m.composer.Blur()
	m.search.Blur()
	m.path.Blur()
	switch f {
	case onPath:
		m.path.Reset()
		return m.path.Focus()
	case onComposer:
		return m.composer.Focus()
	case onSearch:
		return m.search.Focus()
	case onSidebar:
		m.hideSidebar = false
	}
	return nil
}

// compose moves to the composer, or to the messages of a read-only chat.
func (m *Model) compose() tea.Cmd {
	switch {
	case m.conv.chat == nil:
		return nil
	case !m.conv.chat.CanSend:
		return m.setFocus(onMessages)
	}
	m.conv.selected = 0
	m.conv.layout()
	return m.setFocus(onComposer)
}

func (m *Model) send() tea.Cmd {
	if m.conv.chat != nil && m.editing != 0 {
		return m.finishEdit(strings.TrimSpace(m.composer.Value()))
	}
	return m.sendWith(false, time.Time{})
}

// sendWith sends what was written quietly, or at another time.
func (m *Model) sendWith(silent bool, at time.Time) tea.Cmd {
	typed := strings.TrimSpace(m.composer.Value())
	if m.conv.chat == nil || !m.conv.chat.CanSend {
		return nil
	}
	text, ents := chat.ParseMarkdown(chat.Clean(typed))
	if strings.TrimSpace(text) == "" {
		text, ents = typed, nil
	}
	if m.pasting == m.conv.chat.ID {
		m.sendAfterPaste = true
		return nil
	}
	o := outgoing{chatID: m.conv.chat.ID, topic: m.conv.topic, text: text, ents: ents, typed: typed, replyTo: m.replyTo, quote: m.quoted(), silent: silent, at: at}
	limit := maxMessage
	if files, ok := m.attached(); ok {
		o.files, limit = files, maxCaption
	}
	if text == "" && len(o.files) == 0 {
		return nil
	}
	if n := len(utf16.Encode([]rune(text))); n > limit {
		return m.say(trf("Too long: %d of %d characters", n, limit), true)
	}
	delete(m.attachments, o.chatID)
	m.composer.Reset()
	m.replyTo = 0
	return m.enqueue(o)
}

func (m *Model) enqueue(o outgoing) tea.Cmd {
	o.id = m.nextPending
	m.nextPending++
	if o.typed == "" {
		o.typed = o.text
	}
	if n := len(o.files); n > 0 {
		percent := new(atomic.Int32)
		o.percent = percent
		o.files = slices.Clone(o.files)
		for i := range o.files {
			o.files[i].Progress = func(done, total int64) {
				if total > 0 {
					percent.Store(int32((100*int64(i) + 100*done/total) / int64(n)))
				}
			}
		}
	}
	m.outbox = append(m.outbox, o)
	var back tea.Cmd
	if m.conv.chat != nil && m.conv.chat.ID == o.chatID && m.conv.topic == o.topic && o.at.IsZero() {
		if m.conv.gap {
			back = m.toNewest()
		}
		m.conv.landing = false
		m.conv.put(o.message())
		m.resize()
		m.conv.layout()
		m.conv.bottom()
	}
	tick := back
	if len(o.files) > 0 {
		tick = tea.Batch(back, m.uploadTick())
	}
	if len(m.outbox) > 1 {
		return tick // gotSent continues with it
	}
	return tea.Batch(tick, m.sendNext())
}

type uploadTickMsg struct{}

// uploadTick updates the progress of uploads until they are done.
func (m *Model) uploadTick() tea.Cmd {
	uploading := false
	for _, o := range m.outbox {
		if len(o.files) == 0 {
			continue
		}
		uploading = true
		if m.conv.chat != nil && m.conv.chat.ID == o.chatID && m.conv.topic == o.topic && !m.conv.gap && o.at.IsZero() {
			m.conv.put(o.message())
			m.conv.layout()
		}
	}
	if !uploading {
		return nil
	}
	return tea.Tick(500*time.Millisecond, func(time.Time) tea.Msg { return uploadTickMsg{} })
}

func (m *Model) quit() tea.Cmd {
	if len(m.outbox) > 0 && !m.quitting {
		m.quitting = true
		return m.say(tr("Finishing sending, then quitting. Quit again to leave now."), false)
	}
	return m.leave()
}

// Keys.

func (m *Model) key(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "ctrl+c", "ctrl+q":
		return m.quit()
	case "alt+d":
		if m.ringing() != nil {
			return m.decline()
		}
	case "ctrl+b": // also while writing
		return m.toggleSidebar()
	}
	if m.record != nil {
		return m.keyRecording(k)
	}
	if cmd, ok := m.keyPlayer(k); ok {
		return cmd
	}
	if k.String() == "ctrl+k" {
		m.search.Reset()
		m.uncover()
		m.hideSidebar = false
		return m.setFocus(onSearch)
	}
	if m.help {
		switch k.String() {
		case "j", "down":
			m.helpTop++ // the view keeps it in bounds
		case "k", "up":
			m.helpTop--
		case "pgdown", "ctrl+d", "space":
			m.helpTop += m.bodyHeight() / 2
		case "pgup", "ctrl+u":
			m.helpTop -= m.bodyHeight() / 2
		default:
			m.help = false
		}
		return nil
	}
	switch {
	case m.prompt != nil:
		return m.keyPrompt(k)
	case m.menu != nil:
		return m.keyMenu(k)
	case m.playerOn && m.play != nil:
		return m.keyPlayerPane(k)
	case m.viewer != nil:
		return m.keyViewer(k)
	case m.keyShown != nil:
		m.keyShown = nil
		return nil
	case m.packs != nil:
		return m.keyPacks(k)
	case m.shared != nil:
		return m.keyShared(k)
	case m.profile != nil:
		return m.keyProfile(k)
	case m.members != nil:
		return m.keyMembers(k)
	case m.finder != nil:
		return m.keyFinder(k)
	}
	switch m.focus {
	case onPicker:
		return m.keyPicker(k)
	case onSearch:
		return m.keySearch(k)
	case onComposer:
		return m.keyComposer(k)
	case onPath:
		return m.keyPath(k)
	}

	switch k.String() {
	case "q":
		return m.quit()
	case "?":
		return m.openHelp()
	case "/":
		if m.focus == onMessages {
			break
		}
		m.hideSidebar = false
		return m.setFocus(onSearch)
	case ",":
		return m.settingsMenu()
	case "P":
		return m.openProfile(m.backend.Self())
	case "b":
		return m.toggleSidebar()
	case "f":
		if m.focus == onMessages {
			return m.forward()
		}
		m.toggleFolders()
		return nil
	case "n":
		return m.newMenu()
	case "@":
		if m.focus == onMessages && m.conv.chat != nil {
			return m.nextMention(m.conv.chat.ID)
		}
		return m.nextMention(m.cursor)
	case "M", "A", "R":
		c := m.chat(m.cursor)
		if m.focus == onMessages {
			c = m.conv.chat
		}
		if c == nil || c.Outside {
			return nil
		}
		switch k.String() {
		case "A":
			return m.toggleArchive(c)
		case "R":
			return m.toggleRead(c)
		}
		return m.muteMenu(c)
	case "a":
		m.noMotion = !m.noMotion
		if m.noMotion {
			return m.say(tr("GIFs stand still now"), false)
		}
		return m.say(tr("GIFs play now"), false)
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		return m.chooseFolder(int(k.String()[0] - '1'))
	case "F":
		return m.folderMenu()
	case "i":
		return m.compose()
	case "ctrl+r":
		for key, p := range m.pictures {
			if p.failed {
				delete(m.pictures, key)
			}
		}
		if m.conv.gap {
			return tea.Batch(m.reload(), m.toNewest())
		}
		return tea.Batch(m.reload(), m.history(chat.HistoryQuery{}))
	case "space":
		if m.play != nil {
			return m.toggleSound()
		}
		if msg := m.selected(); m.focus == onMessages && msg != nil && msg.File.Playable() {
			return m.playSound(*msg)
		}
		return nil
	case "x":
		m.stopSound()
		return nil
	case "[":
		return m.seekSound(-seekStep)
	case "]":
		return m.seekSound(seekStep)
	}
	if m.focus == onSidebar {
		return m.keySidebar(k)
	}
	return m.keyMessages(k)
}

func (m *Model) toggleSidebar() tea.Cmd {
	if m.width < narrow { // there's only room for one
		if m.sidebarFocused() {
			return m.compose()
		}
		return m.setFocus(onSidebar)
	}
	m.hideSidebar = !m.hideSidebar
	if m.hideSidebar && m.conv.chat == nil {
		m.hideSidebar = false
	}
	if m.hideSidebar && m.sidebarFocused() {
		return m.setFocus(onMessages)
	}
	return nil
}

func (m *Model) toggleFolders() { m.hideFolders = !m.hideFolders }

func (m *Model) moveCursor(by int) {
	l := m.listed()
	if len(l) == 0 {
		return
	}
	i := slices.IndexFunc(l, func(c *chat.Chat) bool { return c.ID == m.cursor })
	if i < 0 {
		i, by = 0, 0
	}
	m.cursor = l[min(max(0, i+by), len(l)-1)].ID
}

func (m *Model) keySidebar(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "j", "down":
		m.moveCursor(1)
		return m.moreChats()
	case "k", "up":
		m.moveCursor(-1)
	case "pgdown", "ctrl+d":
		m.moveCursor(8)
		return m.moreChats()
	case "pgup", "ctrl+u":
		m.moveCursor(-8)
	case "g", "home":
		m.moveCursor(-len(m.chats))
	case "G", "end":
		m.moveCursor(len(m.chats))
		return m.moreChats()
	case "enter":
		return m.openChat(m.cursor)
	case "p":
		return m.openProfile(m.cursor)
	case "u":
		return m.openMembers(m.cursor)
	case "T":
		if c := m.chat(m.cursor); c != nil && !c.Outside {
			return m.togglePinned(c)
		}
	case "ctrl+f":
		return m.askSearch(0)
	case "l", "right", "tab":
		if m.conv.chat != nil {
			return m.setFocus(onMessages)
		}
	case "esc":
		m.search.Reset()
	}
	return nil
}

func (m *Model) keySearch(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		m.search.Reset()
		return m.setFocus(onSidebar)
	case "down", "ctrl+n":
		m.moveCursor(1)
		return nil
	case "up", "ctrl+p":
		m.moveCursor(-1)
		return nil
	case "tab":
		return m.lookFurther()
	case "enter":
		if len(m.listed()) == 0 { // maybe someone we have no chat with yet
			return m.lookFurther()
		}
		m.moveCursor(0)
		m.search.Reset()
		return m.openChat(m.cursor)
	}
	before := m.search.Value()
	cmd := m.input(k)
	if m.search.Value() != before {
		if l := m.listed(); len(l) > 0 {
			m.cursor = l[0].ID
		}
	}
	return cmd
}

func (m *Model) keyMessages(k tea.KeyPressMsg) tea.Cmd {
	c := &m.conv
	switch k.String() {
	case "j", "down":
		c.move(1)
		m.replay(m.selected())
	case "k", "up":
		c.move(-1)
		m.replay(m.selected())
	case "m":
		return m.messageMenu()
	case "u":
		if c.chat != nil {
			return m.openMembers(c.chat.ID)
		}
	case "v":
		return m.mark()
	case "t":
		return m.openTopics()
	case "T":
		return m.showPins()
	case "+":
		return m.reactMenu()
	case "S":
		return m.showReaders(m.selected())
	case "/", "ctrl+f":
		if c.chat != nil {
			return m.askSearch(c.chat.ID)
		}
	case "c":
		if msg := m.selected(); msg != nil && msg.CanComment && c.post == nil {
			return m.openComments(*msg)
		}
	case "e":
		if msg := m.selected(); msg != nil && canEdit(msg) {
			return m.startEdit(*msg)
		}
		return m.say(tr("Pick one of your own messages to edit"), false)
	case "d":
		if msg := m.selected(); msg != nil && len(c.marked) == 0 && m.canDelete(msg) {
			return m.askDelete(*msg)
		}
		if list := m.picked(); len(c.marked) > 0 && !slices.ContainsFunc(list, func(msg chat.Message) bool { return !m.canDelete(&msg) }) {
			return m.askDelete(list...)
		}
		return m.say(tr("Pick a message you can delete"), false)
	case "ctrl+d", "pgdown":
		c.scroll(max(1, c.height/2))
	case "ctrl+u", "pgup":
		c.scroll(-max(1, c.height/2))
	case "g", "home":
		if len(c.msgs) > 0 {
			c.choose(c.msgs[0].ID)
		}
	case "G", "end":
		c.selected = 0
		c.layout()
		return m.toNewest()
	case "r":
		i, ok := c.find(c.selected)
		if !ok {
			return m.say(tr("Pick a message with j and k first"), false)
		}
		if c.msgs[i].Pending || c.msgs[i].Service || !c.chat.CanSend {
			return m.say(tr("Can't reply to this"), false)
		}
		m.replyTo, m.quote = c.selected, nil
		return m.compose()
	case "y":
		if i, ok := c.find(c.selected); ok && c.msgs[i].Text != "" {
			return tea.Batch(tea.SetClipboard(c.msgs[i].Text), m.say(tr("Copied"), false))
		}
	case "p":
		if c.chat == nil {
			return nil
		}
		// That of the chat, with what was shared in it. The sender's is in
		// the menu of the message.
		return m.openProfile(c.chat.ID)
	case "s":
		if msg := m.selected(); msg != nil {
			return m.save(*msg)
		}
		return m.say(tr("Pick a message with j and k first"), false)
	case "enter", "o":
		if msg := m.selected(); msg != nil && msg.File != nil {
			return m.openFile(*msg)
		} else if msg != nil {
			if cmd, ok := m.openExtra(*msg); ok {
				return cmd
			}
		}
		if k.String() == "enter" {
			if s := c.chat; s != nil && s.Secret != nil && s.Secret.State == chat.SecretAsked {
				return m.secretMenu(s)
			}
			return m.compose()
		}
	case "h", "left", "esc":
		if len(c.marked) > 0 {
			m.unmark()
			return nil
		}
		if c.back != nil {
			return m.jump(*c.back)
		}
		c.selected = 0
		c.layout()
		return m.setFocus(onSidebar)
	case "tab":
		if cmd := m.compose(); m.focus == onComposer {
			return cmd
		}
		return m.setFocus(onSidebar)
	}
	return m.older()
}

func (m *Model) keyComposer(k tea.KeyPressMsg) tea.Cmd {
	if cmd, ok := m.keySuggest(k); ok {
		return cmd
	}
	switch k.String() {
	case "enter":
		return m.send()
	case "esc":
		if m.composer.HasSelection() {
			m.composer.ClearSelection()
			return nil
		}
		if m.editing != 0 {
			m.stopEdit()
			return nil
		}
		if _, ok := m.attached(); ok {
			delete(m.attachments, m.conv.chat.ID)
			return nil
		}
		if m.replyTo != 0 {
			m.replyTo = 0
			return nil
		}
		return m.setFocus(onMessages)
	case "tab":
		if m.play != nil && m.playerRows() > 0 {
			return m.focusPlayer() // then on to the sidebar
		}
		return m.setFocus(onSidebar)
	case "ctrl+o":
		return m.setFocus(onPath)
	case "ctrl+e":
		return m.openPicker(emojiTab)
	case "ctrl+s":
		return m.openPicker(stickerTab)
	case "ctrl+t":
		return m.sendMenu()
	case "ctrl+f":
		return m.askSearch(m.conv.chat.ID)
	case "ctrl+v":
		return m.pasteImage()
	case "ctrl+r":
		return m.startRecording()
	case "pgup":
		m.conv.scroll(-max(1, m.conv.height/2))
		return m.older()
	case "pgdown":
		m.conv.scroll(max(1, m.conv.height/2))
		return m.older()
	}
	before, selected := m.composer.Value(), m.composer.SelectedText()
	cmd := tea.Batch(m.input(k), m.copySelected(selected))
	if m.composer.Value() != before {
		return tea.Batch(cmd, m.tellTyping())
	}
	return cmd
}

// input passes a message to the focused text field.
func (m *Model) input(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	if m.prompt != nil {
		m.prompt.input, cmd = m.prompt.input.Update(msg)
		return cmd
	}
	if m.covered() {
		return nil
	}
	switch m.focus {
	case onSearch:
		m.search, cmd = m.search.Update(msg)
	case onComposer:
		m.composer, cmd = m.composer.Update(msg)
	case onPath:
		m.path, cmd = m.path.Update(msg)
	}
	return cmd
}

// Mouse.

func (m *Model) wheel(e tea.Mouse) tea.Cmd {
	by := 0
	switch e.Button {
	case tea.MouseWheelUp:
		by = -1
	case tea.MouseWheelDown:
		by = 1
	}
	if m.playerRows() > 0 && e.Y == m.bodyHeight() {
		return m.changeVolume(-by * volumeStep)
	}
	if e.X >= m.sidebarWidth() {
		switch {
		case m.menu != nil:
			m.menu.move(by)
			return nil
		case m.prompt != nil || m.viewer != nil || m.keyShown != nil:
			return nil
		case m.packs != nil:
			if p := m.packs.open; p != nil {
				p.cursor = min(max(0, p.cursor+by*m.packGrid().cols), max(0, len(p.files)-1))
			} else {
				m.packs.cursor = min(max(0, m.packs.cursor+by), max(0, len(m.packs.sets)-1))
			}
			return nil
		case m.shared != nil:
			_, _, cols, _ := m.sharedGrid()
			if cols == 1 {
				by *= 3
			}
			return m.moveShared(by * cols)
		case m.profile != nil:
			m.profile.cursor = min(max(0, m.profile.cursor+by), max(0, len(m.profileItems())-1))
			return nil
		case m.members != nil:
			return m.moveMember(3 * by)
		case m.finder != nil:
			return m.moveFinder(by)
		case m.help:
			m.helpTop += 3 * by
			return nil
		case m.covered():
			return nil
		case m.assistHeight() > 0 && e.Y >= m.conv.height+2 && e.Y < m.conv.height+2+m.assistHeight():
			return m.moveAssist(by * m.assistCols())
		case m.pick != nil && e.Y >= m.conv.height+2 && e.Y < m.conv.height+2+m.pickerHeight():
			_, _, cols, _ := m.grid()
			m.movePick(by * cols)
			return nil
		}
	}
	if e.X < m.sidebarWidth() {
		m.listTop = max(0, m.listTop+by)
		m.listTop = min(m.listTop, max(0, len(m.listed())-m.listRows()))
		if by > 0 {
			return m.moreChats()
		}
		return nil
	}
	if m.overText(e.Y) {
		m.scrollText(3 * by)
		return nil
	}
	m.conv.scroll(3 * by)
	return m.older()
}

func (m *Model) click(e tea.Mouse) tea.Cmd {
	right := e.Button == tea.MouseRight
	if e.Button != tea.MouseLeft && !right {
		return nil
	}
	if m.playerOn && e.Y != m.height-1 && (e.Y != m.bodyHeight() || m.playerRows() == 0) {
		m.leavePlayer() // a click elsewhere takes the keys back, but not on its hints
	}
	if z, ok := m.zoneAt(e.X, e.Y); ok {
		if !right {
			return z.act()
		}
		if z.right != nil {
			return z.right()
		}
	}
	if m.record != nil {
		return nil
	}
	if e.X >= m.sidebarWidth() && m.covered() {
		switch { // a click beside the content closes it, one layer at a time
		case m.prompt != nil:
		case m.spectrum() != nil: // beside the square is no reason to close it
			if !right {
				m.clickSpectrum(e)
			}
		case m.menu != nil:
			m.menu = m.menu.back
		case isMovie(m.viewer) && !right:
			return m.toggleMovie()
		case m.inAlbum() && len(m.profile.photos) > 1:
			if right {
				return m.photoMenu()
			}
			if e.X < m.sidebarWidth()+(m.width-m.sidebarWidth())/2 {
				m.flip(-1)
			} else {
				m.flip(1)
			}
		case m.viewer != nil:
			m.viewer = nil
		case m.keyShown != nil, m.packs != nil, m.shared != nil, m.profile != nil, m.members != nil, m.finder != nil: // too easy to hit by accident
		default:
			m.help = false
		}
		return nil
	}
	if e.X < m.sidebarWidth() {
		l := m.listed()
		top := m.listTopRow()
		row := (e.Y - top) / chatRowHeight
		if i := m.listTop + row; right && e.Y >= top && row < m.listRows() && i < len(l) {
			m.uncover()
			m.cursor = l[i].ID
			return m.openProfile(l[i].ID)
		}
		if i := m.listTop + row; e.Y >= top && row < m.listRows() && i < len(l) {
			return m.openChat(l[i].ID)
		}
		return nil
	}
	if m.conv.chat == nil {
		return nil
	}
	if e.Y > m.conv.height+1 {
		if e.Y < m.conv.height+2+m.pickerHeight()+m.suggestHeight() {
			return nil
		}
		path := m.focus == onPath
		cmd := m.compose()
		if !right && !path && m.focus == onComposer {
			m.holdWriting(e)
		}
		return cmd
	}
	if id, ok := m.conv.at(m.textPlace(e)); ok {
		again := m.conv.selected == id
		m.conv.choose(id)
		cmd := m.setFocus(onMessages)
		if right {
			return tea.Batch(cmd, m.messageMenu())
		}
		m.replay(m.selected())
		if msg := m.selected(); msg != nil && msg.File != nil && (again || msg.File.Playable() || isRound(msg.File)) {
			return m.openFile(*msg)
		} else if msg != nil && again && len(linksIn(*msg)) > 0 {
			return m.linkMenu(linksIn(*msg))
		}
		return cmd
	}
	return nil
}
