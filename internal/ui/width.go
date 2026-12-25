package ui

import (
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// Terminals disagree on how wide emojis made of several characters are. When
// the renderer counts differently than the terminal, whatever comes after one
// on the same row lands in the wrong column. So the terminal is asked.

// probes are such emojis: a joined one, one with a variation selector and one
// with a skin tone. They take six cells if the terminal treats each as one.
const (
	probes      = "\U0001F636‍\U0001F32B️" + "❤️" + "\U0001F44D\U0001F3FD"
	probesWidth = 6
)

// clusters are letters made of several characters, as in Burmese and Hindi.
// They take two cells if the terminal treats each as one, like the renderer.
const clusters = "\u1004\u103a\u1039\u1002" + "\u0939\u093f"

var cursorReport = regexp.MustCompile(`\x1b\[\d+;(\d+)R`)

// joins reports whether the terminal shows those emojis and letters as one
// each. It must run before the program reads from the terminal.
func joins() (emojis, letters bool) {
	in, out := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if !term.IsTerminal(in) || !term.IsTerminal(out) {
		return false, false
	}
	old, err := term.MakeRaw(in)
	if err != nil {
		return false, false
	}
	defer term.Restore(in, old)
	for _, s := range []string{probes, clusters} {
		os.Stdout.WriteString("\r" + s + ansi.RequestCursorPositionReport + "\r" + ansi.EraseLineRight)
	}

	var got []byte
	buf := make([]byte, 256)
	for end := time.Now().Add(500 * time.Millisecond); ; {
		left := time.Until(end)
		if left <= 0 {
			return false, false
		}
		fds := []unix.PollFd{{Fd: int32(in), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, int(left.Milliseconds())+1)
		if err == unix.EINTR {
			continue
		}
		if err != nil || n == 0 {
			return false, false
		}
		n, err = unix.Read(in, buf)
		if err != nil || n == 0 {
			return false, false
		}
		got = append(got, buf[:n]...)
		if at := cursorReport.FindAllSubmatch(got, -1); len(at) > 1 { // the columns after them
			return string(at[0][1]) == "7", string(at[1][1]) == "3"
		}
	}
}

// countJoined makes the renderer count joined emojis as one. It normally does
// so only if the terminal reports mode 2027, which kitty for one doesn't.
func countJoined() tea.Msg {
	return tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet}
}

// plainEmojis replaces emojis whose width is ambiguous by their first
// character, in the same space, for terminals which don't join them.
func plainEmojis(s string) string {
	if ansi.StringWidth(s) == ansi.StringWidthWc(s) && !strings.ContainsAny(s, "‍️") {
		return s
	}
	var out strings.Builder
	for len(s) > 0 {
		if s[0] < 0x80 { // also the escape sequences, byte by byte
			// A selector may follow a digit: 1️⃣
			if len(s) == 1 || s[1] < 0x80 {
				out.WriteByte(s[0])
				s = s[1:]
				continue
			}
		}
		cluster, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if cluster == "" {
			out.WriteString(s)
			break
		}
		s = s[len(cluster):]
		if ansi.StringWidthWc(cluster) == w {
			out.WriteString(cluster)
			continue
		}
		first := string([]rune(cluster)[:1])
		if n := ansi.StringWidthWc(first); n <= w {
			out.WriteString(first + strings.Repeat(" ", w-n))
		} else {
			out.WriteString(strings.Repeat(" ", w))
		}
	}
	return out.String()
}

// odd are characters nobody sees, which terminals and the renderer give
// different widths. People use some of them to decorate names.
func odd(r rune) bool {
	return r == 0xAD || r == 0x3164 || r == 0xFFA0 || r >= 0x115F && r <= 0x11FF || r >= 0xD7B0 && r <= 0xD7FB ||
		r >= 0x600 && r <= 0x605 || r == 0x6DD || r == 0x70F || r == 0x890 || r == 0x891 || r == 0x8E2 ||
		r >= 0xFFF9 && r <= 0xFFFB || r == 0x110BD || r == 0x110CD || r >= 0x13430 && r <= 0x1343F ||
		r == 0x2E3A || r == 0x2E3B || r == 0x2028 || r == 0x2029 || r >= 0x16D63 && r <= 0x16D6A
}

// steady makes the terminal agree with the renderer on the width of text. It
// leaves alone what has a width everyone agrees on, and changes the rest, but
// never its width:
//   - marks which stand alone, which some terminals put on the letter before;
//   - emoji selectors after characters which don't become emojis, and text
//     selectors, which only some terminals follow;
//   - emojis which some terminals show wide without being asked to;
//   - invisible characters, which some terminals show, or join to others;
//   - letters made of several characters, unless the terminal joins them too.
func steady(s string, joined bool) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if !ascii(l) {
			lines[i] = steadyLine(l, joined)
		}
	}
	return strings.Join(lines, "\n")
}

func ascii(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func steadyLine(s string, joined bool) string {
	var out strings.Builder
	for len(s) > 0 {
		if s[0] < 0x80 && (len(s) == 1 || s[1] < 0x80) { // also the escape sequences
			out.WriteByte(s[0])
			s = s[1:]
			continue
		}
		cluster, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if cluster == "" {
			out.WriteString(s)
			break
		}
		s = s[len(cluster):]
		first, size := utf8.DecodeRuneInString(cluster)
		switch {
		case odd(first) || unicode.IsMark(first) || unicode.Is(unicode.Cf, first):
			out.WriteString(strings.Repeat(" ", w))
		case wideAnyway(first) && w == 2:
			out.WriteString(string(first) + "\uFE0F")
		case wideAnyway(first):
			out.WriteString(string(first) + "\uFE0E") // the plain way
		case strings.ContainsRune(cluster, 0xFE0E) || strings.ContainsRune(cluster, 0xFE0F) && !becomesEmoji(first):
			plain := strings.NewReplacer("\uFE0E", "", "\uFE0F", "").Replace(cluster)
			out.WriteString(pad(steadyLine(plain, joined), w))
		case !joined && w == 1 && ansi.StringWidthWc(cluster) > 1:
			out.WriteString(cluster[:size])
		default:
			out.WriteString(cluster)
		}
	}
	return out.String()
}

// wideAnyway are emojis which some terminals show wide even without a selector.
func wideAnyway(r rune) bool {
	switch r {
	case 0x261D, 0x26F9, 0x270C, 0x270D, 0x1F3CB, 0x1F3CC, 0x1F574, 0x1F575, 0x1F590:
		return true
	}
	return false
}

func becomesEmoji(r rune) bool {
	for _, x := range emojiStyle {
		if r >= x.lo && r <= x.hi {
			return true
		}
	}
	return false
}

// emojiStyle are the characters which an emoji selector (U+FE0F) makes
// emojis, two cells wide. Everywhere else the selector is ignored.
var emojiStyle = []struct{ lo, hi rune }{
	{0x23, 0x23}, {0x2A, 0x2A}, {0x30, 0x39}, {0xA9, 0xA9}, {0xAE, 0xAE},
	{0x203C, 0x203C}, {0x2049, 0x2049}, {0x2122, 0x2122}, {0x2139, 0x2139},
	{0x2194, 0x2199}, {0x21A9, 0x21AA}, {0x2328, 0x2328}, {0x23CF, 0x23CF},
	{0x23ED, 0x23EF}, {0x23F1, 0x23F2}, {0x23F8, 0x23FA}, {0x24C2, 0x24C2},
	{0x25AA, 0x25AB}, {0x25B6, 0x25B6}, {0x25C0, 0x25C0}, {0x25FB, 0x25FC},
	{0x2600, 0x2604}, {0x260E, 0x260E}, {0x2611, 0x2611}, {0x2618, 0x2618},
	{0x2620, 0x2620}, {0x2622, 0x2623}, {0x2626, 0x2626}, {0x262A, 0x262A},
	{0x262E, 0x262F}, {0x2638, 0x263A}, {0x2640, 0x2640}, {0x2642, 0x2642},
	{0x265F, 0x2660}, {0x2663, 0x2663}, {0x2665, 0x2666}, {0x2668, 0x2668},
	{0x267B, 0x267B}, {0x267E, 0x267E}, {0x2692, 0x2692}, {0x2694, 0x2697},
	{0x2699, 0x2699}, {0x269B, 0x269C}, {0x26A0, 0x26A0}, {0x26A7, 0x26A7},
	{0x26B0, 0x26B1}, {0x26C8, 0x26C8}, {0x26CF, 0x26CF}, {0x26D1, 0x26D1},
	{0x26D3, 0x26D3}, {0x26E9, 0x26E9}, {0x26F0, 0x26F1}, {0x26F4, 0x26F4},
	{0x26F7, 0x26F8}, {0x2702, 0x2702}, {0x2708, 0x2709}, {0x270F, 0x270F},
	{0x2712, 0x2712}, {0x2714, 0x2714}, {0x2716, 0x2716}, {0x271D, 0x271D},
	{0x2721, 0x2721}, {0x2733, 0x2734}, {0x2744, 0x2744}, {0x2747, 0x2747},
	{0x2763, 0x2764}, {0x27A1, 0x27A1}, {0x2934, 0x2935}, {0x2B05, 0x2B07},
	{0x1F170, 0x1F171}, {0x1F17E, 0x1F17F}, {0x1F321, 0x1F321},
	{0x1F324, 0x1F32C}, {0x1F336, 0x1F336}, {0x1F37D, 0x1F37D},
	{0x1F396, 0x1F397}, {0x1F399, 0x1F39B}, {0x1F39E, 0x1F39F},
	{0x1F3CD, 0x1F3CE}, {0x1F3D4, 0x1F3DF}, {0x1F3F3, 0x1F3F3},
	{0x1F3F5, 0x1F3F5}, {0x1F3F7, 0x1F3F7}, {0x1F43F, 0x1F43F},
	{0x1F441, 0x1F441}, {0x1F4FD, 0x1F4FD}, {0x1F549, 0x1F54A},
	{0x1F56F, 0x1F570}, {0x1F573, 0x1F573}, {0x1F576, 0x1F579},
	{0x1F587, 0x1F587}, {0x1F58A, 0x1F58D}, {0x1F5A5, 0x1F5A5},
	{0x1F5A8, 0x1F5A8}, {0x1F5B1, 0x1F5B2}, {0x1F5BC, 0x1F5BC},
	{0x1F5C2, 0x1F5C4}, {0x1F5D1, 0x1F5D3}, {0x1F5DC, 0x1F5DE},
	{0x1F5E1, 0x1F5E1}, {0x1F5E3, 0x1F5E3}, {0x1F5E8, 0x1F5E8},
	{0x1F5EF, 0x1F5EF}, {0x1F5F3, 0x1F5F3}, {0x1F5FA, 0x1F5FA},
	{0x1F6CB, 0x1F6CB}, {0x1F6CD, 0x1F6CF}, {0x1F6E0, 0x1F6E5},
	{0x1F6E9, 0x1F6E9}, {0x1F6F0, 0x1F6F0}, {0x1F6F3, 0x1F6F3},
}
