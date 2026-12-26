package ui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuigram/internal/chat"
)

// Filters in a search, like "from:hana has:photo after:2025-09-01 beach".

// search is what was typed, taken apart.
type search struct {
	words        string
	from         string // as typed: "me", "@name" or a part of a name
	kind         chat.SharedKind
	since, until time.Time
}

const exampleDate = "2025-10-31"

var searchKinds = map[string]chat.SharedKind{
	"photo": chat.Photos, "video": chat.Videos, "file": chat.Files, "link": chat.Links, "voice": chat.Voices,
	"gif": chat.GIFs, "music": chat.Music, "audio": chat.Music,
}

// parseSearch finds the filters in a search. Anything else with a colon, like a
// web address, is text, and so is a filter in quotes. The error is for people.
func parseSearch(typed string) (search, error) {
	var s search
	var words []string
	used := map[string]bool{}
	unquoted := false
	for _, part := range searchParts(typed) {
		key, value, ok := strings.Cut(part, ":")
		key = strings.ToLower(key)
		if !ok || value == "" || !slices.Contains([]string{"from", "has", "before", "after"}, key) {
			if inside, ok := strings.CutPrefix(part, `"`); ok && looksLikeFilter(inside) {
				part, unquoted = strings.TrimSuffix(inside, `"`), true
			}
			words = append(words, part)
			continue
		}
		if used[key] {
			return s, errors.New(trf("%s can only be there once", key+":"))
		}
		used[key] = true
		value = strings.Trim(value, `"`)
		switch key {
		case "from":
			if s.from = strings.TrimSpace(value); strings.TrimPrefix(s.from, "@") == "" {
				return s, errors.New(trf("%s needs a name, @name or me", "from:"))
			}
		case "has":
			name := strings.ToLower(value)
			kind, ok := searchKinds[name]
			if !ok {
				kind, ok = searchKinds[strings.TrimSuffix(name, "s")]
			}
			if !ok {
				return s, errors.New(trf("%s can be photo, video, file, link, voice, gif or music", "has:"))
			}
			s.kind = kind
		default:
			day, err := time.ParseInLocation("2006-1-2", value, time.Local)
			if err != nil {
				return s, errors.New(trf("%s needs a date like %s", key+":", exampleDate))
			}
			if key == "after" { // with that day
				s.since = day
			} else { // without it
				s.until = day
			}
		}
	}
	if !s.since.IsZero() && !s.until.IsZero() && !s.since.Before(s.until) {
		return s, errors.New(trf("no day is both %s and %s, turn them around", "after:"+s.since.Format(time.DateOnly), "before:"+s.until.Format(time.DateOnly)))
	}
	if s.words = strings.TrimSpace(typed); len(used) > 0 || unquoted {
		s.words = strings.Join(words, " ")
	}
	return s, nil
}

func looksLikeFilter(s string) bool {
	key, value, ok := strings.Cut(strings.ToLower(s), ":")
	return ok && value != "" && slices.Contains([]string{"from", "has", "before", "after"}, key)
}

// searchParts splits at spaces, but not within the quotes of from:"Anna Maria".
func searchParts(s string) []string {
	quoted := false
	at := 0
	return strings.FieldsFunc(s, func(r rune) bool {
		start := at
		at += len(string(r))
		if r == '"' {
			quoted = !quoted && (strings.HasSuffix(s[:start], ":") || looksLikeFilter(s[start+1:])) && strings.Contains(s[start+1:], `"`)
		}
		return !quoted && (r == ' ' || r == '\t')
	})
}

// searchTips explain the filters below the prompt.
func (m *Model) searchTips(c *chat.Chat) [][2]string {
	tips := [][2]string{
		{"has:photo", tr("or video, file, link, voice, gif, music")},
		{"after:" + exampleDate, tr("from that day on")},
		{"before:" + exampleDate, tr("until the day before")},
	}
	if c != nil && c.Kind != chat.Channel {
		tips = append([][2]string{{"from:me", tr("or from:name, from:@name")}}, tips...)
	}
	return tips
}

// startSearch reads what was typed, and asks again if it can't be used.
func (m *Model) startSearch(id int64, topic int, name, typed string) tea.Cmd {
	again := func(problem string) tea.Cmd {
		return tea.Batch(m.askSearchFor(id, typed), m.say(problem, true))
	}
	s, err := parseSearch(typed)
	if err != nil {
		return again(err.Error())
	}
	v := &finder{chatID: id, topic: topic, name: name, query: typed, words: s.words, find: chat.SearchQuery{Chat: id, Topic: topic,
		Text: s.words, Kind: s.kind, Since: s.since, Until: s.until, Limit: finderPage}}
	c := m.chat(id)
	switch {
	case id == 0 && s.from != "":
		return again(tr("from: only works in one chat, not in all of them"))
	case id == 0 && s.words == "" && s.kind == 0:
		return again(tr("to search all chats, add a word or has: to the dates"))
	case s.from == "":
	case c != nil && c.Kind == chat.Channel:
		return again(tr("from: doesn't work in channels"))
	case strings.EqualFold(s.from, "me"):
		v.find.From = m.backend.Self()
	case c != nil && c.Kind != chat.Group: // only the two of us
		if !calledLike(chat.Member{Name: c.Name, Username: c.Username}, s.from) {
			return again(trf("from: can only be me or %s here", c.Name))
		}
		v.find.From = id
		if c.Secret != nil {
			v.find.From = c.Secret.User
		}
	default:
		m.finder = v
		return m.findSender(v, s.from)
	}
	m.finder = v
	return m.loadFinder()
}

// calledLike reports whether someone is meant by @name, or by a part of a name.
func calledLike(p chat.Member, name string) bool {
	if user, ok := strings.CutPrefix(name, "@"); ok {
		return strings.EqualFold(p.Username, user)
	}
	name = strings.ToLower(name)
	return strings.Contains(strings.ToLower(p.Name), name) || strings.Contains(strings.ToLower(p.Username), name)
}

type sendersMsg struct {
	view *finder
	name string
	list []chat.Member
	err  error
}

// findSender looks for who is meant in a group: among those whose messages are
// loaded, who may have left, and among its members.
func (m *Model) findSender(v *finder, name string) tea.Cmd {
	var known []chat.Member
	if m.conv.chat != nil && m.conv.chat.ID == v.chatID {
		for _, msg := range m.conv.msgs {
			p := chat.Member{ID: msg.SenderID, Name: msg.Sender}
			if !msg.Service && !msg.Out && p.ID != 0 && calledLike(p, name) {
				known = append(known, p)
			}
		}
	}
	v.loading = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		list, _, err := m.backend.Members(ctx, v.chatID, chat.AllMembers, strings.TrimPrefix(name, "@"), 0)
		if strings.HasPrefix(name, "@") {
			list = slices.DeleteFunc(list, func(p chat.Member) bool { return !calledLike(p, name) })
			if len(list) == 0 { // they may have left
				if found, e := m.backend.Resolve(ctx, name); e == nil && found.Chat != nil {
					list, err = []chat.Member{{ID: found.Chat.ID, Name: found.Name, Username: found.Chat.Username}}, nil
				}
			}
		}
		if len(known) > 0 {
			err = nil
		}
		return sendersMsg{v, name, append(list, known...), err}
	}
}

func (m *Model) gotSenders(msg sendersMsg) tea.Cmd {
	v := msg.view
	if m.finder != v {
		return nil
	}
	v.loading = false
	if msg.err != nil {
		v.err = msg.err
		return nil
	}
	var list, exact []chat.Member
	for _, p := range msg.list {
		if slices.ContainsFunc(list, func(o chat.Member) bool { return o.ID == p.ID }) {
			continue
		}
		list = append(list, p)
		if strings.EqualFold(p.Name, msg.name) || p.Username != "" && strings.EqualFold(p.Username, strings.TrimPrefix(msg.name, "@")) {
			exact = append(exact, p)
		}
	}
	if len(exact) == 1 {
		list = exact
	}
	take := func(p chat.Member) tea.Cmd {
		v.find.From, v.err = p.ID, nil
		return m.loadFinder()
	}
	switch len(list) {
	case 0:
		v.err = errors.New(trf("nobody called %s here", msg.name))
		return nil
	case 1:
		return take(list[0])
	}
	v.err = errors.New(trf("several people are called %s, write more of the name", msg.name))
	if m.menu != nil || m.prompt != nil || m.help {
		return nil // busy with something else
	}
	var items []menuItem
	for _, p := range list {
		items = append(items, menuItem{label: p.Name, note: at(p.Username), run: func() tea.Cmd { return take(p) }})
	}
	return m.showSearch(tr("messages from whom?"), "", items...)
}
