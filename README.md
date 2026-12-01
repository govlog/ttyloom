<p align="center"><img src="docs/logo.svg" alt="TTYloom — Many networks. One terminal." width="800"></p>

<p align="center"><b>Telegram, Discord and IRC, woven into your terminal.</b><br>Real pixels in Ghostty, kitty, foot, xterm and Terminology. Videos with sound through mpv.<br>IRC-style windows and conversations in one place.</p>

<p align="center">
<a href="https://github.com/govlog/ttyloom/actions/workflows/ci.yml"><img src="https://github.com/govlog/ttyloom/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
<a href="https://go.dev/dl/"><img src="https://img.shields.io/badge/Go-1.27.4+-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.27.4 or newer"></a>
<img src="https://img.shields.io/badge/platform-Linux-FCC624?logo=linux&amp;logoColor=black" alt="Linux">
<a href="LICENSE.md"><img src="https://img.shields.io/badge/license-MIT-89b4fa" alt="MIT license"></a><br>
<a href="docs/guide.md">Full manual</a> · <a href="docs/authentication.md">Account setup</a>
</p>

<p align="center"><sub>Fully vibe-coded: the code, the tests and the documentation were written by <a href="https://claude.com/claude-code">Claude Code</a>.</sub></p>

![TTYloom, animated: Telegram messages arrive with a reply and reactions, a GIF and a sticker play, then a Discord channel shows its own GIF](docs/screenshots/live.webp)

## Why “TTYloom”?

**TTY** is the Unix term for a terminal, inherited from *teletype*. A **loom** weaves threads into fabric. TTYloom brings conversation threads from different networks into one terminal. The name describes the idea: **many networks, one terminal**.

## Built for conversations

- **Play videos in the terminal, with sound.** With mpv, `l` (or a click on the ▶ of the label) hands the whole terminal to mpv through the best output the terminal has — kitty graphics, sixel or text — with mpv's own keys; `q` comes back, and messages keep arriving meanwhile. Without mpv, FFmpeg plays it silently inside the conversation: `l` plays or pauses, `s` stops. Choose previews, hidden videos or autoplay.
- **Listen to voice messages from their label.** A voice message or an audio file shows its waveform in its label, `[▶ ▁▂▅█▇▃▁▂ 0:06]`: click ▶ (or press `l`) to play or pause, click the wave to seek, press `s` to stop. The part played lights up, and the status bar keeps pause and stop in reach from any window. The sound plays through mpv, else ffplay, else your desktop player.
- **Open an image and explore it.** Click or press `v` for the built-in viewer. Zoom up to 8× with the wheel or `+`/`-`, **drag with the mouse to pan**, press `0` to fit again, and ←/→ to go to the previous or next media. [Viewer controls](docs/guide.md#viewer).
- **Keep photos and GIFs in the flow.** Real pixels in Ghostty and kitty (kitty graphics), foot and xterm (sixel) and Terminology, Unicode half blocks elsewhere — [see the table](#pictures-in-your-terminal). `F5` shows images only on hover; `Ctrl+G` opens a searchable GIF picker whose previews play under the mouse, with a Stickers tab (Tab); `Ctrl+M` (or `/media`) browses every photo, video, GIF and file of a conversation, and `Ctrl+D` (or `/files`) every file sent and received, by person.
- **See more than text.** A sticker shows under its message, and a video sticker plays. A link shows its title and its description, with a thumbnail on Telegram. Small profile photos sit beside the names and in the sidebar (kitty graphics). A Telegram location can show its OpenStreetMap map (`maps`, off by default: the tiles come from a third party).
- **Move between conversations your way.** Numbered windows, a draft in each, `/query`, `/join`, `/msg`, `/me`, and a cycle through unread windows. `F6` combines conversations in window 0. The status bar lists the windows with something new, `[Act: 2(3),5(1)]`: click one to go to its first unread message.
- **Make the sidebar work for you.** Fold networks and Discord servers, filter with `/net` or by typing over it, sort by recent activity, name or unread messages, split the windows into channels and direct messages, and drag the border to resize. The wheel switches between open conversations. `/rename` gives a conversation or a contact a name of your own, kept on your machine; `/mute discord:Gophers` silences a whole server.
- **Find a message, then jump to it.** `Ctrl+F` searches locally; press it twice to search across networks. Click a reply’s quote to return to its original message, loading the surrounding history when needed.
- **React without a detour.** A right-click menu with quick reactions, the ones you use most first, double-click 👍, replies, edits (`Ctrl+↑` walks your previous messages), custom Discord emojis and message details. When someone reacts to one of your messages, the reaction shows on the line of the conversation in the sidebar and in the status bar. On Telegram, ✓ and ✓✓ say what was read, and `i` says by whom in a group. `F3` shows members and presence; click a member to open a conversation.
- **Give your draft some room.** Expand the multiline editor, paste a code block, complete an `@mention` or a `:shortcode:`, pick an emoji or paste an image with `Ctrl+V`. `Ctrl+B`, `Ctrl+I` and `Ctrl+U` style the draft in bold, italic and underline, sent as Discord Markdown, Telegram entities or mIRC codes. Optional Hunspell underlines misspellings; `Ctrl+R` offers corrections.
- **Keep the useful little details.** Drag to select and copy text, without timestamps or nicks, preview themes live, show seconds in timestamps, spot the unread divider, click or drag the scrollbar, and see your conversations and their history from the local cache before the network answers. Typing indicators, focus-aware read state, configurable notifications that merge a burst into one, and `/mute` for a noisy conversation complete the flow.
- **Answer with your own programs.** Hooks run a script when a message matches a network, a chat, a sender or a pattern; its output is sent, proposed in the input line or shown. [Hooks](docs/hooks.md).
- **Stay careful with what strangers send.** A video, an animated picture or a sound from a peer goes to FFmpeg in a sandbox: limits on memory and CPU, `no_new_privs` and, on a kernel with Landlock, nothing to read but its libraries and the one file it decodes, nothing to write and no connection to open. A small file that claims a huge image is not decoded by itself. Control characters are removed from every remote text, and a link whose text hides its target asks before it opens. The Discord token and an IRC password can come from a command of your password manager (`token_cmd`, `nickserv_password_cmd`). [The sandbox](docs/guide.md#media) · [Security policy](SECURITY.md).
- **A demo at start, in the spirit of the 90s.** Tunnel, fire, a glass cube, a morphing torus, copper bars and Matrix rain around the TTYLOOM logo, in ASCII over your chat, until you press a key. `/demo` plays it again, `/set intro off` turns it off, `/set screensaver 1h` makes it a screensaver. [Start demo](docs/guide.md#start-demo).
- **Switch languages while chatting.** French and English interface: `/set lang fr` or `/set lang en` applies immediately.

Capabilities depend on the network. Unsupported actions are hidden.

| Network | Available now | Limits |
| --- | --- | --- |
| Telegram | User and bot login, DMs, groups, channels, media, voice messages, GIFs, stickers, search, reactions, forwards, pinned messages, read state, bot buttons, bot keyboards and command menus, polls | Bot mode receives new messages; no account history or dialog list. Web app, game and payment buttons are not supported; no quiz creation |
| Discord | User accounts, DMs, group DMs, server text channels, media, voice messages, GIFs, stickers, custom emojis, search, reactions, forwards, pinned messages | No threads, forums, voice, read receipts or bot-account mode |
| WhatsApp | Planned | No implementation yet |
| IRC | As many networks as wanted, no bouncer: channels, private chats, SASL or NickServ login, `/whois`, members, mIRC styles, DCC SEND/GET | No history on the server (the disk cache is the scrollback); no edits, reactions, pinned messages, read receipts, search, GIFs or media browser; no DCC resume or DCC CHAT |

Discord user-token access is unsupported by Discord and can lead to account suspension. Read the [authentication guide](docs/authentication.md#discord) before enabling it.

## Pictures in your terminal

TTYloom asks the terminal what it can draw when it starts, and picks the best: the `terminal` line of window 0 says what it found, and `/set images` or `F4` overrides it.

| Terminal | Photos, stickers, GIFs | Videos (`l`, with mpv) |
| --- | --- | --- |
| **Ghostty**, **kitty** | kitty graphics protocol: pixels placed over the text, animated GIFs, zoom and pan in the viewer | kitty graphics; shared memory on a local kitty or Ghostty 1.4 |
| **foot**, **xterm** (as a `vt340`), other sixel terminals | sixel, encoded in Go with an adaptive 256-colour palette, zoom and pan in the viewer | sixel |
| **Terminology** | its own protocol: the terminal draws the picture from a file, zoom and pan in the viewer | text half blocks |
| Any other terminal | Unicode half blocks in 24-bit colour, animated | text half blocks |

Without mpv, FFmpeg plays videos silently inside the conversation, in kitty graphics or half blocks. Sixel and Terminology pictures do not animate: a GIF or a video shows one frame. Only the screen rows that changed are sent, so a key typed never redraws the pictures. [Image settings and troubleshooting](docs/guide.md#sixel-and-terminology-images).

## Take a look

<table>
<tr><td width="50%"><img src="docs/screenshots/files.webp" alt="Animated: a PDF, a voice message, a picture and a poll arrive; the menu of the file opens, the voice message plays, a vote goes in, then Ctrl+D lists the files"></td><td width="50%"><img src="docs/screenshots/gifs.webp" alt="Animated: Ctrl+G opens the GIF picker, Tab shows the stickers, a search fills the grid and Enter sends a GIF"></td></tr>
<tr><td align="center">Files, voice messages and polls; Ctrl+D lists the files</td><td align="center">Ctrl+G opens the GIF picker, Tab its stickers</td></tr>
<tr><td><img src="docs/screenshots/discord.svg" alt="Discord conversation in TTYloom"></td><td><img src="docs/screenshots/search.svg" alt="Search results from Telegram and Discord"></td></tr>
<tr><td align="center">Discord, with the same windows and shortcuts</td><td align="center">Search across networks with Ctrl+F twice</td></tr>
<tr><td><img src="docs/screenshots/main.svg" alt="TTYloom: Telegram messages, Discord channels, replies, reactions, an inline GIF and one tab per network"></td><td><img src="docs/screenshots/members.svg" alt="Group members and contextual actions"></td></tr>
<tr><td align="center">Every network in one window</td><td align="center">F3 opens the member list</td></tr>
<tr><td colspan="2"><img src="docs/screenshots/tabs.svg" alt="Tabs per network on the status line, an IRC channel and a WHOIS answer"></td></tr>
<tr><td colspan="2" align="center">Tab per network with F9, IRC channel and WHOIS</td></tr>
</table>

The animated pictures show **the real client on a scripted demo network**, filmed in kitty: the people and the messages are fictional, the GIF clips and the stickers are real results of the Discord and Telegram pickers and belong to their authors. The still frames use the actual UI renderer with fictional data; their PNG previews come from its kitty output. All use the Catppuccin Mocha palette.

## Documentation

| Guide | What you will find |
| --- | --- |
| [Full user manual](docs/guide.md) | Installation, every setting, commands, mouse controls, media, cache and troubleshooting |
| [Account setup](docs/authentication.md) | Telegram API credentials, QR/phone/bot login, Discord tokens, IRC passwords and session handling |
| [Hooks](docs/hooks.md) | Programs run on incoming messages: filters, variables, replies, safety and examples |
| [Contributing](CONTRIBUTING.md) | Testing, feedback, translations, development and checks |

## Install

### Download a binary

[Download TTYloom v0.19-beta](https://github.com/govlog/ttyloom/releases/tag/v0.19-beta) for **Linux x86-64 (`amd64`)** or **ARM64 (`arm64`)**. These portable builds need no Go installation or C library. They omit Hunspell spell checking; the source build below supports it.

Download your architecture’s `.tar.gz` archive and `SHA256SUMS` from that release into the same directory, then:

```bash
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf ttyloom_0.19-beta_linux_amd64.tar.gz
cd ttyloom_0.19-beta_linux_amd64
./ttyloom --version
./ttyloom
```

For ARM64, replace `amd64` with `arm64`. `--version` prints the version, the build id (the first 8 hex digits of the source commit) and the commit. Each archive includes the dependency licenses; keep them with the binary when redistributing it. The release also includes matching source.

### Build from source

Requires **Linux** and **Go 1.27.4 or newer**. The smallest build needs no C compiler or Hunspell:

```bash
git clone https://github.com/govlog/ttyloom.git
cd ttyloom
CGO_ENABLED=0 go build -trimpath -tags nospell -o ttyloom ./cmd/ttyloom
./ttyloom
```

The first run creates `~/.config/ttyloom/config.toml` and asks you to configure a network.

For spell checking, install the native library and dictionaries, then build normally:

```bash
# Debian / Ubuntu
sudo apt install build-essential libhunspell-dev hunspell-fr hunspell-en-us
go build -trimpath -o ttyloom ./cmd/ttyloom
```

| Optional tool | Enables |
| --- | --- |
| `mpv` | Video playback with sound over the whole terminal (kitty graphics, sixel or text); voice messages and audio files |
| `ffmpeg` and `ffprobe` (run in a sandbox) | Video previews, silent inline playback, animated WebP, video stickers, video metadata, the waveform of a voice message or an audio file when the network sends none |
| `ffplay` (part of FFmpeg) | Voice messages and audio files when mpv is missing |
| `wl-clipboard` (`wl-paste`, `wl-copy`) or `xclip` | Clipboard text and image paste, image copy from the viewer (`c`) |
| `notify-send` | Desktop notifications |
| Ghostty, kitty, foot, xterm or Terminology | Native inline images ([which protocol where](#pictures-in-your-terminal)); other terminals use half blocks |

GIF decoding works in Go without FFmpeg. macOS, Windows and other terminal combinations are not validated in this release.

## Connect an account

Use Telegram, Discord, IRC, or any mix. **Telegram credentials are not required for the other networks.**

The first start opens the **Networks** box: pick a network, follow its page (Telegram: how to get an api_id, then the QR code; Discord: the QR code or a `token_cmd`; IRC: the form of `/irc add`), and TTYloom writes `config.toml` and connects. `/networks` opens it again to see the state of each network, connect, disconnect, log out of an account or remove an IRC network. The sections below are the `config.toml` way.

### Telegram

Create your application at [my.telegram.org/apps](https://my.telegram.org/apps), then edit the existing top-level keys in `config.toml`:

```toml
api_id = 123456                    # replace with your own application ID
api_hash = "YOUR_TELEGRAM_API_HASH"
```

Start `./ttyloom`. Scan the QR code from **Telegram → Settings → Devices → Link Desktop Device**, or press Enter for phone/code login. If enabled, complete the 2FA prompt. A regular account needs no BotFather token.

[Step-by-step Telegram setup, bot tokens and session recovery →](docs/authentication.md#telegram)

### Discord

Add an empty `[discord]` section **at the end** of `config.toml`, start `./ttyloom`, scan the QR code from the Discord app (**Settings → Scan QR Code**) and confirm on the phone. TTYloom logs in as a device of its own and keeps the token in `~/.config/ttyloom/discord.token` (mode `0600`).

Prefer to hold the token yourself? Store it in a password manager and name the command that prints it:

```toml
[discord]
token_cmd = "pass show discord/token"
```

`token_cmd` must print only the token. It runs without a shell and has a 30-second timeout. TTYloom does not save that token in its configuration.

[How to obtain and store a Discord token, and why a bot token will not work →](docs/authentication.md#discord)

### IRC

Type `/irc add` in TTYloom: a form asks for the name, host (← → pick Libera.Chat, OFTC, EFnet, DALnet, Undernet, IRCnet, QuakeNet, Rizon, hackint and more, ports filled in), port, TLS, nick, user, real name and NickServ password, then writes an `[[irc]]` table at the end of `config.toml` and connects. No bouncer, no helper program; as many networks as you like, each one a section of the sidebar; `/irc delete <name>` removes one. The password logs in with SASL when the server offers it, with NickServ otherwise. Rooms joined with `/join`, with their key, are remembered and joined again at the next start. `/dcc send <nick> <path>` and `/dcc get` transfer files straight between clients.

```toml
[[irc]]
name = "libera"
host = "irc.libera.chat"
port = 6697
tls = true
nick = "me"
nickserv_password_cmd = "pass show irc/libera"  # prints the password; wins over the next key
nickserv_password = ""
channels = ["#go-nuts"]
```

The usual IRC commands answer in the window they were typed in (a window of that network; else window 0): `/join #room [key]`, `/part`, `/cycle`, `/topic`, `/nick`, `/notice`, `/invite`, `/names`, `/mode`, `/kick`, `/ban`, `/kickban`, `/who`, `/whowas`, `/whois`, `/motd`, `/ctcp`, `/quote` and `/ignore`, whose masks are kept in the `ignores` key of the table.

[IRC networks, DCC and the NAT settings →](docs/guide.md#irc-networks)

### Existing installation

The new defaults use `ttyloom` for configuration, cache, downloads and logs. To keep an existing configuration and session, point to its directory explicitly:

```bash
TTYLOOM_DIR=/absolute/path/to/your/existing/config ./ttyloom
```

Review `download_dir` and `log_dir` in that configuration. Caches written with earlier Go package paths can be rebuilt from the network. Keep a backup of your session files before moving them.

## A few keys to learn

| Action | Key or command |
| --- | --- |
| Next window / window number | Ctrl+X / Alt+1…9 or `/5` |
| Open a conversation | Ctrl+N or the sidebar |
| Keep chatting privately from this window | `/q name`; `/q` alone returns to the usual target |
| Sidebar / network filter | F2 / Shift+F2 or `/net discord`, `/net irc:libera` |
| Filter the sidebar, then open a line | Type with the pointer over it (or after Shift+Tab), ↑/↓, Enter |
| Tab per network / next tab | F9 (or click a tab) |
| Aggregate conversations in window 0 | F6 |
| Go to a window with something new | Click its number in `[Act: …]` on the status bar |
| Load older messages | PgUp or the wheel at the top, or `/history N` |
| Search here / search across networks | Ctrl+F / Ctrl+F again |
| GIFs / emoji | Ctrl+G / Ctrl+T |
| Photos, videos, GIFs and files of the conversation | Ctrl+M or `/media` |
| Files sent and received, by person, in every conversation | Ctrl+D or `/files` |
| Copy the image or the path of a file, send it on, open it | Click its label or right-click its picture |
| Mute or unmute a conversation, a whole server | `/mute` / `/unmute`, `/mute discord:Gophers` |
| Local name for a conversation or a contact | `/rename [target] name` / `/unrename [target]` |
| Keep a conversation in a text file | `/log` (off by default) |
| Hide the messages that match a regex, everywhere | `/hide ^\.\.\.$` / `/unhide ^\.\.\.$` |
| Pin or unpin a message (banner at the top) | `n` or the right-click menu; click the banner to jump |
| Local note in the same banner | `/note text` / `/unnote` |
| Your own command, its removal | `/alias ver /ctcp version` then `/ver nick` / `/unalias ver` |
| Select a message | Alt+↑ / Alt+↓ or click |
| Reply / forward / edit / react / copy selection | `p` / `f` / `e` / `r` / `c`, or the right-click menu |
| Press a button under a bot's message | Click it, or `b` on the selected message; a link button asks first |
| Use a bot's keyboard / its menu of commands | Click a key of the panel above the status bar, `[⌨]` or `/keyboard toggle` hides it, `/keyboard` lists it / `[≡ Menu]` or `/menu` |
| Vote in a poll, take your vote back / create a poll | Click an option, or `x` on the selected message / `/poll [-m] question \| yes \| no` |
| Edit my previous message, the next one | Ctrl+↑ / Ctrl+↓ |
| Paste / send a file | Ctrl+V / `/send path [caption]`, `/send "path with spaces" [caption]` |
| Bold / italic / underline in the draft | Ctrl+B / Ctrl+I / Ctrl+U |
| Clear the screen, keep the history | Ctrl+L |
| Member list / image mode | F3 / F4 |
| Away message | `/away not here`, `/away` back |
| Help | `/help` or `/help topic` |

## Languages

| Language | Code | How to select |
| --- | --- | --- |
| English | `en` | Default unless `LC_ALL`, `LC_MESSAGES` or `LANG` names French |
| Français | `fr` | `lang = "fr"` in `config.toml`, or `/set lang fr` live; `fr+en` falls back to English for a missing text |

The documentation is written in English; the interface follows `lang`.

## Make it yours

Use `/set key value` to change supported settings live. The generated configuration describes every option; `/theme` opens the theme picker. The themes are the ones of Ghostty: an empty `theme` follows your Ghostty configuration, and `terminal` keeps the colours of the terminal.

```toml
lang = "en"                  # en, fr, or a fallback chain such as fr+en
images = "auto"              # auto, kitty, sixel, terminology, halfblock, off
video = "show"               # first frame; l plays the selected video
gifplay = "always"           # always, hover (the GIF under the mouse only), off
link_previews = true         # title, description and thumbnail under a link
avatars = true               # profile photos beside the names (kitty graphics)
maps = false                 # true: OpenStreetMap map under a Telegram location
sidebar_sort = "recent"      # recent, alpha, unread
sidebar_split = false        # channels, then direct messages
sidebar_autohide = false     # true: slides away when the mouse leaves it, back at the left edge
sidebar = "hidden"           # hidden, chats, windows; F2 writes it
members = false              # member box open at start; F3 writes it
spell = "off"                # fr+en_US enables installed dictionaries
notify = "terminal"          # terminal, desktop, off
auto_media_max_kb = 5120     # 0 disables automatic media downloads
cache_messages = 2000
update_check = false         # true asks GitHub at start whether a newer release exists
```

Configuration and session files contain account data. They live outside the source checkout. Logs and downloaded media also contain private conversation content; enable logging only when you want to keep it.

## Code layout

```text
cmd/ttyloom/       application entry point and the list of network modules
protocols/
  tgc/            Telegram module: MTProto through gotd
  dsc/            Discord module: arikawa and ningen
  irc/            IRC module: ergochat/irc-go, DCC
internal/
  model/          shared messages, events, Backend and capability contract
  module/         what a network module gives the client: config, commands, setup page
  ui/             windows, editor, sidebar, overlays and event loop
  term/           terminal input/output, keyboard and mouse
  render/         text, entities, wrapping and half-block images
  media/          bounded downloads/decoding helpers and kitty graphics
  cache/          per-network disk snapshots
  config/         settings and private file writes
  hook/           hooks.toml: filters and program runs
  update/         build id and the optional update check
  emoji/ i18n/ spell/ theme/
```

**One Go module, separate protocol packages.** The modules depend on the shared model; the UI has no Telegram, Discord or IRC library imports. This keeps a future network module in `protocols/` without adding separate versioning or a `go.work` file. [Writing a network module](docs/modules.md) explains how one plugs in.

```mermaid
flowchart LR
    T[Terminal] <--> U[UI event loop]
    U --> M[model.Backend + Caps]
    M --> TG[protocols/tgc]
    M --> DC[protocols/dsc]
    M --> IR[protocols/irc]
    TG -->|events| U
    DC -->|events| U
    IR -->|events| U
    U <--> C[Local cache]
```

## Development

**Testers are welcome!** Try TTYloom with your terminal and chat networks, and share bugs or usability feedback through [GitHub Issues](https://github.com/govlog/ttyloom/issues). The [contribution guide](CONTRIBUTING.md) covers useful reports, translations, code changes and checks.

Please follow the [code of conduct](CODE_OF_CONDUCT.md). Report vulnerabilities privately using the [security policy](SECURITY.md).

See the [changelog](CHANGELOG.md), [full manual](docs/guide.md) and [TODO](TODO.md) for more detail.

To prepare another release, follow the [release instructions](docs/releases.md). Tagged versions build Linux archives, checksums and matching source in GitHub Actions, then create a draft release for review.

## Licenses and credits

TTYloom is fully vibe-coded. Main author: Claude ([Claude Code](https://claude.com/claude-code), by Anthropic), under the direction of Christopher Amiaud.

TTYloom’s original code, documentation and artwork are [MIT licensed](LICENSE.md). Third-party components retain their own licenses; see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) for dependency versions, license texts, copied code, Unicode data and native-library requirements.

Built on [gotd](https://github.com/gotd/td), [arikawa](https://github.com/diamondburned/arikawa), [ningen](https://github.com/diamondburned/ningen), [ergochat/irc-go](https://github.com/ergochat/irc-go), [rsc.io/qr](https://github.com/rsc/qr), [Hunspell](https://hunspell.github.io/) and the [kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/). Inspired by ircii and BitchX. Screenshot colours are from [Catppuccin](https://github.com/catppuccin/palette).
