// Package keyring keeps a key in the keyring of the desktop, such as those of
// GNOME, KDE or KeePassXC. It's locked while nobody is logged in.
package keyring

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/godbus/dbus/v5"
)

var (
	// ErrMissing says that there is no keyring at all.
	ErrMissing = errors.New("secret chats need a keyring to lock your messages, such as GNOME Keyring, KWallet or KeePassXC")
	// ErrLocked says that someone has to open it first.
	ErrLocked = errors.New("your keyring is locked")
	// ErrNoKey says that the key isn't there.
	ErrNoKey = errors.New("the key for your secret chats isn't in your keyring any more")
)

const (
	service  = "org.freedesktop.secrets"
	root     = dbus.ObjectPath("/org/freedesktop/secrets")
	api      = "org.freedesktop.Secret."
	noPrompt = dbus.ObjectPath("/")
	size     = 32
)

// secret is how the service passes one.
type secret struct {
	Session     dbus.ObjectPath
	Params      []byte
	Value       []byte
	ContentType string
}

// Keyring has one key, by the name of what it's for.
type Keyring struct{ Name string }

func (k Keyring) attributes() map[string]string {
	return map[string]string{"application": "tuigram", "purpose": k.Name}
}

type link struct {
	conn    *dbus.Conn
	session dbus.ObjectPath
	ask     bool // may show a window for the password
}

func open(ctx context.Context, ask bool) (*link, error) {
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return nil, ErrMissing
	}
	l := &link{conn: conn, ask: ask}
	var none dbus.Variant
	// Both ends are on this computer, and the bus belongs to us alone.
	if err := l.call(ctx, root, "Service.OpenSession", "plain", dbus.MakeVariant("")).Store(&none, &l.session); err != nil {
		conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrMissing
	}
	return l, nil
}

func (l *link) call(ctx context.Context, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
	return l.conn.Object(service, path).CallWithContext(ctx, api+method, 0, args...)
}

// confirm waits for the person if the service has to ask them.
func (l *link) confirm(ctx context.Context, prompt dbus.ObjectPath) (dbus.Variant, error) {
	var none dbus.Variant
	if prompt == noPrompt || prompt == "" {
		return none, nil
	}
	if !l.ask {
		return none, ErrLocked
	}
	signals := make(chan *dbus.Signal, 8)
	l.conn.Signal(signals)
	defer l.conn.RemoveSignal(signals)
	match := []dbus.MatchOption{dbus.WithMatchObjectPath(prompt), dbus.WithMatchInterface(api + "Prompt"), dbus.WithMatchMember("Completed")}
	if err := l.conn.AddMatchSignalContext(ctx, match...); err != nil {
		return none, err
	}
	defer l.conn.RemoveMatchSignal(match...)
	if err := l.call(ctx, prompt, "Prompt.Prompt", "").Err; err != nil {
		return none, err
	}
	for {
		select {
		case <-ctx.Done():
			return none, ctx.Err()
		case s, ok := <-signals:
			if !ok {
				return none, ErrMissing
			}
			if s.Path != prompt || s.Name != api+"Prompt.Completed" || len(s.Body) != 2 {
				continue
			}
			if dismissed, _ := s.Body[0].(bool); dismissed {
				return none, ErrLocked
			}
			result, _ := s.Body[1].(dbus.Variant)
			return result, nil
		}
	}
}

func (l *link) unlock(ctx context.Context, what dbus.ObjectPath) error {
	var done []dbus.ObjectPath
	var prompt dbus.ObjectPath
	if err := l.call(ctx, root, "Service.Unlock", []dbus.ObjectPath{what}).Store(&done, &prompt); err != nil {
		return fmt.Errorf("opening the keyring: %w", err)
	}
	_, err := l.confirm(ctx, prompt)
	return err
}

// find returns the item with our key, or nothing.
func (l *link) find(ctx context.Context, attrs map[string]string) (item dbus.ObjectPath, locked bool, err error) {
	var open, closed []dbus.ObjectPath
	if err := l.call(ctx, root, "Service.SearchItems", attrs).Store(&open, &closed); err != nil {
		return "", false, fmt.Errorf("searching the keyring: %w", err)
	}
	if len(open) > 0 {
		return open[0], false, nil
	}
	if len(closed) > 0 {
		return closed[0], true, nil
	}
	return "", false, nil
}

// Key returns the key. create makes one if there is none, and ask allows the
// keyring to show a window for its password.
func (k Keyring) Key(ctx context.Context, create, ask bool) ([]byte, error) {
	l, err := open(ctx, ask)
	if err != nil {
		return nil, err
	}
	defer l.conn.Close()
	item, locked, err := l.find(ctx, k.attributes())
	if err != nil {
		return nil, err
	}
	if item == "" {
		if !create {
			return nil, ErrNoKey
		}
		return k.create(ctx, l)
	}
	if locked {
		if err := l.unlock(ctx, item); err != nil {
			return nil, err
		}
	}
	return l.read(ctx, item)
}

func (l *link) read(ctx context.Context, item dbus.ObjectPath) ([]byte, error) {
	var s secret
	if err := l.call(ctx, item, "Item.GetSecret", l.session).Store(&s); err != nil {
		return nil, fmt.Errorf("reading the keyring: %w", err)
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(s.Value)))
	if err != nil || len(key) != size {
		return nil, errors.New("the key for your secret chats in the keyring is damaged")
	}
	return key, nil
}

func (k Keyring) create(ctx context.Context, l *link) ([]byte, error) {
	var home dbus.ObjectPath
	if err := l.call(ctx, root, "Service.ReadAlias", "default").Store(&home); err != nil || home == noPrompt || home == "" {
		return nil, ErrMissing
	}
	if err := l.unlock(ctx, home); err != nil {
		return nil, err
	}
	// It may have been there, but not to be seen before.
	if item, locked, err := l.find(ctx, k.attributes()); err != nil {
		return nil, err
	} else if item != "" && !locked {
		return l.read(ctx, item)
	}
	key := make([]byte, size)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	props := map[string]dbus.Variant{
		api + "Item.Label":      dbus.MakeVariant("tuigram: " + k.Name),
		api + "Item.Attributes": dbus.MakeVariant(k.attributes()),
	}
	var item, prompt dbus.ObjectPath
	s := secret{l.session, []byte{}, []byte(hex.EncodeToString(key)), "text/plain"}
	if err := l.call(ctx, home, "Collection.CreateItem", props, s, false).Store(&item, &prompt); err != nil {
		return nil, fmt.Errorf("writing to the keyring: %w", err)
	}
	result, err := l.confirm(ctx, prompt)
	if err != nil {
		return nil, err
	}
	if path, ok := result.Value().(dbus.ObjectPath); ok && item == noPrompt {
		item = path
	}
	// Only trust it with messages if it really has the key.
	if got, err := l.read(ctx, item); err != nil {
		return nil, err
	} else if string(got) != string(key) {
		return nil, errors.New("the keyring didn't keep the key")
	}
	return key, nil
}

// Forget deletes the key.
func (k Keyring) Forget(ctx context.Context) error {
	l, err := open(ctx, true)
	if err != nil {
		return err
	}
	defer l.conn.Close()
	item, locked, err := l.find(ctx, k.attributes())
	if err != nil || item == "" {
		return err
	}
	if locked {
		if err := l.unlock(ctx, item); err != nil {
			return err
		}
	}
	var prompt dbus.ObjectPath
	if err := l.call(ctx, item, "Item.Delete").Store(&prompt); err != nil {
		return err
	}
	_, err = l.confirm(ctx, prompt)
	return err
}
