# Changelog

## v0.20-beta — 2026-12-16

### Changed

- **Go 1.27.5 and dependencies**: the build now asks for Go 1.27.5. gotd/td moves from v0.166.1 to v0.180.0 (Telegram layer 237): an upload to Telegram now sends several parts at once, and a part of a download lost on a closed connection is asked again instead of failing the download. arikawa moves to the head of its `v3` branch: a Discord bot message whose top level holds a text display no longer fails to decode, which lost the event or the page of history that carried it. gorilla/websocket moves to the head of its main branch; GO-2026-6278, the reason for the previous commit, was withdrawn on 9 December. x/crypto, x/net, x/sys, x/text, x/term, x/image, coder/websocket, OpenTelemetry and klauspost/compress move up too, with no change to the code ttyloom runs beyond small fixes; go-runewidth follows Unicode 18.0. Each diff was read before the update. klauspost/compress stays at v1.20.5 for now: v1.21.0 rewrites the gzip decoder that reads Telegram data and is three days old. CI runs govulncheck v1.11.0.

### Fixed

- **Animated GIFs play in kitty**: in kitty (seen with 0.45), a GIF showed its first picture and did not move. ttyloom sends each picture of an animation in several pieces and named the action on the first piece only; kitty reads a piece with no action as the data of a new image, so no picture was added to the animation. Every piece of a picture now names the action, as the kitty graphics protocol asks. Ghostty accepted the old form.

## v0.19-beta — 2026-11-30

### Added

- **Telegram bot buttons**: the buttons a bot puts under its message now show as a grid under it, each button on a background of its own and the grid only as wide as its longest label needs, 12 rows at most, then a `… N more` line that lists them all. A click presses one: the press goes to the bot, and the button stays in reverse video until the bot answers (10 seconds at most); the answer shows in the status bar, and an alert also stays as a line in the window. A link button asks before it opens and names its address; a link in an answer is shown, never opened. A copy button copies its text, a profile button opens the private conversation of its user. `b` on the selected message, or its right-click menu, lists the buttons for the keyboard; the pointer on a button lights that button, not the whole message, and shows its whole label or the address of its link. Web apps, games, payments and buttons behind a password are drawn dimmed and only say they are not supported; a bot account sees the buttons but cannot press them. Discord and IRC show no buttons.
- **Telegram polls**: a poll now shows under its message, `📊` and its question, then its options. Before your vote each option has a box, `( )`, or `[ ]` for a multiple choice, and the last line counts the votes; after your vote or once the poll is closed, each option shows a bar, its count and its share, ✓ on your choices, and a quiz shows its right answer and your wrong one in colour, with its explanation. A click on an option votes; on a multiple choice it checks the box, and the `[ Vote ]` line sends the boxes checked. `x` on the selected message, or its right-click menu, lists the options for the keyboard, and after your vote offers to take it back (a quiz answer is final). The counts move live, as Telegram sends them. `/poll [-m] question | option 1 | option 2` creates a poll: 2 to 10 options, `-m` for a multiple choice, `\|` for a `|` in a text; it shows at once, like a message on its way. A bot account sees the polls and can create one, but cannot vote. Discord and IRC show no polls, and `/poll` is not offered there.
- **Telegram bot keyboards and command menus**: the keyboard a bot sends with its message now shows as a panel of keys between the messages and the status bar, a third of the message area at most, the wheel scrolling a taller one; a click on a key sends its label to the bot. `[⌨]` before the prompt, or `/keyboard toggle`, hides the panel and shows it again; a keyboard for one use hides once a key is pressed, until the next keyboard of the bot; `/keyboard` lists the keys for the keyboard. When a bot asks for a reply and nothing is typed, the input replies to its message. In a private conversation with a bot, `[≡ Menu]` before the prompt, or `/menu`, lists the commands of the bot with their description, and Enter sends one; a menu that only opens a web app shows dimmed. Discord and IRC show no keyboard and no menu.
- **Voice messages and audio files play from their label**: on Telegram and Discord, a voice message or an audio file now shows a player in its label, `[▶ ▁▂▅█▇▃▁▂ 0:06]`, with its waveform: the one Telegram sends, or one that ffmpeg computes in the sandbox from the downloaded file. A click on ▶, or `l` on the selected message, plays and pauses; a click on the wave seeks there; `s` stops. The part played lights up and the time counts, and the label keeps its width, so the line does not move. While a sound plays or waits in pause, a segment of the status bar shows it in every window, `[⏸ ■ Alice 0:02/0:06]`: a click on ⏸ pauses, a click on ■ stops. One sound plays at a time; it plays on when you switch windows, and stops when its message is deleted or ttyloom exits. The sound plays through mpv, with no video and no window, else ffplay, else the desktop player, as `o` does; mpv uses your `mpv.conf` but not your mpv scripts. On Discord, a voice message and an audio attachment, until now plain files, show the player too. Discord gives no length for them: with ffmpeg, such a file under `auto_media_max_kb` downloads by itself, so that its wave and its length show before the first play (`auto_media_max_kb = 0` turns that off). A sound with no known length shows `-:--`. IRC has no media.
- **▶ on video labels**: the label of a video now starts with a ▶; a click on it does what `l` does (mpv over the whole terminal, or silent playback in the conversation), and it shows ⏸ while the video plays in the conversation.
- **`/hide` a message by its text**: `/hide <regex>` hides, in every window and on every network, the messages of others whose text matches the regex: `/hide ^\.\.\.$` and the messages that are just `...` are gone. A hidden message is not drawn and counts for nothing: no unread, no bell, no notification; hooks still see it. Your own messages, service lines and a media with no caption never hide. `/hide` alone lists the patterns, `/unhide <regex>` removes one and its messages show again. Saved in `hidden.toml`; the network is not told. `/hi` no longer opens `/history`: `/hist` does.

### Changed

- **Dependencies**: `gorilla/websocket` moves from v1.5.3 to the commit of its main branch that fixes GO-2026-6278 (the mask of the frames a client sends came from `math/rand`); no tagged version holds the fix. Its diff was read before the update. ttyloom was not at risk: its WebSocket connections, all to Discord, go through TLS, where this mask protects nothing.

### Fixed

- **A file you sent is not downloaded again**: to play or open a video or a document sent from here, ttyloom now uses the file that went out, as long as it is still on the disk with the same size; before, it downloaded the file back into `download_dir`. A photo, which the network compresses again, and a pasted image still download.
- **A typed `@username` notifies on Discord**: in a server, the `@username` of a member, typed by hand or inserted by the suggestions, now goes out as a real mention, in a message, an edit and the caption of a file; before, Discord got plain text and nobody was notified. The case does not matter, and a dot that ends the sentence is not taken for a part of the name. `\@name`, a mail address and the text inside code stay as typed. A member that ttyloom has not seen yet stays text, and so does a role; a private or group conversation is not changed. Telegram resolves `@username` by itself; IRC has no mentions.

## v0.18-beta — 2026-11-19

### Added

- **Mute a whole server**: `/mute discord:Gophers` (the section keys of `/fold`, completed by Tab) mutes every conversation of a section of the sidebar, the ones that come later too: no bell, no notification and no pulse, even on a mention, the counts dimmed and out of `[Act: …]` and of the tab. A muted server goes after the other servers of its network whatever the sort, however many unread messages it holds, its header dimmed; in the windows list its windows take the darkest colour, like the oldest ones. `/unmute discord:Gophers` undoes it; `/mute` alone in a window with no conversation lists the muted sections too. Saved in `muted.toml` (`sections`); any section works, an IRC network as well, but a conversation with that exact name comes first (`/mute telegram` stays the conversation "Telegram"). A section is known by its name: a server renamed must be muted again.
- **Sidebar auto-hide**: `/set sidebar_autohide on` slides the F2 sidebar away to the left once the mouse has been off it for `sidebar_autohide_delay` (1 s by default), and slides it back as soon as the mouse touches the left edge of the screen; F2, F7, Shift+F2 and Shift+Tab bring it back too. It never hides when the terminal reports no mouse move.
- **ffmpeg sandbox**: ffmpeg and ffprobe now run in a sandbox when they decode a video, an animated PNG or an animated WebP: resource limits, `no_new_privs` and, where the kernel has Landlock, read access to the decoded file and their own libraries only, with no write and no network. `/debug` shows the active mode; `TTYLOOM_FFMPEG_SANDBOX=off` turns it off. mpv is not sandboxed: it runs only on your action.
- **Stickers tab in the GIF box**: Tab in Ctrl+G, a click on `Stickers` at its top, or `/sticker [query]` shows the stickers you can send, on the grid of the GIF box. Telegram: your recent and favorite stickers, then your installed packs, each loaded when the list reaches it, one request at a time; typing a word or an emoji asks Telegram for the stickers of that emoji (`joy` finds 😂). Discord: your favorite and most used stickers of the server (from the settings Discord syncs between its apps), then all its stickers; typing filters by name. Enter or a click sends. Discord without Nitro allows only the stickers of the server of the channel, so the tab offers no other; IRC has no stickers.
- **Stickers show**: a Discord sticker, ignored until now (a message holding only one looked empty), shows under its message with a `[sticker name]` label, up to the three a message can hold: a PNG one as a picture, an APNG or GIF one playing like a GIF; Discord's own stickers, drawn in Lottie, show their name alone. On Telegram, a video sticker now plays like a GIF, its transparency kept (ffmpeg with libvpx), and an animated sticker (Lottie) shows the still picture Telegram gives with it instead of a label alone. IRC has no stickers.

### Changed

- **The reactions you use most come first**: the reaction picker and the quick reactions of the right-click menu now start with the reactions your account uses most, as the network counts them across all your apps, phone included. On Telegram that is the quick bar of the official apps (`messages.getTopReactions`), ordered within what the chat allows; on Discord, your favorite emojis then your most used reactions, read from the settings Discord syncs between its apps, before the local recents. The order is read again at each connection; when the network does not answer, the order stays as before. Telegram does not offer 😂 as a reaction, so it never shows there; IRC has no reactions.
- **Telegram logout empties the session file**: `/telegram logout` now logs out on every Telegram data center the session used and empties `session.json`; the next login makes a new key. The library now keeps the keys of the other data centers in that file, and they must not stay after a logout.
- **Dependencies**: gotd/td v0.166.1 (connection core rewritten upstream: a clock that is off no longer blocks the connection, a ping is sent again after a salt change, the QR login retries a temporary error), gotd/contrib v0.26.0, `golang.org/x/net` v0.63.0, and five modules that are not compiled into the binary (ogen, goldmark, `x/exp`, `x/mod`, `x/tools`); govulncheck v1.10.0 and `actions/setup-go` v7.1.0 in the CI. Each diff was read before the update; the bundle of `setup-go` was rebuilt from its sources and is identical to the published one.
- **Notes belong to an account**: on Telegram and Discord a `/note` now belongs to the account that wrote it, and another account on the same network no longer sees it; on IRC it belongs to the network, so a `/nick` keeps it. An existing `notes.toml` is kept: its notes go to the first account known on their network.
- **Transfers show the same way on the three networks**: a file that downloads shows `loading 42 %` on its line, and a document or an IRC DCC offer shows `downloading <file>… 42 %` in the status bar too; an upload shows `sending <file>… 42 %` in the status bar on Telegram, Discord and IRC. A DCC send, once the peer has it, becomes a normal file line that its menu, `o` and Ctrl+D open.
- **48 and 50 Mpx photos load**: phone photos up to 50 megapixels now show; the old limit was about 42. A large image is halved before its last resize: a 12 Mpx photo in a 4K preview takes 47 MB instead of 326 MB, with no visible change.
- **Image bombs are refused**: a small file that claims a huge flat image (PNG, JPEG, GIF or WebP) no longer decodes by itself. Over 64 MiB of memory, an image that shows with no action of yours may take at most 128 bytes of memory per byte of its file; its label says why, and the preview (`v` or a click) still shows it. A text-only 8K screenshot falls under this rule.
- **Scrolled-up view keeps its place**: while you read older messages, new messages, history pages, edits and a resize no longer move the lines you are reading. At the bottom, new messages still show.
- **Ctrl+K in the expanded editor stays on its line**: it deleted every line after the cursor, with no undo. It now deletes to the end of the current line, and at the end of a line it joins the next one, as in readline.
- **Window after a chat goes**: when the chat you are reading is left, removed or dropped at an account change, the window before it now shows, as with `/close`, instead of window 0.
- **IRC rooms that need a registered nick join at start**: on a network without SASL, ttyloom now waits up to 5 seconds for NickServ to confirm the login before it joins your rooms, so a room with +r no longer refuses you at each start and reconnection.
- **Masked links carry no terminal hyperlink**: a link whose text is not its address is no longer sent to the terminal as an OSC 8 link, so a Shift-click of the terminal cannot open it with no question. A click in ttyloom still shows the address first.
- **Reproducible local release builds**: `scripts/release.sh` now ignores the Go settings of the caller (`GOFLAGS`, `GOEXPERIMENT`, `go env -w`) and any `go.work` above its build folder, which is now private under `dist/`.

### Fixed

- **A narrow sidebar no longer crashes the client**: at the minimum sidebar width, with avatars, the network letter and an unseen reaction on the current conversation, ttyloom exited. The reaction mark, then the network letter (and in the windows list the activity counter), now give way, and every row keeps the width of the panel.
- **A very thin, very long picture no longer takes hundreds of MB**: a PNG of a few KB, 1 pixel wide and millions of pixels high (or wide), took up to 776 MB of memory to show in a message line. A picture with a side over 32,768 pixels is now refused from its header, before any decoding, with the "image too large" label; photos, 8K screenshots and long scrolling screenshots show as before.
- **`/send` sends the file you name**: when `~/report` and `~/report final.pdf` both existed, `/send ~/report final.pdf for you` sent `~/report`. A path with a space now goes in double quotes (`/send "~/report final.pdf" for you`), Tab adds the quotes, and an unquoted path that does not exist says to use them. `/dcc send <nick> <path>` accepts the same quotes.
- **A message sent during a long IRC paste no longer lands inside it**: a paste goes out a few lines at a time, and a message typed meanwhile went out between two of its lines, so other users saw the paste cut in two; two quick messages could also swap. Messages, `/me`, IRC commands and DCC offers now leave in the order they were sent, each paste in one piece.
- **Messages missed while away are loaded**: when more than one page of messages came while ttyloom was closed or offline, the window showed the cached messages and the recent ones side by side, with no sign that messages were missing between them. The hole is now marked and loaded page by page until it closes; a hole still open when ttyloom stops stays in the cache, marked, and its loading starts again at the next start. No cached message is lost.
- **A conversation read on another device leaves the activity list**: `[Act: …]`, the pulse, `last_unread` and a bell still waiting now clear when the phone reads the conversation up to its last message. A read of an older message keeps the newer ones counted.
- **A login prompt that closes by itself no longer sends what was typed**: when the network closed a password or code prompt during the typing, the rest of the secret went into the chat input and Enter sent it. For one second after such a close, Enter, typing and pastes are ignored, and the status bar says the login prompt closed.
- **Two links side by side no longer pass for one**: a message could put two links next to each other with no space, each one showing its own site, so the reader saw one link and a click on its end opened the second site at once. Every part of such a link that does not go where the whole link says now asks first and names its target, on Telegram and Discord.
- **A click on a reaction sends that reaction**: when the reactions went on two lines, a click on ❤‍🔥 could send 🔥, because the label of one reaction was found inside another one. Each reaction is now clickable exactly where it is drawn.
- **Portrait phone videos are no longer squashed**: a video stored in landscape with a rotation tag (most phone videos filmed upright) played inline squashed into a landscape box, and a video you sent gave the wrong width and height. This needs ffprobe from FFmpeg 5.1 or later; with an older one these videos play as before.
- **Discord keeps every message of the history it loads**: when a message came before a conversation was opened (or after a reconnection), almost all of the history loaded next was forgotten at once, so reactions and link previews that came later on those messages did not show, and reacting, "who reacted" and `i` on them cost one more request each.
- **A Discord conversation opened from the cache is marked read on Discord too**: when its newest message was already in the disk cache, opening the conversation marked it read only in ttyloom, and it stayed unread on the phone and at the next start until a new message came.
- **Telegram: a data race on an incoming reply**: the conversation of a reply whose quote was still to read was copied while the screen updated it, which the race detector reports and which could in rare cases put a wrong name on the quote.
- **Typing right after Ctrl+V no longer sends the clipboard**: the paste and image prompts of Ctrl+V open when the clipboard read ends, so a key typed meanwhile could answer them, and an `e` sent several lines or an image at once. For 300 ms after such a prompt opens, its `e`, `c` and `l` keys are ignored, as the `y` of a confirmation is.
- **Local names survive an account change**: a `/rename` was erased for good, in `aliases.toml` too, when another account logged in on the same network. It now stays: an id names the same person or room for every account. A `/mute` already stayed, and still does.
- **No pinned banner from another account**: after a switch to another account on the same network, a chat no longer shows the pinned message of the first account. A removed chat also loses its banner.
- **Switching windows during an image caption keeps each draft**: the draft of the first window went into the second, and Enter sent it there.
- **Received files no longer deleted at start**: a received file whose name starts with `.part-` was deleted at the next start; it now keeps a safe name and stays. An empty or relative `download_dir` no longer makes the clean-up look outside it.
- **History backups kept**: a second unreadable history file no longer replaces the backup of the first, and a history file that cannot be opened (permissions, too many open files) is no longer moved aside or overwritten.
- **IRC unread counts kept at login**: the unread count of an IRC room or private chat saved at exit now survives the next login.
- **Long IRC messages keep their end**: the pieces of a long message are now sized for the room name and your nick; the server no longer cuts the end of each piece for the other users in rooms with long names.
- **`/join` no longer stays on "resolving…"**: a join refused for a reason ttyloom did not know (bad name, join throttle, TLS-only or oper-only room) now shows the reason of the server, and a join with no answer fails after 30 seconds.
- **IRC commands in rooms with unusual names**: in the window of a room whose name holds a control or bidi character, `/part`, `/topic`, `/mode`, `/kick`, `/ban`, `/cycle` and the room completion now use the real room name. Such a room no longer shows up twice after a reconnection: its history stays under one entry.
- **Pinned banner after a slow start**: on Telegram, a pinned message that could not be read when a chat first opened (rate limit during the start-up sync, network error) is read again the next time the window loads.
- **Who reacted, on Telegram**: in a private chat where you and your contact pick the same reaction, the popup now names you both; in a group, a reaction sent as a channel shows the name of the channel instead of "?".
- **Telegram connection state**: the status bar no longer stays on "disconnected" after a reconnection during a large burst of updates.
- **Discord custom emojis stay current**: when a guild changes its emojis while ttyloom is loading chats, the picker and the emoji pictures of that guild now show the new set.
- **Discord inline code keeps `:name:` as typed**: a custom emoji name inside `` `code` `` no longer goes out as raw `<:name:id>`.
- **Discord: your own typing, and a blank `token_cmd`**: your own typing no longer shows as a typing line; a `token_cmd` that holds only spaces counts as no command, so the QR login saves its token and `/discord logout` revokes it.
- **Large GIFs show again**: an animated GIF too large to animate (1920×1080 for example) now shows its first frame instead of an error.
- **Multi-line quotes**: a Telegram blockquote of several lines shows the `│` bar in front of every line, not only the first.
- **Scrollbar after Ctrl+L**: a click on the empty last column no longer jumps into the hidden lines.
- **Open a file of an unknown type from a box**: the question now shows with the file browser, the media browser or the preview closed, so `y` answers it.
- **A code block pasted mid-line goes out as a code block**: in the expanded editor its closing fence now gets its own line.
- **The menu search keeps your draft**: "search" in the menu of a conversation replaced the draft that conversation kept; a draft now stays, and the status bar says to send or clear it first.
- **`/msg` with only a conversation name sends nothing**: `/msg Fri` + Tab gave `/msg Friends room `, and Enter sent "room" to "Friends room".
- **`/sticker` works like the other commands**: Tab completes it, a prefix runs it, and `/alias` can no longer take its name.
- **`/unmute` says when the section still mutes**, and the first Tab after `/mute` lists the sections too.
- **Paste works in the Ctrl+F search**.
- **A refused image is not downloaded again**: a file refused at decoding stays refused when the network sends its message again; a failed download still retries. `o` opens the file, and F4 or the preview decode it again.
- **A failed upload no longer says "loading"**: a send that fails keeps its error line and its file label, without the "loading" mark that stayed on it.
- **One history load at a time for a window**: a sync page or a media refresh that came during a scroll load let a second load of the same window start (a page asked twice, one more request against the flood limits).
- **Smaller fixes**: sync counts of a second sync in one session; the "last message" pill on a very narrow terminal; a Ghostty `theme = light:x, dark:y` value with spaces; a link whose address is not valid UTF-8 is no longer clickable; `v1.0-rc.10` is newer than `v1.0-rc.9` for the update check; Hunspell dictionaries that are not UTF-8 (source builds); a word added to `spell.txt` after a last line with no newline.
- **Lighter and faster**: the file browser (Ctrl+D) searches the disk in the background; an unchanged screen with kitty pictures sends nothing; a Telegram delete of many messages costs about five times less; plain Telegram messages allocate nothing for their formatting; the start demo allocates about 40 % less a frame; old sticker previews are freed.

## v0.17-beta — 2026-11-13

### Added

- **Start demo**: at start, a 90s demo in ASCII plays over the chat until the first key or click — a tunnel lined with the three threads of the logo, fire that burns the letters, a glass cube whose faces, hatched with `#` where the chat has no text, show the chat through them, a torus that changes its shape, copper bars with a sine scroller in big letters, and Matrix rain that lays the logo and decrypts it into the motto. One effect is picked at random, then another comes every 15 seconds with a transition; the TTYLOOM logo stays in the middle and its threads weave over and under its letters. The chat stays alive behind it and shows through, its pictures too on kitty and Ghostty, dimmed like the chat, with the effects over them (sixel and Terminology pictures come back at the end). The key that stops it is not typed; a mouse move does not stop it. It ends by itself when a login prompt, a QR code or a form opens, after 10 minutes with no key on a terminal that never reports the focus, or when the terminal cannot keep 20 frames a second (a slow ssh link); it pauses while the terminal has no focus. ASCII only, on every terminal; TTYloom now asks the terminal for its colours at start (OSC 10, 11, 4) to blend with the chat under the default `terminal` theme; a terminal that does not answer gets a plain dark backdrop, with no fade. `/demo` plays it again, `/set intro off` turns it off.
- **Screensaver**: `/set screensaver 1h` (or `60m`, `3600s`) plays the start demo after that long with no key, click, wheel or paste, until the next key; `0` turns it off, the default. It never starts over a login prompt, the image viewer or mpv, waits paused while the terminal has no focus, and comes back only after some activity.

- **File browser**: Ctrl+D or `/files` lists the files sent and received in every conversation the disk cache and the open windows hold, by person: documents, photos, videos and audio, not stickers, GIFs nor link previews. The people go on the left, grouped by network, in one list in the aggregate view (F6), cut to the network of `/net`, me first for what I sent; their files on the right, newest first, with date, size, name and conversation. Typing filters the files by name: a part of it (`rapport`), or a pattern on the whole name (`*.pdf`, `*toto*.gif`), case and accents aside. Enter or a click on a file opens its menu, with "go to the message" first.
- **Click on `[Act: …]`**: a click on a window of the activity list goes to that window, on its first unread message, lit for 2 seconds, and reads it; on the message that got a reaction when one waits there (`5🔥`).
- **Menu of a file**: a click on the label of a media, or a right click on its picture, opens a menu — view, copy the image (through `wl-copy` or `xclip`), copy the absolute path (OSC 52), send to a conversation, open with `xdg-open`. "Send to a conversation" picks any chat of any network: on the network of the file the network forwards the message; elsewhere (another network, an IRC nick by DCC, one attachment of several) the file goes up as a file of mine. A file not downloaded yet downloads first, then the entry runs; a failure says so in the window. A left click on the picture still opens the viewer.

### Changed

- **The message of a reaction is lit, not selected**: going to a window where someone reacted to one of my messages now lights that message for 2 seconds instead of selecting it, so the keys typed next go to the input rather than to the keys of a selected message.
- **Received files keep their name**: a file someone sends is saved under the name its sender gave it, suffix included, in the folder of its conversation (`download_dir/<network>/<conversation>/`) with the date of its message as its time, instead of a name made of the date, the network, the chat and the message with `.bin` for any type off the allow list. When another message already holds the name, the file takes the id of its message: `report (1234).pdf`. A path separator, a control character or a bidi override in the name becomes `_`. A document downloaded under the old name moves to its new place when it shows or opens, and all of them when the file browser opens. A photo, a video, an audio or a GIF keeps its name only when its suffix is the one of its type, since the suffix steers the decoders, and one downloaded before stays where it is.
- **Opening a file of an unknown type asks**: `o` and the menu open the common types at once, as before; another type now asks "Open name?" instead of refusing. A launcher (`.desktop`, `.sh`, `.AppImage`, `.run`, `.jar`, `.exe` and the like) is still never opened.
- **Sixel and Terminology pictures no longer hold the keys**: each one was decoded, scaled and encoded on the interface loop, 15 to 40 ms a picture, so a screen of pictures (a conversation opening, a scroll, a zoom step of the viewer) froze the input for a moment. They are now made outside it, up to four at a time, and each shows as soon as it is ready; a zoom step keeps the picture before it on the screen meanwhile.

- **Go 1.27.4 and dependencies**: the build now asks for Go 1.27.4, which fixes a flaw of `net/http` (GO-2026-6859, a crash of an HTTP/1 server; ttyloom runs no server, but govulncheck finds the package reached). x/crypto v0.59.0 drops the `openpgp` package (GO-2026-5932, never used by ttyloom); x/sys, x/text, x/image, x/sync, x/term, klauspost/compress, brotli and murmur3 move to their latest releases, with no change to the code ttyloom runs beyond a gzip encoder fix. Each diff was read before the update, and the generated code and assembly were regenerated from their sources and found identical. gotd/td stays at v0.163.0 for now: its newer releases rewrite the connection core and are a day old. govulncheck finds no vulnerability.

### Fixed

- **A scrollbar shaken up and down no longer brings a FLOOD_WAIT**: each time the view touched the top of a conversation, a page of older history went out, so a thumb dragged up and down fast sent a burst of pages and Telegram stopped answering for a while; every page asked meanwhile then added its own `history: FLOOD_WAIT running` line to the window. The older page now goes out once the view has rested at the top for 0.4 seconds (wheel, PgUp and the scrollbar alike), and a history error shows once, not once per refused page.
- **A box over a picture no longer hides all of it**: a menu, the file browser or any other box that covered one cell of a picture took the whole picture off the screen. The picture now stays around the box, placed in parts that the box leaves free (kitty, sixel, Terminology), and a GIF cut that way plays in every part.
- **Old Telegram files download again**: a message kept in the cache for weeks may carry a dead file reference, and its download failed with nothing said (opening a document from the file browser did nothing). The download now asks Telegram for the message again, once, and starts over with the fresh reference, which the cache keeps; a download asked by a key or a menu that still fails says so in the window.
- **Every attachment of a Discord message shows**: several photos sent at once (from the phone app, say) are one Discord message, and only the first one showed. Each attachment now shows under the message with its own label and picture, and works like any media: it downloads to a file of its own, plays, opens in the viewer (`v`, a click, ←/→) and with `o`, and stays after a restart. Alt+↑/↓ or a click selects one; edit, delete, reply, react and pin act on the whole message. The media browser (Ctrl+M) gives each attachment a cell of its own. A message already in the disk cache gets its other attachments when Discord sends it again (the recent history of a conversation, when it opens). A message with several link previews still shows the first.

## v0.16-beta — 2026-10-28

### Added

- **Pinned messages**: the newest pinned message of a conversation shows in a red banner at the top of its window; a click on the banner jumps to it. `n` on a selected message, or "pin" in its right-click menu, pins it; `n` again unpins. Live pins and unpins follow the server. Telegram and Discord (a Discord server needs the Manage Messages right); IRC has no pins and does not offer it.
- **Local note**: `/note text` puts a one-line note on the conversation of the window, shown in the same red banner and over the pinned message while it is there; `/unnote` removes it. Local to ttyloom (`notes.toml`, next to `config.toml`): the network is not told.

### Changed

- **Mouse selection of text**: a drag now selects text cell by cell, like a terminal, and shows the selected cells in reverse video while the button is held. Only the text is taken: never the time, the `<nick>` nor the indent of a message, nor the reactions, images or day separators, also when the range goes over several lines or messages. Held on the top or the bottom row of the message area, the drag scrolls the view while there is more on that side (older history loads at the top, like PgUp), and the selection follows. A paragraph cut by the wrap is copied back as one line; a line break or a new message stays a break. On release the text goes to the clipboard (OSC 52) and the status bar says "copied to the clipboard". It works on every line of the message area: conversations, window 0, system lines and `/help`. A click with no move still selects the message.
- **GIFs played by the terminal**: on kitty and Ghostty 1.4, which play animations themselves, a GIF is sent once — its first frame, then the others over a few ticks — and the terminal loops it at the speed of the GIF. ttyloom no longer sends every frame again ten times a second, so a screen of GIFs costs almost nothing in CPU or bandwidth (ssh included), and GIFs faster than 10 frames a second play at their real speed. `gifplay` and the pause still stop them where they are. Videos, and the GIFs that would take more than 160 MB of terminal memory, keep the frames sent one by one. Other terminals are unchanged; the startup banner says `animation true` when the terminal answers.
- **GIF box and media browser load in order, with a state per cell**: the previews on the screen were all asked at once, queued in no order behind the backend's three download slots, ahead of the media of the conversation, with "loading" on every cell. They now download three at a time in the order of the grid, so the first cells show first and a cell scrolled away before its turn is never fetched. Each cell shows where it stands, in grey: its download fills it with vertical bars, left to right, as the bytes come (Telegram and Discord now report them); when the size is unknown, a band of bars sweeps it back and forth; decoding, it stays full with "decoding" on its middle line; a cell waiting for its turn says so.
- **mpv through shared memory on Ghostty 1.4**: Ghostty before 1.4 showed mpv's shared memory frames as a black screen, so ttyloom never asked for it there. From 1.4 on (told apart by its animation support), mpv reads its frames from shared memory, as on kitty: no base64 for every frame.

- **Dependencies**: gotd/td v0.163.0 follows Telegram's layer 232 (generated code only, regenerated from the schema and identical; TON addresses and the new wallet messages show as plain text). brotli v1.2.7 rejects an invalid stream earlier in its decoder, which utls reaches. x/net v0.62.0 fixes two flaws of its `html` package (GO-2026-6866, GO-2026-6860), which ttyloom does not use. Each diff was read before the update; govulncheck finds no vulnerability reached.

### Fixed

- **Discord channel mentions show the channel name**: a message linking a channel (`<#id>`) showed the raw id (`#1561746994798661694`); it now shows `#name` when the channel is known, so the name can be joined or found in the sidebar. An unknown channel keeps the id, as before.
- **A disconnection no longer lights window 0**: the gateway drops at every sleep of the laptop, and each drop counted in `[Act: 0(N)]` although the status bar already says `disconnected` live. The line still shows in window 0; a network that stops with an error counts as before.

## v0.15-beta — 2026-10-20

### Added

- **Forward a message**: `f` on a selected message, or "forward" in its right-click menu, opens the new chat box limited to the conversations of the same network; Enter forwards the message there and opens that conversation, ready for a comment. Telegram and Discord forward natively, so the receiver sees where the message comes from; IRC has no forward and does not offer it.

### Changed

- **Go 1.27**: building from source now needs Go 1.27.3 or newer, and the release binaries are built with it. Go 1.27.3 fixes a vulnerability in `crypto/x509`, which every TLS connection reaches. The two defaults Go 1.27 changes do not touch ttyloom on Linux: `SSL_CERT_FILE` overriding the system roots concerns Windows and macOS only, and goroutine labels in crash traces are only an addition.
- **Dependencies**: klauspost/compress v1.20.3 fixes a crafted zstd frame that crashed its decoder (GHSA-fpmh-frq8-7rj8; ttyloom links the decoder but never feeds it). x/text v0.43.0 makes the bidi algorithm linear instead of quadratic on long runs. go-runewidth v0.0.31 counts 39 invisible format characters as zero cells, as terminals draw them. x/crypto, x/image, x/net, x/sync, x/sys, x/term and murmur3 follow, with no change that reaches ttyloom. The CI moves to govulncheck v1.9.0, upload-artifact v7.0.2 and download-artifact v8.0.2. Each diff was read before the update, and the license bundle under `licenses/` follows. govulncheck finds no vulnerability reached.

### Fixed

- **Ghost lines on Discord**: Discord also updates old messages (a link unfurled again, a thread started under one); such an update showed the old message again as a new line at the bottom of the window, gone after a restart. An edit now only changes a message that is already shown.

## v0.14-beta — 2026-10-09

### Added

- **Sixel images**: foot, WezTerm, xterm and the other terminals that answer sixel to DA1 show photos, stickers and GIF frames in pixels, in the conversation, the GIF picker, the media browser and the viewer (with its zoom). The encoder is in Go (adaptive palette of 256 colours, dithering), each picture encoded once per size and kept. `/set images sixel`, or `auto` when the terminal has no kitty graphics.
- **Terminology images (first version)**: Terminology, recognised by its answer to DA3, draws the pictures itself from a file (`ESC } i c`, as `tycat` does); its cell size comes from its own query. As it can neither crop nor enlarge, it gets a PNG of what the cells show — the frame as it is, or the zoomed region of the viewer, or the visible part of a picture cut by the view — in a private directory (0700, under `XDG_RUNTIME_DIR`) removed at exit. Same machine only. `/set images terminology`, or `auto` after kitty and sixel.
- **Videos with sound through mpv**: when `mpv` is installed, `l` on a video gives the whole terminal to mpv (software decoding) until it ends: sound, seeking and the other mpv keys, `q` to come back. Messages keep arriving meanwhile. mpv opens the file through libavformat with no nested access, so a text file sent as a video cannot make it fetch an address. If mpv fails, the line says so and FFmpeg plays the video silently in the conversation, as before. A video already playing in the conversation (`autoplay`) keeps `l` as pause; `s` then `l` opens it in mpv. The output follows the terminal, which the start-up probe now asks for sixel (DA1) and for shared memory (a 1-pixel `t=s` query): kitty graphics, with shared memory on a local kitty (not on Ghostty, which shows black with it); sixel; text half blocks in 24-bit or 256 colours. The `terminal` line of window 0 shows both answers.

### Changed

- **Only the rows that changed are sent**: a frame is split by screen row and compared with the last one; typing a letter rewrites the input line instead of the whole screen. Sixel and Terminology pictures go again only when a row under them changes.
- **Window 0 stays calm at connection**: the lines nobody waits for (connected, chats loaded, sync, MOTD, notices of the server, SASL login) no longer count as activity; window 0 shows in `[Act: …]` in the plain colour with no count until visited. Errors, disconnections, invitations and notices from people count as before.
- **Dependencies**: Go 1.26.9 and x/net v0.60.0 fix the vulnerabilities published since v0.13-beta in `net/http`, its HTTP/2 transport, `net/textproto` and `crypto/tls` (GO-2026-6603 to GO-2026-6617), which the update check and the Discord client reached; the license bundle under `licenses/` follows. govulncheck finds no vulnerability reached.
- **The replies of a query** (`/q nick`) show in the window where the query is open, as `*nick* text` (a notice as `-NickServ- text`), as well as in the conversation with that person; seen there, they count as read. After a `/msg` with no query, they still go to the conversation only.

## v0.13-beta — 2026-10-07

### Added

- **`/alias` and `/unalias`**: `/alias ident /msg nickserv identify …` makes `/ident` run that line, with what follows the name appended (`/alias ver /ctcp version`, then `/ver govlog`); a text that is no command goes to the current conversation as a message. `/alias` lists them; the names of the commands of ttyloom are refused, and an alias never runs another one. Saved in `commands.toml` (0600).
- **Reactions to your messages** made while you look elsewhere are no longer silent: the last one shows at the end of the conversation's sidebar line and in `[Act: …]` (`5🔥`), a notification names who reacted and quotes your message (no bell), and going to the window selects the message that got it. On Telegram the unread reactions of the start-up list show 👍.
- **Emoji shortcodes**: typing `:` then a letter opens a box of matching emojis above the input, the same box as `@`, each with its shortcode (gemoji ones such as `:+1:` and `:tada:`, and one made from the Unicode name). Tab, Enter or a click inserts the emoji; Enter on a single letter sends `:D` as typed; the closing `:` of a whole shortcode converts it. On Discord, the custom emojis of the server come first.

### Changed

- **A muted chat** keeps its unread count in its own line only: not in `[Act: …]` nor in the count of its tab.

### Fixed

- **Telegram mentions** are read on the server when you read their chat: the phone and the other clients drop their @ badge. Reading the history left them unread, as the mentions and the replies to you are read apart.
- **A notice sent to you** (the answers of NickServ) shows in your conversation with its sender when that conversation has a window, next to what you wrote, instead of window 0. With no such window it still goes to window 0, as the server notices do.
- **`/join #room key` in a room already joined** saves the key for the next connections instead of dropping it.
- **Discord DMs** are back in the sidebar, titled after the correspondent, and `/m` completes their names again. Built with Go 1.27, whose JSON decoder drops the `recipient_ids` of the READY the way ningen reads them, the DMs had no recipient: arikawa left the one-to-one ones out and a group DM with no name showed its id.
- **The Discord member box** (F3) of a server under 100 members no longer fails with "panic in Participants: makeslice: cap out of range" once another channel of the server has loaded the list.
- **Discord server channels** no longer offer "delete the chat" in their menu: it asked for a confirmation, then did nothing.
- **The pulse of a hot window** in the sidebar inverts its counter only, not the space in front of it.

## v0.12-beta — 2026-10-05

### Added

- **Previous and next in the viewer**: ←/→ show the media before and after, in the conversation or in the media browser the viewer was opened from; ↑/↓ and Shift+←/→ pan a zoomed image.

### Changed

- **GIF picker and media browser** are large boxes again: up to six previews by four rows; a smaller terminal shrinks the previews first, then shows fewer columns or rows. The scrollbar thickens under the pointer, and a drag of its thumb scrolls.
- **A new `config.toml`** lists `multiline`, `spell`, `spell_quotes`, `sidebar` and `members` too, and its IRC block `user`, `realname`, `dcc_ip` and `dcc_ports`; the comments of the file follow the code (F6 for the aggregate view, avatars in the sidebar, `$LC_MESSAGES` for the language, the `[telegram]` section that replaces the top-level keys).
- **The manual, the README, the account and hooks guides and `/help`** were checked against the code: Discord's global search asks the ten most recently active servers, `/send` keeps the media kind of a video or a sound file on Telegram, `/history` asks at most what a window keeps, the bell and the notifications follow the same rule, IRC notices, `/nick`, `/ctcp` and DCC are described as they work, and the help of F4, F7, `/log` and `/me` is fixed.
- **Dependencies**: arikawa moves to the head of its v3 branch, and ningen stays at the head of its own (read states now carry their type and badge count, and a message the thread it started); brotli v1.2.6, OpenTelemetry v1.47.0 and x/tools v0.51.0 move along; builds use Go 1.26.8; the license bundle under `licenses/` is regenerated to match. govulncheck and osv-scanner find no vulnerability reached.

### Fixed

- **`/join #room` with several IRC networks**, from a window of none of them, asks which one instead of joining the room on all of them; the tab (F9) or `/net` picks the network of a lookup.
- **IRC `/cycle`** joins a room with a key again with its saved key.
- **An `[[irc]]` table with no `port`** dials 6697 with TLS, 6667 without, instead of port 0.
- **IRC messages** no longer offer "delete", which IRC cannot do.
- **`/help log`** shows the `log` option, `/help /log` the command.

## v0.11-beta — 2026-10-05

### Added

- **Media browser**: Ctrl+M (with the kitty keyboard protocol) or `/media [media|gifs|files]` lists the photos and videos, the GIFs or the files of the conversation, sent by anyone, newest first, on Telegram and Discord. Six at a time with a scrollbar, older pages load as you scroll; Enter or a click shows the media, `j` goes to its message, `o` opens it.
- **`/mute` and `/unmute`**: a muted conversation rings no bell, sends no notification and never pulses in the sidebar, even on a mention; its unread count stays, dimmed. `/mute` alone in a window with no conversation lists them. Saved in `muted.toml`, local to ttyloom.
- **Update check**: `update_check = true` (or `/set update_check on`) asks GitHub at start, in the background, whether a newer release exists, and window 0 names it with its build id. Off by default: no request is made unless you turn it on. Each build has an id, the first 8 hex digits of its source commit, shown in window 0 at start and by `ttyloom --version`.

### Changed

- **No more blinking**: every frame goes to the terminal as one synchronized update (DEC mode 2026: Ghostty, kitty, WezTerm, foot and most recent terminals), so the screen never shows a half-drawn frame, and a repaint that changes nothing is not sent at all. An idle client no longer repaints three times a second: the long title of the current sidebar line scrolls once after it changes, then rests.
- **GIF picker**: six previews at a time with a scrollbar (the wheel or a click on it moves the rows), and only the preview under the mouse, or the one the arrows reached, plays; the others hold their frame. Previews far from the view let their decoded frames go.
- **Bell and notifications** of a burst merge: one at once, then one for the last message after 2 seconds, instead of one per message.
- **IRC highlights**: your nick as a word in a room ("chris: are you there?") rings, notifies and marks the window hot like a private message; a muted room stays quiet.
- **A pasted tab** becomes four spaces instead of one, so pasted code keeps its indentation.
- **Cache and download folders**: at start, GIF previews, media thumbnails and custom emoji images unused for a week are removed, and so are pasted images never sent after a day.
- **Release workflow**: the tests and the build run without write or signing rights, and a separate job attests and publishes; CI checks that `licenses/` follows `go.mod`.
- **Faster frames**: style sequences are built once, the lines of a window are drawn into reused buffers, sorting the sidebar by name costs a millisecond a frame instead of ten with a thousand chats, and a long word wraps in linear time.

### Fixed

- **IRC `/me` lines** read `* nick does` alone, without the `<nick>` that came before them.
- **Sidebar filter**: the wheel over the sidebar drops the filter, then steps as usual; a filter typed unseen no longer blocks the wheel.
- **IRC times**: lines received from the server show local time; they showed UTC, with UTC day separators.
- **F1** in a terminal without the kitty keyboard protocol (xterm, GNOME Terminal, Konsole) no longer cancels the input and types "OP".
- **Separator line**: its last cell is no longer erased in some terminals.
- **Security**: an IRC nick carrying terminal escape sequences no longer reaches the terminal through the @mention box or Tab completion; the input line is drawn with control characters blanked.
- **Crash**: with `/set spell` on, a login prompt or a cancelled edit while the correction box (Ctrl+R) was open no longer crashes the client.
- **`/msg`, `/rename`, `/whois` with a name of several words**: a whole chat title, as Tab puts it, is the target and the rest of the line is the message or the new name — no more "room hello" sent, nor a message to the chat named like the first word.
- **Names typed without their accents** (`/query`, `/msg`, `/whois`, `/rename`, `/window`, Tab) find "Stéfany" from "stef" as the sidebar filter does, instead of asking the network to resolve "stef" as a public username.
- **No bell nor notification** for a message you are reading in the aggregate view.
- **Drafts stay with their window**: opening a chat that had no window, closing the window shown (`/close`, the menu, a chat gone from the account) and Up/Down in the input history no longer carry a draft into another chat nor wipe the one of the window you land on.
- **A login prompt** that comes during an edit or a reply ends it (its text no longer comes back as a draft that Enter would send), and gives back the theme in use when it closes the theme picker.
- **`/join &room key` and `/join !room key`** hide the key like `#room key`.
- **`/history N`** asks at most what a window keeps (2000 messages, or `cache_messages`), one page at a time.
- **@mention box**: a click picks the member under the pointer instead of going through to the message under the box (and its link); IRC nicks show and filter whole.
- **Two boxes at once** (the Networks box coming back while another box is open): the one drawn on top is the one that takes the keys.
- **Tab and Ctrl+W in the expanded editor** stop at a line break; repeated Tab shows the long list once instead of filling the window.
- **Paste** goes into the query of the global search and of the new chat box, as in the GIF box.
- **Sidebar**: leaving the terminal with the pointer over the sidebar gives the keyboard back to the input line; folding a section while a filter is typed ends the filter, so the fold shows at once.
- **"o" on a link preview** (the key, the palette entry, `/open`, and inside the preview) asks before it opens the page, as a click on it already did.
- **GIFs play at their real speed**: a GIF made of frames shorter than 100 ms played up to three times too slowly. It now keeps one frame per 100 ms and loops in the time it takes in a browser, with less memory.
- **Memory of images and GIFs**: decoded frames no longer hold up to twice their size in spare buffer, and the frames budget counts what they really hold. A stopped video releases its decoded frames. A GIF off the screen is decoded only when its line shows; font zoom with the GIF box or the emoji picker open no longer decodes their previews again at message size.
- **F4, `/set video` and `/set maps`** no longer download and decode again every media of every window: the last page of the shown window loads at once, the rest when it shows.
- **Half-block GIFs above the view** no longer animate and repaint the screen at every tick.
- **A failed download** no longer opens its file later, without a key press, when a new download of it succeeds.
- **16-bit PNG images** of more than 20 Mpx are refused before decoding (one took up to 390 MB).
- **Ctrl+V of a large text** is refused while it is read, instead of freezing the input while it is cleaned.
- **Custom emoji names** that are not `:name:` no longer show in the emoji picker.
- **The cache write** no longer reads the state of a photo while its larger variant downloads (a rare data race).
- **Muted IRC rooms** stay muted when the server's case mapping renames the chats at connection.
- **Telegram FLOOD_WAIT**: once Telegram asks to wait, the history sync, `/search` and the media browser stop asking until the wait is over, instead of one refused request and one error line per chat; read marks and typing hints pause too.
- **Typing line on Telegram**: a cleared draft, a voice-chat speaker or an emoji tap no longer shows as "typing".
- **Telegram replies to another chat** (a channel post) quote that chat and its text, instead of an unrelated message of the current chat.
- **Deleting a long Telegram chat** deletes its whole history, not only the first part.
- **Telegram replies** show at once; their quote fills in a moment later, and the messages after them no longer wait.
- **Telegram mentions**: a member picked in the member box without a @username is mentioned for real (link and notification).
- **Telegram chats left or deleted on another device** leave the sidebar at the next start.
- **Discord forwards** show the forwarded text and file, with the channel they come from, instead of an empty line.
- **Discord quotes** of a multi-line message stay on one line instead of reading as the text of the reply.
- **Older Discord messages**: dropping your reaction and `i` work beyond the newest hundred messages of a channel.
- **Discord search** on a server or a DM whose index is still being built says so (after one retry) instead of "no result"; the media browser too.
- **Discord downloads** no longer fail after 60 s on a slow link; only a download that stops moving is cut.
- **Discord custom emojis** are no longer saved with every channel: `dialogs.gob` of a big account stays small.
- **Revoked Discord token** (password change, "log out of all devices"): the network stops and says why, and `/discord login` shows a new QR code.
- **Library messages** (Discord gateway errors, failed read acks) no longer print over the screen.
- **Discord global search** asks the ten most recently active servers, paced, instead of every server at once.
- **Old Discord attachments**: a file read days later downloads again (its link is signed anew) instead of failing with 404.
- **Discord GIFs** play from any provider, through Discord's media proxy: the provider no longer sees who reads them.
- **Discord reactions cleared by a moderator** disappear at once.
- **Discord custom emojis in a code block** stay as typed.
- **GIFs uploaded on Discord** play in the chat, and stay in the Media tab of the browser.
- **IRC notices, invites and SASL answers** (NickServ, a refused password, "you are now logged in") show in window 0, and so does the warning of a password withheld without TLS.
- **IRC `/me`** goes out as a real action: the other clients show `* you waves`, not an italic message from you.
- **IRC `/motd`** no longer identifies to NickServ again nor rejoins every room.
- **IRC after a kick or a disconnection**: the room no longer counts as joined and its members leave the nick completion; a `/join`, `/whois` or member list waiting when the connection drops gets an error instead of waiting for ever.
- **IRC rooms with a key** are saved with it and joined with it at the next start.
- **IRC reconnection** joins the rooms in a few grouped lines, not one line per room in a burst.
- **IRC nick changes** are followed: mentions, hooks and `/me` use your current nick.
- **IRC `/topic #other`** no longer opens a window for a room you are not in.
- **IRC `/join` forwarded (470) or refused during a split (437)** answers at once instead of "resolving…" for ever.
- **IRC stop during a connection**: `/irc disconnect` while a server never answers ends at once.
- **IRC on Ergo**: two nicks that differ by a bracket are no longer one chat.
- **IRC `/mode` and `/whowas` answers** are translated.
- **IRC messages to the ops of a room** (`@#room`) show in the room, marked, instead of in a private chat with the sender.
- **IRC room and ignore lists** are saved in the right order (two `/ignore` in a row keep the latest list), and a save can no longer freeze the client.
- **`nickserv_password_cmd`** runs at start before the screen is taken, so a terminal pinentry works, like Discord's `token_cmd`.
- **config.toml**: an `[[irc]]` table with a refused name is reported and kept, never erased by the next save; a symlinked `config.toml` stays a link; files are on the disk before they replace the old ones.
- **Secret commands** (`token_cmd`, `nickserv_password_cmd`) give up after 30 s even when a child process keeps their output open.
- **Language**: `LC_MESSAGES` is followed before `LANG`.

## v0.10-beta — 2026-09-29

### Added

- **Sidebar filter**: with the pointer over the sidebar, or after Shift+Tab, typing filters the list (case and accents apart) and underlines the text in each name; ↑/↓ move a cursor, Enter opens the line and gives the keyboard back to the input line, so the next message goes to that chat; Escape drops the filter. Both sidebar modes, conversations and windows.
- **Back where you left**: the conversation shown when you quit, a room or a private chat, opens again at the next start, once its network has listed its chats (`last.toml`).
- **`/shrug [text]`** (or `/shrugs`) sends the text followed by `¯\_(ツ)_/¯`; on Discord the shrug goes out escaped, so its arm stays.

### Changed

- **F2 and F3 are kept across restarts**: `sidebar` (`hidden`, `chats`, `windows`) and `members` in `config.toml`, written by F2 and F3 like F4 to F7 write theirs.
- **Closing the terminal** (SIGHUP) or a `kill` (SIGTERM) quits like `/quit`: the cache is written instead of being cut.
- **Dependencies**: ningen follows the head of its v3 branch, which brings arikawa past v3.6.0 (the member of a guild message now carries its user, activity start times read in milliseconds; the gateway capabilities sent at login stay the same); x/crypto v0.57.0, x/net v0.59.0, x/time v0.16.0, klauspost/compress v1.20.1 and the other indirect modules move along; the license bundle under `licenses/` is regenerated to match.

## v0.9-beta — 2026-09-24

### Added

- **Hooks**: `hooks.toml`, next to `config.toml`, runs a program when an incoming message matches its filters (network, chat, kind, sender, pattern, mention); its output is sent as a reply, put in the input line, shown in the window, or ignored. `/hooks` lists them with their counters, `/hooks reload` reads the file again, `/hooks test <name> <text>` tries one without sending anything. At most 4 runs at a time and 10 sent replies a minute per hook; your own messages, notices and messages caught up after a cut never fire one. [docs/hooks.md](docs/hooks.md).

### Changed

- **Telegram `/whois`** shows the id of the account, the value `from` takes in `hooks.toml`.

## v0.8-beta — 2026-09-23

### Added

- **Networks box**: `/networks`, and at the first start, lists each network and its state; a page per network adds one (Telegram: how to get an api_id, then the QR code; Discord: the QR code or a token_cmd; IRC: the form of `/irc add`); connect, disconnect, log out of the account and remove (IRC) from it. ttyloom now starts with no network configured.
- **Age colour in the window list**: in window mode, the number and the name of a chat window fade with the age of its last message, from the text colour (less than an hour) to the dim colour (a week or more), in four steps. The `terminal` theme, with no RGB colours, has two: the last 24 hours, then older. The unread counter, the mention pulse and the current line keep their colours.

### Changed

- **Networks are modules**: Telegram, Discord and IRC each bring their configuration, launch, commands and texts from their own package under `protocols/`; adding a network is a package and one line in `cmd/ttyloom/main.go` ([docs/modules.md](docs/modules.md)). Nothing changes in `config.toml`, except that a file the client rewrites (`/set`, F4 to F7) lists its sections in alphabetical order.
- **Texts that named Telegram on every network**: the `/whois` line of a renamed chat names its network ("title on discord: …"), and the separator of the new-message box says "from the network".
- **IRC commands with several IRC networks**: typed outside an IRC window, they answer "several irc networks: …".
- **`/help`**: `/telegram`, `/discord`, `/irc` and `/dcc` now come at the end of the "chats" section, after the commands of the client.
- **Discord guild sections** come from the group the Discord module gives each channel; at the first start after the update they appear once the channel list arrives from the server.

## v0.7-beta — 2026-09-23

### Added

- **Full-size Telegram photos**: the conversation keeps the 800 px size, but the full-screen preview (a click on the image, `v`, `/view`) and `o` / `/open` now take the largest size Telegram has (1280 or 2560 px), downloaded once into `download_dir` next to the inline file, with a `_full` suffix. Photos with nothing above 800 px change nothing. The local history cache moves to format 3 and is rebuilt from the network at the first start: the older scrollback comes back as you scroll up, the downloaded files are reused as they are.

### Security

- **IRC password no longer sent in clear**: on a connection without TLS, neither SASL PLAIN nor `NickServ IDENTIFY` sends the password any more, unless the new `[[irc]] password_without_tls = true` key is set; a warning line says so at connection. The NickServ fallback itself is now sent only when the server offers no SASL at all, and never again after a SASL failure (no more IDENTIFY on top of a rejected SASL attempt). The `/irc add` form refuses `TLS = no` together with a NickServ password.
- **New `[[irc]]` key `nickserv_password_cmd`**: runs a command (no shell, 30 s timeout) that prints the NickServ password, like the Discord `token_cmd`. It wins over `nickserv_password`, which still works; a failing command is a launch error of the network.
- **CTCP hygiene**: VERSION, PING, TIME and CLIENTINFO requests are answered only when sent directly to me, never from an ignored nick, and at most 3 in a burst then one every 2 seconds; USERINFO is no longer answered.
- **DCC SEND hardening**: the listener now binds only the announced address (`dcc_ip`, else the IRC socket's), not every interface. An incoming offer pointing to `0.0.0.0`, loopback (unless my own `dcc_ip` is loopback), multicast or link-local is refused with a warning line; the offer label shows the `ip:port` it points to (`passive` for a reverse offer).
- **Desktop notifications**: the body now escapes `&`, `<` and `>`, so markup from a remote sender shows as plain text instead of being interpreted.
- **Remote text sanitized once at ingestion**: chat titles, usernames, sender names, message bodies, media labels and link descriptions, member lists, WHO/WHOIS/MOTD lines, login prompts, typing notices, search hits and error texts are neutralised when they arrive and when the cache is read, so a terminal escape sequence never reaches the stored data, the cache file, the window log or the clipboard.
- **Masked links ask before opening**: a click on a link whose text is not its target (a masked link, or the label of a link preview) now asks "Open `<url>`?" first; a plain link still opens at once. `mailto:` links with a query or a fragment (`?subject=`, `?attach=`, `#...`) are no longer clickable and are no longer sent as OSC 8 links.

### Fixed

- **Reactions read on Telegram**: a reaction to one of my messages no longer stays "new" on the phone. It is marked read on the server when it arrives in the window shown while the terminal has the focus, or at the next visit of the window; the unread reactions the dialog list reports at start-up are read the same way.
- **IRC history survives a reconnect**: a nick already in use at login (ghost, quick restart, changed nick in `config.toml`) no longer wipes the network cache — history, sidebar entries and `/rename` aliases survive.
- **`/part` and leaving a chat keep the history file on disk**: `/part`, the sidebar menu "leave the room" and "delete the chat" close the window and drop the sidebar entry, but the history file stays; it plays again when the room or query is opened again. When a query partner changes nick, the private window stays open with its history and shows "X is now known as Y"; the new nick opens its own window at its next message.
- **`/clear` no longer shrinks the disk history**: on any network, the next write merges the window into the file instead of replacing it.
- **Account switch archives the old cache instead of deleting it**: on Telegram and Discord, logging in with another account moves the old cache directory aside as `<dir>.old-<timestamp>`.
- **Cache format bumps no longer discard history**: IRC histories survive a cache format change (Telegram and Discord still refetch, since the server keeps their history); a history file that cannot be read is kept as `<id>.gob.bak-<version>` next to the new one. At start, when a cache's chat list cannot be read, its history files are no longer deleted — kept on IRC, moved aside elsewhere.
- **DCC SEND completion**: a send is reported as sent only after the peer acknowledged the whole file; a peer that closes early or stays silent 2 minutes now gives an error on the line instead of a false success.
- **`/nick` sticks**: the underlying IRC library no longer reverts it to the configured nick at the next keepalive.
- **`/ignore` also hides service lines**: JOIN, PART, QUIT, NICK, TOPIC and MODE lines of an ignored mask are dropped too (the member list still follows them).
- **Outbound IRC pacing**: lines I type or paste (messages, commands, DCC offers) now go out at most 4 at once, then one per second, avoiding an "Excess Flood" disconnect on a burst.
- **`/msg` targeting**: it now sends only to an exact chat name or a unique name prefix; a word found only inside a chat name is refused with "unknown" instead of being guessed.
- **Late terminal answers stay out of the input line**: a slow-link reply such as the kitty graphics probe no longer appears as typed text.
- **Confirmation debounce**: a `y` typed less than 300 ms after a confirmation question cancels it instead of confirming it (for example `dy` typed over one of my selected messages).
- **`@` mention box**: it now inserts and sends a member's plain name, without the `★` admin mark or the `(me)` suffix, and also offers IRC operators and voiced users. Nick completion now lists room members in sorted order.
- **Control characters removed from login prompts**: the question of a login prompt (for example the Discord QR scanner name) is stripped before the input line is drawn.
- **`cleanParts` no longer races a second instance**: at start, TTYloom now removes only the `.part-*` download temp files untouched for more than an hour, so a second running instance keeps its downloads.
- **`Config.Save` keeps unknown keys**: saving the configuration (`/set`, `/theme`, F4 to F7) keeps the top-level keys of `config.toml` this version does not know (comments are still lost; a file with such keys is written back with its keys sorted). When `config.toml` no longer parses (for example after a hand edit while TTYloom runs), a save no longer overwrites it — the error line names the file.
- **Disconnected upload no longer waits forever**: an upload waiting for a free upload slot now ends with an error if its network disconnects, instead of waiting indefinitely.
- **Sidebar highlight**: a chat line no longer stays highlighted after its context menu is closed by a login prompt or an account change.
- **Tab completion for `/set multiline `**: it now offers `on`/`off` like every other on/off key (the completion list used to forget that key).
- **NAMES, WHOIS and MOTD answers capped**: at 10000 lines each.

### Changed

- **IRC `/part` semantics**: leaving a room or a query closes the window and the sidebar entry but is no longer a destructive "forget the history" action (see Fixed, above).
- **Performance**: with many windows open, read receipts, edits and reactions now update only the views of their own chat, using much less CPU; history pages (including the start-up sync) no longer force a redraw of every window; day separators are no longer rebuilt at every frame.
- **Dependencies**: gotd/td v0.162.0, go-runewidth v0.0.30, x/image v0.46.0, x/sys v0.48.0, x/term v0.46.0 and x/text v0.42.0 (the indirect modules moved along, x/crypto v0.56.0 among them); the license bundle under `licenses/` is regenerated to match.

## v0.6-beta — 2026-09-14

- **GIF playback**: `gifplay = "always" | "hover" | "off"` in the configuration, `/set gifplay` live. `hover` moves only the GIF of the message under the mouse, the others hold their frame; `off` shows the first frame alone. Changing it reloads nothing. The GIF box and the preview play whatever the setting.

- **`/irc delete <name>`**: removes the `[[irc]]` table from `config.toml`, stops the network, closes its windows and drops its chats from the sidebar; Tab completes it. The cache directory of the network stays on disk.

- **Cursor under a GIF**: an animated frame in kitty went out with the cursor hidden for the whole of its bytes, so the input cursor went out and back at every frame. The bytes now go first (`a=t`), the cursor hides for the placement alone.

- **Tab bar**: the tabs leave their own line and sit at the right of the status line, right-aligned on its last column; `all` becomes `[*]`. The current tab, in its own colour, now names the network of the window shown, so the `[net]` segment of the status line goes while the tabs are on (it comes back with the tabs off, or with a single network). A narrow line gives the room by dropping whole segments of its left part, from the end — the flash message first, then `[away: …]`, `[Act: …]`, `[img: …]` — so it never ends in the middle of one; the clock, the account and the window stay, and the tabs go only when they no longer fit alone. The message area gains the line the old bar took.

- **Screenshots and documentation**: the screenshots are regenerated with real frames of the Discord and Telegram GIF searches (`scripts/gifshots.go`), a new tab mode scene shows an IRC channel, a WHOIS answer, a hot counter and the away segment, and the SVG exporter now takes the cell widths from the renderer and a colour emoji font, so emoji keep their size and colours and the overlays stay aligned. The documentation is in English only: the French README, manuals and screenshots are gone, a Languages table in the README lists the interface languages, and the changelog is in English. The manual, the README and the built-in help were checked line by line against the code: `/join #room [key]`, the IRC `/whois` rule, `/away`, the tab scoping of *Ctrl+X* and *Alt+←/→*, the Tab completion sources, `/part` instead of the non-existent `/leave`, the `g` key, `disconnect` on `/telegram` and `/discord`, `irc:<name>` on `/net`, IRC in the account setup guide.

## v0.5-beta — 2026-09-13

- **Versioning**: the project stays in beta; versions 1.0.0, 1.1.0, 1.1.1 and 1.2.0 become 0.1-beta to 0.4-beta below, the v1.x GitHub releases are withdrawn and the next versions follow the `v0.N-beta` form.
- **Tabs per network**: *F9* turns on a `[all] [telegram(6)] [discord(5)] [irc:libera]` bar above the status bar and moves from one tab to the next (a click does too), in network name order; a network tab shows only its windows (*Ctrl+X*, *Alt+←/→*, sidebar, aggregate view, *[Act: …]*), window 0 included, *Alt+N*, */win N* and */N* reach everything and the tab follows, and coming back to a tab returns to the last window seen on that network; `tabs = false` in the configuration, `/set tabs off` removes the bar. Same filter as `/net` and *Shift+F2*, no effect with a single network.
- **Hot windows**: a private message or a pending mention colours the `(N)` counter of the window in the mention colour, in bold, pulsing one second out of two, in the status bar, on the network tab and in the sidebar; visiting the window puts it out.
- **IRC commands**: `/part`, `/cycle`, `/topic`, `/nick`, `/notice`, `/invite`, `/names`, `/mode` (`/mode #room +ntk key`), `/kick`, `/ban` and `/kickban` (`*!*@host` mask through USERHOST), `/who`, `/whowas`, `/whois <nick>` in a framed layout, `/motd` (and the MOTD in window 0 at connection), `/ctcp`, `/quote`, `/ignore` (persistent masks in the `ignores` key of the `[[irc]]` table); `/join #room key`. Available in an IRC context only: a window of the network, the IRC tab or a single IRC network; the answers arrive in the window they were typed in, server errors in window 0. Tab completion of nicks and rooms given as arguments, of CTCP names and of masks; a nick at the start of a message becomes `nick: `.
- **/away [message]**: away on the networks that allow it (IRC `AWAY`, Discord idle with a custom status, experimental; nothing on Telegram); every network from the `all` tab, the only network of the current tab otherwise; `/away` alone comes back; an `[away: …]` segment in the status bar, nothing is said in the rooms.
- **IRC**: third network, as many servers as wanted, with no bouncer and no helper program (`ergochat/irc-go`). One `[[irc]]` table per network in `config.toml`, key `irc:<name>` (`/net irc:libera`, a sidebar section under its name, superscript `ⁱ`). `/irc add` opens an overlay form (name, host, port, TLS, nick, user, real name, NickServ password; ← → on the host scroll through thirteen known networks, Libera.Chat, OFTC, EFnet, DALnet, Undernet, IRCnet, QuakeNet, Rizon, hackint, GameSurge, EsperNet, Snoonet, tilde.chat, with host, port and TLS), writes the table and connects; `/irc` gives the state, `/irc connect` and `/irc disconnect <name>` start and stop a network. SASL PLAIN when the server announces it, `NickServ IDENTIFY` otherwise. The rooms joined (`/join`) are remembered in the table and joined again at start-up, `/leave` removes them; the disk cache is the scrollback, the server has no history. mIRC bold/italic/underline codes kept on reception (colours removed) and emitted for the styles of the draft; `/me`, `/whois` (aggregated WHOIS), *F3* (NAMES), service lines for JOIN/PART/QUIT/NICK/KICK/TOPIC/MODE, notices in window 0. Edits, reactions, receipts and search hidden. A `#room` typed from an unlinked window goes to the IRC networks only; from a linked window, to its own network only (two IRC networks no longer join the same room).
- **DCC**: `/dcc send <nick> <path>` (and `/send` in an IRC private conversation) sends a file from client to client, `/dcc get [nick]` accepts the last offer received (or the download key on its line), `/dcc` lists offers and transfers. Reverse offers accepted; `dcc_ip` and `dcc_ports` in the table for a NAT. No resume and no DCC CHAT.
- **Networks**: `/telegram disconnect` and `/discord disconnect` cut the connection while keeping the session; `login` connects again without a QR code. A network back after an outage reads the recent page of its loaded windows again (the displayed window right away, the others at their next visit): the messages of the interval take their place in the window instead of being lost, or put at the top where nobody looks.
- **Message menu**: a right click on a message opens its context menu where the click happened, the quick reactions of the conversation on the first line (seven at most, clickable), then its actions, edit and delete last (delete in the error colour); the entry under the pointer is the current entry. The help line of the selection and of the hover disappears, as does the guessed quick-reaction emoji; `hover = menu` and `highlight` now come to the same thing (highlight of the message under the pointer).
- **Deleted message**: a click on the *(deleted)* mark reveals the content kept by the cache (text, media, reactions), the next click hides it again.
- **Ctrl+↑ / Ctrl+↓**: from an empty input, *Ctrl+↑* edits my last message, then walks up from one of my messages to the next, *Ctrl+↓* comes back down; past the most recent one, the edit is left and the input cleared. A draft is never replaced.
- **Custom Discord emojis**: a received `<:name:id>` is displayed as `:name:`; the picker (*Ctrl+T*, *r*) lists the emojis of the server first, searched by their name, inserted as `:name:` and sent with their identifier; in kitty, their image takes the cell of the grid, downloaded once for the session. As Discord accepts any emoji as a reaction, the reaction picker there is the whole table, with the search.
- **Mentions by identifier**: the `@` box also offers the members with no nickname; the choice inserts `@Name`, sending turns it into a mention by identifier (Telegram entity, Discord `<@id>`), the longest name first so that “Bob” leaves “@Bobby” alone.
- **Sidebar**: `sidebar_split` (the `⊟` of the header, or `/set`) cuts the window list in two sections, rooms then direct messages, each in the order of `sidebar_sort`; numbers aligned to the right, marker stuck to the name; a Discord `#general` no longer doubles its `#` (sidebar, input label, new conversation, search), and a marker typed in `/rename` is removed.
- **Idle**: the terminal only counts as away after 1.5 s without focus; a quicker round trip marks nothing as read and leaves the red line, the counters and the bell in place.
- **Completion**: the choice lists of a double *Tab* are removed from the window by *Esc*.
- **Display**: the cursor is hidden while a kitty image is written (no more erratic blinking on the input line); the trace of a panic caught in a network goes to `/debug`.

## v0.4-beta — 2026-09-10

- **Documentation**: READMEs, manuals and built-in help (`/help`) checked against the code; `wl-copy`/`xclip` tools of the image copy, Discord GIF provider (KLIPY, no longer Tenor), *Alt+Backspace*, scope of the input styles.
- **Viewer**: *c* copies the displayed image to the system clipboard (`wl-copy` under Wayland, `xclip` under X11), ready to paste in another application; a video is refused.
- **Input styles**: *Ctrl+B*, *Ctrl+I*, *Ctrl+U* toggle bold, italic and underline at the cursor, and can be combined (underline+italic); the input line shows the style, the status bar the open styles (`[bold+underline]`), *Backspace* on a toggle cancels it. Sent as markdown on Discord and as entities on Telegram, with a styled local echo; valid as well when editing a message (*e*) and for `/me`, where the markers used to go out as raw bytes. *Ctrl+U* no longer deletes to the start of the line (*Ctrl+K* and *Ctrl+W* remain); *Ctrl+I* needs the kitty keyboard protocol, elsewhere it is *Tab*.
- **Scrolling over images**: an image cut by the top or the bottom of the window shows its visible part (kitty cropping) instead of being moved up whole or left blank; scrolling advances line by line.
- **Back to the last message**: scrolled up in the history, a *↓ last message* pill at the bottom right of the messages brings you back to the end in one click; it disappears under an image placed at that spot.
- **Ctrl+L**: clears the current window like the `clear` of a terminal; the lines stay in the history and come back with *Page Up* or the wheel (`/clear` still deletes them).
- **Completion**: `/m `, `/q ` and `/j ` followed by Tab with no letter show a short list (20), then a larger list (100) at the second Tab, contacts online first; `/join` offers channels and groups only, `/query` private chats only, `/msg` everything. Commands cycle in alphabetical order (`/ne` → `/net` → `/new`); a unique prefix resolves without Tab. `/qu` is an explicit alias of `/query`.
- **Query mode**: `/q name` and `/j channel` fix the send target while keeping the current flow visible, in every window, the aggregated window 0 included. `/q` or `/j` alone closes the mode. The target survives incoming messages and window changes; a late resolution result does not reopen a closed mode. As in ircii, the message sent is also displayed in the current window as `[msg(name)] text`, between “Opening conversation with name” and “Closing conversation with name”, without entering its history; `/msg` does the same without opening the mode.
- **Discord GIFs**: the `static.klipy.com` CDN of the current results is accepted; the previews all stayed on “discord: media URL refused”. Searches now explicitly ask the Discord provider for MP4 clips.

- **Discord by QR code**: a `[discord]` section without `token_cmd` is enough; TTYloom displays the QR code of the remote authentication of the official client (`remote-auth-gateway`, local RSA key, token decrypted on the spot), the phone scans and confirms it, and the token goes to `~/.config/ttyloom/discord.token` (0600). The session is a device in its own right: a logout from the browser no longer kills it. `/discord logout` closes the session on the server side and deletes the file; `token_cmd` is still possible and takes priority, with no QR code.
- **Networks**: `/telegram` and `/discord` (`status`, `login`, `logout`). `/discord login` runs `token_cmd` (or the QR code) again and connects without a restart: a token renewed in the password manager is taken on the spot, where “*token_cmd: exit status 1*” used to leave Discord absent until the next start; the error now carries the first line of the stderr of the command (“cat: … No such file”). `/telegram logout` closes the session on the server side (it leaves *Settings → Devices*), and `/telegram login` goes through the QR code again. A network whose connection dies (revoked token, fatal error) stops on its own and is started again by `login`; the client starts even when the only configured network fails on its token.
- **Input**: *Tab* after `/send` completes the path of the file (`~`, relative paths, spaces; a directory gets its `/` and the next *Tab* continues inside it). Conversation names complete from the start of any word of the title (`/query cop` → `copains du foot`) and `@nick` is understood; `/query`, `/msg`, `/join` accept a piece taken from the title when it is the only one to contain it. When several names remain and nothing can be added, a second *Tab* lists them. Completion also after `/log` and `/telegram`, `/discord`.
- **Telegram**: archived conversations (the “Archived” folder) are listed with the others; they only appeared at the next message received.
- **Window 0**: with `timestamps`, the system lines of the status windows (window 0, aggregate view, log) carry the time they arrived.
- **Sidebar**: in window mode (*F2*), the activity counter *(N)* is red, like the unread badge of conversation mode.

## v0.3-beta — 2026-09-05

- **License**: MIT license for the original code, the documentation and the artwork; third-party components keep their licenses. The archives of this version include those texts.
- **Community**: GitHub contribution, code of conduct and security tabs, with English and French texts and private reporting of vulnerabilities.
- **Documentation**: mirrored READMEs, features put forward, a complete manual in English and an updated one in French; viewer commands, cache paths, installation and network-specific limits checked in the code.

## v0.2-beta — 2026-09-05

- **Distribution**: Linux amd64 and arm64 binaries without Hunspell, archives with licenses, matching source and SHA-256 checksums. `ttyloom --version` shows the version and the source commit. A tag creates a draft release in GitHub Actions.

- **TTYloom**: new name, module `github.com/govlog/ttyloom`, `cmd/ttyloom` command and new configuration paths. The adapters are in `protocols/tgc` and `protocols/dsc`, with a single `go.mod`.
- **Start-up**: Discord can work on its own. The errors of the token provider are reported when no other network is available.
- **Security and stability**: the GIF limit applied before decoding, restrictions on Discord media URLs and on FFmpeg protocols, a video decoding timeout, the Telegram session written by atomic replacement, cache and Hunspell lifetime fixes. History requests keep a copy of the chat and the event loop regularly hands control back to the keyboard.
- **Files**: two successive image pastes have distinct paths; downloads include the network and the conversation identifier. An automatic threshold of zero also disables media of unknown size.
- **Maps**: OpenStreetMap attribution in the flow, in the viewer and in the saved PNG; tile cache shared between nearby positions; no off-screen map prefetch.
- **Documentation**: English and French READMEs, the story of the name, kitty screenshots in two languages, guides to obtain the credentials, a manual in French of its own and dependency notices.

- **Memory**: the decoded frames (PNG) of all media are capped at 256 MB in total. A Discord GIF displayed in the flow weighs 12 to 15 MB of frames and stayed in memory as long as the window lived, in kitty as in half blocks: a GIF session went past 7 GB of RSS. Beyond the cap, the media displayed longest ago lose their frames (never the ones on screen) and are decoded again from their file as soon as their line comes back on screen; a message from the cache never downloaded also loads its media when it is displayed. Closing a window frees its frames in every image mode.
- **Windows**: `/set cycle_mode last_unread` changes *Ctrl+X*: the unread windows one after another in the order of their numbers, then back to the window left behind; with no unread, the classic cycle. `next` (default) keeps the original behaviour.
- **Display**: `/set timestamps_seconds on` puts the seconds in the timestamp of the messages (`15:04:05`).
- **Paste**: a bracketed paste (`ESC[200~`) cut in two by a slow link (SSH, terminal without the kitty keyboard protocol) is no longer replayed key by key after 30 ms of silence — every `\r` sent a message, and a line starting with `/` ran a command. The client waits for the end of the paste, and a paste never finished comes out as it is, as a paste.
- **Display**: the bidirectional control characters (U+202A-202E, U+2066-2069) are neutralised like the other sequences; a file name or a link can no longer be read backwards (`gpj.exe` displayed as `exe.jpg`).
- **Discord**: an attachment of an unknown type is saved as `.bin` as on Telegram, so never handed to `xdg-open`; a download is capped at 512 MB whatever the server sends; the state of the connection is built from start-up, and a conversation replayed from the cache can no longer bring the client down before Discord answers.
- **Editing a media**: when the sender replaces the photo of a message, the new one is displayed instead of the old one kept in memory.
- **Configuration**: an unknown key of `config.toml` (a typo, `imagess = "off"`) is reported in window 0 at start-up instead of being ignored silently.
- **Media**: the format of a downloaded file is recognised from its first bytes (PNG, GIF, WebP, MP4…) and no longer from the type announced by the network — the Tenor route of Discord announced `image/gif` for animated WebP, and every preview of the picker stayed on “gif: can't recognize format”. An animated WebP goes through `ffmpeg` like a video (the Go decoder only reads still WebP), and the Discord picker takes the MP4 clip first.
- **README**: a GitHub README in English with screenshots rendered off screen by the drawing code itself (`docs/screenshots/`), the manual in French moving to a file of its own.
- **Discord search**: */search* in a room or a private message goes through the search of Discord (the one of the official client), and the global search (*Ctrl+F* twice) now queries every network that can search — Discord server by server then in the ten most recent private messages, fifteen seconds at most — or only the one of the */net* filter (which *F2* rotates in window mode), and merges the answers from the most recent to the oldest once they have all arrived, instead of keeping the last one to come.
- **GIF picker** (*Ctrl+G*, */gif [search]*): a centred box with the trending GIFs then the results of the typing, in animated previews (kitty or half blocks, downloaded into the cache for the visible cells only); *Enter* or a click sends the GIF to the conversation like a file send. Telegram goes through the *@gif* bot (the GIF leaves “via @gif”), Discord through Tenor with the token of the account (the message sent is the address of the page, which Discord expands); a Tenor GIF received animates in the flow instead of staying a link.
- **Mouse**: a terminal wheel with a multiplier (Ghostty sends three per notch) counts as one notch — the conversation sidebar scrolls one line per notch and not ten, the zoom of the preview one step. A click on the label of a photo, a video, a GIF or a map opens the internal preview, never the desktop; in the preview, the left button held down moves the zoomed image, a click without movement always closes.
- **Speed**: the sidebar only formats the lines on screen (×7 with 500 conversations), rendering a window of 2000 messages costs four times less per frame and twice less cold (ASCII width without segmentation, day compared as integers, style runs built in one go, one index table per rune instead of one style per rune in the wrapping).
- **Files**: `aliases.toml`, `sidebar.toml`, the cache and the maps go through the same atomic write as `config.toml` (temporary file then rename); `spell.txt` is created as 0600; the avatars are stored per network (`avatars/<network>/<id>.jpg`).

- **Video decoding**: a decoding in flight is cancelled when nobody waits for it any more — `s`, the window closed, the preview closed again, the media freed, the image mode changed — and the `ffmpeg` feeding it stops with it, instead of running to the end for frames nothing will display.
- **History**: a jump to an old message (search result, quote) loads a page far from what the window already held; the seam between the two now carries a `*** … messages not loaded` line instead of gluing the two blocks end to end without a word. The marker disappears as soon as a page fills the gap.
- **`video = autoplay`**: a video is only decoded over its whole length when it is displayed, instead of at download time — a hidden window or a message left above the view no longer fill the memory with frames nobody is looking at. A clip that gives a single frame stays at rest.
- **Sending images and files**: the line is displayed in the conversation right away, like a text send, instead of waiting for the end of the transfer then the echo of the server — that was the latency reported on one's own messages. The placeholder carries the name and the size of the file; the send receipt and the echo replace it with the real media, whichever of the two arrives first, and a failure marks the line instead of writing in window 0 only. Sends have a queue of their own (two in parallel) instead of sharing the one of the downloads, so a send no longer queues behind three downloads. Sending from a `/search` result or from the aggregate view: the status bar says which window the line went to.
- **Context menu**: the `leave the room` and `report / block` entries disappear when the network cannot do them (Discord) instead of asking for a confirmation with no effect; `close the chat` stays there, it only closes the window.
- **Discord**: the system messages (arrival in a room, pin, boost) are displayed as a `*** …` line instead of an empty line attributed to their author.
- **Discord**: the presence of the correspondents is given as soon as the conversation list is loaded, without waiting for a gateway update — a correspondent already *online* at start-up is reported right away.
- **Pointer tracking**: the hovered area takes the wheel and shows it — the `│` bar of the sidebar or the column of the scrollbar in the accent colour, the cursor of the scrollbar as a full block under the pointer. Above the sidebar, the wheel moves to the previous or next window in the order of the sidebar instead of scrolling the list, without ever opening a new one (a click is still needed), section headers and conversations never opened stepped over, with no overflow at the ends. `hover = off` gives the previous behaviour, to the byte.
- **Windows**: `/N` goes to window N (`/5`, `/21`), the **ircii** shortcut for `/window N`; a number outside the list answers with a single system line.
- **`/set lang`**: the texts already stored in memory also move to the new language — presence of the correspondents and the `cache` marker under the history, the latter otherwise staying stuck in the window (it is found by its text). Still waiting for the next event: the “seen <date>” presence, whose argument is translated too.
- **Log**: the file of `/log` is now called `<title>-<network>-<id>.log`, title cut at 40 characters — two conversations with long, close titles wrote in the same file. Existing logs keep their name (no migration).
- **Sidebar**: the header of window mode shows `[sort:…]` and answers a click like the one of conversation mode — the sort already held for both modes.
- **Sidebar**: window mode follows the F7 sort order (`recent`, `alpha`, `unread`) applied to the conversation of each window — window 0 first, windows without a conversation at the end in the order of their numbers. The numbers displayed stay the real window numbers, so with the default sort (`recent`) the lines are no longer in the order of their numbers.
- **Sidebar**: foldable sections — one `─── name ───` header per network and per Discord server, a click or `/fold` to fold, unread and windows aggregated on the folded header, state kept in `sidebar.toml`. Guild rooms listed without the `Guild /` prefix. No header with a single network without a guild.
- **Spell checking** (`/set spell fr|us|fr+us|off`): mistakes underlined in red in the input (undercurl when the terminal can), hunspell dictionaries of the system, personal dictionary `spell.txt`. `Ctrl+R` walks the mistakes (Enter corrects, `i` ignores, `a` adds, Ctrl+R skips, Esc quits); right click on an underlined word to correct that one alone. `/set spell_quotes on` also checks the `>` quotes and the code blocks. Build: `libhunspell-dev` required, or `-tags nospell` to do without it.
- **Mentions**: typing `@…` opens a box above the input with the members of the chat (same source as F3); ↑/↓ chooses, Tab/Enter inserts `@nick`, Esc closes (until the word is left). Only the members with an @nick are offered.
- **Sidebar**: header with the title of the mode and the sort order, clickable to change the sort (like F7); the status window is prefixed with `*` in the window list; the `[sort:…]` leaves the status bar.
- **Sidebar**: the counter of unread messages turns red.
- **Scrollbar**: the cursor becomes thick (█) as long as it is held with the mouse.
- **Multiline editing** (`/set multiline on`): Shift+Enter opens an extended input area (one screen line per line of the draft, capped at half the screen), Enter sends and folds it, Esc folds it keeping the draft. Editing a message containing line breaks reopens the area. ↑/↓ move the cursor from line to line, Home/End and Ctrl+A/E act on the current line.
- **Word navigation**: Ctrl+←/→ jumps from word to word (everywhere, kitty protocol or classic CSI sequences).
- **Paste in the extended area**: a multiline paste offers the insertion as it is (`e`) or as a code block (`c`, fenced with ` ``` `) instead of sending it; on sending, the ` ``` ` blocks of the draft go out as a `pre` entity (optional language on the opening fence), and on editing too.

## v0.1-beta — 2026-08-31

First public release. A text-mode Telegram client, in the spirit of ircii/BitchX, for Ghostty and kitty.

- **V1 (August 29)**: user and bot account login, numbered windows (`/window`, `Ctrl+X`, `/query`, `/join`), messages with entities, photos/stickers/GIFs in the kitty graphics protocol (half-block fallback), Ghostty themes (`/theme`), OSC 8 links, notifications, automatic download below a threshold.
- **V2 A–D**: mouse (wheel, clicks, links), message selection and palette (`e d p r i o v l s c g`), edit/delete/reply/reactions, disk cache of the conversations and of the history (`cache_messages`), F2 sidebar, aggregated window 0, local search Ctrl+F, Tab completion, emoji picker, multiline paste.
- **V2 E–F**: `/log` logging, server search `/search`, `/whois`, presence, avatars, full-screen preview (`v`) with zoom, inline video (`l`/`s`), link previews, OpenStreetMap maps (`maps`, off by default), login by QR code, undercurl, kitty keyboard protocol (Shift+Enter = multiline), send progress.
- **V2 G–H**: emoji width (VS16/ZWJ), `/debug` window, name resolution without a network (FLOOD_WAIT circuit breaker), differential kitty placements (zoom and resize without flicker), message hover (3 levels), quick reaction, 👍 double click, reactions limited to the available emojis, ✓/✓✓/• ticks, red unread line, sidebar context menu (right click), F3 participants box, F7 sort, resizable sidebar, `+ new message`, global search Ctrl+F ×2, jump to a message (quote, results), `/rename`, `/help` by topic, theme picker, Ctrl+V image, `/send`, mouse selection/copy (OSC 52), fr/en i18n (`lang`).
- **Security and stability (August 30)**: image decoding bounds, extension allowlist, environment secrets out of the configuration, 0600/0700 permissions, atomic writes, `CleanLine` on every single line, input in linear time, overlay refactor, broader test coverage (226 tests).

Known limits: no audio; images need Ghostty or kitty; maps are off by default; the tags of Saved Messages need Telegram Premium; one account per configuration directory.
