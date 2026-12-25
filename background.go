package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"

	"tuigram/internal/background"
	"tuigram/internal/cache"
	"tuigram/internal/lang"
	"tuigram/internal/notify"
	"tuigram/internal/telegram"
	"tuigram/internal/ui"
)

// exitLoggedOut tells systemd not to try again.
const exitLoggedOut = 3

var (
	errLoggedOut = errors.New("not logged in; start tuigram without -background first")
	errRunning   = errors.New("already running in another terminal")
)

// folders returns where the settings and the session are, and creates them.
func folders() (confPath, data string, err error) {
	confDir, err := os.UserConfigDir()
	if err != nil {
		return "", "", err
	}
	confPath = filepath.Join(confDir, "tuigram", "config.toml")
	if data, err = dataDir(); err != nil {
		return "", "", err
	}
	for _, d := range []string{filepath.Dir(confPath), data} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return "", "", err
		}
	}
	return confPath, data, nil
}

// Two copies sharing one session would confuse each other, so whoever uses it
// holds a lock. The one in the background gives it up when asked to.

func takeLock(dir string) (*os.File, error) {
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errRunning
		}
		return nil, err
	}
	return lock, nil
}

func socketPath(dir string) string { return filepath.Join(dir, "background.sock") }

// takeOver gets the lock, from the one in the background if it has to.
func takeOver(dir string) (*os.File, error) {
	lock, err := takeLock(dir)
	if !errors.Is(err, errRunning) {
		return lock, err
	}
	for wait := time.Now().Add(15 * time.Second); time.Now().Before(wait); time.Sleep(50 * time.Millisecond) {
		// It may just be starting, so ask more than once.
		asked := askToStop(dir)
		if lock, err = takeLock(dir); !errors.Is(err, errRunning) {
			return lock, err
		}
		if !asked && time.Until(wait) < 14*time.Second {
			break // not the one in the background
		}
	}
	return nil, errRunning
}

func askToStop(dir string) bool {
	conn, err := net.DialTimeout("unix", socketPath(dir), time.Second)
	if err != nil {
		return false
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Second))
	if _, err := fmt.Fprintln(conn, "stop"); err != nil {
		return false
	}
	answer, _ := bufio.NewReader(conn).ReadString('\n')
	return answer == "ok\n"
}

// obey waits to be asked to stop. Only the holder of the lock may call it.
func obey(dir string, stop func()) (net.Listener, error) {
	path := socketPath(dir)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			conn.SetDeadline(time.Now().Add(time.Second))
			if line, _ := bufio.NewReader(conn).ReadString('\n'); line == "stop\n" {
				fmt.Fprintln(conn, "ok")
				stop()
			}
			conn.Close()
		}
	}()
	return l, nil
}

func stopBackground() error {
	_, dir, err := folders()
	if err != nil {
		return err
	}
	lock, err := takeLock(dir)
	if err == nil {
		lock.Close()
		fmt.Println("tuigram isn't running.")
		return nil
	}
	if !errors.Is(err, errRunning) {
		return err
	}
	if !askToStop(dir) {
		return errors.New("tuigram is open in a terminal, nothing runs in the background")
	}
	if lock, err = takeOver(dir); err != nil {
		return err
	}
	lock.Close()
	fmt.Println("Stopped.")
	return nil
}

// goOn starts the background part, independent of this terminal.
func goOn(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(dir, "background.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(self, "-background")
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// silent is a login nobody can answer.
type silent struct{}

func (silent) Say(string)                                        {}
func (silent) Ask(context.Context, string) (string, error)       { return "", errLoggedOut }
func (silent) AskSecret(context.Context, string) (string, error) { return "", errLoggedOut }

// runBackground shows notifications until it's asked to stop, or the desktop
// session ends.
func runBackground(ctx context.Context) error {
	syscall.Umask(0o077)
	confPath, dir, err := folders()
	if err != nil {
		return err
	}
	var conf config
	if _, err := toml.DecodeFile(confPath, &conf); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lang.Use(conf.Language)
	session := filepath.Join(dir, "session.json")
	if _, err := os.Stat(session); err != nil || conf.APIID == 0 || conf.APIHash == "" {
		return errLoggedOut
	}
	if conf.Notifications == notify.Off {
		return nil
	}
	lock, err := takeLock(dir)
	if errors.Is(err, errRunning) {
		return nil // whoever has it shows the notifications
	} else if err != nil {
		return err
	}
	defer lock.Close()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	control, err := obey(dir, stop)
	if err != nil {
		return err
	}
	defer control.Close()

	desktop, err := notify.Connect(ctx)
	if err != nil {
		return fmt.Errorf("no desktop to notify: %w", err)
	}
	defer desktop.Close()
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	mb := ui.DefaultCacheMB
	if conf.CacheMB != nil {
		mb = max(0, *conf.CacheMB)
	}
	store, err := cache.Open(filepath.Join(cacheDir, "tuigram", "media"), int64(mb)*1_000_000)
	if err != nil {
		return err
	}
	open := func(args ...string) error {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		return notify.Terminal(append([]string{self}, args...)...)
	}
	var opened atomic.Int64
	unread := func(int) {}
	if tray, err := notify.ShowTray(ctx, func() {
		// A double click shouldn't open two windows.
		if now := time.Now().Unix(); now-opened.Swap(now) < 3 {
			return
		}
		if err := open(); err != nil {
			desktop.Tell("tuigram", "Couldn't open a window: "+err.Error())
		}
	}, stop); err == nil {
		unread = tray.SetUnread
	} else {
		fmt.Fprintln(os.Stderr, "no icon in the bar:", err)
	}

	route, err := telegram.ParseProxy(conf.Proxy)
	if err != nil {
		return fmt.Errorf("the proxy in the settings: %w", err)
	}
	const first, longest = 5 * time.Second, 5 * time.Minute
	for wait := first; ; wait = min(2*wait, longest) {
		started := time.Now()
		client := telegram.New(conf.APIID, conf.APIHash, session, route)
		client.UseSecrets(secretDir(dir), secretKey, true)
		err := client.Run(ctx, silent{}, func(ctx context.Context) error {
			return background.Run(ctx, cache.Wrap(client, store), desktop, conf.Notifications,
				func(r notify.Response) error { return open("-open", r.String()) }, unread)
		})
		switch {
		case ctx.Err() != nil:
			return nil // asked to stop
		case errors.Is(err, errLoggedOut):
			return errLoggedOut
		case errors.Is(err, background.ErrNoDesktop):
			return nil
		}
		fmt.Fprintln(os.Stderr, time.Now().Format(time.DateTime), "trying again:", err)
		if time.Since(started) > longest {
			wait = first
		}
		select {
		case <-ctx.Done():
			return nil
		case <-desktop.Done():
			return nil
		case <-time.After(wait):
		}
	}
}

const unitMark = "# Written by tuigram, which also removes it. Change it in its settings."

// startAtLogin sets up a service for the background part, or removes it. It
// doesn't start it now, since we are running.
func startAtLogin(on bool) error {
	conf, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	const name = "tuigram.service"
	path := filepath.Join(conf, "systemd", "user", name)
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	exists := err == nil
	if exists && !strings.HasPrefix(string(old), unitMark) {
		return fmt.Errorf("%s exists already and isn't from tuigram", path)
	}
	systemctl := func(args ...string) error {
		out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("systemctl %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if !on {
		if !exists {
			return nil
		}
		return errors.Join(systemctl("disable", name), os.Remove(path), systemctl("daemon-reload"))
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(unit(self)), 0o644); err != nil {
		return err
	}
	if err := errors.Join(systemctl("daemon-reload"), systemctl("enable", name)); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

func unit(program string) string {
	program = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "$", "$$").Replace(program)
	// A terminal opened by a click on a notification belongs to the service,
	// and has to stay when the service makes room for it.
	return unitMark + `
[Unit]
Description=Telegram notifications from tuigram
After=graphical-session.target
PartOf=graphical-session.target

[Service]
ExecStart="` + program + `" -background
Restart=on-failure
RestartSec=30
RestartPreventExitStatus=` + fmt.Sprint(exitLoggedOut) + `
KillMode=process

[Install]
WantedBy=graphical-session.target
`
}
