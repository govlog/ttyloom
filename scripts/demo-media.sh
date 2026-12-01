#!/usr/bin/env bash
# Media of the demo network (protocols/demo), for the animated pictures of
# the README. See docs/screenshots/README.md.
#
#   scripts/demo-media.sh candidates <dir>
#       Writes in <dir> numbered contact sheets of the clips of the GIF box
#       and of the stickers the client keeps in its cache, and list.txt, the
#       path of each number. Nothing goes to the repository.
#
#   scripts/demo-media.sh pick <list>
#       Copies the files <list> names (one cache path per line, as list.txt
#       gives them) to docs/screenshots/fixtures/demo/, makes the files of
#       the demo (a PDF, a voice message, a picture), SOURCES.md and
#       planche.png, the contact sheet to check before anything is published.
#
# Only two directories of the cache are read: gifs/ (results of the GIF
# searches of Discord and Telegram) and stickers/ (sticker packs). The
# downloads and the history of the conversations are never read.
set -euo pipefail

cache="${XDG_CACHE_HOME:-$HOME/.cache}/ttyloom"
root="$(cd "$(dirname "$0")/.." && pwd)"
out="$root/docs/screenshots/fixtures/demo"
allowed='^(gifs/(telegram|discord)|stickers/telegram)/[0-9a-f]+\.(mp4|webp)$'

die() { echo "demo-media: $*" >&2; exit 1; }

for tool in ffmpeg magick python3; do
	command -v "$tool" >/dev/null || die "$tool is not installed"
done

# still <file> <png>: one picture of a clip (at one third of its length) or
# of a sticker, in a 160x120 box.
still() {
	case "$1" in
	*.mp4)
		local d
		d=$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$1" 2>/dev/null || echo 0)
		ffmpeg -v error -y -ss "$(awk -v d="$d" 'BEGIN { printf "%.2f", d / 3 }')" -i "$1" -frames:v 1 \
			-vf "scale=160:120:force_original_aspect_ratio=decrease" "$2" ;;
	*)
		magick "$1" -resize 160x120 "$2" ;;
	esac
}

# sheet <png> <label> <file>...: a contact sheet, each tile under its label
# (the number of the file, from <label> on).
sheet() {
	local png=$1 n=$2 tmp
	shift 2
	tmp=$(mktemp -d)
	local tiles=()
	for f in "$@"; do
		if still "$f" "$tmp/$n.png" 2>/dev/null; then
			tiles+=(-label "$n" "$tmp/$n.png")
		fi
		n=$((n + 1))
	done
	magick montage "${tiles[@]}" -tile 8x -geometry 160x120+4+4 -background '#1e1e2e' -fill '#cdd6f4' "$png"
	rm -rf "$tmp"
}

candidates() {
	local dir=${1:?candidates needs a directory}
	case "$(realpath -m "$dir")" in "$root"/*) die "the candidates do not go in the repository" ;; esac
	mkdir -p "$dir"
	local files=()
	while IFS= read -r f; do files+=("$f"); done < <(
		cd "$cache" && for d in gifs/telegram gifs/discord stickers/telegram; do
			[ -d "$d" ] && find "$d" -maxdepth 1 -type f -printf '%T@ %p\n' | sort -n | cut -d' ' -f2-
		done
	)
	[ ${#files[@]} -gt 0 ] || die "no clip and no sticker in $cache"
	printf '%s\n' "${files[@]}" | nl -w1 -s$'\t' > "$dir/list.txt"
	local i=0 page=1
	while [ $i -lt ${#files[@]} ]; do
		local part=("${files[@]:i:48}")
		sheet "$dir/sheet-$(printf '%02d' $page).png" $((i + 1)) "${part[@]/#/$cache/}"
		i=$((i + 48)) page=$((page + 1))
	done
	echo "$dir: $((page - 1)) sheets, ${#files[@]} files, list.txt"
}

pick() {
	local list=${1:?pick needs a list}
	[ -f "$list" ] || die "no list $list"
	local paths=()
	while IFS= read -r line; do
		line=${line##*$'\t'} # a line of list.txt: "number<TAB>path"
		[ -n "$line" ] || continue
		[[ $line =~ $allowed ]] || die "refused: $line (only gifs/telegram, gifs/discord and stickers/telegram of the cache)"
		[ -f "$cache/$line" ] || die "not in the cache: $line"
		paths+=("$line")
	done < "$list"
	[ ${#paths[@]} -gt 0 ] || die "the list is empty"

	rm -rf "$out"
	mkdir -p "$out"/{gifs/telegram,gifs/discord,stickers,files}
	local n=0 date
	date=$(date +%F)
	{
		echo "# Sources of the demo media"
		echo
		echo "Copied on $date from the cache of the client. The clips are results of the"
		echo "GIF searches of Discord and Telegram, the stickers are from Telegram sticker"
		echo "packs. They remain the property of their authors and are used here to"
		echo "illustrate the documentation only. The files of files/ are made by"
		echo "scripts/demo-media.sh."
		echo
	} > "$out/SOURCES.md"
	for p in "${paths[@]}"; do
		n=$((n + 1))
		local to what
		case "$p" in
		gifs/telegram/*) to="gifs/telegram/$(printf '%03d' $n).mp4" what="GIF search of Telegram (@gif)" ;;
		gifs/discord/*) to="gifs/discord/$(printf '%03d' $n).mp4" what="GIF search of Discord" ;;
		*) to="stickers/$(printf '%03d' $n).webp" what="Telegram sticker pack" ;;
		esac
		cp "$cache/$p" "$out/$to"
		# The demo shows the clips in the order of their dates: the order of the list.
		touch -d "2026-01-01 00:00:00 UTC + $n minutes" "$out/$to"
		echo "- \`$to\`: $what" >> "$out/SOURCES.md"
	done

	# A picture: a drawn sunset over hills, the work of this script.
	magick -size 960x540 gradient:'#27306b'-'#f6a15b' \
		-fill '#ffe9a8' -draw 'circle 650,360 650,300' \
		-fill '#5b4b8a' -draw 'polygon 0,540 0,380 180,300 330,390 520,290 700,400 860,330 960,380 960,540' \
		-fill '#2f2a52' -draw 'polygon 0,540 0,450 140,400 300,470 470,410 640,480 800,430 960,470 960,540' \
		"$out/files/photo.png"
	# A voice message: nine seconds of a tone that goes up and down like speech.
	ffmpeg -v error -y -f lavfi -i "sine=frequency=170:duration=9" \
		-af "tremolo=f=3.1:d=0.9,vibrato=f=5:d=0.4,volume=0.5" -c:a libopus -b:a 24k "$out/files/voice.ogg"
	# A PDF of one page, with the weight of real slides.
	python3 - "$out/files/meetup-slides.pdf" <<-'EOF'
		import sys
		text = [(28, "TTYloom"), (16, "Many networks. One terminal."), (12, "Slides of the Gophers meetup (demo file)")]
		stream = "BT /F1 12 Tf 72 700 Td " + " ".join(
		    "/F1 %d Tf (%s) Tj 0 -40 Td" % (size, line.replace("(", r"\(").replace(")", r"\)")) for size, line in text) + " ET"
		objs = [
		    "<< /Type /Catalog /Pages 2 0 R >>",
		    "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		    "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		    "<< /Length %d >>\nstream\n%s\nendstream" % (len(stream), stream),
		    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		]
		# Slides have pictures: an object nothing reads gives the file their weight.
		objs.append("<< /Length 1400000 >>\nstream\n%s\nendstream" % "".join(chr(33 + i * 7 % 90) for i in range(1400000)))
		out, offs = "%PDF-1.4\n", []
		for i, o in enumerate(objs, 1):
		    offs.append(len(out))
		    out += "%d 0 obj\n%s\nendobj\n" % (i, o)
		xref = len(out)
		out += "xref\n0 %d\n0000000000 65535 f \n" % (len(objs) + 1) + "".join("%010d 00000 n \n" % o for o in offs)
		out += "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n" % (len(objs) + 1, xref)
		open(sys.argv[1], "w", encoding="latin-1").write(out)
	EOF

	local all=()
	while IFS= read -r f; do all+=("$f"); done < <(find "$out/gifs" "$out/stickers" -type f | sort)
	sheet "$out/planche.png" 1 "${all[@]}" "$out/files/photo.png"
	echo "$out: ${#paths[@]} files copied, planche.png to check"
}

case "${1:-}" in
candidates) candidates "${2:-}" ;;
pick) pick "${2:-}" ;;
*) die "usage: demo-media.sh candidates <dir> | pick <list>" ;;
esac
