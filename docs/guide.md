# TTYloom manual

[Overview](../README.md) · [Account setup](authentication.md)

Manual for **0.19-beta**, checked against the code on **October 5, 2026** and
updated with each change since.

<details>
<summary>Contents</summary>

- [Introduction](#introduction) and [requirements](#requirements)
- [Installation](#installation)
- [Configuration and accounts](#configuration)
- [Windows, conversations and controls](#using-ttyloom)
- [Image and video viewer](#viewer)
- [Cache and synchronization](#cache-and-synchronization)
- [Version and limits](#version-and-limits)
- [Signing out](#signing-out)
- [Troubleshooting](#troubleshooting)

</details>

## Introduction

This manual covers installation, accounts, every configuration option, commands,
mouse controls and keyboard shortcuts on Linux. The amd64 and arm64 binaries
do not need Go. Building from source requires **Go 1.27.4 or newer**.

**TTYloom** is a terminal client for **Telegram, Discord and IRC**, inspired by
**ircii** and **BitchX**: numbered message windows, a status bar and an input
line. The kitty graphics protocol displays photos, stickers, GIFs and video
frames inside Ghostty or kitty; sixel shows them in foot, WezTerm or xterm, and
Terminology draws them itself. Unicode half blocks provide a fallback in other
terminals. It supports message formatting, clickable OSC 8 links and Ghostty
color themes. Each frame goes to the terminal as one synchronized update (DEC
mode 2026), so the screen never shows a half-drawn frame; a terminal without
that mode ignores it. Only the screen rows that changed are sent: a key typed
rewrites the input line, not the screen.

Automated checks run on Ubuntu; the ARM64 binary gets a startup check under
QEMU. These checks do not cover every terminal combination or live account login.

Connect **Telegram, Discord, IRC, or any mix**. Discord and IRC need no
Telegram credentials. IRC takes as many networks as you want. The sidebar and
aggregate view combine networks; `/net` filters them. WhatsApp is planned but
not implemented.

Telegram supports a user account, through QR or phone/code/2FA login, and bot
login through BotFather. Bots only see messages received after login. Discord
uses a user token, from a QR login or from a command you name; bot tokens and
OAuth login are not supported.

## Requirements

- For source builds only: [Go 1.27.4 or newer](https://go.dev/dl/).
- Optional: `ffmpeg` and `ffprobe` for videos, animated WebP, the waveform of
  a voice message or an audio file when the network sends none, and the
  metadata of a video sent with `/send`. Actual GIF files are decoded in Go.
  `ffplay`, part of FFmpeg, plays voice messages and audio files when mpv is
  missing.
- Optional: `mpv` to play videos with sound over the whole terminal, and to
  play voice messages and audio files.
- For source builds with spell checking: Hunspell development files and
  dictionaries. The portable release binaries use `nospell`.
- For Telegram only: an application API ID and hash from
  [my.telegram.org/apps](https://my.telegram.org/apps). Both Telegram user and bot
  modes need them; Discord and IRC do not. See the [account setup guide](authentication.md).

On Debian or Ubuntu:

```bash
sudo apt update
sudo apt install ffmpeg mpv
sudo apt install build-essential libhunspell-dev hunspell-fr hunspell-en-us
```

Install only the optional components you intend to use.

## Installation

### Ready-to-run binary

Download the Linux archive for your CPU (`amd64` for x86-64, `arm64` for ARM64)
and `SHA256SUMS` from [v0.19-beta](https://github.com/govlog/ttyloom/releases/tag/v0.19-beta).

```bash
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf ttyloom_0.19-beta_linux_amd64.tar.gz
cd ttyloom_0.19-beta_linux_amd64
./ttyloom --version
./ttyloom
```

Replace `amd64` with `arm64` for ARM64. Portable binaries omit Hunspell. Keep
the supplied licenses and notices with the binary. `--version` prints the
version, the build id (the first 8 hex digits of the source commit) and the
commit.

### Build from source

```bash
git clone https://github.com/govlog/ttyloom.git
cd ttyloom
go build -trimpath -o ttyloom ./cmd/ttyloom
```

Optionally install it on your command path:

```bash
sudo install -m 0755 ttyloom /usr/local/bin/ttyloom
ttyloom --version
ttyloom
```

With no network configured, the expected result is the Networks box (see
[Networks box](#networks-box)) and a new `~/.config/ttyloom/config.toml`
containing defaults. A source build without release flags reports `dev` for
its version; built in a Git checkout, it also knows the build id of its
commit.

To build without Hunspell or a C compiler:

```bash
CGO_ENABLED=0 go build -trimpath -tags nospell -o ttyloom ./cmd/ttyloom
```

Other optional tools are `wl-paste`/`wl-copy` (package `wl-clipboard`) or
`xclip` for clipboard paste and the image copy of the viewer, and
`notify-send` for desktop notifications.

## Configuration

### Networks box

The first start, with no network configured, opens the **Networks** box;
`/networks` opens it again at any time. It lists, module by module, each
configured network with its state (connected as whom, connecting, stopped) and
a `+ Add …` line when one more can be added: Telegram and Discord while none is
configured, IRC always.

- **Enter on `+ Add …`** opens the page of that network in the box: a short
  guide, and the fields to fill. Telegram: a link to my.telegram.org (Ctrl+O
  opens it), then the api_id and api_hash of your application; the page refuses
  an api_id that is not a number and an api_hash that is not 32 hexadecimal
  characters. Discord: the warning about the terms of Discord, and an optional
  `token_cmd` (empty: the QR code). IRC: the form of `/irc add`. Enter writes
  `config.toml` and connects; Esc goes back to the list. The box does not set
  up a Telegram bot: see [Telegram bot login](#telegram-bot-login).
- **Enter on a network** gives its actions: Connect when it is stopped;
  Disconnect and Log out of the account (Telegram and Discord) while it runs;
  Remove (IRC, after a `y`).

A login prompt or a QR code closes the box; once a network started from the
box is connected, or has stopped, the box comes back with its new state.
Closing the box with no network leaves a line in window 0 that points at
`/networks`. The box does not change the settings of an existing network: edit
`config.toml` for that.

### Configuration file

The default file is `~/.config/ttyloom/config.toml`, or
`$XDG_CONFIG_HOME/ttyloom/config.toml` when that variable is set. The first run
creates it. `TTYLOOM_DIR` overrides the complete configuration directory path.

Edit existing keys. This is a reference example; do not replace a file holding
your credentials with this empty example. Put the `[telegram]` and `[discord]`
sections and the `[[irc]]` tables after all top-level settings.

```toml
api_id = 0
api_hash = ""
bot_token = ""
theme = ""
lang = ""
download_dir = "~/Downloads/ttyloom"
auto_media_max_kb = 5120
images = "auto"
images_hover = false
kitty_images = 48
video_inline_frames = 300
video = "show"
gifplay = "always"
link_previews = true
maps = false
avatars = true
hover = "menu"
separator = true
redline = true
intro = true
screensaver = "0"
sidebar_sort = "recent"
sidebar_split = false
sidebar_autohide = false
sidebar_autohide_delay = "1s"
spell = "off"
spell_quotes = false
sidebar_width = 26
sidebar = "hidden"
members = false
timestamps = true
timestamps_seconds = false
cycle_mode = "next"
multiline = false
bell = true
auto_open_days = 7
aggregate = false
tabs = false
cache = true
cache_messages = 2000
notify = "terminal"
log = false
log_dir = "~/.local/share/ttyloom/logs"
update_check = false
```

| Key | Purpose |
| --- | --- |
| `api_id`, `api_hash` | Telegram application credentials; required only for Telegram. |
| `bot_token` | Empty for a user account; a BotFather token for Telegram bot mode. |
| `lang` | `en`, `fr`, or a fallback chain such as `fr+en`. The first language also selects plural rules. Empty follows the first of `LC_ALL`, `LC_MESSAGES` and `LANG` that is set: French when it starts with `fr`, otherwise English. `/set lang` changes it live and rejects unknown languages. See the Languages table of the README. |
| `theme` | Ghostty theme name. Empty reads the `theme` setting in `~/.config/ghostty/config`; `terminal` uses the terminal’s ANSI colors. |
| `download_dir` | Downloaded media directory. A file someone sends keeps its own name in the folder of its conversation, `<network>/<conversation>/`; a media with no name of its own is named by date, network, chat ID, title and message ID. |
| `auto_media_max_kb` | Automatic download threshold in KiB, from 0 to 524288. **0 disables all automatic downloads of message media**, including unknown sizes; avatars and the pictures of the GIF picker and media browser still load. `/open`, `/view`, `v`, `o` and a click remain explicit requests. |
| `images` | `auto` takes the best the terminal has — kitty graphics, then sixel, then Terminology —, else half blocks; `kitty`, `sixel`, `terminology`, `halfblock` and `off` select an explicit mode. `F4` cycles modes. |
| `images_hover` | Show images in an overlay when hovering over a message, with no reserved image rows in the conversation. `F5` toggles it. |
| `kitty_images` | Maximum number of images retained in the terminal, including GIFs and avatars. The least recently displayed image is released and sent again when needed. |
| `video_inline_frames` | Frames decoded for FFmpeg video playback, at 10 frames per second. Default 300; decoding also has a 200 MiB budget. Change this in the file and restart. |
| `video` | `show`: first frame until `l` starts playback. `hidden`: label only, with `v` and `o` still available. `autoplay`: loop a downloaded video when visible; `s` stops and `l` controls playback. Frame limits still apply. |
| `gifplay` | `always`: every animated GIF on the screen plays. `hover`: only the GIF of the message under the mouse moves, the others hold their frame. `off`: the first frame alone. |
| `link_previews` | Display the preview the network gives of a link: on Telegram its site, title, description and thumbnail; on Discord the title and description of an embed. Off, the label stays alone. `o` or a click on the label asks before it opens the page. |
| `maps` | Fetch OpenStreetMap tiles for a visible Telegram location or an explicit viewer request. Attribution remains visible; the map of each position is kept under `download_dir/maps`, the tiles in the cache directory. Disabled by default because it contacts `tile.openstreetmap.org`. |
| `avatars` | Small profile photos beside names and in the sidebar; kitty graphics only. |
| `hover` | `menu` and `highlight` highlight the message under the pointer; a right click opens its menu. `off`: disable hover tracking. Old boolean values remain accepted. Also controls pointer tracking for sidebar wheel navigation. |
| `separator` | A horizontal rule between messages and the status bar. |
| `redline` | An unread divider after the last read message. It stays in place during the visit and resets when you return to the window or regain focus. |
| `intro` | The demo at start: a 90s demo in ASCII over the chat, until the first key or click. See [Start demo](#start-demo). |
| `screensaver` | The same demo after that long with no key, click, wheel or paste: a Go duration (`60m`, `1h`, `3600s`); `0` turns it off (the default). |
| `sidebar_width` | Width in columns, from 12 to half the terminal width. Drag its vertical border to resize and save it. |
| `sidebar_sort` | `recent`, `alpha` or `unread`. `F7` cycles these orders. |
| `sidebar_split` | Windows list in two sections, channels then direct messages, each in `sidebar_sort` order. The `⊟` of the sidebar header toggles it. |
| `sidebar_autohide` | `true` (`/set sidebar_autohide on`): the sidebar slides away when the mouse leaves it and comes back at the left edge of the screen. See [Sidebar and notifications](#sidebar-and-notifications). |
| `sidebar_autohide_delay` | How long the mouse stays off the sidebar before it slides away: a Go duration (`500ms`, `1s`, `2s`), `1s` by default; `0` slides it away at once. |
| `sidebar` | `hidden`, `chats` or `windows`: the sidebar mode at start. `F2` writes it, so the panel comes back as you left it. |
| `members` | The member box (F3) open at start. `F3` writes it. |
| `spell` | `off`, or installed Hunspell dictionary codes joined with `+`, such as `fr+en_US`. Dictionaries are `.aff`/`.dic` pairs in `/usr/share/hunspell`. Two-letter prefixes resolve to installed dictionaries; `us` is an alias for `en_US`. Misspellings get a red underline. `Ctrl+R` cycles corrections; Enter applies, `i` ignores, `a` adds to `spell.txt`, Escape closes. Right-click a word to correct only that word. |
| `spell_quotes` | Also check quoted lines and fenced code blocks; off by default. |
| `timestamps` | Show a timestamp before each message. |
| `timestamps_seconds` | Include seconds: `15:04:05` instead of `15:04`. |
| `cycle_mode` | `next`: Ctrl+X selects the next window. `last_unread`: visit unread windows in number order, then return to the window you left; use the normal cycle when nothing is unread. |
| `multiline` | Shift+Enter opens an expanded editor. Enter sends and collapses it; Escape collapses it but keeps the draft. Editing a multiline message reopens it. |
| `bell` | Terminal bell for a private message or mention outside the active window, or while the terminal is not focused. A burst rings once, then once more for the last message after 2 seconds; a muted conversation (`/mute`) never rings. |
| `auto_open_days` | Create hidden windows for conversations active within N days on startup; 0 disables this. |
| `aggregate` | Combine open conversations in window 0; `F6` toggles it. |
| `tabs` | One tab per network at the right of the status line, clickable; `F9` turns them on and walks the tabs. Nothing with a single network. |
| `cache` | Save dialogs and recent message history on disk. False disables the history cache. |
| `cache_messages` | Recent messages kept per conversation on disk; a change reaches the disk cache at the next start. Window memory follows it at once, never below 2000 messages. |
| `notify` | `terminal` for native terminal notifications (OSC 777), `desktop` for `notify-send`, or `off`. Same conditions as the bell: a private message or a mention outside the window shown, or while the terminal is not focused; a burst gives one notification at once, then one for the last message after 2 seconds; a muted conversation never notifies. A `desktop` notification escapes `&`, `<` and `>` in its body, so markup from a remote sender shows as plain text. |
| `log`, `log_dir` | Plain-text conversation logs. `/log` toggles one window; `log = true` enables logging for new windows. |
| `update_check` | Off by default: no request. On, each start asks the GitHub API (`api.github.com`), in the background, for the newest release, and window 0 names it when it is newer than the running build. A release build compares versions; a build from source compares the date of its commit with the release. `/set update_check on` checks at once. Window 0 shows the version and build id at start; the build id is the first 8 hex digits of the source commit, also printed by `ttyloom --version`. |
| `[discord] token_cmd` | Command printing the Discord user token. Omit the section to disable Discord; a section without the command logs in by QR code and keeps the token in `discord.token`. |

`[telegram]` accepts `api_id`, `api_hash` and `bot_token` and replaces those
top-level keys as a whole: a key left out of the section is empty. Unknown
settings produce a startup warning. `/set` lists settings that can change
live. Credentials, `cache` and `video_inline_frames` are file settings that
require a restart; `theme` changes with `/theme`, `sidebar` with F2 and
`members` with F3.

The `TG_API_ID`, `TG_API_HASH` and `TG_BOT_TOKEN` environment variables override
file values, a `[telegram]` section included. `/set`, `/theme` and the keys
that write the configuration (F2 to F7, F9) save it, but do not copy these
environment-supplied secrets into it. Saving keeps the keys and tables of
`config.toml` this version does not know (comments are still lost, and the
file comes out with its keys sorted); if `config.toml` no longer parses, for
example after a hand edit while TTYloom runs, a save no longer overwrites it
and the error line names the file.

```bash
chmod 0600 ~/.config/ttyloom/config.toml
TTYLOOM_DIR=/absolute/path/to/existing/config ttyloom
```

That directory must contain `config.toml` and session files directly. When a
destination directory already exists, `mv old_directory destination` nests the
old directory inside it instead of merging its contents. Back up your
configuration before moving it, and review `download_dir` and `log_dir` too.

### Telegram user login

Leave `bot_token` empty and supply your application ID and hash. On startup,
scan the QR code through **Telegram → Settings → Devices → Link Desktop
Device**. The code refreshes when it expires. Complete the 2FA prompt if enabled;
it can also follow a scanned QR code. For phone login, press Enter at the QR
prompt (a number typed first is taken as the phone number), then follow the
prompts.

```text
Phone number (+1…):
Code received:
2FA password:
```

Window 0 reports the connected account and conversation count. The session is
saved as `~/.config/ttyloom/session.json`, with mode `0600`, without encryption.
Later starts reuse it. A session file grants account access: never commit it or
share it. See [detailed Telegram setup](authentication.md#telegram).

### Telegram bot login

Create a bot through **@BotFather** and set `bot_token` in your configuration.
The application API ID and hash are still required.

```toml
bot_token = "YOUR_BOTFATHER_TOKEN"
```

Bots cannot list dialogs or load account history: Telegram rejects
`messages.getDialogs` and `messages.getHistory` for bots. TTYloom only shows
messages received after login; `/chats`, `/history`, `/search`, the
new-conversation box, the GIF picker and the media browser are unavailable.
`/query @user` or `/join @channel` chooses where to send. A bot cannot initiate
a private conversation with a user who has not contacted it. The buttons of
another bot and the polls show, but a bot can neither press the buttons nor
vote; it can create a poll with `/poll`.

Bot sessions use `session-bot.json`, separate from the user session. Switching
modes does not merge identities.

### Discord login

Discord user-token access is unsupported by Discord and can lead to account
suspension. Read the [official policy](https://discord.com/safety/360044104071-Tips-against-spam-and-hacking)
and the [token setup guide](authentication.md#discord).

Add this section once, at the end of `config.toml`, and start TTYloom:

```toml
[discord]
```

A QR code appears over window 0, like the Telegram one. Scan it from the
Discord app (**Settings → Scan QR Code**), confirm on the phone, and TTYloom
is logged in as its own device: the session shows in **Discord → Settings →
Devices** and survives a logout of your browser. The box counts the code down
and does not renew it: Enter, an expired code or a refusal on the phone stops
Discord, and `/discord login` shows a new one. The token is kept in
`~/.config/ttyloom/discord.token`, mode `0600`, next to the Telegram session.
`/discord logout` ends that session on the server and deletes the file.

You may instead keep the token yourself, in a password manager for example,
and name the command that prints it:

```toml
[discord]
token_cmd = "pass show discord/token"
```

The command must print only the token. It runs without a shell, splits on
whitespace and times out after 30 seconds: no pipes, redirections, variable
expansion or shell quoting. Use a wrapper script for a command that needs those
features. Its output is not copied into the configuration, logs or window 0.
A failing command, or one that prints nothing, leaves Discord stopped and is
reported in window 0 with the first line it wrote on stderr; the client starts
all the same. Fix the manager entry, then `/discord login` runs the command
again and connects without a restart. That later run happens inside the raw
terminal: a command that prompts on the tty (a curses pinentry) only works at
start; use a graphical pinentry or an unlocked agent for `/discord login`. With
`token_cmd`, no QR is shown and `/discord logout` only disconnects: the token
is yours.

Sections must follow top-level settings: a plain key written after `[discord]`
belongs to that section. Telegram is optional. With several networks
configured, each one reports its connected account in window 0.

Outside sections, a superscript letter (`ᵗ`, `ᵈ`, `ⁱ`) shows the network of
each chat in the sidebar.
Direct messages use the other person’s name. Server text channels are grouped
by server and sorted by channel name within it. Network and server headers
appear when needed; click a header or use `/fold` to collapse it. A collapsed
header shows unread activity and whether it contains an open window. The state
is saved in `sidebar.toml`. One network without a server needs no section headers.

| Command or key | Effect |
| --- | --- |
| `/networks` | The Networks box: each network and its state, add one, connect, disconnect, log out, remove (IRC). |
| `/hooks` | Hooks: list them; `/hooks reload` reads `hooks.toml` again; `/hooks test <name> <text>` tries one without sending anything. See [Hooks](hooks.md). |
| `/net`, Shift+F2 | Cycle all networks, then each network in name order. |
| `/net discord` | Show Discord in the sidebar and aggregate view. |
| `/net telegram`, `/net irc:libera` | Show Telegram, or one IRC network. |
| `/net all` | Remove the filter. |
| `/discord`, `/telegram` | Network status: not started, connecting, connected as X, or disconnected and reconnecting. |
| `/discord login` | Start Discord again: at once with the token of the QR login, else a new QR code; with `token_cmd`, the command runs again. |
| `/discord logout` | End the session on the server and forget the token file; with `token_cmd`, only disconnect. |
| `/telegram login` | Start Telegram again: at once with the saved session (after a disconnect), else QR, or phone and code. |
| `/telegram logout` | End the session on the server (it leaves **Telegram → Settings → Devices**) and disconnect. |
| `/discord disconnect`, `/telegram disconnect` | Disconnect and keep the session: `login` connects again without a QR. |
| `/irc`, `/irc add`, `/irc connect <name>`, `/irc disconnect <name>`, `/irc delete <name>` | The IRC networks, see [IRC networks](#irc-networks). |

A network whose connection ends with an error (a revoked token, a closed
session) says so in window 0 and is stopped, not the client: `/discord login`
or `/telegram login` starts it again. A network back after a cut (Discord
after a sleep of the laptop) reads the recent page of its loaded windows
again, the current one at once, the others at their next visit: the
messages of the meantime take their place in the window.

Filtering does not close windows. In the sidebar’s window mode, window 0 stays
visible and F2 cycles network filters before hiding the panel. With one network,
`/net` simply reports it.

Available on Discord:

- Direct messages, group DMs and server text/announcement channels.
- Sending, replies, editing, deletion and Discord Markdown.
- Paged history and disk cache, reactions and reaction participants.
- Typing, synchronization of your own read position, attachments, images and
  uploads with `/send`. This is not a read receipt from the other person.
- F3 members, online ones highlighted, at most 200 for a server, from what the
  gateway has sent so far (a first opening can be short). A DM's status bar
  shows online, idle or do not disturb.
- Deleting a DM; deleting a group DM leaves that group.
- Conversation search, and a global search of the ten most recently active
  servers and the ten most recent DMs, one request every 250 ms, within 15
  seconds; a server whose search index is still being built is asked once more.
- Ctrl+G GIF search through Discord's provider (currently KLIPY). Sending a GIF
  posts its page URL; supported received GIFs animate in the conversation.
- The Ctrl+M media browser, and `/away` as an idle status with the message as
  custom status (experimental).

Current limits:

- No threads, forums, voice channels or categories in the list.
- No `/whois`, contact directory or resolution of an unknown Discord username:
  a click on a member in F3 opens only a DM already in the list.
- Unread counts are the mention count, or 1 for something new: Discord gives no
  exact count.
- Custom emojis show as `:name:`; on kitty their image takes the cell of the
  picker. Only the emojis of the current server are offered and sent.
- No other-person read receipts or location cards. Stickers show: PNG ones as
  pictures, APNG and GIF ones playing like GIFs, Discord's own (Lottie) ones by
  their name.
- Leave/report/block actions are hidden where unsupported. Closing a DM window
  only closes the local window. Deleting a server channel conversation is
  unsupported and records a warning in `/debug`.
- No startup sweep of all Discord history. Open a conversation to load its
  history; the disk cache retains what has already been fetched.

Other unsupported actions report their limit in the window.

### IRC networks

IRC needs no bouncer and no helper program: TTYloom connects straight to the
server, as many networks as you like. Each one is an `[[irc]]` table at the
end of `config.toml`, and `/irc add` writes one for you from a form:

```toml
[[irc]]
name = "libera"              # network key: irc:libera
host = "irc.libera.chat"
port = 6697
tls = true
nick = "me"
user = "me"                  # empty = nick
realname = "me"              # empty = nick
nickserv_password_cmd = ""   # command printing the password (no shell, like token_cmd); wins over the next key
nickserv_password = ""       # SASL PLAIN when the server offers it, NickServ IDENTIFY when it offers none at all
password_without_tls = false # true sends the password in clear on a connection without TLS; withheld otherwise
channels = ["#go-nuts"]      # kept by the client: /join adds ("#room key" for a room with a key), /part removes, joined again at start
ignores = []                 # kept by the client: /ignore adds and removes; lines of those masks are dropped
dcc_ip = ""                  # address DCC SEND announces (the public one behind a NAT); empty = the IRC socket's
dcc_ports = ""               # "5000-5010" to pin the DCC ports; empty = any free port
```

The name is the key of the network (`irc:libera`): `/net irc:libera`, a
section of its own in the sidebar headed by the name, superscript `ⁱ` in
front of its chats when the sidebar shows no section headers. A private chat
is a nick, a room a channel. `/join #room [key]` and `/query nick` reach them:
the room is joined, or the private chat made, with its own window in the
sidebar, and it becomes the send target of the window. With several IRC
networks, type them from a window of the network: elsewhere `#room` goes to
every IRC network. The channel list of the table is the memory of the client
across sessions; the disk cache is the scrollback, the server keeps no
history. Because that cache is the only copy, TTYloom keeps it on disk across
`/part`, a leave-the-room or delete-the-chat action, `/clear`, a peer's nick
change or a cache format change: the history plays back the next time the room
or query is opened, and a nick already taken at login (a ghost session, a
quick restart) does not wipe the network's cache. Incoming bold, italic,
underline, strikethrough and monospace codes are kept, colours dropped; the
draft styles (Ctrl+B/I/U) go out as mIRC codes. `/whois`, F3 (NAMES) and `/me`
work: `/me` goes out as a CTCP ACTION and shows as `* nick does`, without
`<nick>`, like the actions received. A reply (`p`) goes out as a plain message
with no quote. Edits, reactions, read receipts, search, GIFs and the media
browser do not exist on IRC. A notice sent to you, by a person or a service
(NickServ), shows as `-nick- text` in your conversation with its sender when
that conversation has a window, and in window 0 otherwise, as do the server
notices, the SASL answers and the invitations; a notice to a room shows in the room as `-nick- text`, and a message to its ops
(`@#room`) shows there marked `[@#room]`. NAMES answers are capped at 10000
nicks, WHOIS and MOTD answers at 10000 lines.

| Command | Effect |
| --- | --- |
| `/irc` | State of each IRC network. |
| `/irc add` | The form: name, host, port, TLS, nick, user, real name, NickServ password. On the hostname field, ← → (or Space) cycle through the well-known networks — Libera.Chat, OFTC, EFnet, DALnet, Undernet, IRCnet, QuakeNet, Rizon, hackint, GameSurge, EsperNet, Snoonet, tilde.chat — and fill host, port, TLS and name; typing gives a host of your own. Tab or ↓ moves to the next field, Shift+Tab or ↑ back, Ctrl+U clears one, Enter saves and connects at once, Escape cancels. |
| `/irc connect <name>`, `/irc disconnect <name>` | Start or stop one network. |
| `/irc delete <name>` | Stop one network, remove its `[[irc]]` table from `config.toml`, close its windows and drop its chats from the sidebar. Its cache directory stays on disk. |
| `/dcc` | DCC offers waiting and transfers running. |
| `/dcc send <nick> <path>` | Send a file straight to that person (DCC SEND), from an IRC window or tab, or with a single IRC network; `/send` in a private IRC chat does the same, without its caption. The rest of the line is the path; double quotes around it are accepted. |
| `/dcc get [nick]` | Fetch the last offer of the window, or of that nick's chat; `o` on the selected file line fetches it too, then opens it. |

DCC goes from client to client over TCP: the sender listens on `dcc_ip` when
it is an address of the machine, else on the IRC socket's address, never on
every interface; it announces `dcc_ip` (or that address) and the port, and the
receiver has 2 minutes to connect. A send is reported as sent only once the
peer has acknowledged the whole file; a peer that closes early or stays silent
for 2 minutes gives an error on the line instead. While it goes, the status
bar shows `sending <file>… N %`, as for a Telegram upload; once sent, the line
is a file line like on the other networks: its menu, `o` and Ctrl+D open the
file from where it was sent (a pasted image, removed after the send, has
nothing left to open). Behind a NAT, set `dcc_ip`
to the public address and `dcc_ports` to a forwarded range. A received offer
shows as a file line in the private chat, labelled with the `ip:port` it
points to (`passive` for a reverse offer); it never downloads on its own.
While it comes, its line shows `loading N %` and the status bar
`downloading <file>… N %`, as for a document on Telegram or Discord; the file
lands in `download_dir`.
An offer pointing to `0.0.0.0`, to loopback (unless `dcc_ip` is itself
loopback), or to a multicast or link-local address is dropped, with a warning
in `/debug`. Reverse offers (a sender behind a NAT) are accepted. No resume, no
DCC CHAT, no DCC to a room.

The usual IRC commands need an IRC context: a window on an IRC chat (or with an
IRC send target), the IRC tab or `/net irc:<name>`, or a single IRC network
configured. With several IRC networks and none of those, the answer says to
type the command from a window of the network or on its tab; with no IRC
network at all they stay unknown commands. Answers land in the window the
command was typed in when it is a window of that network, else in window 0;
server errors go to window 0. A short prefix goes to the generic commands
first: `/i` is `/irc` and `/wh` is `/whois`, while `/who` has to be typed in
full.

| Command | Effect |
| --- | --- |
| `/join #room [key]` | Join a room, with its channel key when it has one; the room is kept in `channels`, with its key (typed again in a room one is already in, the key is saved for the next start), and becomes the send target of the window. |
| `/part [#room] [reason]` | Leave the room, the current one by default: closes the window and drops the sidebar entry, but keeps the history file on disk, replayed when the room is joined again. This is the command other clients call `/leave`; TTYloom only knows `/part`. |
| `/cycle [#room]` | Leave and rejoin the room, the window kept: the way to take ops back. |
| `/topic [#room] [text]` | Show or set the topic. |
| `/nick <nick>` | Change my nick on this network for the session (`nick` in `config.toml` stays); the other networks keep theirs. A taken nick is refused in window 0. |
| `/notice <target> <text>` | Send a NOTICE to a nick or a room. |
| `/invite <nick> [#room]` | Invite a nick into the room. |
| `/names [#room]` | List the nicks of the room in the window, ops `@` and voices `+` marked; F3 opens the same list as a box. |
| `/mode [target] [modes…]` | Show or set channel or user modes, sent as typed: `/mode #room +ntk key`, `/mode #room +b` lists the bans. |
| `/kick [#room] <nick> [reason]` | Kick a nick out of the room; ops only. |
| `/ban [#room] <nick \| mask>` | Ban a mask (mode `+b`); a bare nick becomes `*!*@host` through USERHOST, an unknown nick answers that no such nick exists, a full mask goes out as typed. |
| `/kickban [#room] <nick> [reason]` | Ban, then kick, so that the nick cannot come back before the mode is set. |
| `/who [mask]` | WHO: the users of the room, or those matching a mask such as `*!*@*.fr`. |
| `/whowas <nick>` | The last known identity of a nick that left, to build a ban mask after a quit. |
| `/whois <nick>` | Profile of a nick in an irssi-style box: nick, user@host, ircname, server, secure, actually, loggedin, oper, bot, channels, idle, away. No open chat needed; no answer within 10 seconds gives an error. |
| `/motd` | Message of the day of the server; every connection also shows its MOTD in window 0. |
| `/ctcp <nick> <VERSION \| PING \| TIME \| …>` | Send a CTCP request; the answer comes back as `[ctcp(nick)] …`, and a PING answer gives the round trip in seconds. TTYloom itself answers VERSION, PING, TIME and CLIENTINFO only when asked directly (not through a room), never to an ignored nick, at most 3 at once then one every 2 seconds, and nothing else (USERINFO included). |
| `/quote <raw line>` | Send a raw IRC line as typed, for what the client has no command for. |
| `/ignore [nick \| mask]` | List, add or remove an ignored mask, saved in `ignores`. |
| `/away [message]` | Mark me away on the networks that can (any network, see below); `/away` alone comes back. |

Tab completes the arguments of those commands: the nick or the room where one
is expected, the CTCP names after `/ctcp`, the masks after `/ignore`; a nick
typed at the start of a message becomes `nick: `.

`/ignore` alone lists the masks. A nick becomes `nick!*@*`, a `user@host`
becomes `*!user@host`, and `*` and `?` are wildcards; typing an existing mask
removes it. The list lives in the `ignores` key of the `[[irc]]` table, and a
hand-written entry is normalized the same way. Messages, notices, actions and
CTCP of a matching source are dropped by the network, and so are its JOIN,
PART, QUIT, NICK, TOPIC and MODE lines; the member list still follows them.

From window 0, with a single IRC network, `/whois name` looks the name up among
the contacts first and asks IRC only when nothing matches.

`/away message` marks you away where the network knows how: IRC sends `AWAY`,
Discord goes idle with the message as a custom status (experimental, through the
gateway presence), Telegram has no equivalent. With no network filter (the
`all` tab, no `/net`), every network that can; on a network tab, or after
`/net`, that network only. `/away` alone comes back. The status bar carries an
`[away: message]` segment while it lasts, IRC's answer shows in window 0, and
nothing is announced in the rooms.

### Themes

```text
/theme list catppuccin
/theme Catppuccin Mocha
```

Tab completes names. A theme applies immediately and is saved in `config.toml`.
Theme files are read from `~/.config/ttyloom/themes`, `~/.config/ghostty/themes`,
`$GHOSTTY_RESOURCES_DIR/themes` and `/usr/share/ghostty/themes`, using Ghostty’s
`palette = N=#rrggbb`, `background` and `foreground` settings.

`/theme` without arguments opens a filterable picker. Arrows, the wheel or a
click preview themes live. Enter keeps the choice; Escape restores the old theme.

### Start demo

At start, TTYloom plays a 90s demo in ASCII over the chat: a tunnel, fire, a
glass cube, a torus that changes its shape, copper bars with a sine scroller,
and Matrix rain, each one around the TTYLOOM logo. One effect is picked at
random, then another one comes every 15 seconds. The chat stays visible and
alive behind it: connections and messages go on. Its pictures stay too, on
kitty and Ghostty, dimmed like the chat, with the effects over them.
Sixel and Terminology pictures come back at the end.

The first key or click stops it with a short fade; that key is not typed. A
second key ends the fade at once. A mouse move does not stop it. The demo also
ends by itself when a login prompt, a QR code or a form opens, after 10 minutes
with no key on a terminal that never reports the focus, or when the terminal
cannot keep up (a slow ssh link). It pauses
while the terminal has no focus.

It uses ASCII characters only, in 24-bit colour, on every terminal. To blend
with the chat under the default `terminal` theme, TTYloom asks the terminal for
its colours at start (OSC 10, 11 and 4); on a terminal that does not answer,
the chat goes dark at once, with no fade.

`/demo` plays it again. `/set intro off` turns it off at start; the screen needs
at least 40 × 12.

The demo is also a screensaver: `/set screensaver 1h` (or `60m`, `3600s`) plays
it after an hour with no key, click, wheel or paste, until the next key; a mouse
move is not activity. `/set screensaver 0` turns it off, the default. It never
starts over a login prompt, the image viewer or mpv, and it waits, paused, while
the terminal has no focus. Once it ended, it comes back only after some
activity. Where the terminal reports the focus, the demo plays until a key; the
10-minute limit stays only for terminals that never report it (tmux without
`focus-events`, screen).

## Using TTYloom

### Windows

Window 0 starts as the status window for connections, logs and command output.
Every open conversation has a numbered window.

| Command or key | Effect |
| --- | --- |
| `/window new` | Create a window and switch to it. |
| `/window new hide` | Create a window without switching. |
| Ctrl+X | Next window; with `/set cycle_mode last_unread`, visit unread windows then return. |
| Alt+1…9, Alt+0 | Switch to windows 1–9 or 0. |
| Alt+Left, Alt+Right | Previous or next window. |
| `/win N`, `/win name` | Switch by number or name. |
| `/N` | Switch to any window number, such as `/5` or `/21`. |
| `/window close`, `/close` | Close the current window, except window 0. |
| `/window list`, `/window` | List windows and their activity. |
| F2 | Sidebar: conversations, windows, hidden; window mode also cycles networks. |
| Shift+F2 | Cycle the network filter. |
| Shift+Tab | Give the keyboard to the sidebar, or back to the input line. |
| F3 | Open the member box in the upper-right corner. |
| F4 | Cycle the terminal's images (kitty, sixel or Terminology), half blocks and images off. |
| F5 | Toggle images on hover only. |
| F6 | Toggle aggregate window 0. |
| F7 | Sidebar order: recent, alphabetical, unread. |
| F9 | Tab mode: one tab per network, cycling all → each network → all. |
| Ctrl+R | Spell correction: Enter applies, `i` ignores, `a` adds, Escape closes. |

For example, talk to a contact while keeping the current feed visible:

```text
/query alice
hello alice
/q
```

An incoming message for a conversation without a window creates a hidden
window and adds its activity to `[Act: …]` in the status bar.

#### Tab mode (F9)

F9 turns the tabs on (`tabs = true`) and cycles `all` → each network, in
name order → `all`. They sit at the right of the status line, clickable:

```text
[15:42] [@chris] [2:#go]        [*] [telegram(6)] [discord(5)] [irc:libera]
```

The current tab is highlighted; each network tab carries the unread count of
its windows, pulsing in the mention colour when one of them is hot. `[*]` is
all the networks. The current tab already names the network
of the window shown, so the `[net]` segment of the status line goes while the
tabs are on; when the line is too narrow, whole segments of its left part go
first, from the end (flash message, `[away: …]`, `[Act: …]`, `[img:…]`, …),
the clock, the account and the window always staying, and the tabs go only when
they no longer fit alone. A network tab shows only the
windows of that network, window 0 included: Ctrl+X and Alt+Left/Right stay
inside it, the sidebar and the aggregate view are cut to it, and `[Act: …]`
lists its windows only. It is the same filter as `/net` and Shift+F2.

Alt+1…9, `/win N`, `/N` and a click still reach any window, and the tab follows
the window shown. Coming back to a network tab returns to the last window shown
on that network. `/set tabs off` removes the tabs and makes the window cycle
global again. A single network has no tabs.

### Conversations

| Command | Effect |
| --- | --- |
| `/query name`, `/q name`, `/qu name` | Pin this window's send target to a contact or channel, using an exact name, a prefix or a word inside a name; a name unknown here is asked of the networks that can resolve it (`@username` or a `t.me/…` link on Telegram, a nick or `#room` on IRC). |
| `/join channel`, `/j channel` | Join or resolve a channel/group and pin it as the send target. |
| `/q`, `/j` without a name | Clear the target and return input to this window's usual conversation. |
| `/msg name text`, `/m name text` | Send without switching windows; the line is echoed here as `[msg(name)] text`. `name` must be an exact chat name or a name unique to one prefix; a word found only inside a chat's name is refused with "unknown". |
| `/new`, Ctrl+N | Open the new-conversation picker. |
| `/chats` | List conversations, highlighting unread ones. |
| `/net [network]` | Filter the sidebar and aggregate view; `telegram`, `discord`, `irc:libera`, `all`, or no argument to cycle. |
| `/telegram [status\|login\|logout\|disconnect]`, `/discord [status\|login\|logout\|disconnect]` | One network: its status, a new login (Discord runs `token_cmd` again), a logout (Telegram ends the session on the server) or a `disconnect`, which cuts the connection and keeps the session. |
| `/fold [section]` | Toggle a sidebar section by key, such as `telegram` or `discord:Gophers`, or a displayed-name prefix. No argument lists sections and their collapsed/expanded state. |
| `/mute [name]`, `/unmute [name]` | Mute the conversation of the window, or the one named (exact name or prefix): no bell, no notification and no pulse in the sidebar, even on a mention; its unread count stays, dimmed, in its own line only (not in `[Act: …]` nor in the count of its tab). A section key of the sidebar (the keys of `/fold`, such as `/mute discord:Gophers`; Tab completes them) mutes a whole section instead, a Discord server for example: all its conversations, the ones that come later too, its header dimmed, and a muted server goes after the other servers of its network whatever the sort, however many unread messages it holds; in the windows list its windows take the darkest colour, like the oldest ones. A conversation with that exact name comes first. `/mute` alone in a window with no conversation lists the muted conversations and sections. Saved in `muted.toml` (`chats`, `sections`); the network is not told. A section is known by its name: a server renamed must be muted again. |
| `/hide [regex]`, `/unhide <regex>` | Hide, in every window and on every network, the messages of others whose text matches the regex (Go RE2 syntax, case-sensitive; `(?i)` at the start ignores case): `/hide ^\.\.\.$` hides the messages that are just `...`. A hidden message is not drawn, in its window, the aggregate or a search, and counts for nothing: no unread, no bell, no notification; hooks still see it. Your own messages, service lines and a media with no caption never hide. The messages stay in memory, so `/unhide` with the pattern written as `/hide` lists it shows them again. `/hide` alone lists the patterns. Saved in `hidden.toml` (`patterns`); the network is not told. |
| `/poll [-m] question \| option 1 \| option 2` | Create a poll in the conversation of the window (Telegram, bot accounts included). See [Messages](#messages). |
| `/keyboard [toggle]` | List the keys of the bot keyboard of the conversation, Enter sends one; `toggle` hides its panel or shows it again, as `[⌨]` does (Telegram). See [Messages](#messages). |
| `/menu` | List the commands of the bot of a private conversation, as `[≡ Menu]` does (Telegram). See [Messages](#messages). |
| `/note [text]`, `/unnote` | A local one-line note on the conversation of the window, shown in a red banner at the top like a pinned message — and over one while it is there. `/note` alone shows it, a new `/note` replaces it, `/unnote` removes it. Saved in `notes.toml`; the network is not told. On Telegram and Discord a note belongs to the account that wrote it: another account on the same network does not see it. On IRC it belongs to the network, and a nick change keeps it. |
| `/history N`, `/hist N` | Load N older messages, 50 by default and at most what a window keeps (2000, or `cache_messages` when higher); PgUp at the top also loads older history. |
| `/clear`, `/c` | Clear the current window. Ctrl+L only clears the screen: the lines stay in the history. `/clear` keeps the disk history too: the next write merges the window into the file instead of replacing it. |
| `/rename [target] name`, `/unrename [target]` | Set or remove a local chat/contact alias, saved in `aliases.toml`. It applies to the sidebar, status bar, aggregate view, completion and the DM contact’s displayed name. It is not sent to the network. |
| `/alias [name [text]]`, `/unalias name` | A command of your own: after `/alias ver /ctcp version`, `/ver govlog` runs `/ctcp version govlog` (what follows the name is always appended). A text that is no command is sent to the current conversation (`/alias blop "Blop !!!"`). `/alias` alone lists the aliases, `/alias name` shows one. The name of a command of ttyloom or of a module is refused, and an alias never runs another alias. Saved in `commands.toml` (0600: an alias can hold a password). |
| `/away [message]` | Mark yourself away on every network that can, or on the one of the current tab; `/away` alone comes back. See [IRC networks](#irc-networks). |
| `/help`, `/h` | List commands, keys and options. `/help topic` explains one, including `/help F3` or `/help hover`; Tab completes topics. |
| Text without `/` | Send to the pinned target, or this window's usual conversation. |
| `//text` | Send text beginning with `/`. |

The window command also accepts `/w`; `/theme` accepts `/t`, `/open` accepts
`/o`, and `/quit` accepts `/exit`. Quote names with spaces when using `/rename`,
for example `/rename "Friends - General" General`. `/whois` retains Telegram’s
real contact information.

`/q alice` keeps the current feed visible and routes successive messages to
Alice until `/q` closes the mode. This works in every window, including aggregate
window 0. Incoming activity never changes a pinned target. Each window remembers
its own target across window switches; `[→ @Alice]` in the input prompt names it.
`/j channel` works the same way for channels. Use `/new`, the sidebar, or `/win`
to view the conversation itself. In aggregate mode, clearing the target restores
the default of replying to the last visible conversation. While a name is being
resolved, sends wait and ordinary unsent text stays in the editor.

A message sent to the target from another window is echoed there as
`[msg(alice)] text`, between the *Opening conversation with alice* and *Closing
conversation with alice* notices, and stays in Alice's own conversation; the
echo never enters the history, cache or log of the window. While the mode is
open, Alice's replies show there too, as `*alice* text` (a notice as
`-NickServ- text`), and stay in her conversation; seen there, they count as
read. `/msg alice text` echoes the same way without opening the mode, and her
replies then go to her conversation only.

Tab after `/m `, `/q ` or `/j `, with no letters yet, lists up to 20 targets;
a second Tab expands to up to 100. `/join` completes channels and groups only,
`/query` private conversations only, `/msg` all of them. Online contacts come
first, with one name per chat in the unfiltered list. Command completion cycles alphabetically:
`/ne` → Tab → `/net` → Tab → `/networks` → Tab → `/new`. Unique command prefixes work on Enter
without Tab, for example `/quer alice`; `/qu` is an explicit alias for `/query`
because `/quit` shares that prefix. Exact aliases take precedence when executing.

### Media

| Command or key | Effect |
| --- | --- |
| `/open`, `/open N` | Download if needed and open the newest, or Nth-newest, media with `xdg-open`; a link preview asks before it opens its page. |
| `/set images halfblock` | Select half blocks; `auto`, `kitty`, `sixel`, `terminology` and `off` are also available. |
| `/view [N]`, `v` on a selected message | Open media in the full-screen viewer. |
| `l` on a downloaded video, or a click on the ▶ of its label | With mpv: play over the whole terminal with sound, mpv keys apply, `q` comes back. Otherwise: play in the conversation without sound; press again to pause. |
| Click the ▶ of a voice message or an audio file, or `l` on it | Play it; press again to pause, and again to play on. See [voice messages and audio files](#voice-messages-and-audio-files). |
| Click the wave of a voice message or an audio file | Play it from that point, or seek there in the sound that plays. |
| `s` | Stop playback: a video returns to its first frame, a sound to rest. |
| Click ⏸ or ▶, or ■, in the status bar | Pause or play on the sound that plays, or stop it, from any window. |
| `/set video hidden` | Keep only video labels in the conversation; `show` previews one frame and `autoplay` loops visible downloaded videos. |
| `/send path [caption]` | Send a local file of 2 GB at most. On Telegram, PNG/JPEG goes as a photo, a video or a sound file as a playable media with its ffprobe metadata, other formats as documents; on Discord, as an attachment; in a private IRC chat, by DCC SEND. The path is the first word and the rest of the line is the caption. A path with a space goes in double quotes: `/send "~/my report.pdf" for you`. A double quote inside a name needs nothing special when the path has no quotes around it; a name with both a space and a double quote cannot be sent. Tab completes the path: `~` and relative paths work, a path with a space gets its double quotes, a directory gets its `/` and the next Tab goes on inside it. |
| Ctrl+V | Paste an image through `wl-paste` or `xclip`, then `e` sends it, `l` adds a caption first, `a` or Escape cancels. The prompt opens when the read ends, so an `e` or `l` typed less than 300 ms after it shows is ignored. Plain text goes into the editor. |
| Ctrl+G, `/gif [query]` | Search animated GIF previews: Telegram’s `@gif` bot or Discord’s GIF provider (currently KLIPY). Images must be on (F4). Trends appear immediately; typing searches. Up to 24 previews show at a time, six by four rows; they download three at a time in grid order. Until its preview appears, a cell fills with grey bars as its bytes arrive (a band sweeps it when the size is unknown), stays full while it decodes, and says "waiting" before its turn; a smaller terminal shrinks the previews first, then shows fewer columns or rows. A scrollbar on the right, thicker under the pointer, shows the others: click it or drag its thumb. Only the preview under the mouse, or the one the arrows reached, plays. Arrows, PgUp/PgDn, Home/End, the wheel or the scrollbar move; Enter or a click sends; Escape closes. Tab, or a click on `Stickers` at the top, goes to the Stickers tab. |
| Tab in Ctrl+G, `/sticker [query]` | The Stickers tab of the GIF box, on the same grid. Telegram: your recent and favorite stickers, then your installed packs, each one loaded when the list reaches it (one request at a time, to stay clear of FLOOD_WAIT); typing a word or an emoji asks Telegram for the stickers of that emoji (`joy` finds 😂). Discord: your favorite and most used stickers of the server, then all its stickers; typing filters them by name and tags. Outside a server, or for the stickers of another server, Discord asks for Nitro, which ttyloom does not handle. A Lottie sticker with no still picture is not offered. Enter or a click sends; Tab goes back to the GIFs. IRC has no stickers. |
| Ctrl+M, `/media [media\|gifs\|files]` | Browse the media of the conversation of the window, sent by anyone, newest first: photos and videos, GIFs, or files (Telegram, Discord; not for a bot account). Same grid as the GIF picker: up to six by four, with the same scrollbar; older ones load as you scroll. Tab and Shift+Tab, or a click on a tab, change tab; Enter or a click shows the media in the viewer, where ←/→ go through the list (a file opens with its program); `j` goes to its message, `o` opens it, Escape or Ctrl+M closes. Only the GIF under the mouse plays. A cell shows the small picture the network gives (kept in the cache directory), a small GIF itself, or the name, size, sender and date of a file; a GIF or a media with no small picture downloads to `download_dir`, like the ones of the conversation, when it is under `auto_media_max_kb`. Ctrl+M needs the kitty keyboard protocol (Ghostty, kitty, WezTerm, foot); elsewhere it is Enter, so use `/media`. |
| Ctrl+D, `/files` | Browse the files sent and received in every conversation the disk cache and the open windows hold, by person: documents, photos, videos and audio, not stickers, GIFs nor link previews. The people go on the left, grouped by network, in one list in the aggregate view (F6), cut to the network of `/net`; me comes first for what I sent. The files of the person picked go on the right, newest first, with their date, size, name and conversation. Typing filters the files by name, case and accents aside: `rapport` finds a part of the name, `*.pdf` or `*toto*.gif` a pattern on the whole name (`*` any run of characters, `?` one); Backspace takes a letter back, Escape clears the filter. ↑/↓, PgUp/PgDn, Home/End and the wheel move; ←/→ or Tab go from the people to the files and back, as Enter on a person does. Enter or a click on a file opens its menu (below), with "go to the message" first; Escape or Ctrl+D closes. The box shows what was there at its opening. Opening it also moves the documents still under the names of before to the folder of their conversation. |
| Click the label of a media (not its ▶ nor its wave), right-click a picture | Open the menu of its file: view (a media with a preview), copy the image (a picture: through `wl-copy` or `xclip`), copy its absolute path (OSC 52, like a selection), send it to a conversation, open it with `xdg-open`. "Send to a conversation" opens the new chat box over every network: on the network of the file the network forwards the message, so the receiver sees where it comes from; anywhere else (another network, an IRC nick by DCC, one attachment of several) the file goes up as a file of mine. A file not downloaded yet downloads first, and a failure says so in the window. A left click on the picture still opens the viewer; the label of a map opens the viewer too. |
| `/set auto_media_max_kb 20480` | Raise the automatic download threshold to 20 MiB. |

#### Voice messages and audio files

On Telegram and Discord, a voice message or an audio file shows a player in
its label: `[▶ ▁▂▅█▇▃▁▂ 0:06]`, with the name of an audio file before its
wave. Click ▶, or press `l` on the selected message, to play it; do it again
to pause, and again to play on. Click the wave to play from that point, or to
seek there in the sound that plays. `s` stops. While the sound plays, the
label shows ⏸, the part played lights up and the time counts; the label keeps
its width, so the line does not move. A file not downloaded yet downloads
first, then plays.

While a sound plays or waits in pause, the status bar shows it in every
window: `[⏸ ■ Alice 0:02/0:06]`, with its author, the time played and its
length, and ▶ in pause. A click on ⏸ or ▶ pauses or plays on; a click on ■
stops.

One sound plays at a time: a new one stops the one before, and so does a
video that mpv plays. A sound plays on when you switch windows, and stops
when its message is deleted or ttyloom exits.

The sound plays through mpv, with no video and no window; without mpv,
through ffplay; without either, ▶ opens the file in the desktop player, as
`o` does. When mpv fails to start, a line says why and ffplay plays the
sound. Neither of them reads the keyboard or writes to the terminal. mpv
uses your `mpv.conf` (audio device, volume), but not your mpv scripts.

The wave is the one Telegram sends with a voice message. Otherwise ffmpeg
computes it from the downloaded file, in the sandbox described below;
without ffmpeg the wave stays flat. Discord gives no length for a voice
message or an audio file: with ffmpeg, such a file under
`auto_media_max_kb` downloads by itself, so that its wave and its length
show before the first play; `auto_media_max_kb = 0` turns that off. A sound
with no known length shows `-:--`, and ffplay cannot seek in it.

<a id="viewer"></a>

#### Built-in viewer: zoom, pan and video

Click an inline image, select a message and press `v`, use `/view [N]`, or
open a media from the media browser (Ctrl+M). ←/→ show the media before and
after: in the conversation, in the order of the window, skipping messages
without a picture; from the media browser, in the order of its grid.
Images must be enabled with F4. The viewer works with kitty pixels, sixel,
Terminology and Unicode half blocks. A Telegram photo is shown at up to 800 px in the conversation; the
viewer, `o` and `/open` take its largest size (1280 or 2560 px), downloaded
once to a `_full` file next to the inline one.

| Key or gesture | Effect |
| --- | --- |
| `+`, `=`, wheel up | Zoom in. |
| `-`, wheel down | Zoom out. |
| ←/→ | Previous or next media of the conversation or of the media browser. |
| ↑/↓, Shift+←/→ | Pan the visible area. |
| Hold the left mouse button and drag | Pan with the mouse. |
| `0` | Center and fit to the screen again. |
| `l` on a video | With mpv: play with sound, as in the conversation. Otherwise: start or pause full-screen playback, without sound. |
| `s` | Stop and return to the first frame. |
| `o` | Open the file externally, or, after a question, the web page of a link preview. |
| `c` | Copy the image to the system clipboard (`wl-copy` on Wayland, `xclip` on X11), to paste it in another application. |
| Escape, `q`, or a click without dragging | Close the viewer. |

Zoom ranges from 25% to 800% of the fitted view, by a factor of 1.25 per step.
Other unassigned keys close the viewer. With mpv, `l` gives the whole
terminal to mpv, with sound, until it ends; ttyloom keeps receiving messages
meanwhile. The output follows what the start-up probe found (the `terminal`
line of window 0): kitty graphics (Ghostty, kitty, WezTerm), with shared
memory on a local kitty — faster, but black on Ghostty; then sixel (foot,
WezTerm, xterm with sixel), falling back on text if mpv was built without it;
then text half blocks (`--vo=tct`), in 256 colours unless `COLORTERM` says
`truecolor`. If mpv fails (old version, unreadable file), the
line says so and FFmpeg plays the video instead. FFmpeg playback is silent
and bounded by frame and memory limits; `show`, `hidden` and `autoplay`
control the conversation view. A video already playing in the conversation
(`autoplay`, or the FFmpeg fallback) keeps `l` as pause; `s` then `l` hands it
to mpv.

Photos, stickers (a video sticker plays like a GIF; an animated Lottie one
shows its still picture, or its label when Telegram gives none), GIFs and videos below the
download threshold are fetched into `download_dir`; GIFs animate and a video
shows its first frame. On kitty and Ghostty 1.4, the terminal plays the GIFs
itself: ttyloom sends their frames once, a few at a time, and only controls
play and pause. Videos, and GIFs that would take more than 160 MB of terminal
memory, are sent one frame at a time, as on other terminals. A link preview shows a clickable label (site and title
on Telegram, title on Discord) and a description, with a thumbnail on
Telegram. Only HTTP and HTTPS links, and mailto links without a `?` or `#`
part, are made clickable and passed to `xdg-open`. Larger media stay as labels
until requested. While a media downloads, its label says `loading N %` when
the network gives its size; a document, which never downloads on its own,
also shows `downloading <file>… N %` in the status bar, so a download asked
from another window (`/dcc get <nick>`, Ctrl+D) still shows. An upload shows
`loading` on its line until the network has it; Telegram and IRC show its
percent in the status bar. A file keeps the name its sender gave it, in the folder of
its conversation, `download_dir/<network>/<conversation>/`, with the date of
its message as its time. When another message already holds that name, the
file takes the id of its own message: `report (1234).pdf`. A path separator, a
control character or a bidi override in the name becomes `_`. A photo, a
video, an audio or a GIF keeps its name only when its suffix is the one ttyloom
gives its type, since the suffix steers the decoders; one downloaded before
stays where it is. A document downloaded under the name of its message, before
the names were kept, moves to its new place when it is shown or opened, and
all of them when the file browser (Ctrl+D) opens. A Telegram file reference
dies after a while: a message kept in the cache for weeks may carry a dead one.
Its download then asks the network for the message again, once, and starts
over. `o` and `xdg-open` open the common images, video, audio,
office files, archives, text and PDF at once; another type asks first, and a
launcher (`.desktop`, `.sh`, `.AppImage`, `.run`, `.jar`, `.exe` and the like)
is never opened: copy its path from the menu of its label. Downloads are
created with mode `0600` in `0700` directories.

Image decoding reads the size of an image from its header, before it
decodes, and rejects an image that would take more than 256 MiB to decode: a
50-megapixel photo (8192x6144) loads, and so does an 8K screenshot; a
progressive JPEG over about 31 megapixels or a 16-bit colour PNG over about
29 does not. An image that loads by itself (a line that shows, a download that
lands) must also stay in proportion with its file: over 64 MiB decoded, it
may take at most 128 bytes of memory for each byte of the file. A flat image
of a few hundred KB that claims tens of megapixels is not decoded; its label
says so, and the preview (`v`, or a click) shows it within the 256 MiB.
`o` opens the file with the desktop in all cases. A file refused at decoding
is not downloaded again when the network sends its message again; F4 and the
next start decode it again from the disk. Animated GIF frames over about 1.6
megapixels, or a GIF out of proportion with its file, show their first frame
only. An image or a video
with a side over 32,768 pixels is rejected too, whatever its pixel count. GIFs in the
conversation decode at most 100 frames; the GIF picker at most 40 per preview.
Videos use `video_inline_frames`, capped
at 1,000 frames and 200 MiB of decoded PNG per operation. Off-screen decoded
images are released when the 256 MiB target budget is exceeded, then decoded
again from their files when visible. This is not a cap on total process memory.

Videos, animated PNG, animated WebP and the sound files whose wave ttyloom
computes go to `ffmpeg` and `ffprobe`, C programs that read a file a peer
chose. They run in a sandbox: ttyloom starts
itself again as a small launcher that limits the program (no file written, no
core dump, 64 open files, 10 minutes of CPU, 256 MiB of memory plus 128 MiB per
CPU), sets `no_new_privs` and, where the kernel has Landlock, lets it read only
its own libraries and the one file it decodes. It writes nowhere, and it can
open no TCP connection (Landlock ABI 4 and later) and send no UDP (ABI 10). A
kernel without Landlock keeps the limits and `no_new_privs`; when even those
stop ffmpeg from starting, it runs as before. The mode is chosen once, at the
first video or wave, and one line in `/debug` says which protections are active.
`TTYLOOM_FFMPEG_SANDBOX=off` in the environment of ttyloom turns the sandbox
off. mpv and ffplay are not in it: they run only when you ask. mpv plays a
video with the screen, the GPU and the sound; mpv, or ffplay without it,
plays a voice message or an audio file through the sound output. The Go
decoders of still images and GIFs are not in it either.

Kitty images are transmitted when first visible. At most `kitty_images` stay
in the terminal; least recently displayed images are freed first. Alternating
GIF placements avoid black flashes between frames, and stable placement IDs
avoid retransmitting pixels on a simple terminal resize. Font-size changes
trigger decoding for the new cell size.

With `images_hover` or F5, images take no rows in the conversation. A preview
appears beside the label when space allows, otherwise below or above the
message; it covers the message text only when none of those fits. Hover
tracking must be on (`hover` not `off`).

### Cache and synchronization

The default cache is `~/.cache/ttyloom`, or `$XDG_CACHE_HOME/ttyloom`. With
`TTYLOOM_DIR`, it becomes `$TTYLOOM_DIR/cache`, so separate instances can keep
separate identities. Each network has its own directory: `telegram/`,
`discord/` and `irc:<name>/` for each IRC network, each with `dialogs.gob` and
`history/`. Telegram bots use `telegram/bot/`. The pictures of the GIF picker,
of the media browser and of the custom emojis live in `gifs/`, `thumbs/` and
`emoji/`; at start, those unused for a week are removed, and so are the pasted
images of `download_dir/paste` never sent after a day.

Cached conversations and history appear before the network connects. Recently
active conversations get hidden windows according to `auto_open_days`; other
history loads when a window is opened. PgUp or the wheel at the top loads older
history from the conversation’s network, normally 100 messages at a time. The
disk cache keeps the most recent `cache_messages` per conversation.

After a Telegram user account connects, TTYloom synchronizes conversations
sequentially: up to 200 recent messages on the first pass, then newer messages
on later starts. Requests are spaced by 150 ms. An error is reported and the
pass continues; window 0 shows progress. Discord does not sweep all history on
startup: opening a conversation fetches its history. Bots do not run a history
sync and can cache only received messages. Media under the threshold are fetched
for open conversations.

A cache belonging to another account is detected after login and ignored.
To rebuild a cache, quit TTYloom and move only the affected network’s directory
to a backup. Adjust the path for `TTYLOOM_DIR` or `XDG_CACHE_HOME`:

```bash
mv ~/.cache/ttyloom/telegram ~/.cache/ttyloom/telegram.backup
```

Choose a backup name that does not already exist. Session files remain in the
configuration directory; rebuilding the cache does not log out the account.

### Sidebar and notifications

F2 cycles conversations, open windows and hidden. With multiple networks,
window mode visits each network filter before hiding; Shift+F2 changes only the
filter. F7, or clicking the sidebar title, cycles recent, alphabetical and
unread order. In window mode, window 0 stays first and the windows bound to no
conversation come last, in number order. Sorting changes display order, not
actual window numbers.

The sidebar uses `#` for a group, `&` for a channel, `@` for a person and `*`
for the status window; in window mode the number comes first, right-aligned,
then the marker glued to the name (a Discord `#general` keeps one `#`). In
window mode a name also fades with the age of the last message of its chat:
the text colour under an hour, darker under a day, darker again under a week,
and the dim colour after that (the `terminal` theme has two steps only: under
a day or older). The `⊟` of the header, or `sidebar_split`, puts the windows in
two sections, channels then direct messages; the section rules take no click.
Kitty can show avatars. A long current-chat title scrolls once within the
column, then rests. Drag the vertical border to resize and save the panel
width. A terminal too narrow to leave 20 columns to the messages hides the
panel.

With `sidebar_autohide` on, the panel slides out to the left once the mouse
has been off it for `sidebar_autohide_delay` (one second by default), in five
steps over about 150 ms, and the messages take its columns; it slides back as
soon as the mouse touches the first column of the screen. Only a move brings
it back: a click on that column stays a click on the messages. It stays out
while the mouse is over it, while the menu of one of its lines is open, while
its filter or its keyboard (Shift+Tab) is on, and while its border is dragged.
F2, F7, Shift+F2 and Shift+Tab bring it back too; F2 then keeps its mode, and
the next F2 cycles as usual. The panel stays open for F2 and for the saved
`sidebar` mode while it is away. With no mouse move seen in the session (ssh
without mouse reporting, a tmux that does not pass the mouse) it never slides
away. A focus change moves nothing: the last position of the mouse decides.
Unread activity still shows in `[Act: …]` and rings the bell; a message never
brings the panel back. Kitty avatars of the panel stay in place during a
slide; sixel and Terminology pictures show again once it ends, and nothing
slides under the full-screen viewer.

Click a conversation to open it; click a section header or use `/fold` to
collapse it. With hover tracking enabled, the wheel over the sidebar switches
between already-open windows in sidebar order. It skips headers and unopened
chats, does not wrap, and does not create new windows. Arriving in a hidden
pre-opened window loads its history, marks it read and refreshes the member box
just as a click or keyboard switch would.

The keyboard follows the pointer: over the sidebar, typing filters its list
instead of the draft; Shift+Tab gives the keyboard to the sidebar, or back to
the input line, without the mouse. The filter ignores case and accents, keeps
the lines whose name contains the text, underlines it in each name, and shows
under the sidebar title as `filter: fa`; folded sections open while it runs. ↑
and ↓ move a cursor, which starts on the first line left. Enter opens the line
under the cursor, drops the filter and gives the keyboard back to the input
line, so the next message goes straight to that chat. Escape drops the filter
and gives the keyboard back too, and so does the wheel; a click on a line does
the same as Enter. It works in both sidebar modes, conversations and windows.

The `+ new message` row, `/new` or Ctrl+N opens a live-filtered conversation
picker. Telegram contacts and local chats appear immediately; at least three
characters or `@` adds Telegram network search. Enter or a click opens a window.

Right-click a sidebar row for available actions such as close/leave, report or
block, delete, information and search. Availability depends on the network.
"Leave the room" and "delete the chat" close the window and drop the sidebar
entry, keeping the history file on disk on IRC. Destructive actions ask for
confirmation with `y`; another key cancels, and a `y` typed less than 300 ms
after the question is also read as a cancel (it does not confirm a `d`+`y`
typed in quick succession on a selected message). Members
have a similar context menu.

F3 opens the member box: contact and presence for DMs, members with admins
marked `★` and online members highlighted in groups, subscriber count for
channels, IRC operators and voiced users included. Click a member to open a
DM (on Discord, only a DM already in the list); right-click it for its menu;
click `[x]` to close the box.

The message scrollbar supports clicking to jump and dragging to scroll. Its
track highlights under the pointer, and its thumb becomes a solid block during
mouse interaction. The status bar lists background activity as
`[Act: 2(3),5(1)]`: window number and unread count. A click on one goes to its
window, on its first unread message, lit for 2 seconds, and reads it (on the
message that got a reaction, when one waits there). Window 0 shows with no
count and in the plain colour when it only received lines nobody waits for
(connected, disconnected — the status bar says it live —, chats loaded, sync,
MOTD, notices of the server, SASL login); errors, invitations and notices
from people count as usual.
Private messages and mentions
(on IRC, your nick as a word: `chris: hello`) can trigger the bell when their
window is not shown or the terminal is not focused; `/set bell off` disables
it. Desktop or terminal notifications follow the same rule and `notify`. A
burst merges: one alert at once, then one for the last message after 2
seconds. `/mute` silences one conversation, or a whole section of the sidebar
(a Discord server).

A window holding an unread private message or a mention of you is hot: its
`(N)` counter takes the mention color, in bold, and pulses once a second, in
`[Act: …]`, on the tab of its network and in the sidebar list of windows.
Visiting the window clears it.

### Aggregate window 0 and search

F6 or `/set aggregate on` combines open conversations in window 0. Each message
includes its conversation name, for example `12:01 [alice] <alice> hello`.
Typing replies to the conversation of the last displayed message; the prompt
shows the target. While the terminal has focus, displayed messages are marked
read on their network. Discord synchronizes your read position without exposing
other people’s read receipts.

Ctrl+F starts local search. Typing searches the window as you type, without
case or accent sensitivity: matches are highlighted, the view goes to the
newest one, and the status bar shows the current/total count. Enter moves to
the previous match, Ctrl+N to the next, and Escape closes search.

Press Ctrl+F again for global search. Telegram searches the account; Discord
searches the ten most recently active servers and the ten most recent DMs,
within 15 seconds; IRC has no search. The `/net` filter limits the networks queried. Not
available when every network is a bot account. After a 300 ms typing delay,
results from participating networks are merged newest first, with up to 50
results per backend. Use arrows, the wheel or a click to select; Enter opens
the conversation at the message. Ctrl+F returns to local search; Escape closes.

### Drafts, focus and logging

Each window keeps its own draft across window switches. `/me text` sends an
action, `* name text` in italics; on IRC it goes out as a CTCP ACTION and shows
like the actions received, without `<nick>`, its Ctrl+B/U styles kept.
`/shrug text` (or `/shrugs`) sends the text followed by `¯\_(ツ)_/¯`, escaped
on Discord so that the arm stays.

The conversation shown when you quit comes back at the next start: its key is
kept in `last.toml`, next to `config.toml`, and it opens again once its network
has listed its chats, unless you already went to another window. Closing the
terminal or a `kill` quits like `/quit`: the cache and `last.toml` are written.

When the terminal loses focus for more than 1.5 s, the status bar shows an away
marker, read acknowledgments pause and unread counts increase even in the
current window; a quicker switch and back changes nothing.
Returning to the window marks visible messages read, and on Telegram the
reactions to your messages and the mentions of you too (the phone drops its
badges). Bell and notifications
depend on absence or activity in other windows.

`/log` toggles conversation logging; `/log on` and `/log off` set it explicitly.
Plain-text lines go to `<log_dir>/<title>-<network>-<id>.log`, for example
`2026-09-05 12:01 <alice> hello`. The title is capped at 40 characters; network
and chat ID distinguish similar titles. `[log]` appears in the status bar.
Renaming a conversation starts a new filename; previous logs keep their names.
Logs contain private conversation content.

```text
/search invoice
```

Server search works for Telegram and Discord, with up to 50 results in a
separate search window bound to the conversation. Selection, reply, reactions
and editing work there. Enter on a selected result, or `g`, jumps to the real
conversation. `/close` closes the search window.

```text
/whois alice
```

Telegram contact information can include name, username, id, phone, bio, last seen
and common chats. With no argument, `/whois` describes the current private
conversation. A DM status bar can show presence such as online or last seen.
Discord does not support `/whois`.

`/debug` replaces window 0 with the in-memory diagnostic log. F6 or switching
windows leaves it. Library warnings appear there; errors also remain visible
in window 0. This diagnostic view does not write a disk log.

Received code blocks have a vertical border. Opening an unread conversation
positions the view at the unread divider when enabled. Typing indicators are
sent at most once every five seconds.

### Messages

Select with Alt+Up/Down or a click outside links and images. The message gets
a selection marker; the keys below act on it. Click it again or press Escape
to deselect. Hover highlights the message under the pointer without selecting
or shifting text.

A right click on a message opens its context menu at the pointer: the quick
reactions the chat allows on the first row (click one to toggle it), then the
actions of the message — go to the quoted message, the buttons of a bot, the
vote of a poll, reply, forward, react, pin or unpin, copy, info, open, view,
play — with edit and delete last. The entry under the pointer is
the current one; Enter or a click runs it, any other key closes the menu.
The quick reactions, like the reaction picker, start with the reactions your
account uses most: on Telegram the quick bar of the official apps, on Discord
your favorite emojis then your most used reactions (both synced with your
phone), read again at each connection.
Double-click a message to toggle 👍 (or the first reaction the chat allows).
Clicking any reaction below a message also toggles it.

When someone else reacts to one of your messages on Telegram or Discord, in a
conversation you are not looking at, the reaction shows at the end of the
conversation's sidebar line and next to its window in `[Act: …]` (`5🔥`,
`5(3)🔥`), and a notification follows the `notify` setting, without the bell:
`#room · Eve` / `🔥 « the start of your message »`. A custom emoji shows as ⭐.
Going to the window shows the message that got the reaction, lit for 2
seconds (loading it when it is older than the page shown), and clears the
mark. At start-up the
Telegram list only says which conversations hold unread reactions, not which:
they show 👍 until visited. A muted conversation keeps a dimmed mark and sends
no notification.

The buttons a Telegram bot puts under its message show as a grid under it,
each button on a background of its own, the grid only as wide as its longest
label needs, 12 rows at most, then a `… N more` line that lists them all, as
`b` does. A click presses the button: the press goes to the bot, and the
button stays in reverse video until the bot answers, 10 seconds at most. The
answer shows in the status bar; an alert also stays as a line in the window.
A link button asks before it opens and names its address; a link in an
answer is shown in the status bar, never opened. A copy button copies its
text, a profile button opens the private conversation of its user when it is
among your conversations. The pointer on a button lights that button, not
the whole message, and shows its whole label, or the address of a link. Web
apps, games, payments and buttons behind a password are drawn dimmed: a click
on one only says it is not supported. A bot account sees the buttons but
cannot press them.

A Telegram bot can also send a keyboard with its message. Its keys show in a
panel between the messages and the status bar, a third of the message area at
most: the wheel over the panel scrolls a taller keyboard, and past 12 rows a
`… N more` line lists every key. A click on a key sends its label to the bot,
as a message of yours. The panel shows the newest keyboard of the conversation
until the bot sends another one or takes it back.
`[⌨]` before the prompt hides the panel and shows it again; a keyboard for one
use hides once a key is pressed, and the next keyboard of the bot shows.
`/keyboard` lists the keys, and Enter sends the one chosen; `/keyboard toggle`
does what `[⌨]` does. A key that asks for your phone number, your location or a
web app is drawn dimmed and only says it is not supported. When a bot asks for
a reply and its message comes in the window shown while nothing is typed, the
input replies to that message, as `p` does.

In a private conversation with a bot, `[≡ Menu]` before the prompt lists the
commands of the bot, each with its description; Enter or a click sends the one
chosen, `/start` for example. `/menu` opens the same list. A bot whose menu
button opens a web app, with no command, shows `[≡ Menu]` dimmed: ttyloom cannot
show a web app, and a click says so.

A Telegram poll shows under its message: `📊` and its question, then one line
per option. Before your vote, each option has a box, `( )`, or `[ ]` for a
multiple choice, and the last line counts the votes. A click on an option
votes for it; on a multiple choice it checks or unchecks the box, and a
`[ Vote ]` line sends the boxes checked. `x` on the selected message, or its
right-click menu, does the same from the keyboard: one entry per option, and
on a multiple choice Enter checks the option and leaves the list open, until
its last entry, “Vote”. After your vote, or once the poll is closed, each
option shows a bar, its count and its share, ✓ on your choices; while the
poll is open, `x` then offers “Retract my vote”, which takes your vote back.
A quiz shows its right answer and your wrong one in colour, with its
explanation, and its answer is final.
The counts move as Telegram sends them, never before; a bot account sees the
polls but cannot vote.

```text
/poll -m Pizza tonight? | Margherita | Calzone | Four cheese
```

`/poll` creates a poll in the conversation of the window: the question, then 2
to 10 options, each after a `|`; `\|` writes a `|` in the question or in an
option, and `-m` at the start allows several answers. The poll shows at once,
like a message on its way, and a refusal of the network shows as a failed
send. There is no quiz and no duration (`-d` is refused), and a poll cannot be
closed from ttyloom. `/poll` is Telegram only, bot accounts included: Tab
does not offer it on Discord or IRC, and typed there it says so.

A deleted message shows
the "(deleted)" marker alone: a click on it reveals the content the cache
still holds, the next click hides it again.
The active mouse area controls the wheel: sidebar navigation over the sidebar,
history scrolling over messages. `hover = "off"` disables hover tracking and
sidebar wheel switching; normal message scrolling remains available.

| Key | Effect |
| --- | --- |
| `e` | Edit your message; Enter sends, Escape cancels. |
| `d` | Delete your message after confirmation. |
| `p` | Reply to the selected message. |
| `f` | Forward the message to another conversation of the same network (Telegram, Discord): the new chat box opens on that network only, Enter forwards and opens the conversation. The receiver sees where it comes from. A Discord private conversation must already be in the sidebar. |
| `r` | Choose a supported reaction; choosing it again removes it. Telegram chats can restrict the available set; Discord takes any emoji, so the picker is the whole table with the search, and `:name:` sends a custom emoji of the server. |
| `n` | Pin the message in its conversation, or unpin it when it is already pinned (Telegram, Discord; a Discord server needs the Manage Messages right). The newest pinned message shows in a red banner at the top of the window; a click on the banner jumps to it, and `/note` puts a local line in the same banner. |
| `i` | Show message details: dates, ID, views, reaction participants and, where supported, read receipts. |
| `o` | Open the message’s media externally; a link preview asks before it opens its page. |
| `v` | Open the built-in full-screen viewer. |
| `l`, `s` | Play/pause a video, a voice message or an audio file, or stop it (a video goes back to its first frame). |
| `c` | Copy message text through OSC 52. |
| `g` | Jump to a quoted message, or from a search result to its conversation. Clicking the quote does the same; missing surrounding history is loaded. |
| `b` | List the buttons of a bot under the message; Enter or a click presses one, as a click on the button does. |
| `x` | Vote in the poll of the message: one entry per option, Enter votes, or on a multiple choice checks the option, and “Vote” sends. After your vote, “Retract my vote” takes it back (not in a quiz). |
| Escape | Deselect. |

Up on an empty input edits your last message when no other editing/selection
mode is active. Drag with the left button to select text: the selected cells
show in reverse video, and the release copies them through OSC 52, with "copied
to the clipboard" in the status bar. The selection takes the text alone, never
the time, the `<nick>` or the indent of a message, nor reactions or images,
across as many lines and messages as the drag covers. Hold the pointer on the
top or the bottom row of the message area to scroll that way while there is
more to see; older history loads at the top, as with PgUp. Lines cut by the wrap
join back; line breaks and message boundaries stay breaks. It works the same in
window 0, on system lines and in `/help`.

On Telegram, outgoing messages show sent and read markers, and incoming
messages distinguish unread from read. `i` can show who read a group message,
subject to Telegram’s privacy and server limits. These other-person read
receipts are unavailable on Discord and IRC.

Editing starts with the message’s text, without reconstructing its original
formatting. Complete triple-backtick fences work when sending and editing;
restore their delimiters to retain a code block. Discord interprets its Markdown,
while ordinary Telegram input is not a full Markdown editor. A reply takes
precedence over sending a fenced/code-block paste. The Ctrl+B/I/U styles go out as
Discord Markdown, Telegram entities or mIRC codes, on a new message, an edit or `/me`
(which stays italic under them); a reply or a code-block paste drops the
toggles and goes out plain.

### Input line

| Key or gesture | Effect |
| --- | --- |
| Left/Right, Home/End, Ctrl+A/E | Move the cursor; Home/End and Ctrl+A/E apply to the current line in the expanded editor. |
| Ctrl+Left/Right | Move by word. |
| Ctrl+K, Ctrl+W, Alt+Backspace | Delete to the end of the line, or the previous word. In the expanded editor Ctrl+K deletes to the end of the current line only; at the end of a line it joins the next line. |
| Ctrl+B, Ctrl+I, Ctrl+U | Toggle bold, italic, underline at the cursor: what follows takes the style until the same key comes again, and the styles stack (Ctrl+U then Ctrl+I: underline+italic). The status bar shows the styles open at the cursor, `[bold+underline]`; Backspace on a toggle takes it back. Ctrl+I needs kitty keyboard support (Ghostty, kitty, WezTerm, foot): elsewhere it is Tab. |
| Ctrl+T, `/emoji` | Search the emoji picker; arrows or a click choose, Enter inserts, Escape closes. Recent choices are saved. In a Discord channel the custom emojis of the server come first, searched by name, inserted as `:name:`; kitty shows their image in the grid. |
| Up/Down | Input history, or vertical movement in the expanded editor. Up on empty input can edit the last sent message. |
| Ctrl+Up/Down | Walk my messages in edit mode: from an empty input Ctrl+Up edits the last one, each Ctrl+Up goes one message of mine up, Ctrl+Down one down; past the newest the edit is left and the input emptied. A draft is never replaced. |
| Shift+Enter, Alt+Enter | Insert a line break. Shift+Enter needs kitty keyboard support; Alt+Enter is the fallback. With `multiline` enabled, open the expanded editor. |
| Enter, Ctrl+Enter | Send the draft. |
| Tab | Complete commands, chats (after `/query`, `/join`, `/msg`, `/whois`, `/rename`, `/unrename`, `/mute`, `/unmute`, and in a message: from the start of any word of a title, `@username` too), the nicks of an IRC room (a nick at the start of a message becomes `nick: `), windows, settings and their values, themes, help topics, `/send` paths, and the arguments of `/log`, `/media`, `/net`, `/fold`, `/irc`, `/telegram`, `/discord` and the IRC commands. Several names left and nothing more to add: Tab lists up to 20 of them in the window, a further Tab up to 100; Escape removes those listings. |
| PgUp/PgDn | Scroll history. An image cut by the edge of the window shows its visible part, so the scroll moves line by line over it. Scrolled up, a pill `↓ last message` at the bottom right of the messages brings back to the end on a click. |
| Ctrl+L | Clear the window like a terminal `clear`: the lines stay in the history, Page Up or the wheel brings them back. |
| Ctrl+C, `/quit`, `/exit` | Quit. |
| Wheel | Scroll three message lines; at the top, load history. Over the sidebar with hover tracking, switch existing windows. Over the keyboard panel of a bot, scroll its keys. |
| Click a link | Open it with `xdg-open`; a masked link, or the label of a link preview, asks "Open `<url>`?" first when its visible text is not its target. A plain link still opens at once. |
| Click an inline image | Open the viewer. Shift+click keeps the terminal’s own selection behavior where supported. |
| Ctrl+V | Paste an image with a confirmation prompt, or text into the editor. |

Long output from `/chats`, `/theme list`, `/help` and `/window list` is paged.
Space or Enter shows the next page; `q` shows all; Escape abandons the rest.
The wheel shows all output and returns scrolling control.

Pastes over 64 KiB are rejected, and a pasted tab becomes four spaces.
Multiline paste asks before sending: `e` sends it as text, `c` as a code block,
`a` or Escape cancels. In the expanded editor the same keys insert it, as text
or as a code block, into the draft; while you edit a message, the paste goes
into the text with no question. An `e` or `c` typed less than 300 ms after the
question shows is ignored: Ctrl+V reads the clipboard in the background, and a
key typed meanwhile is not an answer.

Typing `@` opens member suggestions, IRC operators and voiced users included.
Arrows or the wheel choose, Tab, Enter or a click inserts, and Escape closes.
The `@username` is inserted and sent (on IRC the bare nick), without the `★`
admin mark or the `(me)` suffix the box shows; a member with no username is
inserted as `@Name` and sent as a mention by id, so the person is notified all
the same. In a Discord server, the `@username` of a member that ttyloom has
seen goes out as a mention by id too, typed by hand or inserted: Discord
leaves a plain `@username` as text. Spell correction and mention completion
work without leaving the conversation.

Typing `:` then a letter opens emoji suggestions, with their shortcode:
GitHub and Slack ones (`:+1:`, `:tada:`, `:joy:`) and one made from each
Unicode name (`:thumbs_up:`, `:flag_france:`). The text typed matches the start
of a shortcode or of one of its words; an exact shortcode comes first, then
your recent emojis, and on Discord the custom emojis of the server lead. Tab,
Enter or a click inserts the emoji, and Escape closes. With a single letter,
Enter sends the line as typed unless you chose with the arrows, so `:D` and
`:P` stay text smileys. Typing the closing `:` of a whole shortcode (`:fire:`)
turns it into the emoji at once. The box does not open in a command line, after
a space, or on `:)`, `12:30` or a URL.

```text
/set
/set timestamps off
```

`/set` lists live settings; `/set key value` changes one and saves it.

### Hooks

A hook runs a program when an incoming message matches its filters — a
network, a chat, a kind of chat, a sender, a pattern, a mention — and its
output can be sent as a reply, put in the input line, shown in the window or
ignored. Hooks live in `hooks.toml`, next to `config.toml`; TTYloom never
writes that file. `/hooks` lists them with their counters, `/hooks reload`
reads the file again, `/hooks test <name> <text>` tries one without sending
anything. The file, the variables, the guards and four examples:
[Hooks](hooks.md).

## Version and limits

This manual describes **0.19-beta**. See the [changelog](../CHANGELOG.md) and
the [planned work](../TODO.md).
Videos have sound only through mpv. Portable binaries omit Hunspell. Discord threads,
forums, voice and bot tokens are not supported; IRC has no server history, no
DCC resume and no DCC CHAT; WhatsApp is not implemented. One configuration
directory holds one account per network. Use separate `TTYLOOM_DIR` paths for
separate instances.

## Signing out

`/telegram logout` and `/discord logout` end the session on the server from
inside TTYloom; the Discord one also deletes `discord.token`. To remove local
Telegram sessions by hand, quit TTYloom first:

```bash
rm -f ~/.config/ttyloom/session.json ~/.config/ttyloom/session-bot.json
```

Adjust the path if you use another configuration directory. A user account will
ask for login again; a bot can reconnect while its token remains configured.
Deleting a local file does not revoke another copy. Use **Telegram → Settings →
Devices** to terminate the server-side session when necessary.

Removing an `[[irc]]` table forgets that network; its NickServ password
lives in `config.toml` (mode `0600`) and nowhere else. Removing `[discord]`
disables Discord in TTYloom but leaves `discord.token`: run `/discord logout`
first, or delete the file. Revoke an exposed token through
Discord account settings. The [authentication guide](authentication.md) covers
session and credential handling in more detail.

## Troubleshooting

### The Networks box opens after moving directories

TTYloom starts on the Networks box, as at a first start, when the `config.toml`
it reads holds no network. The active file must contain your credentials
directly in the configuration directory, not inside a nested folder created by
`mv`. Start with `TTYLOOM_DIR=/absolute/path/to/config ttyloom` to select the
intended directory. Do not attach a complete configuration to a public issue.

### Viewer controls or videos do not respond

Enable images with F4, open the media with `v`, and wait for the download before
using the wheel or `+`/`-`. Hold the left button to pan: a click without dragging
closes the viewer. For videos, install `ffmpeg` and `ffprobe`, then press `l`.
FFmpeg playback has no audio: install `mpv` for sound.

### Spell checking stays disabled

Portable archives use `nospell`. Build normally with Hunspell, install the
dictionaries, then try `/set spell fr+en_US`. Installing dictionaries alone
does not add Hunspell support to a `nospell` executable.

### Window 0 fills with warnings

Library warnings belong in `/debug`; errors still appear in window 0.
The debug view can show `FLOOD_WAIT` or peer-resolution warnings. A flood wait
pauses the Telegram requests that can wait — name resolution, the history
sync, `/search`, the media browser, member lists, read marks and typing hints —
for the interval Telegram asked, with one `FLOOD_WAIT … network lookups held`
line in `/debug`. It does not mean that credentials are missing.

### Alt+A does not work

Alt+A is an old shortcut of the aggregate view, and desktop environments may
intercept Alt+letter combinations. Use F6, the supported shortcut.

### Reaction unavailable here

Telegram has a supported reaction set that each chat can restrict. The picker
offers permitted reactions. Some common emojis, such as 😂, are not in the set:
Telegram refuses them as reactions. In Saved Messages, reactions are tags and require
Telegram Premium; the client reports that restriction when applicable.

### Images use half blocks in Ghostty

TTYloom probes the terminal at startup. If a multiplexer does not relay the
kitty graphics response, it falls back to half blocks. This depends on the
terminal and multiplexer configuration. Try Ghostty or kitty directly to
isolate the cause. The startup diagnostic line reports cell dimensions, graphics
support, keyboard support and the selected image mode.

If graphics support is true but the cell size is `0x0`, the terminal may not
have supplied dimensions yet. Resizing supplies them and restores the selected
mode, with visible media decoded again. F4 can also change mode manually.

### Sixel and Terminology images

The probe reads sixel support in the answer to DA1 (attribute 4) and
recognises Terminology by its answer to DA3; the `terminal` line of window 0
shows both. Sixel needs the cell size in pixels, which foot and xterm give
through the terminal size; xterm also needs a sixel terminal type and enough
colour registers, in `~/.Xresources`:

```
XTerm*decTerminalID: vt340
XTerm*numColorRegisters: 256
```

Sixel and Terminology pictures are drawn in the cells: they go again only when
a row under them changes (a scroll, a hover), not at each key. Each one is
decoded, scaled and encoded outside the interface loop, up to four at a time:
the keys answer while a screen of them is made, and a picture shows as soon as
it is ready. A zoom step of the viewer keeps the picture before it on the
screen until the new one is ready. They do not
animate: a GIF shows one frame, and a video plays in mpv. Terminology draws a
file and can neither crop nor enlarge it, so it gets a PNG of what the cells
show (the zoomed region of the viewer, the visible part of a picture cut by
the view), written to a private directory under `XDG_RUNTIME_DIR` and removed
at exit; it works on the same machine only.

### Shift+Enter does not insert a newline

Shift+Enter needs kitty keyboard support. Check the startup diagnostic line for
the keyboard-probe result. Try running directly in the terminal to see whether
tmux or screen blocks the probe. Alt+Enter provides the newline fallback without
that protocol; pasting multiline text is another option.

### GIFs remain labels

Some media called GIFs by Telegram are actually MP4 clips. Animated WebP also
needs FFmpeg. The label reports the failure if FFmpeg is missing; install it
and request the media again. Actual GIF files are decoded in Go.

### BOT_METHOD_INVALID in window 0

A Telegram bot attempted a user-only operation, commonly history access, or an
operation on a user who has never contacted the bot. Use a user account for
history and dialog listing. A bot must wait for a user to contact it first.

### Missing api_id or api_hash

For Telegram, create an application at [my.telegram.org/apps](https://my.telegram.org/apps)
and edit the active configuration, or supply `TG_API_ID` and `TG_API_HASH`.
Check whether a `[telegram]` section overrides top-level values. Setting one
Telegram key without the others (a `bot_token` alone, say) stops TTYloom at
start with a message that names the file. If you only want Discord or IRC,
omit Telegram credentials and add a `[discord]` section or an `[[irc]]` table.

## Sources

- [Telegram API](https://core.telegram.org/api)
- [Kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/)
- [Account setup](authentication.md)
- [Contribution guide](../CONTRIBUTING.md)
- [Security policy](../SECURITY.md)
- [Project license](../LICENSE.md) and [third-party notices](../THIRD_PARTY_NOTICES.md)
