package notify

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"sync"

	"github.com/godbus/dbus/v5"

	"tuigram/internal/lang"
)

const (
	watcherName = "org.kde.StatusNotifierWatcher"
	itemName    = "org.kde.StatusNotifierItem"
	menuName    = "com.canonical.dbusmenu"
	itemPath    = dbus.ObjectPath("/StatusNotifierItem")
	menuPath    = dbus.ObjectPath("/StatusNotifierItem/Menu")
)

// Entries of the menu. 0 is the menu itself.
const (
	menuOpen int32 = iota + 1
	menuLine
	menuQuit
)

// Tray is an icon among those of the programs in the background.
type Tray struct {
	conn       *dbus.Conn
	open, quit func()

	mu     sync.Mutex
	unread int
	props  properties // of the icon
}

// properties can be read by others. Everything here is exported by name: the
// library's own way to do so keeps Go from leaving out unused code, which
// doubles the size of the program.
type properties map[string]any

func (t *Tray) exportProperties(path dbus.ObjectPath, iface string, props properties) error {
	unknown := func(name string) *dbus.Error {
		return dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"unknown: " + name})
	}
	return t.conn.ExportMethodTable(map[string]any{
		"Get": func(of, name string) (dbus.Variant, *dbus.Error) {
			t.mu.Lock()
			defer t.mu.Unlock()
			v, ok := props[name]
			if of != iface || !ok {
				return dbus.MakeVariant(""), unknown(name)
			}
			return dbus.MakeVariant(v), nil
		},
		"GetAll": func(of string) (map[string]dbus.Variant, *dbus.Error) {
			t.mu.Lock()
			defer t.mu.Unlock()
			out := map[string]dbus.Variant{}
			if of == iface {
				for name, v := range props {
					out[name] = dbus.MakeVariant(v)
				}
			}
			return out, nil
		},
		"Set": func(_, name string, _ dbus.Variant) *dbus.Error {
			return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", []any{name})
		},
	}, path, "org.freedesktop.DBus.Properties")
}

// change sets a property. The caller holds the lock.
func (t *Tray) change(name string, v any, signal string) {
	t.props[name] = v
	t.conn.Emit(itemPath, "org.freedesktop.DBus.Properties.PropertiesChanged", itemName, map[string]dbus.Variant{name: dbus.MakeVariant(v)}, []string{})
	t.conn.Emit(itemPath, itemName+"."+signal)
}

// pixmap is an icon the way trays want it: ARGB, the highest byte first.
type pixmap struct {
	Width, Height int32
	Data          []byte
}

type tooltip struct {
	Icon        string
	Pictures    []pixmap
	Title, Text string
}

func icons(unread bool) []pixmap {
	var out []pixmap
	for _, scale := range []int{1, 2, 3} { // also for sharper screens
		out = append(out, argb(logo(scale, unread)))
	}
	return out
}

func argb(img *image.NRGBA) pixmap {
	b := img.Bounds()
	out := pixmap{int32(b.Dx()), int32(b.Dy()), make([]byte, 0, len(img.Pix))}
	for i := 0; i < len(img.Pix); i += 4 {
		p := img.Pix[i : i+4]
		out.Data = append(out.Data, p[3], p[0], p[1], p[2])
	}
	return out
}

func tip(unread int) tooltip {
	t := tooltip{Title: "tuigram", Pictures: []pixmap{}, Text: lang.T("No new messages")}
	switch {
	case unread == 1:
		t.Text = lang.T("New messages in 1 chat")
	case unread > 1:
		t.Text = lang.F("New messages in %d chats", unread)
	}
	return t
}

// ShowTray puts the icon there until ctx ends. A desktop without a tray is no
// error: it appears once there is one. open and quit are called for clicks.
func ShowTray(ctx context.Context, open, quit func()) (*Tray, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	t := &Tray{conn: conn, open: open, quit: quit}
	t.props = properties{
		"Category": "Communications", "Id": "tuigram", "Title": "tuigram", "Status": "Active", "WindowId": int32(0),
		"IconName": "", "OverlayIconName": "", "AttentionIconName": "", "AttentionMovieName": "",
		"IconPixmap": icons(false), "OverlayIconPixmap": []pixmap{}, "AttentionIconPixmap": []pixmap{},
		"ToolTip": tip(0), "ItemIsMenu": false, "Menu": menuPath,
	}
	name := fmt.Sprintf("%s-%d-1", itemName, os.Getpid())
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	nothing := func(_, _ int32) *dbus.Error { return nil }
	menu := trayMenu{t}
	err = errors.Join(
		t.exportProperties(itemPath, itemName, t.props),
		t.exportProperties(menuPath, menuName, properties{"Version": uint32(3), "TextDirection": "ltr", "Status": "normal", "IconThemePath": []string{}}),
		conn.ExportMethodTable(map[string]any{
			"Activate":          func(_, _ int32) *dbus.Error { go open(); return nil },
			"SecondaryActivate": nothing, "ContextMenu": nothing,
			"Scroll": func(int32, string) *dbus.Error { return nil },
		}, itemPath, itemName),
		conn.ExportMethodTable(map[string]any{
			"GetLayout": menu.GetLayout, "GetGroupProperties": menu.GetGroupProperties, "GetProperty": menu.GetProperty,
			"Event": menu.Event, "EventGroup": menu.EventGroup, "AboutToShow": menu.AboutToShow, "AboutToShowGroup": menu.AboutToShowGroup,
		}, menuPath, menuName),
		conn.AddMatchSignal(dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchInterface("org.freedesktop.DBus"),
			dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, watcherName)))
	if err == nil {
		_, err = conn.RequestName(name, dbus.NameFlagDoNotQueue)
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	register := func() {
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		conn.Object(watcherName, "/StatusNotifierWatcher").CallWithContext(ctx, watcherName+".RegisterStatusNotifierItem", 0, name)
	}
	go func() {
		defer conn.Close()
		register()
		for {
			select {
			case <-ctx.Done():
				return
			case s, ok := <-signals:
				if !ok {
					return
				}
				// The bar started or was reloaded.
				if s.Name == "org.freedesktop.DBus.NameOwnerChanged" && len(s.Body) == 3 && s.Body[2] != "" {
					register()
				}
			}
		}
	}()
	return t, nil
}

// SetUnread says how many chats have something new.
func (t *Tray) SetUnread(n int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n == t.unread {
		return
	}
	if (n > 0) != (t.unread > 0) {
		t.change("IconPixmap", icons(n > 0), "NewIcon")
	}
	t.unread = n
	t.change("ToolTip", tip(n), "NewToolTip")
}

// trayMenu is the menu for the right button.
type trayMenu struct{ t *Tray }

type menuNode struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type menuProps struct {
	ID    int32
	Props map[string]dbus.Variant
}

type menuEvent struct {
	ID   int32
	Kind string
	Data dbus.Variant
	Time uint32
}

func describe(id int32) map[string]dbus.Variant {
	label := func(s string) map[string]dbus.Variant {
		return map[string]dbus.Variant{"label": dbus.MakeVariant(s), "enabled": dbus.MakeVariant(true), "visible": dbus.MakeVariant(true)}
	}
	switch id {
	case 0:
		return map[string]dbus.Variant{"children-display": dbus.MakeVariant("submenu")}
	case menuOpen:
		return label(lang.T("Open tuigram"))
	case menuLine:
		return map[string]dbus.Variant{"type": dbus.MakeVariant("separator")}
	case menuQuit:
		return label(lang.T("Quit"))
	}
	return map[string]dbus.Variant{}
}

func (m trayMenu) GetLayout(parent, depth int32, _ []string) (uint32, menuNode, *dbus.Error) {
	node := menuNode{parent, describe(parent), []dbus.Variant{}}
	if parent == 0 && depth != 0 {
		for id := menuOpen; id <= menuQuit; id++ {
			node.Children = append(node.Children, dbus.MakeVariant(menuNode{id, describe(id), []dbus.Variant{}}))
		}
	}
	return 1, node, nil
}

func (m trayMenu) GetGroupProperties(ids []int32, _ []string) ([]menuProps, *dbus.Error) {
	if len(ids) == 0 {
		ids = []int32{0, menuOpen, menuLine, menuQuit}
	}
	out := []menuProps{}
	for _, id := range ids {
		out = append(out, menuProps{id, describe(id)})
	}
	return out, nil
}

func (m trayMenu) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	v, ok := describe(id)[name]
	if !ok {
		return v, dbus.MakeFailedError(errors.New("no such property"))
	}
	return v, nil
}

func (m trayMenu) Event(id int32, kind string, _ dbus.Variant, _ uint32) *dbus.Error {
	if kind == "clicked" {
		switch id {
		case menuOpen:
			go m.t.open()
		case menuQuit:
			go m.t.quit()
		}
	}
	return nil
}

func (m trayMenu) EventGroup(events []menuEvent) ([]int32, *dbus.Error) {
	for _, e := range events {
		m.Event(e.ID, e.Kind, e.Data, e.Time)
	}
	return []int32{}, nil
}

func (m trayMenu) AboutToShow(int32) (bool, *dbus.Error) { return false, nil }

func (m trayMenu) AboutToShowGroup([]int32) ([]int32, []int32, *dbus.Error) {
	return []int32{}, []int32{}, nil
}
