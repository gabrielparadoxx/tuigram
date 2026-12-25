package chat

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Style is a kind of formatting.
type Style int

const (
	Bold Style = iota
	Italic
	Underline
	Strike
	Code
	Pre
	Spoiler
	Quote
	Link    // URL is the address
	Mention // User is set if there's no username
	Tag     // a hashtag or command
	Custom  // an emoji from a pack, User is its ID
)

// Entity formats the bytes [From, To) of a text.
type Entity struct {
	Style    Style
	From, To int
	URL      string
	User     int64
	Lang     string // of code
}

// markers are tried in this order.
var markers = []struct {
	text  string
	style Style
}{{"```", Pre}, {"**", Bold}, {"__", Italic}, {"~~", Strike}, {"||", Spoiler}, {"`", Code}}

// languages are those recognized in a block on a single line, as in
// ```py print(1)```. Names which are also commands, such as go and bash, would
// take a word away from the code.
var languages = map[string]bool{
	"py": true, "js": true, "ts": true, "jsx": true, "tsx": true, "javascript": true, "typescript": true,
	"json": true, "yaml": true, "yml": true, "toml": true, "xml": true, "html": true, "css": true, "scss": true,
	"sql": true, "rs": true, "rust": true, "golang": true, "cpp": true, "csharp": true, "cs": true, "kt": true, "kotlin": true,
}

const userLink = "tg://user?id="

// ParseMarkdown reads the marks Telegram's apps know: **bold**, __italic__,
// ~~struck~~, ||hidden||, `code`, ```blocks``` and [text](address). Marks
// without a counterpart stay as they are, and so do those after a backslash.
func ParseMarkdown(s string) (string, []Entity) {
	var out strings.Builder
	var ents []Entity
	parseInto(&out, &ents, s)
	slices.SortStableFunc(ents, func(a, b Entity) int {
		if a.From != b.From {
			return a.From - b.From
		}
		return b.To - a.To
	})
	return out.String(), ents
}

func parseInto(out *strings.Builder, ents *[]Entity, s string) {
next:
	for i := 0; i < len(s); {
		rest := s[i:]
		if rest[0] == '\\' {
			for _, m := range markers {
				if strings.HasPrefix(rest[1:], m.text) {
					out.WriteString(m.text)
					i += 1 + len(m.text)
					continue next
				}
			}
			if _, _, n := parseLink(rest[1:]); n > 0 {
				out.WriteByte('[')
				i += 2
				continue
			}
		}
		for _, m := range markers {
			if !strings.HasPrefix(rest, m.text) {
				continue
			}
			inner, n := enclosed(s, i, m.text)
			if n == 0 {
				continue
			}
			e := Entity{Style: m.style, From: out.Len()}
			switch m.style {
			case Pre:
				if lang, code, ok := strings.Cut(inner, "\n"); ok && !strings.ContainsAny(lang, " \t") {
					e.Lang, inner = lang, code
				} else if lang, code, ok := strings.Cut(inner, " "); ok && languages[strings.ToLower(lang)] && strings.TrimSpace(code) != "" {
					e.Lang, inner = lang, code
				}
				out.WriteString(strings.TrimSuffix(inner, "\n"))
			case Code:
				out.WriteString(inner)
			default:
				parseInto(out, ents, inner)
			}
			if e.To = out.Len(); e.To > e.From {
				*ents = append(*ents, e)
			}
			i += n
			continue next
		}
		if rest[0] == '[' {
			if text, address, n := parseLink(rest); n > 0 {
				e := Entity{Style: Link, From: out.Len(), URL: address}
				if id, ok := strings.CutPrefix(address, userLink); ok {
					e.Style, e.URL = Mention, ""
					e.User, _ = strconv.ParseInt(id, 10, 64)
				}
				parseInto(out, ents, text)
				if e.To = out.Len(); e.To > e.From {
					*ents = append(*ents, e)
				}
				i += n
				continue
			}
		}
		_, size := utf8.DecodeRuneInString(rest)
		out.WriteString(rest[:size])
		i += size
	}
}

// enclosed returns what is between the mark at i and the next one, and the
// length of it all. Marks in the middle of a word don't count, so that
// addresses and names like __init__x survive.
func enclosed(s string, i int, mark string) (string, int) {
	from := i + len(mark)
	isCode := mark[0] == '`'
	if !isCode {
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[from:])
		if i > 0 && wordy(before) || from >= len(s) || unicode.IsSpace(after) {
			return "", 0
		}
	}
	for at := from; at < len(s); {
		j := strings.Index(s[at:], mark)
		if j < 0 {
			return "", 0
		}
		j += at
		end := j + len(mark)
		last, _ := utf8.DecodeLastRuneInString(s[from:j])
		after, _ := utf8.DecodeRuneInString(s[end:])
		ok := j > from && (isCode || (last != '\\' && !unicode.IsSpace(last) && (end == len(s) || !wordy(after))))
		if mark == "`" && strings.Contains(s[from:j], "\n") {
			return "", 0
		}
		if ok {
			return s[from:j], end - i
		}
		at = j + 1
	}
	return "", 0
}

func wordy(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func parseLink(s string) (text, address string, length int) {
	if !strings.HasPrefix(s, "[") {
		return "", "", 0
	}
	mid := strings.Index(s, "](")
	if mid < 2 || strings.Contains(s[:mid], "\n") {
		return "", "", 0
	}
	end := strings.IndexByte(s[mid:], ')')
	if end < 0 {
		return "", "", 0
	}
	address = s[mid+2 : mid+end]
	if id, ok := strings.CutPrefix(address, userLink); ok {
		if _, err := strconv.ParseInt(id, 10, 64); err != nil {
			return "", "", 0
		}
	} else if address = WebAddress(address); address == "" {
		return "", "", 0
	}
	return s[1:mid], address, mid + end + 1
}

// WebAddress returns a safe form of an http address, or nothing.
func WebAddress(s string) string {
	s = CleanLine(s)
	if s == "" || strings.Contains(s, " ") {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return u.String()
}

// ToMarkdown writes a formatted text so that ParseMarkdown reads it again.
// Formatting without a mark, such as underlines, is lost.
func ToMarkdown(text string, ents []Entity) string {
	marks := map[Style]string{Bold: "**", Italic: "__", Strike: "~~", Spoiler: "||", Code: "`", Pre: "```"}
	open, close := map[int]string{}, map[int]string{}
	literal := func(int) bool { return false }
	for _, e := range ents {
		if e.From < 0 || e.To > len(text) || e.From >= e.To {
			continue
		}
		before, after := marks[e.Style], marks[e.Style]
		switch {
		case e.Style == Pre:
			before, after = "```"+e.Lang+"\n", "\n```"
		case e.Style == Link && text[e.From:e.To] != e.URL && WebAddress(text[e.From:e.To]) != e.URL:
			before, after = "[", "]("+e.URL+")"
		case e.Style == Mention && e.User != 0:
			before, after = "[", fmt.Sprintf("](%s%d)", userLink, e.User)
		case before == "":
			continue
		}
		if e.Style == Code || e.Style == Pre {
			was, from, to := literal, e.From, e.To
			literal = func(i int) bool { return i >= from && i < to || was(i) }
		}
		open[e.From] += before
		close[e.To] = after + close[e.To] // the inner ones end first
	}
	var out strings.Builder
	for i := 0; i <= len(text); {
		out.WriteString(close[i])
		out.WriteString(open[i])
		if i == len(text) {
			break
		}
		if !literal(i) {
			mark := ""
			for _, m := range markers {
				if strings.HasPrefix(text[i:], m.text) {
					mark = m.text
					break
				}
			}
			if _, _, n := parseLink(text[i:]); n > 0 {
				mark = "["
			}
			// Only where nothing starts or ends inside of it.
			inside := false
			for j := i + 1; j < i+len(mark); j++ {
				inside = inside || open[j] != "" || close[j] != ""
			}
			if mark != "" && !inside {
				out.WriteString(`\` + mark)
				i += len(mark)
				continue
			}
		}
		out.WriteByte(text[i])
		i++
	}
	return out.String()
}

// hideSpoilers covers hidden parts, for places where they can't be shown.
func hideSpoilers(text string, ents []Entity) string {
	for _, e := range ents {
		if e.Style == Spoiler && e.From >= 0 && e.To <= len(text) && e.From < e.To {
			// The length in bytes stays, so that the other positions hold.
			text = text[:e.From] + strings.Repeat("\x00", e.To-e.From) + text[e.To:]
		}
	}
	var out strings.Builder
	hidden := false
	for _, r := range text {
		if r != 0 {
			out.WriteRune(r)
		} else if !hidden {
			out.WriteString("░░░")
		}
		hidden = r == 0
	}
	return out.String()
}
