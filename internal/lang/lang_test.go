package lang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// use changes the language for one test.
func use(t *testing.T, code string) {
	t.Helper()
	old := current.Load()
	t.Cleanup(func() { current.Store(old) })
	Use(code)
}

var (
	verbs = regexp.MustCompile(`%(\[\d\])?[a-z%]`)
	latin = regexp.MustCompile(`[A-Za-z]{2}`)
	// Keys, names and numbers are the same everywhere.
	same = regexp.MustCompile(`^(ctrl|alt|shift)\+\S+$|^(enter|space|tab|esc|ok|GIF|%s:|\[text\]\(link\)|/ ctrl\+f|@pic cats|space \[ \] x|%gx|tuigram \(%d\)|[jkgGMASTRvbfpnuryed ]+|(alt|ctrl)\+\S+ (alt|ctrl)\+\S+|1-9 F|o enter)$`)
)

func placeholders(s string) []string {
	var out []string
	for _, v := range verbs.FindAllString(s, -1) {
		out = append(out, "%"+v[len(v)-1:])
	}
	slices.Sort(out)
	return out
}

// said returns the texts in the code which get translated, and where they are.
func said(t *testing.T) (texts, counted map[string]string) {
	t.Helper()
	texts, counted = map[string]string{}, map[string]string{}
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) == 0 {
				return true
			}
			name, arg, list := "", 0, texts
			switch fn := c.Fun.(type) {
			case *ast.Ident:
				name = fn.Name
			case *ast.SelectorExpr:
				if x, ok := fn.X.(*ast.Ident); ok && x.Name == "lang" {
					name = "lang." + fn.Sel.Name
				}
			}
			switch name {
			case "tr", "trf", "lang.T", "lang.F":
			case "lang.Date":
				arg = 1
			case "plural", "lang.N":
				arg, list = 1, counted
			default:
				return true
			}
			if l, ok := c.Args[arg].(*ast.BasicLit); ok && l.Kind == token.STRING {
				s, _ := strconv.Unquote(l.Value)
				list[strings.Trim(s, " ")] = set.Position(l.Pos()).String()
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(texts) < 700 || len(counted) < 5 {
		t.Fatalf("found only %d texts and %d counted words", len(texts), len(counted))
	}
	return texts, counted
}

// covered reports whether every part of a text has a translation.
func covered(list map[string]string, s string) bool {
	if _, ok := list[s]; ok || same.MatchString(s) || !latin.MatchString(verbs.ReplaceAllString(s, "")) {
		return true
	}
	if parts := strings.Split(s, " · "); len(parts) > 1 {
		return !slices.ContainsFunc(parts, func(p string) bool { return !covered(list, p) })
	}
	if core, ok := strings.CutSuffix(s, "…"); ok && covered(list, core) {
		return true
	}
	if a, b, ok := strings.Cut(s, ": "); ok {
		return (covered(list, a) || len(a) < 8 && !strings.Contains(a, " ")) && covered(list, b)
	}
	if low := strings.ToLower(s[:1]) + s[1:]; low != s {
		return covered(list, low)
	}
	return false
}

func TestEverythingIsTranslated(t *testing.T) {
	texts, counted := said(t)
	var first []string
	for _, l := range All[1:] {
		data, err := files.ReadFile(l.Code + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		list := parse(string(data))
		for s, at := range texts {
			if !covered(list, s) {
				t.Errorf("%s: no translation of %q (%s)", l.Code, s, at)
			}
		}
		for s, at := range counted {
			if _, ok := list["%d "+s]; !ok {
				t.Errorf("%s: no translation of %q (%s)", l.Code, "%d "+s, at)
			}
		}
		var keys []string
		for from, to := range list {
			keys = append(keys, from)
			if to == "" {
				t.Errorf("%s: %q is empty", l.Code, from)
			}
			// Terminals disagree about how wide some signs are.
			if a, b := ansi.StringWidth(to), ansi.StringWidthWc(to); a != b {
				t.Errorf("%s: %q is %d or %d wide", l.Code, to, a, b)
			}
			forms := []string{to}
			if strings.HasPrefix(from, "%d ") && strings.Contains(to, "|") {
				forms = strings.Split(to, "|")
				if l.Code == "ar" {
					forms = forms[2:] // one and two of something is a word
				}
			}
			for _, f := range forms {
				if !slices.Equal(placeholders(from), placeholders(f)) {
					t.Errorf("%s: %q has other placeholders than %q", l.Code, f, from)
				}
			}
			if strings.Count(from, "\n") != strings.Count(to, "\n") {
				t.Errorf("%s: %q has other lines than %q", l.Code, to, from)
			}
		}
		slices.Sort(keys)
		if first == nil {
			first = keys
		} else if !slices.Equal(first, keys) {
			t.Errorf("%s has other texts than %s", l.Code, All[1].Code)
		}
	}
}

func TestFind(t *testing.T) {
	use(t, "fr")
	for in, want := range map[string]string{
		"send":                   "envoyer",
		"  send ":                "  envoyer ",
		"esc: close":             "esc: fermer",
		"s: save · esc: close":   "s: enregistrer · esc: fermer",
		"loading…":               "chargement…",
		"never heard of this":    "never heard of this",
		"":                       "",
		"   ":                    "   ",
		"send without a sound":   "envoyer sans son",
		"notifications: %s":      "notifications: %s",
		"enter: pick · esc: xyz": "enter: choisir · esc: xyz",
	} {
		if got := T(in); got != want {
			t.Errorf("T(%q) = %q, want %q", in, got, want)
		}
	}
	use(t, "en")
	if got := T("s: save · esc: close"); got != "s: save · esc: close" {
		t.Errorf("English changed: %q", got)
	}
}

func TestCounting(t *testing.T) {
	for _, x := range []struct {
		code string
		n    int
		want string
	}{
		{"en", 0, "0 messages"}, {"en", 1, "1 message"}, {"en", 2, "2 messages"},
		{"de", 1, "1 Nachricht"}, {"de", 0, "0 Nachrichten"},
		{"fr", 0, "0 message"}, {"fr", 2, "2 messages"},
		{"ru", 1, "1 сообщение"}, {"ru", 3, "3 сообщения"}, {"ru", 5, "5 сообщений"}, {"ru", 11, "11 сообщений"}, {"ru", 21, "21 сообщение"}, {"ru", 112, "112 сообщений"},
		{"uk", 21, "21 повідомлення"}, {"uk", 12, "12 повідомлень"}, {"pl", 1, "1 wiadomość"}, {"tr", 5, "5 mesaj"}, {"id", 1, "1 pesan"}, {"vi", 3, "3 tin nhắn"},
		{"ar", 1, "رسالة واحدة"}, {"ar", 2, "رسالتان"}, {"ar", 5, "5 رسائل"}, {"ar", 11, "11 رسالة"}, {"ar", 100, "100 رسالة"}, {"ar", 105, "105 رسائل"},
		{"ko", 7, "메시지 7개"}, {"zh", 1, "1 条消息"}, {"am", 1, "1 መልእክት"},
	} {
		use(t, x.code)
		if got := N(x.n, "message"); got != x.want {
			t.Errorf("%s: %d is %q, want %q", x.code, x.n, got, x.want)
		}
	}
}

func TestPolishPlurals(t *testing.T) {
	use(t, "pl")
	for n, want := range map[int]string{1: "1 plik", 3: "3 pliki", 5: "5 plików", 12: "12 plików", 21: "21 plików", 22: "22 pliki", 113: "113 plików"} {
		if got := N(n, "file"); got != want {
			t.Errorf("%d is %q, want %q", n, got, want)
		}
	}
}

func TestTurkishCapitals(t *testing.T) {
	use(t, "tr")
	if got := T("Forward"); got != "İlet" {
		t.Errorf("got %q", got)
	}
}

func TestDates(t *testing.T) {
	day := time.Date(2026, time.May, 4, 9, 5, 0, 0, time.UTC) // a Monday
	for _, x := range []struct{ code, layout, want string }{
		{"en", "Monday, 2 January", "Monday, 4 May"},
		{"fr", "Monday, 2 January", "lundi 4 mai"},
		{"de", "Monday, 2 January", "Montag, 4. Mai"},
		{"es", "2 January at 15:04", "4 de mayo a las 09:05"},
		{"ru", "2 Jan 2006", "4 мая 2026"},
		{"zh", "Monday, 2 January", "5月4日 星期一"},
		{"zh", "2 Jan 2006, 15:04", "2026年5月4日 09:05"},
		{"ko", "2 January 2006", "2026년 5월 4일"},
		{"it", "Mon", "lun"},
		{"pl", "Monday, 2 January", "poniedziałek, 4 maja"},
		{"uk", "2 January at 15:04", "4 травня о 09:05"},
		{"tr", "Monday, 2 January", "4 Mayıs Pazartesi"},
		{"id", "2 January 2006", "4 Mei 2026"},
		{"vi", "2 Jan 2006, 15:04", "4 tháng 5, 2026, 09:05"},
	} {
		use(t, x.code)
		if got := Date(day, x.layout); got != x.want {
			t.Errorf("%s: %q is %q, want %q", x.code, x.layout, got, x.want)
		}
	}
	// No month or day may be left in English.
	for _, l := range All[1:] {
		use(t, l.Code)
		for i := range 366 {
			d := time.Date(2028, time.January, 1+i, 0, 0, 0, 0, time.UTC)
			for _, layout := range []string{"Mon", "Monday", "Jan", "January"} {
				if got, want := Date(d, layout), T(d.Format(layout)); got != want {
					t.Errorf("%s: %q is %q, want %q", l.Code, layout, got, want)
				}
			}
		}
		for i := range 12 {
			d := time.Date(2026, time.Month(i+1), i+1, 0, 0, 0, 0, time.UTC)
			for _, layout := range []string{"Monday, 2 January", "2 January 2006", "2 Jan", "2 Jan 2006, 15:04"} {
				if got := Date(d, layout); strings.Contains(got, "January") || strings.Contains(got, "Monday") || strings.Contains(got, "%") {
					t.Errorf("%s: %q", l.Code, got)
				}
			}
		}
	}
}

func TestSystem(t *testing.T) {
	for v, want := range map[string]string{"fr_FR.UTF-8": "fr", "pt_BR": "pt", "zh_CN.UTF-8": "zh", "de": "de", "C.UTF-8": "en", "en_US.UTF-8": "en",
		"nl_NL.UTF-8": "en", "ar_EG.UTF-8": "en", "am_ET": "am", "": "en"} {
		t.Setenv("LC_ALL", "")
		t.Setenv("LC_MESSAGES", "")
		t.Setenv("LANG", v)
		if got := System(); got != want {
			t.Errorf("LANG=%s gives %s, want %s", v, got, want)
		}
	}
	t.Setenv("LANG", "fr_FR")
	t.Setenv("LC_ALL", "de_DE")
	if got := System(); got != "de" {
		t.Errorf("LC_ALL should win, got %s", got)
	}
	if Known("xx") || !Known("") || !Known("am") {
		t.Error("Known is wrong")
	}
}
