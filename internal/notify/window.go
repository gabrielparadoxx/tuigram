package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Raise brings the terminal we run in to the front, as far as the desktop lets
// us: Hyprland does, and herdr switches to our tab.
func Raise(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	inside := []int{os.Getpid()}
	if pane := os.Getenv("HERDR_PANE_ID"); pane != "" {
		raiseHerdr(ctx, pane)
		inside = processes("herdr") // the window belongs to the client
	}
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" {
		return
	}
	out, err := exec.CommandContext(ctx, "hyprctl", "clients", "-j").Output()
	if err != nil {
		return
	}
	address := windowOf(out, inside, parent)
	if address == "" {
		return
	}
	// Newer versions take Lua, older ones their own syntax.
	out, err = exec.CommandContext(ctx, "hyprctl", "dispatch", `hl.dsp.focus({ window = "address:`+address+`" })`).Output()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		exec.CommandContext(ctx, "hyprctl", "dispatch", "focuswindow", "address:"+address).Run()
	}
}

func raiseHerdr(ctx context.Context, pane string) {
	herdr := os.Getenv("HERDR_BIN_PATH")
	if herdr == "" {
		herdr = "herdr"
	}
	out, err := exec.CommandContext(ctx, herdr, "pane", "get", pane).Output()
	if err != nil {
		return
	}
	var got struct {
		Result struct {
			Pane struct {
				Tab       string `json:"tab_id"`
				Workspace string `json:"workspace_id"`
			}
		}
	}
	if json.Unmarshal(out, &got) != nil {
		return
	}
	if id := got.Result.Pane.Workspace; id != "" {
		exec.CommandContext(ctx, herdr, "workspace", "focus", id).Run()
	}
	if id := got.Result.Pane.Tab; id != "" {
		exec.CommandContext(ctx, herdr, "tab", "focus", id).Run()
	}
}

// windowOf finds the window which one of the processes runs in.
func windowOf(clients []byte, pids []int, parent func(int) int) string {
	var windows []struct {
		Address string
		PID     int
	}
	if json.Unmarshal(clients, &windows) != nil {
		return ""
	}
	for _, pid := range pids {
		for range 64 {
			if pid <= 1 {
				break
			}
			for _, w := range windows {
				if w.PID == pid && strings.HasPrefix(w.Address, "0x") && !strings.ContainsAny(w.Address, `"\ `) {
					return w.Address
				}
			}
			pid = parent(pid)
		}
	}
	return ""
}

func parent(pid int) int {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	// The name before may have spaces and brackets.
	rest := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	if len(rest) < 2 {
		return 0
	}
	id, _ := strconv.Atoi(rest[1])
	return id
}

func processes(name string) []int {
	var out []int
	dirs, _ := filepath.Glob("/proc/[0-9]*/comm")
	for _, d := range dirs {
		if comm, err := os.ReadFile(d); err == nil && strings.TrimSpace(string(comm)) == name {
			pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(d)))
			out = append(out, pid)
		}
	}
	return out
}

// terminals which can start a program, and what goes before it.
var terminals = [][]string{
	{"xdg-terminal-exec"}, {"kitty"}, {"ghostty", "-e"}, {"foot"}, {"alacritty", "-e"}, {"wezterm", "start", "--"},
	{"konsole", "-e"}, {"gnome-terminal", "--"}, {"ptyxis", "--"}, {"xterm", "-e"},
}

// Terminal starts a program in a new terminal window which outlives us.
func Terminal(program ...string) error {
	options := terminals
	if t := strings.Fields(os.Getenv("TERMINAL")); len(t) > 0 {
		for _, known := range terminals {
			if filepath.Base(t[0]) == known[0] {
				t = append(t, known[1:]...)
			}
		}
		options = append([][]string{t}, options...)
	}
	for _, t := range options {
		path, err := exec.LookPath(t[0])
		if err != nil {
			continue
		}
		cmd := exec.Command(path, append(append([]string{}, t[1:]...), program...)...)
		for _, v := range os.Environ() {
			// It isn't in the terminal we were started from.
			if !strings.HasPrefix(v, "HERDR_") && !strings.HasPrefix(v, "KITTY_") && !strings.HasPrefix(v, "TERM_PROGRAM") && !strings.HasPrefix(v, "TMUX") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			return err
		}
		failed := make(chan error, 1)
		go func() { failed <- cmd.Wait() }()
		select {
		case err := <-failed:
			return err // some hand over to a window which is open already
		case <-time.After(500 * time.Millisecond):
			return nil
		}
	}
	return errors.New("no terminal found; set TERMINAL to the one you use")
}
