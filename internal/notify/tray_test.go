package notify

import (
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

type watcher struct{ names chan string }

func (w watcher) RegisterStatusNotifierItem(name string) *dbus.Error { w.names <- name; return nil }

func TestTray(t *testing.T) {
	s := serve(t) // for a bus of our own
	clicks := make(chan string, 4)
	tray, err := ShowTray(t.Context(), func() { clicks <- "open" }, func() { clicks <- "quit" })
	if err != nil {
		t.Fatal(err)
	}
	// The bar only starts now.
	w := watcher{make(chan string, 4)}
	s.conn.Export(w, "/StatusNotifierWatcher", watcherName)
	if _, err := s.conn.RequestName(watcherName, 0); err != nil {
		t.Fatal(err)
	}
	var name string
	select {
	case name = <-w.names:
	case <-time.After(3 * time.Second):
		t.Fatal("didn't register")
	}
	item, menu := s.conn.Object(name, itemPath), s.conn.Object(name, menuPath)
	icon := func() []pixmap {
		var out []pixmap
		v, err := item.GetProperty(itemName + ".IconPixmap")
		if err != nil {
			t.Fatal(err)
		}
		if err := dbus.Store([]any{v.Value()}, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	plain := icon()
	if len(plain) != 3 || plain[0].Width != logoSide || len(plain[1].Data) != 4*int(plain[1].Width*plain[1].Height) {
		t.Fatalf("%d icons", len(plain))
	}
	var wait sync.WaitGroup
	for n := range 5 {
		wait.Go(func() { tray.SetUnread(n) })
	}
	wait.Wait()
	tray.SetUnread(2)
	if string(icon()[0].Data) == string(plain[0].Data) {
		t.Error("nothing to see about unread messages")
	}

	var revision uint32
	var root menuNode
	if err := menu.Call(menuName+".GetLayout", 0, int32(0), int32(-1), []string{}).Store(&revision, &root); err != nil || len(root.Children) != 3 {
		t.Fatalf("%v %+v", err, root)
	}
	item.Call(itemName+".Activate", 0, int32(0), int32(0))
	menu.Call(menuName+".Event", 0, menuQuit, "hovered", dbus.MakeVariant(""), uint32(0))
	for _, want := range []string{"open", "quit"} {
		if want == "quit" {
			menu.Call(menuName+".Event", 0, menuQuit, "clicked", dbus.MakeVariant(""), uint32(0))
		}
		select {
		case got := <-clicks:
			if got != want {
				t.Errorf("got %s, want %s", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no", want)
		}
	}
}
