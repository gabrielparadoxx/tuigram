package ui

import (
	"os"
	"regexp"
	"strings"
	"time"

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

var cursorReport = regexp.MustCompile(`\x1b\[\d+;(\d+)R`)

// joinsEmojis reports whether the terminal shows those emojis as one, two
// cells wide. It must run before the program reads from the terminal.
func joinsEmojis() bool {
	in, out := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if !term.IsTerminal(in) || !term.IsTerminal(out) {
		return false
	}
	old, err := term.MakeRaw(in)
	if err != nil {
		return false
	}
	defer term.Restore(in, old)
	os.Stdout.WriteString("\r" + probes + ansi.RequestCursorPositionReport + "\r" + ansi.EraseLineRight)

	var got []byte
	buf := make([]byte, 256)
	for end := time.Now().Add(500 * time.Millisecond); ; {
		left := time.Until(end)
		if left <= 0 {
			return false
		}
		fds := []unix.PollFd{{Fd: int32(in), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, int(left.Milliseconds())+1)
		if err == unix.EINTR {
			continue
		}
		if err != nil || n == 0 {
			return false
		}
		n, err = unix.Read(in, buf)
		if err != nil || n == 0 {
			return false
		}
		got = append(got, buf[:n]...)
		if at := cursorReport.FindSubmatch(got); at != nil {
			return string(at[1]) == "7" // the column after the emojis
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
