package keyring

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/godbus/dbus/v5"
)

// fake is a keyring on a bus of its own. The real one is never touched.
type fake struct {
	conn   *dbus.Conn
	mu     sync.Mutex
	locked bool
	deny   bool // the person closes the window
	value  *secret
	attrs  map[string]string
	asked  int
}

const (
	itemPath   = dbus.ObjectPath("/org/freedesktop/secrets/collection/login/1")
	homePath   = dbus.ObjectPath("/org/freedesktop/secrets/collection/login")
	promptPath = dbus.ObjectPath("/org/freedesktop/secrets/prompt/1")
)

type (
	fakeService    struct{ *fake }
	fakeCollection struct{ *fake }
	fakeItem       struct{ *fake }
	fakePrompt     struct{ *fake }
)

func (f fakeService) OpenSession(kind string, _ dbus.Variant) (dbus.Variant, dbus.ObjectPath, *dbus.Error) {
	return dbus.MakeVariant(""), root + "/session/1", nil
}

func (f fakeService) SearchItems(attrs map[string]string) (open, closed []dbus.ObjectPath, _ *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.value == nil || attrs["purpose"] != f.attrs["purpose"] || attrs["application"] != f.attrs["application"] {
		return nil, nil, nil
	}
	if f.locked {
		return nil, []dbus.ObjectPath{itemPath}, nil
	}
	return []dbus.ObjectPath{itemPath}, nil, nil
}

func (f fakeService) ReadAlias(string) (dbus.ObjectPath, *dbus.Error) { return homePath, nil }

func (f fakeService) Unlock(list []dbus.ObjectPath) ([]dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.locked {
		return nil, promptPath, nil
	}
	return list, noPrompt, nil
}

func (f fakePrompt) Prompt(string) *dbus.Error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	if !f.deny {
		f.locked = false
	}
	f.conn.Emit(promptPath, api+"Prompt.Completed", f.deny, dbus.MakeVariant([]dbus.ObjectPath{homePath}))
	return nil
}

func (f fakeCollection) CreateItem(props map[string]dbus.Variant, s secret, _ bool) (dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.locked {
		return "/", "/", dbus.NewError(api+"Error.IsLocked", nil)
	}
	f.value = &s
	f.attrs, _ = props[api+"Item.Attributes"].Value().(map[string]string)
	return itemPath, noPrompt, nil
}

func (f fakeItem) GetSecret(dbus.ObjectPath) (secret, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.locked || f.value == nil {
		return secret{}, dbus.NewError(api+"Error.IsLocked", nil)
	}
	return *f.value, nil
}

func (f fakeItem) Delete() (dbus.ObjectPath, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.value = nil
	return noPrompt, nil
}

func bus(t *testing.T) *dbus.Conn {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("needs dbus-daemon")
	}
	// Without any services to start, so that the real keyring can't come up.
	dir := t.TempDir()
	conf := `<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig><type>session</type><listen>unix:path=` + filepath.Join(dir, "bus") + `</listen><policy context="default"><allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/></policy></busconfig>`
	if err := os.WriteFile(filepath.Join(dir, "conf"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(daemon, "--config-file="+filepath.Join(dir, "conf"), "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func (f *fake) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fake) windows() (n int) {
	f.set(func() { n = f.asked })
	return n
}

func TestKeyring(t *testing.T) {
	conn := bus(t)
	ctx, k := t.Context(), Keyring{"secret chats"}
	if _, err := k.Key(ctx, true, true); !errors.Is(err, ErrMissing) {
		t.Error("without a keyring:", err)
	}
	f := &fake{conn: conn, locked: true}
	for path, x := range map[dbus.ObjectPath]struct {
		v    any
		name string
	}{root: {fakeService{f}, "Service"}, homePath: {fakeCollection{f}, "Collection"}, itemPath: {fakeItem{f}, "Item"}, promptPath: {fakePrompt{f}, "Prompt"}} {
		if err := conn.Export(x.v, path, api+x.name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.RequestName(service, 0); err != nil {
		t.Fatal(err)
	}

	if _, err := k.Key(ctx, false, true); !errors.Is(err, ErrNoKey) {
		t.Error("made one without being asked:", err)
	}
	if _, err := k.Key(ctx, true, false); !errors.Is(err, ErrLocked) || f.windows() != 0 {
		t.Error("showed a window:", err)
	}
	f.set(func() { f.deny = true })
	if _, err := k.Key(ctx, true, true); !errors.Is(err, ErrLocked) || f.windows() != 1 {
		t.Error("went on without a password:", err)
	}
	f.set(func() { f.deny = false })
	key, err := k.Key(ctx, true, true)
	if err != nil || len(key) != size {
		t.Fatal(key, err)
	}
	f.set(func() { f.locked = true })
	again, err := k.Key(ctx, true, true)
	if err != nil || !bytes.Equal(key, again) {
		t.Error("another key", err)
	}
	if _, err := (Keyring{"something else"}).Key(ctx, false, true); !errors.Is(err, ErrNoKey) {
		t.Error("found the wrong one", err)
	}
	f.set(func() { f.value.Value = []byte("short") })
	if _, err := k.Key(ctx, true, true); err == nil {
		t.Error("took a damaged key")
	}
	if err := k.Forget(ctx); err != nil {
		t.Error(err)
	}
	f.set(func() {
		if f.value != nil {
			t.Error("still there")
		}
	})
}
