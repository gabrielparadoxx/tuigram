# tuigram

A keyboard-driven Telegram client for the terminal, written in Go with
Bubble Tea and gotd.

    go build -o tuigram .
    ./tuigram -demo     # try it with made-up chats
    ./tuigram           # log in and use your own account
    ./tuigram -stop     # stop the part which runs in the background
    ./tuigram -logout   # end the session and delete it

The first start asks for an `api_id` and `api_hash`, which you get at
https://my.telegram.org under "API development tools", then for your phone
number and login code. Sound needs `mpv`, voice recording needs `ffmpeg`, and
attaching copied pictures needs `wl-paste`, and picking files in a window
(`ctrl+o` twice) needs `zenity` or `kdialog`. Press `?` inside the app for all keys.

## Files

- `~/.config/tuigram/config.toml`: the API details and settings
- `~/.cache/tuigram/media`: photos, GIFs, sounds and videos you have seen, up to
  500 MB. Clear it or change its size in the settings (`,`).
- `~/.local/share/tuigram/session.json`: the login. **Anyone who has this file
  can use your account.** Don't share, sync or commit it.
- `~/.local/share/tuigram/background.log`: problems of the background part
- `~/.config/systemd/user/tuigram.service`: only if it starts at login

## Works now

- Chat list with folders, search and profile pictures
- Text, replies, editing, deleting, pinning, read ticks, unread counts, and who
  is typing
- Bold, italic, struck, code, quotes, hidden text and links, shown and written
  (`**bold**`, `__italic__`, `~~struck~~`, `||hidden||`, `[text](link)`)
- Blocks of code, copied with a click
- Forwarding one or several messages (`f`, `v` marks them), also without the
  sender's name
- Searching a chat or all of them (`ctrl+f`), and jumping to what was found
- Bots: their buttons and keyboards, links and answers
- Polls: voting, results, making polls and quizzes
- Sending without a sound or later, and what is waiting to be sent (`ctrl+t`)
- Several files at once, as an album
- Archived chats (`6`, `A` archives), muting (`M`), all chats however many
- Forum topics (`t`)
- Finding people, groups and channels, joining with links, new groups and
  channels (`n`)
- Locations and round video messages from others
- Desktop notifications with the photo of the chat: click to open it, reply right
  there (if your desktop has reply boxes), or mark as read. They can hide the
  text or be off (settings, `,`)
- Going on in the background after closing the window, or from login on, for
  notifications. A paper plane in the tray of your bar shows it: click to open
  tuigram, right click to quit, and a dot says that something is new
- Photos, stickers and GIFs in the chat, enlarged with `o`
- Videos play in the app with sound, starting while they load; `w` moves them to
  an mpv window. Only the parts which are watched are downloaded.
  mp4 files are sent as videos
- Voice messages and music, and recording voice messages
- A player for sounds which stays on screen: pause, skip, click the line to seek,
  speed and volume, also by keyboard while writing (`alt+p`, `alt+,` `alt+.`,
  `alt+s`, `alt+-` `alt+=`, `alt+x`)
- Sending photos and files, emojis, stickers and saved GIFs
- Sticker packs: trending, search, adding and removing; favorite stickers; search
  in your stickers; suggestions when the text is a single emoji
- Profiles with shared photos, videos, files, links and voice messages, groups in
  common, and adding, editing, sharing, deleting and blocking contacts
- Browsing all profile photos (`←` `→`), changing your own photo, name, bio,
  username and birthday (`P`), and the photos of groups and channels you run
- Scroll bars to drag on every list, and key hints which can be clicked
- A folder of your choice for saved files, or another one for a single file
- Clearing and deleting chats, leaving groups, from the profile (right click
  on a chat, or `p`)
- Member lists with admins and their titles
- Admin tasks: rights, titles, mute, remove, ban, invite links, name,
  description and slow mode
- Mouse: buttons next to the text field, `«` and `☰` for the sidebar, the
  folders heading unfolds (it starts folded), right click on a message shows what you can do

Colors come from the terminal: its palette, background, text and cursor color.
The cursor color is used as the accent. Pictures use the terminal's graphics
support; if they look wrong, try `-images blocks`.

The icons need a Nerd Font, which kitty includes. Elsewhere, if you see boxes,
start with `-plain-icons`.

GIFs play for at least ten seconds, only while visible and while the window has
the focus. `a` turns them off.

## Not yet

- Animated stickers in Telegram's vector format (.tgs) show as a still picture;
  video stickers move
- Reactions, and your own folders from Telegram
- Sending locations and round video messages
- Bot buttons which open a web app, pay, log in or use inline bots
- Secret chats and calls

## Development

    go test ./...

`internal/chat` has the shared types, `internal/telegram` talks to Telegram,
`internal/notify` shows notifications and `internal/background` does so without
a window, `internal/cache` keeps media on disk, `internal/photo` prepares profile photos,
`internal/audio` and `internal/video` run mpv and ffmpeg, `internal/stream`
feeds them files which are still loading, `internal/demo` is the fake account and `internal/ui` is the interface.
