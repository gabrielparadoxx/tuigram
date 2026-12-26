# tuigram

A mouse-friendly Telegram client for the terminal, with video, stickers, polls,
bots and secret chats.

![tuigram in a terminal: a group chat, a video playing, moving stickers, a GIF
search and a picture search](docs/demo.gif)

[Watch the whole demo with sound](docs/demo.mp4). The chats in it are made up.

- **Media in the chat:** photos, albums, stickers, GIFs, and videos with sound
- **Keyboard or mouse:** short keys for everything common, and buttons, menus,
  scroll bars and text selection for the mouse
- **Notifications** with replies, also after you close the window
- **Secret chats** with Telegram's end-to-end encryption, [new and not reviewed
  by an expert](#secret-chats)
- **Your terminal's colors,** dark or light, with an accent of your choice
- **Sixteen languages:** English, Amharic, Arabic, Chinese, French, German,
  Indonesian, Italian, Korean, Polish, Portuguese, Russian, Spanish, Turkish,
  Ukrainian and Vietnamese

It's written in Go with [Bubble Tea](https://charm.land) and
[gotd](https://github.com/gotd/td).

**tuigram is an unofficial app.** It uses the Telegram API and is part of the Telegram
ecosystem, but Telegram doesn't make or check it.

## Install

On Fedora 45 or newer, from
[COPR](https://copr.fedorainfracloud.org/coprs/gabrielparadoxx/tuigram/):

    sudo dnf copr enable gabrielparadoxx/tuigram
    sudo dnf install tuigram

It's updated together with the rest of your system. For now there are only packages
for Intel and AMD computers (x86_64).

On any other Linux, take the `.tar.gz` from the
[latest release](https://github.com/gabrielparadoxx/tuigram/releases/latest), and
`SHA256SUMS` to check it with. On 64-bit ARM, write `arm64` instead of `amd64`:

    curl -LO https://github.com/gabrielparadoxx/tuigram/releases/download/v0.1.0/tuigram-v0.1.0-linux-amd64.tar.gz
    curl -LO https://github.com/gabrielparadoxx/tuigram/releases/download/v0.1.0/SHA256SUMS
    sha256sum -c --ignore-missing SHA256SUMS

It should say `tuigram-v0.1.0-linux-amd64.tar.gz: OK`. If it says `FAILED`, the
download is damaged or was changed: delete it and download it again. If it is fine,
install it:

    tar xzf tuigram-v0.1.0-linux-amd64.tar.gz
    install -Dm755 tuigram-v0.1.0-linux-amd64/tuigram ~/.local/bin/tuigram

If `tuigram` isn't found afterwards, add `~/.local/bin` to your `PATH`.

Or build it yourself. You need Go 1.27.5 or newer:

    git clone https://github.com/gabrielparadoxx/tuigram.git
    cd tuigram
    go build -o tuigram .

Then start it with `./tuigram` in this folder, wherever you read `tuigram` below.

To look around first, `tuigram -demo` has made-up chats and needs no account.

## Log in

1. Get your own `api_id` and `api_hash` at https://my.telegram.org, under
   "API development tools". It takes about two minutes, and only once.
2. Run `tuigram` and enter them.
3. Enter your phone number and the login code, or press only enter and scan a QR
   code with your phone.
4. Enter your two-step verification password, if you have one.

Telegram watches accounts that use unofficial apps, to stop spam. Never use tuigram
for mass messages, and better not with a brand-new number. If your account gets
banned although you did nothing wrong, write to recover@telegram.org.

`tuigram -logout` ends the session, and deletes it and the cached media. **It also
deletes your secret chats,** which exist nowhere else on your side.

## Requirements

tuigram is made for and used on Linux. It also compiles for macOS and FreeBSD,
but nobody has tested it there. It doesn't compile for Windows yet.

These programs are optional:

| Program | Needed for |
| --- | --- |
| `mpv` | Sound, and videos in their own window |
| `ffmpeg` (with `ffprobe`) | Videos, moving GIFs and stickers, recording voice messages |
| `wl-paste` | Attaching a copied picture (Wayland) |
| `zenity` or `kdialog` | Picking files in a window |
| A keyring, such as GNOME Keyring, KWallet or KeePassXC | [Secret chats](#secret-chats) |

To install the two for sound and video:

    sudo dnf install mpv ffmpeg      # Fedora, with RPM Fusion turned on
    sudo apt install mpv ffmpeg      # Debian, Ubuntu
    sudo pacman -S mpv ffmpeg        # Arch
    brew install mpv ffmpeg          # macOS

Fedora's own `ffmpeg-free` leaves out some formats, so some videos may not play.

**Pictures** use the kitty graphics protocol or sixel, and colored blocks
elsewhere. If they look wrong, start with `-images blocks`.

**Icons** need a [Nerd Font](https://www.nerdfonts.com), which kitty includes. If
you see boxes, start with `-plain-icons`.

## Features

**Messages**
- Reply (also to just a part), edit, delete, pin and forward, with or without the
  sender's name
- Bold, italic, struck, code, quotes, hidden text and links
- Mentions, read ticks, and who is typing
- Send later, when someone is online, or without a sound
- Reactions: see them, add yours, take it back
- Jump through the messages that mention or answer you
- Pinned messages: the newest on top of the chat, and a list of all
- Chats open at the first message you haven't read
- See who has read your message, and when
- Polls and quizzes: make them, vote, see the results
- Search in one chat or all of them, also by person, date, or what is attached
- Link previews made by Telegram, so the websites never see you

**Media**
- Videos play while they load, in the app or in an mpv window
- Round video messages play in their circle
- Voice messages: play and record
- A music player with next and previous song, seeking, speed and volume
- Files and albums, and GIF search
- Sticker packs, favorites, search and suggestions

**Chats**
- Groups, channels, forum topics, and comments on channel posts
- Your folders from Telegram, and lists for unread, people, groups, channels and
  archived chats
- Pin chats to the top, and mark them as read or unread without opening them
- Unsent texts are synced with your other devices
- Find people and public chats, join with links, create groups and channels
- Bots: commands, buttons, keyboards, and searching with them (`@gif cats`)
- Profiles with shared media, contacts, blocking, and editing your own profile
- Admin tools: members, rights, titles, mute, ban, invite links, slow mode

**Secret chats**
- Telegram's own end-to-end encrypted chats, meant to work with the phone apps:
  text, photos, videos, files, voice messages and self-deleting messages
- See [Secret chats](#secret-chats) for what they need and don't do

**Desktop**
- Notifications with a photo: open, reply (if your desktop has reply boxes) or
  mark as read
- A tray icon while tuigram goes on in the background
- Shows who is calling, so that you can decline. Answering needs your phone

## Keys

Press `?` in the app for all of them. In secret chats, some do nothing.

| Key | What it does |
| --- | --- |
| `tab` | Next area |
| `ctrl+k` | Jump to a chat |
| `1`–`9`, `F` | Switch the folder, or pick one from a list |
| `n` | New chat or secret chat, or open a link |
| `j` `k` | Move |
| `i` | Write |
| `r` `e` `f` `d` `y` | Reply, edit, forward, delete, copy |
| `+` | React, or click on a reaction to add the same one |
| `@` | Go to the next message that mentions you, or click on `@` |
| `S` | See who has read your message, or click on its `✓✓` |
| `T` | In the chat list: pin the chat to the top. In a chat: its pinned messages |
| `R` | Mark a chat as read or unread |
| `p` | Profile of the chat, or the menu of a secret chat |
| `m` or right click | Everything you can do with a message |
| `o` | Open a photo, video, link or poll |
| `/` | Find a chat, or [search](#searching) the open one |
| `ctrl+f` | Search the open chat, or in the chat list all of them |
| `ctrl+o` | Attach a file |
| `ctrl+e` `ctrl+s` | Emojis and GIFs, stickers |
| `ctrl+r` | Record a voice message (while writing) |
| `ctrl+t` | Send later or quietly, make a poll; in a secret chat its menu |
| `,` | Settings |
| `ctrl+q` | Quit |

With a Russian or Ukrainian keyboard layout, the keys keep their places: `о` moves
down like `j`, and `ctrl+л` jumps to a chat like `ctrl+k`. Text you write isn't
touched.

## Searching

Add filters to the words, or use them alone. All of them have to match:

| Filter | Finds messages |
| --- | --- |
| `from:me`, `from:@name`, `from:anna`, `from:"Anna Maria"` | Of one person. If several people match, you can pick one |
| `has:photo` | With a `photo`, `video`, `file`, `link`, `voice`, `gif` or `music` |
| `after:2025-09-01` | From that day on |
| `before:2025-10-01` | Until the day before, so this and the one above give all of September |

For example `from:hana has:photo after:2025-09-01 beach`.

- Days start at midnight where you are.
- `from:` only works in one chat, as Telegram can't do it for all of them. In
  channels it doesn't work either.
- For all chats, dates need a word or `has:` with them.
- With only a date, or with `from:` between two people, tuigram goes through the
  messages itself, up to 2000 at a time.
- In secret chats everything is searched on your computer.
- To look for the text itself, put it in quotes: `"has:photo"`.

## Settings

Change them in the app with `,`, or in `~/.config/tuigram/config.toml`:

| Setting | Values | Default |
| --- | --- | --- |
| **General** | | |
| `language` | `en`, `am`, `ar`, `de`, `es`, `fr`, `id`, `it`, `ko`, `pl`, `pt`, `ru`, `tr`, `uk`, `vi` or `zh` | that of the system |
| `accent` | A name like `purple`, a code like `"#cba6f7"`, or `terminal` for its cursor color | `purple` |
| `right_to_left` | `auto`, `full`, `words` or `off`, see [below](#arabic-persian-and-hebrew) | `auto` |
| **Chats** | | |
| `link_previews` | `full`, `text` or `off` | `full` |
| `sync_drafts` | `false` keeps unsent texts on this computer | `true` |
| **Desktop** | | |
| `notifications` | `full`, `names` (only who wrote) or `off` | `full` |
| `background` | `quit` (go on after closing), `login` (always, from login) or `off` | `quit` |
| **Files and storage** | | |
| `save_to` | Folder for saved files | Your downloads folder |
| `cache_mb` | Size of the media cache on disk, `0` turns it off | `500` |
| `memory_mb` | How much of it is also kept in memory | `32` |

By default, tuigram goes on in the background after you close it, to show
notifications. `tuigram -stop` stops it, and `background = "off"` turns this off.

### Changing keys

Only in `config.toml`, at the end of the file: the usual key, then the one to press
instead. Restart tuigram afterwards.

    [keys]
    "ctrl+k" = "ctrl+g"
    "j" = "n"
    "n" = "j"
    "?" = "f1"

- A key moves everywhere at once, and nothing is left on the old one. If the new
  key already did something, move that too, like `j` and `n` here.
- Letters, signs, and those with `ctrl+` or `alt+` can be moved, also to `f1`–`f12`.
  Keys like `enter`, `esc` and the arrows stay.
- On a Russian or Ukrainian layout your keys work by their place too. A key moved to
  a letter like `ю` is on that letter.
- The help (`?`) and the hints at the bottom show your keys. Some other texts still
  name the usual ones.

### Using a proxy

Only in `config.toml`, above `[keys]`. It can be a SOCKS5 address, or a proxy link
from Telegram:

    proxy = "socks5://name:password@example.com:1080"
    proxy = "https://t.me/proxy?server=example.com&port=443&secret=…"

All connections to Telegram use it, also in the background. If the address has a
mistake, tuigram doesn't start, rather than connecting without the proxy. Links you
open in the browser don't use it. Whoever runs a proxy can't read your messages, but
sees your IP address and that you use Telegram.

## Secret chats

Start one from someone's profile (`p`), or with a contact from the menu for new
chats (`n`). They have to accept it. In a secret chat, `p` or a click on the name at
the top opens its menu, with the key, the timer for messages which delete
themselves, and more.

- **They live on this computer only.** Your phone and other computers don't show
  them, and nobody can bring them back if the files or the key in your keyring are
  lost.
- **Compare the key.** Pick "compare the key…" and hold it against "Encryption
  key" in their app. If both are the same, nobody is in between.
- **Ending one** removes it and its messages from your list. If they end it, it
  stays readable until you delete it.
- **You need a keyring.** In KeePassXC, turn on its Secret Service. It holds the key which locks the messages on your
  disk. Without one, secret chats stay off.
- **Notifications** say neither who wrote nor what.
- **Videos** load completely before they play.

> The encryption follows Telegram's public description, but no expert has
> reviewed this code. Don't bet your safety on it.

## Not supported yet

- **Some reactions:** paid ones and emojis from packs are shown (as `⭐` and `◈`),
  but can't be added
- **Pinned chats inside your own folders:** `T` pins in the main list
- **Changing your folders:** make and edit them in Telegram's apps
- **Drafts in topics and comments:** kept until you quit, but not synced
- **In secret chats:** sending stickers and GIFs, reactions, edits, forwarding.
  Stickers you get show as text
- **Calls:** you can only decline them
- **Stories**
- **Sending** locations and round video messages
- **Animated stickers** (.tgs) show as a still picture; video stickers move
- **Some bot buttons:** web apps, payments, logging in, starting a search
- **Several accounts**
- **Windows**

## Your data

| Where | What |
| --- | --- |
| `~/.local/share/tuigram/session.json` | Your login |
| `~/.local/share/tuigram/background.log` | Problems of the background part |
| `~/.local/share/tuigram/secret/` | Your secret chats, locked with a key in your keyring |
| `~/.config/tuigram/config.toml` | API details and settings |
| `~/.cache/tuigram/` | Media you have seen, and temporary files |
| `/dev/shm/tuigram-…` | Files from secret chats while tuigram is open, in memory only. macOS has no such folder, so there they are with the other temporary files |
| `~/.config/systemd/user/tuigram.service` | Only if it starts at login |

**Anyone who has `session.json` can use your account.** Don't share, sync or
commit it.

## Problems

**"Telegram has blocked this api_id":** it does that if many people share one. Get
your own (see [Log in](#log-in)), and put it at the top of
`~/.config/tuigram/config.toml`:

    api_id = 12345
    api_hash = "your api_hash"

**Letters show as `▯`:** no font on your computer has them. For rare writing
systems, install more fonts, such as all of Noto (about 400 MB) on Fedora:

    sudo dnf install google-noto-fonts-all

**GIFs stop moving:** they play for at least ten seconds, and only while visible
and while the window has the focus. `a` turns them off or on.

## Arabic, Persian and Hebrew

These are written from right to left, and Arabic letters are joined. Terminals
differ a lot in how much of that they do, so tuigram can do the rest. If words are
backwards, in the wrong order, or their letters apart, press `,`, pick *right-to-left
text*, and take the line that looks right:

| `right_to_left` | What tuigram does | Right for |
| --- | --- | --- |
| `full` | Orders the text and joins the letters | Ghostty, foot, Alacritty |
| `words` | Only orders the words | kitty, unless `force_ltr` is on, then `full` |
| `off` | Nothing | GNOME Terminal, Konsole, and others that do it all |
| `auto` | One of these, by the name of the terminal. `off` if it isn't one of those above | |

- Copying, selecting, searching and sending always use the original text.
- What you are writing isn't ordered, only what is shown.
- WezTerm and iTerm2 have settings of their own for this, so there `auto` does
  nothing. In tmux it may not know the terminal either.

## Languages

tuigram follows the language of your system. To choose another one, press `,`
and pick *language*. Messages are never translated.

- The translations haven't been checked by native speakers yet. They are in
  `internal/lang`, one line for each text, and corrections are welcome.
- Arabic has to be chosen by hand, because it depends on the terminal whether it can
  be read. If it looks wrong, see [above](#arabic-persian-and-hebrew).
- Times and dates you type stay in English, like `tomorrow 9:00` or `7 March`.
  So do some rare errors, those from Telegram itself, and `tuigram -help`.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) explains how the code is laid out, how to run
the tests, and how to add a feature.

**Found a bug?** [Open an issue](https://github.com/gabrielparadoxx/tuigram/issues)
with what you did, what happened, your terminal, and what `tuigram -version` says.
Hide names and messages in screenshots, and never post `session.json` or
`config.toml`.

**Found a security problem?** Please keep it out of the issues, and see
[SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). The libraries tuigram is built from have
[their own licenses](THIRD-PARTY-LICENSES).

The demo video has a shortened clip from *Caminandes: Gran Dillama*, © Blender
Foundation, [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/), and stickers
from [Noto animated emoji](https://googlefonts.github.io/noto-emoji-animation/) by
Google, [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
