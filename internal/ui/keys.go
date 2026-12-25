package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// Keys are those a person moved elsewhere. All of tuigram works with the usual
// ones: a key is exchanged when it's pressed, and when its name is shown.
type Keys struct {
	usual map[string]string // by the one to press
	moved map[string]string // the other way around
}

// ParseKeys reads the usual keys with those to press instead.
func ParseKeys(set map[string]string) (Keys, error) {
	k := Keys{map[string]string{}, map[string]string{}}
	for old, now := range set {
		old, now := keyName(old), keyName(now)
		if !movable(old) || isFunctionKey(old) {
			return Keys{}, fmt.Errorf("%q can't be moved, only letters, signs, and those with ctrl or alt", old)
		}
		if !movable(now) || slices.Contains([]string{"ctrl+i", "ctrl+m", "ctrl+h", "ctrl+["}, now) {
			return Keys{}, fmt.Errorf("%q can't be used for %q, only letters, signs, those with ctrl or alt, and f1 to f12", now, old)
		}
		if _, ok := k.moved[old]; ok {
			return Keys{}, fmt.Errorf("%q is there twice", old)
		}
		if other, ok := k.usual[now]; ok {
			return Keys{}, fmt.Errorf("%q is used for both %q and %q", now, other, old)
		}
		k.usual[now], k.moved[old] = old, now
	}
	return k, nil
}

func keyName(s string) string {
	s = strings.TrimSpace(s)
	if isPlain(s) {
		return s
	}
	return strings.ToLower(s)
}

// isPlain reports whether a key writes something in a text field.
func isPlain(name string) bool { return utf8.RuneCountInString(name) == 1 }

func isFunctionKey(name string) bool {
	n, err := strconv.Atoi(strings.TrimPrefix(name, "f"))
	return err == nil && name[0] == 'f' && n >= 1 && n <= 12
}

// movable leaves out keys like enter and esc, without which there would be no
// way out, and ctrl+c.
func movable(name string) bool {
	if name == "" || name == "ctrl+c" {
		return false
	}
	if isFunctionKey(name) {
		return true
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(name, "ctrl+"), "alt+")
	r, _ := utf8.DecodeRuneInString(rest)
	return isPlain(rest) && unicode.IsGraphic(r) && !unicode.IsSpace(r)
}

// swap returns the usual key for the one that was pressed, or false if there's
// nothing on it any more. While typing, letters and signs are only text.
func (k Keys) swap(pressed tea.KeyPressMsg, typing bool) (tea.KeyPressMsg, bool) {
	name := pressed.String()
	if old, ok := k.usual[name]; ok && !(typing && (isPlain(name) || isPlain(old))) {
		return keyNamed(old)
	}
	if now, ok := k.moved[name]; ok && !(typing && (isPlain(name) || isPlain(now))) {
		return pressed, false
	}
	return pressed, true
}

// label is how to show a key, or several like "j k" and "j/k".
func (k Keys) label(s string, typing bool) string {
	if len(k.moved) == 0 {
		return s
	}
	one := func(s string) string {
		if now, ok := k.moved[s]; ok && !(typing && (isPlain(s) || isPlain(now))) {
			return now
		}
		return s
	}
	words := strings.Split(s, " ")
	for i, w := range words {
		if a, b, ok := strings.Cut(w, "/"); ok && isPlain(a) && isPlain(b) {
			words[i] = one(a) + "/" + one(b)
		} else {
			words[i] = one(w)
		}
	}
	return strings.Join(words, " ")
}

// isTyping reports whether letters are text now, in the order key looks at things.
func (m *Model) isTyping() bool {
	switch {
	case m.record != nil, m.help:
		return false
	case m.prompt != nil:
		return true
	case m.menu != nil:
		return m.menu.search
	case m.playerOn && m.play != nil, m.covered():
		return false
	}
	return m.focus == onComposer || m.focus == onSearch || m.focus == onPath || m.focus == onPicker
}
