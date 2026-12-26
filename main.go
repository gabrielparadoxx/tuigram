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
	"tuigram/internal/keyring"
	"tuigram/internal/lang"
	"tuigram/internal/notify"
	"tuigram/internal/secret"
	"tuigram/internal/telegram"
	"tuigram/internal/ui"
)

// An api_id and api_hash can be built in with
// -ldflags "-X main.apiID=… -X main.apiHash=…". They're empty in our packages, so that
// everyone uses their own.
var apiID, apiHash string

type config struct {
	// APIID and APIHash are only those of the user, see api.
	APIID   int    `toml:"api_id,omitzero"`
	APIHash string `toml:"api_hash,omitempty"`
	// SaveTo is the folder for saved files, empty for the downloads folder.
	SaveTo string `toml:"save_to,omitempty"`
	// CacheMB is the size of the cache. 0 turns it off.
	CacheMB *int `toml:"cache_mb,omitempty"`
	// MemoryMB is how much of the cache is kept in memory too.
	MemoryMB *int `toml:"memory_mb,omitempty"`
	// Notifications is full, names or off.
	Notifications string `toml:"notifications,omitempty"`
	// Background is quit, login or off.
	Background string `toml:"background,omitempty"`
	// LinkPreviews is full, text or off.
	LinkPreviews string `toml:"link_previews,omitempty"`
	// Accent is a color like purple or #cba6f7, or terminal.
	Accent string `toml:"accent,omitempty"`
	// Language is a code like fr, empty for that of the system.
	Language string `toml:"language,omitempty"`
	// RightToLeft is auto, full, words or off.
	RightToLeft string `toml:"right_to_left,omitempty"`
	// SyncDrafts is off to keep unsent texts here.
	SyncDrafts *bool `toml:"sync_drafts,omitempty"`
	// Proxy is an address as telegram.ParseProxy reads it. Without it the
	// connection is direct.
	Proxy string `toml:"proxy,omitempty"`
	// Keys has the usual keys with those to press instead.
	Keys map[string]string `toml:"keys,omitempty"`
}

// api is what to introduce ourselves to Telegram with: the user's own details, or
// those built in. ok is false without any.
func (c config) api() (id int, hash string, ok bool) {
	if c.APIID != 0 && c.APIHash != "" {
		return c.APIID, c.APIHash, true
	}
	id, err := strconv.Atoi(apiID)
	return id, apiHash, err == nil && id > 0 && apiHash != ""
}

func main() {
	useDemo := flag.Bool("demo", false, "try the interface with made-up chats")
	logout := flag.Bool("logout", false, "log out, and delete the session, the secret chats and the cached media")
	images := flag.String("images", "auto", "how to draw pictures: auto, kitty, sixel or blocks")
	plain := flag.Bool("plain-icons", false, "for terminals without Nerd Font icons")
	daemon := flag.Bool("background", false, "show notifications without a window")
	halt := flag.Bool("stop", false, "stop the part in the background")
	version := flag.Bool("version", false, "show the version")
	at := flag.String("open", "", "open a message, as chat:message")
	flag.Parse()
	if *version {
		fmt.Println("tuigram", telegram.Version)
		return
	}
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
	lang.Use("")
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
	return ui.Run(ctx, cache.Wrap(demo.New(), store), ui.Options{Images: images, Cache: store, Settings: ui.Settings{CacheMB: ui.DefaultCacheMB, MemoryMB: ui.DefaultMemoryMB}})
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
	// A mistake here must not lead to a direct connection.
	route, err := telegram.ParseProxy(conf.Proxy)
	if err != nil {
		return fmt.Errorf("the proxy in %s: %w", confPath, err)
	}
	keys, err := ui.ParseKeys(conf.Keys)
	if err != nil {
		return fmt.Errorf("the keys in %s: %w", confPath, err)
	}
	id, hash, _ := conf.api()
	client := telegram.New(id, hash, session, route)
	client.UseSecrets(secretDir(dataDir), secretKey, false)

	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	settings := ui.Settings{SaveDir: conf.SaveTo, CacheMB: ui.DefaultCacheMB, MemoryMB: ui.DefaultMemoryMB, Notify: conf.Notifications, Background: conf.Background, Previews: conf.LinkPreviews, Accent: conf.Accent, Language: conf.Language, RightToLeft: conf.RightToLeft, LocalDrafts: conf.SyncDrafts != nil && !*conf.SyncDrafts}
	if conf.CacheMB != nil {
		settings.CacheMB = max(0, *conf.CacheMB)
	}
	if conf.MemoryMB != nil {
		settings.MemoryMB = max(0, *conf.MemoryMB)
	}
	cacheDir = filepath.Join(cacheDir, "tuigram")
	store, err := cache.Open(filepath.Join(cacheDir, "media"), int64(settings.CacheMB)*1_000_000)
	if err != nil {
		return fmt.Errorf("opening the cache: %w", err)
	}
	tempDir, err := cache.Temp(cacheDir)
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
		if err := forgetSecrets(ctx, dataDir); err != nil {
			return fmt.Errorf("logged out, but couldn't delete the secret chats: %w", err)
		}
		if err := store.Clear(); err != nil {
			return fmt.Errorf("logged out, but couldn't clear the cache: %w", err)
		}
		fmt.Println(lang.T("Logged out."))
		return nil
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, syscall.SIGTERM)
	desktop, noDesktop := notify.Connect(ctx)
	stay := noDesktop == nil
	opts := ui.Options{Images: images, Settings: settings, Keys: keys, Cache: store, CacheDir: cacheDir, TempDir: tempDir, Open: start}
	if noDesktop == nil {
		opts.Notify = desktop
		opts.Raise = func() { notify.Raise(ctx) }
		opts.StartAtLogin = startAtLogin
		opts.QuitAll = func() { stay = false }
	}
	opts.Save = func(s ui.Settings) error {
		conf.SaveTo, conf.CacheMB, conf.MemoryMB, conf.Notifications, conf.Background, conf.LinkPreviews, conf.Accent, conf.Language, conf.RightToLeft = s.SaveDir, &s.CacheMB, &s.MemoryMB, s.Notify, s.Background, s.Previews, s.Accent, s.Language, s.RightToLeft
		conf.SyncDrafts = nil
		if s.LocalDrafts {
			conf.SyncDrafts = new(bool)
		}
		return saveConfig(confPath, conf)
	}

	if _, err := os.Stat(session); errors.Is(err, os.ErrNotExist) {
		in.Say("tuigram is an unofficial app. It uses the Telegram API and is part of the Telegram ecosystem.") // Telegram's rules ask for this
	}
	if route != nil {
		fmt.Println(lang.T("Connecting to Telegram through your proxy… (ctrl+c to stop)"))
	} else {
		fmt.Println(lang.T("Connecting to Telegram… (ctrl+c to stop)"))
	}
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
		fmt.Println(lang.T("tuigram goes on in the background for notifications. To stop it: tuigram -stop"))
	}
	return err
}

// secretKey is what locks the secret chats on disk.
var secretKey = keyring.Keyring{Name: "secret chats"}

func secretDir(data string) string { return filepath.Join(data, "secret") }

// forgetSecrets deletes the secret chats, which are nowhere else, and their key.
func forgetSecrets(ctx context.Context, data string) error {
	dir := secretDir(data)
	had := secret.HasChats(dir)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if had {
		secretKey.Forget(ctx) // useless without them, so it's no problem if it stays
	}
	return nil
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
	if !lang.Known(c.Language) {
		return c, false, fmt.Errorf("the language in %s has to be one of %s", path, lang.Codes())
	}
	lang.Use(c.Language)
	if _, _, ok := c.api(); ok {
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

func (p *prompter) Say(s string) { fmt.Println(lang.T(s)) }

func (p *prompter) Ask(ctx context.Context, q string) (string, error) {
	fmt.Print(lang.T(q))
	return wait(ctx, func() (string, error) { return p.in.ReadString('\n') })
}

func (p *prompter) AskSecret(ctx context.Context, q string) (string, error) {
	fd := int(os.Stdin.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return "", errors.New("logging in needs a terminal")
	}
	fmt.Print(lang.T(q))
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
