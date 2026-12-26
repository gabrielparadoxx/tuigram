package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"tuigram/internal/chat"
)

// Secret chats have a menu instead of a profile. Everything which would send
// something out in the open, or write it down, is off in them.

// keyringTimeout leaves time to type the password of the keyring.
const keyringTimeout = 3 * time.Minute

// secretHere reports whether the open chat is a secret one.
func (m *Model) secretHere() bool { return m.conv.chat != nil && chat.IsSecret(m.conv.chat.ID) }

// doSlowly is do for what may need the keyring.
func (m *Model) doSlowly(problem, ok string, f func(context.Context) error, after func() tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, keyringTimeout)
		defer cancel()
		return doneMsg{problem, ok, f(ctx), after}
	}
}

// askSecret explains secret chats before starting one.
func (m *Model) askSecret(id int64, name string) tea.Cmd {
	return m.showMenu(trf("start a secret chat with %s?", name),
		tr("Only this computer and one device of theirs can read it, not even Telegram. They have to accept it first, and it won't show up on your phone."),
		menuItem{label: tr("start a secret chat"), run: func() tea.Cmd {
			var c chat.Chat
			return tea.Batch(m.say(tr("Starting a secret chat…"), false), m.doSlowly(tr("Couldn't start a secret chat"), "", func(ctx context.Context) (err error) {
				c, err = m.backend.StartSecret(ctx, id)
				return err
			}, func() tea.Cmd {
				m.meet(c)
				return m.openChat(c.ID)
			}))
		}},
		menuItem{label: tr("cancel")})
}

// secretContacts picks someone for a secret chat.
func (m *Model) secretContacts() tea.Cmd {
	var list []chat.Chat
	return m.do(tr("Couldn't load your contacts"), "", func(ctx context.Context) (err error) {
		list, err = m.backend.Contacts(ctx)
		return err
	}, func() tea.Cmd {
		var items []menuItem
		for _, c := range list {
			if c.Kind == chat.User && !c.Self {
				items = append(items, menuItem{label: withUsername(c), run: func() tea.Cmd { return m.askSecret(c.ID, c.Name) }, who: &c})
			}
		}
		if len(items) == 0 {
			return m.say(tr("You have no contacts yet"), false)
		}
		return m.showSearch(tr("secret chat with"), "", items...)
	})
}

// secretStatus is what the header says about a secret chat.
func secretStatus(s *chat.Secret) string {
	switch s.State {
	case chat.SecretWaiting:
		return tr("waiting for an answer")
	case chat.SecretAsked:
		return tr("wants to talk")
	case chat.SecretEnded:
		return tr("ended")
	}
	if s.Timer > 0 {
		return trf("timer %s", chat.Span(s.Timer))
	}
	return tr("secret chat")
}

// secretWhy says why nothing can be written.
func secretWhy(s *chat.Secret) string {
	switch s.State {
	case chat.SecretWaiting:
		return tr("they have to accept the secret chat first")
	case chat.SecretAsked:
		return tr("click here to accept or decline")
	}
	return tr("this secret chat has ended")
}

func (m *Model) secretMenu(c *chat.Chat) tea.Cmd {
	s := *c.Secret
	id, name := c.ID, c.Name
	var items []menuItem
	add := func(label string, danger bool, run func() tea.Cmd) {
		items = append(items, menuItem{label: label, danger: danger, run: run})
	}
	person := func() {
		add(trf("profile of %s", name), false, func() tea.Cmd { return m.openProfile(s.User) })
	}
	gone := func() tea.Cmd { return m.forget(id) }
	switch s.State {
	case chat.SecretAsked:
		add(tr("accept"), false, func() tea.Cmd {
			return tea.Batch(m.say(tr("Making the keys…"), false), m.doSlowly(tr("Couldn't accept the secret chat"), "",
				func(ctx context.Context) error { return m.backend.AcceptSecret(ctx, id) }, m.reload))
		})
		add(tr("decline"), true, func() tea.Cmd {
			return m.do(tr("Couldn't end the secret chat"), tr("Declined"), func(ctx context.Context) error { return m.backend.EndSecret(ctx, id) }, gone)
		})
		person()
		add(tr("cancel"), false, func() tea.Cmd { return nil })
		return m.showMenu(trf("%s wants to start a secret chat", name), tr("Only this computer and one device of theirs can read it."), items...)
	case chat.SecretWaiting:
		add(tr("cancel the invitation"), true, func() tea.Cmd {
			return m.do(tr("Couldn't end the secret chat"), "", func(ctx context.Context) error { return m.backend.DeleteChat(ctx, id, true) }, gone)
		})
		person()
		add(tr("cancel"), false, func() tea.Cmd { return nil })
		return m.showMenu(trf("secret chat with %s", name), tr("They have to accept the secret chat first"), items...)
	case chat.SecretReady:
		add(tr("compare the key…"), false, func() tea.Cmd { return m.showKey(c) })
		timer := tr("messages delete themselves…")
		if s.Timer > 0 {
			timer = trf("messages delete themselves after %s…", chat.Span(s.Timer))
		}
		add(timer, false, func() tea.Cmd { return m.timerMenu(c) })
	}
	add(tr("search in this chat…"), false, func() tea.Cmd { return m.askSearch(id) })
	mute := tr("mute…")
	if c.Muted {
		mute = tr("unmute")
	}
	add(mute, false, func() tea.Cmd { return m.muteMenu(c) })
	person()
	items = append(items, m.removals(c)...)
	return m.showMenu(trf("secret chat with %s", name), tr("Only this computer and one device of theirs can read it."), items...)
}

func (m *Model) timerMenu(c *chat.Chat) tea.Cmd {
	set := func(seconds int) func() tea.Cmd {
		return func() tea.Cmd {
			return m.do(tr("Couldn't change the timer"), "", func(ctx context.Context) error { return m.backend.SetSecretTimer(ctx, c.ID, seconds) }, m.reload)
		}
	}
	items := []menuItem{{label: tr("never"), run: set(0)}}
	const minute, hour, day = 60, 60 * 60, 24 * 60 * 60
	for _, n := range []int{5, 10, 30, minute, 5 * minute, hour, day, 7 * day} {
		items = append(items, menuItem{label: trf("after %s", chat.Span(n)), run: set(n)})
	}
	return m.showMenu(tr("messages delete themselves"), tr("The time starts when a message is read. It's for new messages, on both sides."), items...)
}

// The key.

// keyView shows the picture of a key, which is the same on both sides unless
// someone is in between.
type keyView struct {
	name string
	key  []byte
}

// keyColors are the same in all apps.
var keyColors = [4]string{"#ffffff", "#d5e6f3", "#2d5775", "#2f99c9"}

const keySide = 12

func (m *Model) showKey(c *chat.Chat) tea.Cmd {
	var key []byte
	return m.do(tr("Couldn't show the key"), "", func(ctx context.Context) (err error) {
		key, err = m.backend.SecretKey(ctx, c.ID)
		return err
	}, func() tea.Cmd {
		m.uncover()
		m.keyShown = &keyView{c.Name, key}
		return nil
	})
}

// pixel is the color of one part of the picture: 2 bits each, the lowest
// first.
func (v *keyView) pixel(x, y int) string {
	bit := 2 * (y*keySide + x)
	if bit/8 >= len(v.key) {
		return keyColors[0]
	}
	return keyColors[v.key[bit/8]>>(bit%8)&3]
}

// numbers are for those who can't compare colors: the first 32 bytes.
func (v *keyView) numbers() []string {
	var out []string
	for from := 0; from+8 <= min(32, len(v.key)); from += 8 {
		out = append(out, strings.ToUpper(fmt.Sprintf("% x", v.key[from:from+8])))
	}
	return out
}

func (m *Model) keyPane(width, height int) []string {
	v := m.keyShown
	var rows []string
	numbers := v.numbers()
	if height-2 >= keySide+len(numbers)+5 {
		for y := range keySide {
			line := ""
			for x := range keySide {
				line += lipgloss.NewStyle().Background(lipgloss.Color(v.pixel(x, y))).Render("  ")
			}
			rows = append(rows, line)
		}
	} else {
		for y := 0; y < keySide; y += 2 {
			line := ""
			for x := range keySide {
				line += lipgloss.NewStyle().Foreground(lipgloss.Color(v.pixel(x, y))).Background(lipgloss.Color(v.pixel(x, y+1))).Render("▀")
			}
			rows = append(rows, line)
		}
	}
	rows = append(rows, "")
	for _, n := range numbers {
		rows = append(rows, sText.Render(n))
	}
	rows = append(rows, "")
	note := trf("Call %s or meet them, and compare this with “Encryption key” in their app. If the colors or numbers are the same, nobody is in between.", v.name)
	for _, l := range wrapShown(note, min(60, width-6)) {
		rows = append(rows, sSubtext.Render(l))
	}
	for i := range rows {
		rows[i] = center(rows[i], width-4)
	}
	if blank := (height - 2 - len(rows)) / 2; blank > 0 {
		rows = append(make([]string, blank), rows...)
	}
	m.closeZone(width, func() tea.Cmd { m.keyShown = nil; return nil })
	return box(rows, trf("key of the chat with %s", v.name), tr("esc: close"), width, height, cAccent)
}

const privateRoot = "/dev/shm"

var privateName = regexp.MustCompile(`^tuigram-([0-9]+)-[0-9]+$`)

// sweepPrivate removes what a crash left in memory.
func sweepPrivate(root string) {
	list, _ := os.ReadDir(root)
	for _, e := range list {
		name := privateName.FindStringSubmatch(e.Name())
		if name == nil {
			continue
		}
		pid, err := strconv.Atoi(name[1])
		if err == nil && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			os.RemoveAll(filepath.Join(root, e.Name())) // only works if it's ours
		}
	}
}

// privateTemp returns a path for a file nobody else should find later. The
// folder is in memory if there is one like that.
func (m *Model) privateTemp(name string) (string, error) {
	if m.privateDir == "" {
		dir, err := os.MkdirTemp(privateRoot, fmt.Sprintf("tuigram-%d-", os.Getpid()))
		if err != nil {
			return m.temp(name)
		}
		m.privateDir = dir
	}
	return m.tempIn(m.privateDir, name), nil
}

// tempFor is for the content of a file.
func (m *Model) tempFor(f *chat.File, name string) (string, error) {
	if f != nil && f.Private {
		return m.privateTemp(name)
	}
	return m.temp(name)
}

// tempHere is for something made for the open chat.
func (m *Model) tempHere(name string) (string, error) {
	if m.secretHere() {
		return m.privateTemp(name)
	}
	return m.temp(name)
}
