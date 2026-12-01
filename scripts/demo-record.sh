#!/usr/bin/env bash
# Records one animated picture of the README: the real client, built with the
# "demo" tag (protocols/demo), in kitty on a screen nobody sees (Xvfb), filmed
# by ffmpeg. See docs/screenshots/README.md.
#
#   scripts/demo-record.sh <live|files|gifs>
#
# Writes docs/screenshots/<scene>.webp and keeps the raw film, whose path it
# prints. Needs the media of scripts/demo-media.sh, and go, kitty, Xvfb
# (xvfb-run) and ffmpeg with libwebp.
set -euo pipefail

scene=${1:-}
root="$(cd "$(dirname "$0")/.." && pwd)"
media="$root/docs/screenshots/fixtures/demo"
W=1120 H=660 FPS=15

die() { echo "demo-record: $*" >&2; exit 1; }

case "$scene" in live | files | gifs) ;; *) die "usage: demo-record.sh <live|files|gifs>" ;; esac

if [ "${2:-}" != "--inside" ]; then
	# Outside: build, a directory of its own for the client, then this script
	# again on a screen nobody sees.
	for tool in go kitty xvfb-run ffmpeg; do
		command -v "$tool" >/dev/null || die "$tool is not installed"
	done
	[ -d "$media/gifs" ] || die "no media in $media: run scripts/demo-media.sh first"
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	(cd "$root" && go build -tags demo -o "$tmp/ttyloom-demo" ./cmd/ttyloom)
	mkdir -p "$tmp/dir" "$tmp/xdg/mpv" "$tmp/dl"
	cat > "$tmp/dir/config.toml" <<-EOF
		theme = "terminal"
		download_dir = "$tmp/dl"
		images = "kitty"
		gifplay = "always"
		video = "show"
		hover = "off"
		bell = false
		notify = "off"
		intro = false
		sidebar = "chats"
		tabs = true
		spell = "off"
		lang = "en"
		update_check = false
	EOF
	# The sound of a voice message goes nowhere: the player of the client reads mpv.conf.
	echo "ao=null" > "$tmp/xdg/mpv/mpv.conf"
	xvfb-run -a -s "-screen 0 ${W}x${H}x24" "$0" "$scene" --inside "$tmp"
	out="$root/docs/screenshots/$scene.webp"
	ffmpeg -loglevel error -y -i "$tmp/raw.mkv" -c:v libwebp_anim -lossless 0 -q:v "${DEMO_QUALITY:-70}" -compression_level 6 -loop 0 "$out"
	raw="${TMPDIR:-/tmp}/ttyloom-demo-$scene.mkv"
	mv "$tmp/raw.mkv" "$raw"
	cp "$tmp/screen.txt" "${raw%.mkv}.txt"
	# A media still on its way on the last screen: the clip shows an empty box.
	if grep -E -q '· loading|decoding|failed' "$tmp/screen.txt"; then
		die "a media is not shown on the last screen of $scene; see ${raw%.mkv}.txt"
	fi
	echo "$out ($(stat -c %s "$out") bytes), raw film: $raw"
	exit
fi

# Inside Xvfb (the --inside argument, which only the call above gives: a
# variable of the environment could start this part on the real desktop).
# kitty must never open there: X11 only.
tmp=${3:?}
sock="unix:@ttyloom-demo-$$"
k() { kitty @ --to "$sock" "$@"; }
key() { k send-key "$@"; }
type_text() { # types a text one character at a time, like a hand
	local i
	for ((i = 0; i < ${#1}; i++)); do
		k send-text -- "${1:i:1}"
		sleep 0.07
	done
}

env -u WAYLAND_DISPLAY \
	TTYLOOM_DIR="$tmp/dir" TTYLOOM_DEMO_MEDIA="$media" TTYLOOM_DEMO_SCENE="$scene" XDG_CONFIG_HOME="$tmp/xdg" \
	kitty --config NONE --listen-on "$sock" \
	-o linux_display_server=x11 -o allow_remote_control=yes -o remember_window_size=no \
	-o initial_window_width=$W -o initial_window_height=$H -o hide_window_decorations=yes \
	-o window_padding_width=0 -o placement_strategy=top-left -o font_size=11 \
	-o cursor_blink_interval=0 -o enable_audio_bell=no -o update_check_interval=0 -o confirm_os_window_close=0 \
	-o foreground=#cdd6f4 -o background=#1e1e2e -o cursor=#f5e0dc \
	-o color0=#45475a -o color1=#f38ba8 -o color2=#a6e3a1 -o color3=#f9e2af \
	-o color4=#89b4fa -o color5=#f5c2e7 -o color6=#94e2d5 -o color7=#bac2de \
	-o color8=#585b70 -o color9=#f38ba8 -o color10=#a6e3a1 -o color11=#f9e2af \
	-o color12=#89b4fa -o color13=#f5c2e7 -o color14=#94e2d5 -o color15=#a6adc8 \
	"$tmp/ttyloom-demo" 2> "$tmp/kitty.err" &
kitty_pid=$!
ff_pid=
trap 'kill $ff_pid $kitty_pid 2>/dev/null || true' EXIT

# The chats are on the screen: the client is ready.
for _ in $(seq 100); do
	k get-text 2>/dev/null | grep -q Gophers && break
	sleep 0.1
done
k get-text 2>/dev/null | grep -q Gophers || die "the client did not start: $(cat "$tmp/kitty.err")"

film() {
	ffmpeg -loglevel error -y -f x11grab -framerate $FPS -video_size "${W}x${H}" -draw_mouse 0 -i "$DISPLAY" \
		-c:v libx264rgb -crf 0 -preset ultrafast "$tmp/raw.mkv" &
	ff_pid=$!
	sleep 0.6
	touch "$tmp/dir/demo-go" # the signal the scene of the demo network waits for
}

# click <text>: a click of the mouse on the first line of the screen that
# holds <text>, as the terminal reports it to the client (SGR mouse mode).
click() {
	local row col line
	row=$(k get-text | grep -n -m1 -F -- "$1" | cut -d: -f1)
	[ -n "$row" ] || die "nothing on the screen holds: $1"
	line=$(k get-text | sed -n "${row}p")
	line=${line%%"$1"*} # what is before the text: its length is the column, in characters
	col=$((${#line} + 1))
	k send-text "\\x1b[<0;${col};${row}M\\x1b[<0;${col};${row}m"
}

# The scenes. The times follow the steps of protocols/demo/scene.go.

live() {
	click "# general" # a window for the Discord room too
	sleep 1.5
	click "# Gophers"
	sleep 2.5
	film
	sleep 5.2 # alice and bob wrote
	type_text "Congrats! 🎉"
	sleep 0.4
	key enter
	sleep 4.6 # the GIF, the sticker
	click "# general"
	sleep 2.4
}

files() {
	click "# Gophers"
	sleep 2.5
	film
	sleep 7.0 # the PDF, the voice message, the picture, the poll
	click "[file meetup-slides.pdf" # the menu of a file
	sleep 1.2
	key escape
	sleep 0.3
	click "▶" # plays the voice message
	sleep 2.0
	click "( ) Friday" # a vote
	sleep 1.2
	key ctrl+d # the files of the conversation
	sleep 2.0
}

gifs() {
	click "# Gophers"
	sleep 2.5
	film
	sleep 0.8
	key ctrl+g # the trending GIFs
	sleep 2.8
	key tab # the stickers
	sleep 2
	key tab
	sleep 0.5
	type_text "cat" # a search: the clips come one after the other
	sleep 3.2
	key right
	sleep 0.25
	key right
	sleep 0.25
	key down
	sleep 0.6
	key enter # sends the GIF
	sleep 2.6
}

"$scene"
kill -INT "$ff_pid"
wait "$ff_pid" || true
k get-text > "$tmp/screen.txt" # the last screen, as text: what the outside checks
