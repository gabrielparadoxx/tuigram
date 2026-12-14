// Tuigram is a Telegram client for the terminal.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/BurntSushi/toml"
	"golang.org/x/term"

	"tuigram/internal/cache"
	"tuigram/internal/demo"
	"tuigram/internal/notify"
	"tuigram/internal/telegram"
	"tuigram/internal/ui"
)

type config struct {
	APIID   int    `toml:"api_id"`
	APIHash string `toml:"api_hash"`
	// SaveTo is the folder for saved files, empty for the downloads folder.
	SaveTo string `toml:"save_to,omitempty"`
	// CacheMB is the size of the cache. 0 turns it off.
	CacheMB *int `toml:"cache_mb,omitempty"`
	// Notifications is full, names or off.
	Notifications string `toml:"notifications,omitempty"`
	// Background is quit, login or off.
	Background string `toml:"background,omitempty"`
}

func main() {
	useDemo := flag.Bool("demo", false, "try the interface with made-up chats")
	logout := flag.Bool("logout", false, "log out and delete the saved session")
	images := flag.String("images", "auto", "how to draw pictures: auto, kitty, sixel or blocks")
	plain := flag.Bool("plain-icons", false, "for terminals without Nerd Font icons")
	daemon := flag.Bool("background", false, "show notifications without a window")
	halt := flag.Bool("stop", false, "stop the part in the background")
	at := flag.String("open", "", "open a message, as chat:message")
	flag.Parse()
	if *plain {
		ui.PlainIcons()
	}
	protocol, ok := map[string]tea.ImageProtocol{
		"auto": tea.ImageProtocolAuto, "kitty": tea.ImageProtocolKitty,
		"sixel": tea.ImageProtocolSixel, "blocks": tea.ImageProtocolHalfBlocks,
	}[*images]
	if !ok {
		fmt.Fprintln(os.Stderr, "tuigram: -images must be auto, kitty, sixel or blocks")
		os.Exit(2)
	}

	var start notify.Response
	if *at != "" {
		var err error
		if start, err = notify.Parse(*at); err != nil {
			fmt.Fprintln(os.Stderr, "tuigram: -open:", err)
			os.Exit(2)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	var err error
	switch {
	case *useDemo:
		err = runDemo(ctx, protocol)
	case *halt:
		err = stopBackground()
	case *daemon:
		err = runBackground(ctx)
	default:
		err = run(ctx, *logout, protocol, start)
	}
	if errors.Is(err, errLoggedOut) {
		fmt.Fprintln(os.Stderr, "tuigram:", err)
		os.Exit(exitLoggedOut)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "tuigram:", err)
		os.Exit(1)
	}
}

// runDemo has a cache too, but leaves nothing behind.
func runDemo(ctx context.Context, images tea.ImageProtocol) error {
	dir, err := os.MkdirTemp("", "tuigram-demo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	store, err := cache.Open(dir, ui.DefaultCacheMB*1_000_000)
	if err != nil {
		return err
	}
	return ui.Run(ctx, cache.Wrap(demo.New(), store), ui.Options{Images: images, Cache: store, Settings: ui.Settings{CacheMB: ui.DefaultCacheMB}})
}

func run(ctx context.Context, logout bool, images tea.ImageProtocol, start notify.Response) (err error) {
	// Everything we write gives access to the account.
	syscall.Umask(0o077)

	confPath, dataDir, err := folders()
	if err != nil {
		return err
	}
	lock, err := takeOver(dataDir)
	if err != nil {
		return err
	}
	defer lock.Close()

	in := &prompter{in: bufio.NewReader(os.Stdin)}
	conf, isNew, err := loadConfig(ctx, confPath, in)
	if err != nil {
		return err
	}
	session := filepath.Join(dataDir, "session.json")
	client := telegram.New(conf.APIID, conf.APIHash, session)

	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	settings := ui.Settings{SaveDir: conf.SaveTo, CacheMB: ui.DefaultCacheMB, Notify: conf.Notifications, Background: conf.Background}
	if conf.CacheMB != nil {
		settings.CacheMB = max(0, *conf.CacheMB)
	}
	store, err := cache.Open(filepath.Join(cacheDir, "tuigram", "media"), int64(settings.CacheMB)*1_000_000)
	if err != nil {
		return fmt.Errorf("opening the cache: %w", err)
	}

	if logout {
		if err := client.Logout(ctx); err != nil {
			return fmt.Errorf("logging out: %w", err)
		}
		if err := os.Remove(session); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := store.Clear(); err != nil {
			return fmt.Errorf("logged out, but couldn't clear the cache: %w", err)
		}
		fmt.Println("Logged out.")
		return nil
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, syscall.SIGTERM)
	desktop, noDesktop := notify.Connect(ctx)
	stay := noDesktop == nil
	opts := ui.Options{Images: images, Settings: settings, Cache: store, Open: start}
	if noDesktop == nil {
		opts.Notify = desktop
		opts.Raise = func() { notify.Raise(ctx) }
		opts.StartAtLogin = startAtLogin
		opts.QuitAll = func() { stay = false }
	}
	opts.Save = func(s ui.Settings) error {
		conf.SaveTo, conf.CacheMB, conf.Notifications, conf.Background = s.SaveDir, &s.CacheMB, s.Notify, s.Background
		return saveConfig(confPath, conf)
	}

	fmt.Println("Connecting to Telegram… (ctrl+c to stop)")
	used := false
	err = client.Run(ctx, in, func(ctx context.Context) error {
		if isNew { // the details worked, so keep them
			if err := saveConfig(confPath, conf); err != nil {
				return err
			}
		}
		used = true
		return ui.Run(ctx, cache.Wrap(client, store), opts)
	})
	if desktop != nil {
		desktop.Close()
	}
	closed := err == nil || errors.Is(err, context.Canceled)
	if len(shutdown) > 0 {
		stay = false // the computer is going down, or someone wants us gone
	}
	if closed && used && stay && conf.Notifications != notify.Off && conf.Background != ui.NotInBackground {
		lock.Close() // for the next one
		if err := goOn(dataDir); err != nil {
			return fmt.Errorf("couldn't go on in the background: %w", err)
		}
		fmt.Println("tuigram goes on in the background for notifications. To stop it: tuigram -stop")
	}
	return err
}

func dataDir() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "tuigram"), nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "tuigram"), err
}

func loadConfig(ctx context.Context, path string, in *prompter) (c config, isNew bool, err error) {
	_, err = toml.DecodeFile(path, &c)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return c, false, err
	}
	if c.APIID != 0 && c.APIHash != "" {
		return c, false, nil
	}
	in.Say("First, tuigram needs your own api_id and api_hash.\nGet them at https://my.telegram.org under \"API development tools\".\n")
	id, err := in.Ask(ctx, "api_id: ")
	if err != nil {
		return c, false, err
	}
	if c.APIID, err = strconv.Atoi(id); err != nil {
		return c, false, errors.New("api_id should be a number")
	}
	c.APIHash, err = in.AskSecret(ctx, "api_hash (hidden while you type): ")
	if err == nil && c.APIHash == "" {
		err = errors.New("api_hash is empty")
	}
	return c, true, err
}

func saveConfig(path string, c config) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real // keep a link to a file elsewhere
	}
	// A new file takes the place of the old one only once it's complete.
	f, err := os.CreateTemp(filepath.Dir(path), ".config-")
	if err != nil {
		return err
	}
	if err := errors.Join(toml.NewEncoder(f).Encode(c), f.Close()); err != nil {
		os.Remove(f.Name())
		return err
	}
	return os.Rename(f.Name(), path)
}

// prompter asks questions before the interface starts.
type prompter struct{ in *bufio.Reader }

func (p *prompter) Say(s string) { fmt.Println(s) }

func (p *prompter) Ask(ctx context.Context, q string) (string, error) {
	fmt.Print(q)
	return wait(ctx, func() (string, error) { return p.in.ReadString('\n') })
}

func (p *prompter) AskSecret(ctx context.Context, q string) (string, error) {
	fd := int(os.Stdin.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return "", errors.New("logging in needs a terminal")
	}
	fmt.Print(q)
	defer fmt.Println()
	defer term.Restore(fd, state) // also when interrupted
	return wait(ctx, func() (string, error) {
		b, err := term.ReadPassword(fd)
		return string(b), err
	})
}

func wait(ctx context.Context, read func() (string, error)) (string, error) {
	type answer struct {
		text string
		err  error
	}
	ch := make(chan answer, 1)
	go func() {
		s, err := read()
		ch <- answer{strings.TrimSpace(s), err}
	}()
	select {
	case a := <-ch:
		return a.text, a.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
