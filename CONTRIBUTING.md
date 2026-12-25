# Working on tuigram

    go run . -demo      # made-up chats, no account needed
    go test ./...
    go test -race ./...
    gofmt -l . && go vet ./...

Some tests need `ffmpeg`, `mpv` or `dbus-daemon`. None of them uses your account.

## Where things are

| Package | What it does |
| --- | --- |
| `main.go`, `background.go` | Settings, login, the lock on the session, the part in the background |
| `internal/chat` | The types everyone shares, and `Backend`: all the interface needs from Telegram |
| `internal/telegram` | `Backend` for a real account, with gotd |
| `internal/demo` | `Backend` with made-up chats, for `-demo` and the tests |
| `internal/cache` | Wraps a `Backend` and keeps files on disk and pictures in memory |
| `internal/ui` | The interface. It only knows `chat.Backend`, never gotd |
| `internal/background`, `internal/notify` | Notifications without a window, the desktop and the tray |
| `internal/stream`, `internal/video`, `internal/audio` | Playing files while they load, with ffmpeg and mpv |
| `internal/photo`, `internal/emoji` | Profile photos, and the list of emojis |
| `internal/secret` | The encryption of secret chats and their files on disk. It knows nothing of the network |
| `internal/keyring` | Keeps their key in the keyring of the desktop |
| `internal/lang` | The translations, one file for each language |

## How the interface works

It's a [Bubble Tea](https://charm.land) program around one `Model`:

1. Keys, clicks, answers and news from Telegram all arrive in `Model.Update`
   (`model.go`) as messages.
2. `Update` changes the model and returns a `tea.Cmd` for anything slow. The
   command runs in the background, and its result is the next message.
3. `Model.View` (`view.go`) draws the window from the model. The messages of the
   open chat are drawn by `conversation.layout` (`messages.go`).

News takes this way: gotd → `Client.handle` → `Backend.Events` → `Model.listen` →
`Model.event`.

## Adding something Telegram can do

1. Add a method to `chat.Backend`, with a comment.
2. Write it in `internal/telegram`. Pass errors from the server through
   `friendly`.
3. Write it in `internal/demo` too, so it can be tried and tested. In the demo,
   write "call me" or "secret" to someone to get a call or a secret chat.
4. Call it from `internal/ui`, mostly with `Model.do`, which runs it in the
   background and reports how it went.
5. Add a key, a menu item, or both, and mention the key in the help.
6. Wrap new texts in `tr` or `trf`, and add them to every file in `internal/lang`.
   A test finds those which are missing.
7. Test it with `setup(t)`, which gives a `Model` on top of the demo.

## Rules worth knowing

- **Never wait in `Update` or `View`**, and never change the model inside a
  `tea.Cmd`: it runs in another goroutine.
- **Text from others goes through `chat.Clean`**, `CleanText` or `CleanLine`
  before it's stored in a `chat` type. Otherwise a message could control the
  terminal.
- **Show the real address before opening a link** from a message (`askLink`).
- **Files from others go to ffmpeg and mpv only with a forced format** and a list
  of allowed protocols, as in `internal/video` and `internal/audio`.
- **Pictures from others have a limit in pixels** which is checked before
  decoding.
- **Nothing from a secret chat may leave it in the open.** `Client.input` refuses
  them, so new methods don't work there unless they ask for it. Their files go to
  `tempFor` and never into the cache, and notifications name nobody.
- What is written to disk is only readable by its owner. `session.json` gives
  access to the account: never log, copy or commit it.
- Comments say why, not what.
