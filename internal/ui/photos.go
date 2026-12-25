package ui

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
	"tuigram/internal/lang"
)

type photosMsg struct {
	view *profileView
	list []chat.Message
}

func (m *Model) loadPhotos(v *profileView) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		list, err := m.backend.ProfilePhotos(ctx, v.id)
		if err != nil {
			return nil // the current one is shown anyway
		}
		return photosMsg{v, list}
	}
}

func (m *Model) gotPhotos(msg photosMsg) {
	v := msg.view
	v.photos, v.photo = msg.list, 0
	for i := range v.photos {
		v.photos[i].Sender = v.data.Name
		v.photos[i].ID = i + 1
	}
}

// flip shows the next or previous profile photo.
func (m *Model) flip(by int) {
	p := m.profile
	p.photo = min(max(0, p.photo+by), max(0, len(p.photos)-1))
	if m.viewer != nil && p.photo < len(p.photos) {
		m.viewer = &p.photos[p.photo]
	}
}

// enlargePhoto opens the profile photo in the viewer.
func (m *Model) enlargePhoto() tea.Cmd {
	if p := m.profile; p.photo < len(p.photos) {
		m.viewer = &p.photos[p.photo]
	}
	return nil
}

// inAlbum reports whether the viewer shows a profile photo.
func (m *Model) inAlbum() bool {
	p := m.profile
	return m.viewer != nil && p != nil && m.shared == nil && p.photo < len(p.photos) && m.viewer == &p.photos[p.photo]
}

func (m *Model) keyAlbum(k tea.KeyPressMsg) (tea.Cmd, bool) {
	switch k.String() {
	case "right", "l", "j", "down", "n", "space":
		m.flip(1)
	case "left", "h", "k", "up":
		m.flip(-1)
	case "m":
		return m.photoMenu(), true
	default:
		return nil, false
	}
	return nil, true
}

// photoMenu is what can be done with a photo in view.
func (m *Model) photoMenu() tea.Cmd {
	p, photo := m.profile, *m.viewer
	items := []menuItem{
		{label: tr("save"), run: func() tea.Cmd { return m.save(photo) }},
		{label: tr("save to another folder…"), run: func() tea.Cmd { return m.saveElsewhere(photo) }},
	}
	if p.data.Self {
		if p.photo > 0 {
			items = append(items, menuItem{label: tr("make this my photo"), run: func() tea.Cmd {
				m.viewer = nil
				return m.change(p.id, tr("Couldn't change your photo"), tr("This is your photo now"), func(ctx context.Context) error {
					return m.backend.UsePhoto(ctx, photo)
				})
			}})
		}
		items = append(items, menuItem{label: tr("delete this photo…"), danger: true, run: func() tea.Cmd {
			return m.confirm(tr("delete this photo?"), tr("It disappears from your profile for everyone. This can't be undone."), tr("delete photo"), func() tea.Cmd {
				m.viewer = nil
				return m.change(p.id, tr("Couldn't delete the photo"), tr("Photo deleted"), func(ctx context.Context) error {
					return m.backend.DeletePhoto(ctx, photo)
				})
			})
		}})
	}
	return m.showMenu(tr("photo"), lang.Date(photo.Date, "2 January 2006"), append(items, menuItem{label: tr("cancel")})...)
}

// changePhoto asks for a picture for ourselves, a group or a channel.
func (m *Model) changePhoto(id int64, name string) tea.Cmd {
	whose := trf("the photo of %s", name)
	if id == m.backend.Self() {
		whose = tr("your profile photo")
	}
	items := m.pathItems(tr("Pick a new photo"), false, m.browseDir, func(path string) tea.Cmd {
		return m.confirm(trf("change %s?", whose), trf("Everyone who can see it gets the new one: %s. The middle square of the picture is used.", filepath.Base(path)), tr("change photo"), func() tea.Cmd {
			return tea.Batch(m.say(tr("Sending the photo…"), false),
				m.change(id, tr("Couldn't change the photo"), tr("Photo changed"), func(ctx context.Context) error { return m.backend.SetPhoto(ctx, id, path) }))
		})
	})
	return m.showMenu(trf("change %s", whose), tr("A JPEG, PNG or WebP picture."), append(items, menuItem{label: tr("cancel")})...)
}

func (m *Model) removePhoto(id int64, name string) tea.Cmd {
	return m.confirm(trf("remove the photo of %s?", name), tr("Everyone sees its initials instead."), tr("remove photo"), func() tea.Cmd {
		return m.change(id, tr("Couldn't remove the photo"), tr("Photo removed"), func(ctx context.Context) error { return m.backend.RemovePhoto(ctx, id) })
	})
}

// ownItems are for editing our own profile.
func (m *Model) ownItems() []menuItem {
	id, d := m.profile.id, m.profile.data
	set := func(problem, ok string, f func(context.Context) error) tea.Cmd {
		return m.change(id, problem, ok, f)
	}
	return []menuItem{
		{label: tr("change the color of the app…"), tint: cAccent, run: m.chooseAccent},
		{label: tr("change my photo…"), run: func() tea.Cmd { return m.changePhoto(id, d.Name) }},
		{label: tr("change my name…"), run: func() tea.Cmd {
			return m.ask(tr("my name"), tr("first name"), d.First, 64, func(first string) tea.Cmd {
				if first == "" {
					return m.say(tr("You need a first name"), true)
				}
				return m.ask(tr("my name"), tr("last name, may be empty"), d.Last, 64, func(last string) tea.Cmd {
					return set(tr("Couldn't change your name"), tr("Your name changed"), func(ctx context.Context) error { return m.backend.SetName(ctx, first, last) })
				})
			})
		}},
		{label: tr("change my bio…"), run: func() tea.Cmd {
			// People with Premium may write 140 letters; Telegram checks it.
			return m.ask(tr("my bio"), tr("a few words about you, up to 70 letters; empty removes it"), strings.ReplaceAll(d.Bio, "\n", " "), 140, func(bio string) tea.Cmd {
				return set(tr("Couldn't change your bio"), tr("Your bio changed"), func(ctx context.Context) error { return m.backend.SetBio(ctx, bio) })
			})
		}},
		{label: tr("change my username…"), run: func() tea.Cmd {
			return m.ask(tr("my username"), tr("people can find you by it; empty removes it"), d.Username, 33, func(name string) tea.Cmd {
				name = strings.TrimPrefix(name, "@")
				if name == d.Username {
					return nil
				}
				save := func() tea.Cmd {
					return set(tr("Couldn't change your username"), tr("Your username changed"), func(ctx context.Context) error { return m.backend.SetUsername(ctx, name) })
				}
				if d.Username == "" {
					return save()
				}
				return m.confirm(trf("give up @%s?", d.Username), tr("Links to it stop working, and someone else can take it."), tr("change username"), save)
			})
		}},
		{label: tr("change my birthday…"), run: func() tea.Cmd {
			return m.ask(tr("my birthday"), tr("like 7 March or 7 March 1999; empty removes it"), d.Birthday, 20, func(s string) tea.Cmd {
				day, month, year, ok := birthday(s)
				if !ok {
					return m.say(tr("Write it like 7 March or 7 March 1999"), true)
				}
				return set(tr("Couldn't change your birthday"), tr("Your birthday changed"), func(ctx context.Context) error { return m.backend.SetBirthday(ctx, day, month, year) })
			})
		}},
	}
}

// birthday reads a date with or without a year. An empty text is fine too.
func birthday(s string) (day, month, year int, ok bool) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return 0, 0, 0, true
	}
	for _, layout := range []string{"2 January 2006", "2 Jan 2006", "2006-1-2", "2.1.2006", "2/1/2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Day(), int(t.Month()), t.Year(), t.Year() > 1900 && t.Before(time.Now())
		}
	}
	for _, layout := range []string{"2 January 2006", "2 Jan 2006"} { // in a leap year, for 29 February
		if t, err := time.Parse(layout, s+" 2000"); err == nil {
			return t.Day(), int(t.Month()), 0, true
		}
	}
	return 0, 0, 0, false
}

// albumLabel tells which of the photos is in view.
func (p *profileView) albumLabel() string {
	if len(p.photos) < 2 {
		return ""
	}
	return trf("%d of %d", p.photo+1, len(p.photos))
}
