package ui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// Keys on a keyboard which is switched to Russian or Ukrainian. They work by
// their place: о does what j does, because it's the same key.

// Each letter with what the key writes on a US keyboard. Ukrainian has four of
// its own, on places where Russian has other letters.
const (
	cyrillicKeys = "йцукенгшщзхъ" + "фывапролджэ" + "ячсмитьбю" + "ё" + "іїєґ"
	latinKeys    = "qwertyuiop[]" + "asdfghjkl;'" + "zxcvbnm,." + "`" + `s]'\`
	latinShifted = "QWERTYUIOP{}" + `ASDFGHJKL:"` + "ZXCVBNM<>" + "~" + `S}"|`
)

var fromCyrillic = func() map[rune]rune {
	small, large := []rune(latinKeys), []rune(latinShifted)
	out := map[rune]rune{}
	for i, r := range []rune(cyrillicKeys) {
		out[r], out[unicode.ToUpper(r)] = small[i], large[i]
	}
	return out
}()

// keyboard is which kind of letters it writes now, as far as we know:
// most terminals only send the letters, and signs are on both.
type keyboard struct{ cyrillic bool }

// saw remembers the last letter which was pressed.
func (b *keyboard) saw(k tea.KeyPressMsg) {
	r, _ := utf8.DecodeRuneInString(k.Text)
	if k.Mod.Contains(tea.ModCtrl) || k.Mod.Contains(tea.ModAlt) || !unicode.IsLetter(r) {
		return
	}
	b.cyrillic = unicode.Is(unicode.Cyrillic, r)
}

// usKey returns what a key would be on a US keyboard. Everything stays as it is
// on other layouts, and for letters which are text. dot is set where . is a key
// of its own, instead of the one / is on.
func (b keyboard) usKey(k tea.KeyPressMsg, typing, dot bool) tea.KeyPressMsg {
	combined := k.Mod.Contains(tea.ModCtrl) || k.Mod.Contains(tea.ModAlt)
	if typing && !combined {
		return k
	}
	pressed := k.Code
	if !combined {
		pressed, _ = utf8.DecodeRuneInString(k.Text)
		if utf8.RuneCountInString(k.Text) != 1 {
			return k
		}
	}
	us, ok := fromCyrillic[pressed]
	switch {
	case unicode.Is(unicode.Cyrillic, pressed) && k.BaseCode > ' ' && k.BaseCode < 0x7F:
		us = k.BaseCode // the terminal knows better, also about other layouts
		if i := strings.IndexRune(latinKeys, us); i >= 0 && unicode.IsUpper(pressed) {
			us = rune(latinShifted[i])
		}
	case ok:
	case !combined && b.cyrillic && pressed == '"': // shift and 2
		us = '@'
	case !combined && b.cyrillic && pressed == '.' && !dot:
		us = '/'
	default:
		return k
	}
	if combined {
		return tea.KeyPressMsg{Code: us, Mod: k.Mod}
	}
	return tea.KeyPressMsg{Code: us, Text: string(us)}
}

// usual turns what was pressed into one of the keys tuigram works with. It's
// false if there's nothing on it.
func (m *Model) usual(k tea.KeyPressMsg) (tea.KeyPressMsg, bool) {
	m.keyboard.saw(k)
	keys := m.opts.Keys
	// Someone who moved a key to a Cyrillic letter means that letter.
	if _, ok := keys.usual[k.String()]; !ok {
		k = m.keyboard.usKey(k, m.isTyping(), m.playerOn && m.play != nil)
	}
	return keys.swap(k, m.isTyping())
}
