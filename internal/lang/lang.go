// Package lang translates what the app itself says. Everything is written in
// English in the code, and that is also what shows if a translation is missing.
//
// The translations are in files like fr.txt: the English text, " = ", and the
// other one. A text in several parts, like "s: save · esc: close", may be
// missing: its parts are looked up instead.
package lang

import (
	"embed"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed *.txt
var files embed.FS

// Language is one to choose. Name is what its speakers call it.
type Language struct{ Code, Name string }

// All of them, English first.
var All = []Language{{"en", "English"}, {"am", "አማርኛ"}, {"ar", "العربية"}, {"zh", "中文"}, {"de", "Deutsch"}, {"es", "Español"},
	{"fr", "Français"}, {"id", "Indonesia"}, {"it", "Italiano"}, {"ko", "한국어"}, {"pl", "Polski"}, {"pt", "Português"},
	{"ru", "Русский"}, {"tr", "Türkçe"}, {"uk", "Українська"}, {"vi", "Tiếng Việt"}}

type words struct {
	code  string
	texts map[string]string // nil for English
}

var current atomic.Pointer[words]

// Known reports whether there is such a language. Empty is that of the system.
func Known(code string) bool {
	return code == "" || slices.ContainsFunc(All, func(l Language) bool { return l.Code == code })
}

// Codes lists them.
func Codes() string {
	var out []string
	for _, l := range All {
		out = append(out, l.Code)
	}
	return strings.Join(out, ", ")
}

// Use changes the language of everything said from now on.
func Use(code string) {
	if code == "" {
		code = System()
	}
	w := &words{code: "en"}
	if code != "en" && Known(code) {
		if data, err := files.ReadFile(code + ".txt"); err == nil {
			w = &words{code, parse(string(data))}
		}
	}
	current.Store(w)
}

func parse(data string) map[string]string {
	texts := map[string]string{}
	line := strings.NewReplacer(`\n`, "\n")
	for l := range strings.Lines(data) {
		if from, to, ok := strings.Cut(strings.TrimSpace(l), " = "); ok && !strings.HasPrefix(l, "#") {
			texts[line.Replace(from)] = line.Replace(to)
		}
	}
	return texts
}

// System is the language of the computer, or English if we don't have it.
// Arabic has to be chosen: many terminals can't write from right to left.
func System() string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(name); v != "" {
			code, _, _ := strings.Cut(strings.ToLower(v), "_")
			code, _, _ = strings.Cut(code, ".")
			if Known(code) && code != "ar" {
				return code
			}
			break
		}
	}
	return "en"
}

// NameOf returns what a language is called.
func NameOf(code string) string {
	for _, l := range All {
		if l.Code == code {
			return l.Name
		}
	}
	return code
}

func texts() map[string]string {
	if w := current.Load(); w != nil {
		return w.texts
	}
	return nil
}

// T translates a text from the code, never one from other people.
func T(s string) string {
	list := texts()
	if list == nil {
		return s
	}
	// Spaces around it belong to the layout.
	core := strings.Trim(s, " ")
	if core == "" {
		return s
	}
	at := strings.Index(s, core)
	return s[:at] + find(list, core) + s[at+len(core):]
}

// find also puts together what isn't there as a whole.
func find(list map[string]string, s string) string {
	if t, ok := list[s]; ok {
		return t
	}
	if parts := strings.Split(s, " · "); len(parts) > 1 {
		for i, p := range parts {
			parts[i] = find(list, p)
		}
		return strings.Join(parts, " · ")
	}
	if core, ok := strings.CutSuffix(s, "…"); ok {
		if t, ok := list[core]; ok {
			return t + "…"
		}
	}
	if a, b, ok := strings.Cut(s, ": "); ok { // a key or a setting, and what it does or is
		return find(list, a) + ": " + find(list, b)
	}
	if first, size := utf8.DecodeRuneInString(s); unicode.IsUpper(first) {
		if t, ok := list[string(unicode.ToLower(first))+s[size:]]; ok {
			first, size := utf8.DecodeRuneInString(t)
			return string(upper(first)) + t[size:]
		}
	}
	return s
}

func upper(r rune) rune {
	if w := current.Load(); w != nil && w.code == "tr" {
		return unicode.TurkishCase.ToUpper(r) // i has a dot there
	}
	return unicode.ToUpper(r)
}

// F translates a format and fills it in.
func F(format string, args ...any) string { return fmt.Sprintf(T(format), args...) }

// N counts things, like "3 messages". one is the English word for a single one.
func N(n int, one string) string {
	if w := current.Load(); w != nil {
		if t, ok := w.texts["%d "+one]; ok {
			forms := strings.Split(t, "|")
			return strings.Replace(forms[min(form(w.code, n), len(forms)-1)], "%d", fmt.Sprint(n), 1)
		}
	}
	if n != 1 {
		one += "s"
	}
	return fmt.Sprintf("%d %s", n, one)
}

// form is which of the forms of a word goes with a number.
func form(code string, n int) int {
	ones, tens := n%10, n%100
	switch code {
	case "pl": // 1 | 2-4, 22-24 | 5-21
		switch {
		case n == 1:
			return 0
		case ones >= 2 && ones <= 4 && (tens < 12 || tens > 14):
			return 1
		}
		return 2
	case "ru", "uk": // 1, 21 | 2-4, 22-24 | 5-20
		switch {
		case ones == 1 && tens != 11:
			return 0
		case ones >= 2 && ones <= 4 && (tens < 12 || tens > 14):
			return 1
		}
		return 2
	case "ar": // 1 | 2 | 3-10, 103-110 | 11-102
		switch {
		case n == 1:
			return 0
		case n == 2:
			return 1
		case tens >= 3 && tens <= 10:
			return 2
		}
		return 3
	case "fr", "pt", "am":
		if n < 2 {
			return 0
		}
		return 1
	}
	if n == 1 {
		return 0
	}
	return 1
}

// Date writes a time in one of the layouts of the time package, which can be
// translated too.
func Date(t time.Time, layout string) string {
	switch layout {
	case "Mon", "Monday", "Jan", "January":
		// A name alone is no layout to translate: the 2 in T2, which is Monday
		// in Vietnamese, would be taken for the day of the month.
		return T(t.Format(layout))
	}
	layout = T(layout)
	out := t.Format(layout)
	if texts() == nil {
		return out
	}
	for _, x := range []struct{ long, short, name string }{{"January", "Jan", t.Month().String()}, {"Monday", "Mon", t.Weekday().String()}} {
		if strings.Contains(layout, x.long) {
			out = strings.Replace(out, x.name, T(x.name), 1)
		} else if strings.Contains(layout, x.short) {
			out = strings.Replace(out, x.name[:3], T(x.name[:3]), 1)
		}
	}
	return out
}
