package ui

import (
	"bytes"
	"cmp"
	"fmt"
	"image"
	"image/png"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/intro"
	"github.com/govlog/ttyloom/internal/media"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
	"github.com/govlog/ttyloom/internal/spell"
	"github.com/govlog/ttyloom/internal/theme"
)

// draw repaints everything in one write (messages, status, input, images).
func (u *UI) draw() {
	if u.intro != nil && u.introBlocked() {
		u.introEnd()
	}
	if u.viewer != nil { // full screen preview: the screen carries the image only
		u.drawViewer()
		return
	}
	w := u.view()
	rows := u.t.Rows
	x0, cols := u.layout() // x0 > 0: the sidebar takes the columns 0..x0-1
	view := u.viewRows()
	lines, items := w.Visible(u.opts())
	maxScroll := max(0, len(lines)-view)
	w.Scroll = max(0, min(w.anchor(items, view), maxScroll))
	if u.selShow { // on a selection change only: the scroll stays free
		u.selShow = false
		if first, last := blockOf(items, w.Sel); last >= 0 {
			w.Scroll = showRows(w.Scroll, first, last, len(lines), view, maxScroll)
		}
	}
	if u.glow.show { // same for a message lit for a moment
		u.glow.show = false
		if first, last := blockOf(items, u.glow.it); u.glow.w == w && last >= 0 {
			w.Scroll = showRows(w.Scroll, first, last, len(lines), view, maxScroll)
		}
	}
	// Same rule as the selection: it moves only on a hit change, never at
	// each repaint, otherwise the scroll would be blocked.
	if s := u.search; s != nil && s.show {
		s.show = false
		if s.cur >= 0 && s.cur < len(s.hits) {
			l := s.hits[s.cur].line
			w.Scroll = showRows(w.Scroll, l, l, len(lines), view, maxScroll)
		}
	}
	start, end := viewSlice(lines, w.Scroll, view)
	w.keepTop(items, start)

	// The overlay is computed before the message area: an image placed under
	// it would be drawn over, by this repaint as well as by animate().
	ov := u.overlay()
	var avs []avPlace
	var hov *render.Img // media of the hovered message (images_hover mode)
	hovRow := 0
	var b strings.Builder
	bg := theme.Style{FG: u.th.FG, BG: u.th.BG}.SGR()
	u.placed = u.placed[:0]
	u.hits = make([]rowHit, max(0, view)) // map of the clicks, made again at each repaint
	lo, hi, selOn := u.selBounds(items)
	for r := 0; r < view; r++ {
		fmt.Fprintf(&b, "\x1b[%d;%dH%s\x1b[K", r+1, x0+1, bg)
		i := start + r
		if i >= end {
			continue
		}
		u.hits[r] = rowHit{item: items[i], sub: lineRank(items, i), img: lines[i].Img, acts: lines[i].Actions}
		u.showItem(items[i]) // the line shows: its media loads (again) here
		line := lines[i]
		if u.search != nil { // highlight when shown only: never in the cache
			line = highlight(line, string(u.search.q), theme.Style{Reverse: true})
		}
		if c0, c1, ok := selCols(lines[i], i, lo, hi); selOn && ok && c0 < c1 { // same: the drag paints at each frame
			before, mid, after := render.Cut(line, c0, c1)
			for k := range mid {
				mid[k].Style.Reverse = true
			}
			line = render.Line{Spans: slices.Concat(before, mid, after)}
		}
		u.writeLine(&b, line, cols, &u.hits[r])
		if img := lines[i].Img; img != nil {
			// A block cut by the view, or partly under a box, is placed in
			// cropped parts — the ones the boxes leave free, each with a pid of
			// its own. The crop needs the pixel size, known once the frames are
			// decoded (then a repaint comes).
			if row, rows, top, ok := imgPlace(img, r, view); ok {
				md := img.Media
				parts := ov.freeParts(row, x0+img.Col, rows, img.Cols)
				whole := rows == img.Rows && len(parts) == 1 && parts[0] == rect{0, 0, rows, img.Cols}
				for k, f := range parts {
					if !whole && (md.FrameW <= 0 || md.FrameH <= 0) {
						break
					}
					part := *img
					part.Col, part.Cols, part.Rows = img.Col+f.col, f.w, f.h
					src := f
					src.row += top // counted from the top of the block, the rows hidden above included
					u.placed = append(u.placed, placed{row: row + f.row, pid: uint32(row+1) | uint32(k)<<12, img: &part,
						crop: cropOf(src, img.Rows, img.Cols, md.FrameW, md.FrameH)})
				}
			}
		}
		if h := lines[i].Hover; h != nil && u.hover != nil && items[i] == u.hover {
			hov, hovRow = h, r
		}
		if id := lines[i].Avatar; id != 0 {
			// The peer of the avatar is named by the net of the message that shows
			// it: the aggregate mixes networks, and ids collide between them.
			var peer model.ChatKey
			if it := items[i]; it != nil && it.Msg != nil {
				peer = model.ChatKey{Net: it.Msg.Net, ID: id}
				loc := it.Msg.FromPhoto
				if loc == nil { // cache older than the avatar fallback: photo of the chat
					if c := u.chats[peer]; c != nil {
						loc = c.PhotoLoc
					}
				}
				u.noteAvatar(peer, loc)
			}
			col := x0 + lines[i].AvatarCol
			if md := u.avatarAt(peer); md != nil && !ov.hits(r, col, 1, 2) {
				avs = append(avs, avPlace{row: r, col: col, md: md})
			}
		}
	}
	// The previews of the GIF box go with the images of the messages: same
	// placement, same animation, same end-of-frame diff.
	u.placed = append(u.placed, u.thumbPlacements(x0)...)
	u.placed = append(u.placed, u.customPlacements(x0)...)
	if u.cfg.Separator { // separator line, column of the bar included
		dim := theme.Style{FG: u.th.Color(theme.Dim), BG: u.th.BG}.SGR()
		fmt.Fprintf(&b, "\x1b[%d;%dH%s%s", view+1, x0+1, dim, strings.Repeat("─", u.t.Cols-x0)) // the run covers the row: an EL after it would erase the last cell
	}
	u.drawKeyboard(&b, x0, cols) // under the separator, right above the status bar
	if hov != nil {
		// Whole block of the hovered item (reactions included),
		// in screen lines bounded to the view: the image on top must cover none
		// of its lines when another position is possible.
		first, last := blockOf(items, u.hover)
		msgTop := max(0, min(view-1, first-start))
		msgBottom := max(0, min(view-1, last-start))
		u.drawHover(&b, hov, msgTop, msgBottom, hovRow, x0, cols, view, ov)
	}
	u.drawScrollbar(&b, x0+cols, view, len(lines), w.Scroll)
	if x0 > 0 {
		sepRow := -1
		if u.cfg.Separator {
			sepRow = view - sideHdr // list line, the header is above
		}
		side, srows := u.sideBlock(sepRow)
		for i, l := range side {
			fmt.Fprintf(&b, "\x1b[%d;1H", i+1)
			u.writeLine(&b, l, x0, nil)
			if l.Avatar == 0 {
				continue
			}
			// Same rows as sidebarLines, so line i and the chat match: it gives
			// the net that a bare Line.Avatar cannot.
			c := u.sideChatIn(srows, i)
			if c == nil {
				continue
			}
			u.noteAvatar(c.Key(), c.PhotoLoc)
			if md := u.avatarAt(c.Key()); md != nil && !ov.hits(i, 0, 1, 2) {
				avs = append(avs, avPlace{row: i, col: 0, md: md})
			}
		}
	}
	u.drawStatus(&b, rows-u.inputRows(), x0, cols)
	curRow, curCol := u.drawInput(&b, rows, x0, cols)
	curX := x0 + curCol
	if x0 > 0 && u.sideHasKeys() { // the typing goes to the sidebar filter: the cursor goes with it
		_, curX = u.sideFindText()
		curRow = sideHdr
	}
	var cur map[kplace]bool
	var g strings.Builder // kitty commands, apart from the rows of text (paint)
	if u.images == "kitty" {
		// The cap never goes under what is on the screen: an image that shows
		// is never dropped by another one of the same repaint.
		u.kittyLRU.cap = max(u.cfg.KittyImages, len(u.placed)+len(avs)+1)
		cur = make(map[kplace]bool, len(u.placed)+len(avs)+1)
		for _, p := range u.placed {
			md := p.img.Media
			if len(md.Frames) == 0 {
				continue
			}
			u.redecode(md) // zoom: decode again only the images on the screen
			fmt.Fprintf(&g, "\x1b[%d;%dH", p.row+1, x0+p.img.Col+1)
			u.placeKitty(&g, cur, p.pid, md, md.Frames[md.Frame%len(md.Frames)], p.img.Cols, p.img.Rows, p.crop)
		}
		for _, a := range avs {
			u.redecode(a.md)
			fmt.Fprintf(&g, "\x1b[%d;%dH", a.row+1, a.col+1)
			u.placeKitty(&g, cur, avatarPID(a.row, a.col), a.md, a.md.Frames[0], 2, 1)
		}
		if u.intro != nil {
			u.placeVeils(&g, cur, x0, avs)
		}
		// The QR after all the rest: its overlay already covers the text, and
		// the placement (z=0) covers the white cells kept free.
		if row, col, cols, rows, ok := u.qrImage(); ok && u.intro == nil {
			fmt.Fprintf(&g, "\x1b[%d;%dH", row+1, col+1)
			u.placeKitty(&g, cur, qrPID, u.qr.md, u.qr.png, cols, rows)
		}
	}
	if u.t.Kitty {
		u.endFrameKitty(&g, cur) // after every placement: never a hole
	}
	var pics []cellPic
	if u.hide.next.IsZero() { // a picture in the cells goes again at each move: it waits for the end of a slide
		pics = u.cellPics(x0)
	}
	if u.intro != nil {
		pics = nil
	}
	// The pill "↓ last message" gives way to an image placed over its cells:
	// an image goes above the text, and dropping the block for a pill would
	// leave its label alone with blank lines.
	u.jumpShown = false
	if r, ok := u.jumpRect(); ok {
		u.jumpShown = true
		for _, p := range u.placed {
			if r.hits(p.row, x0+p.img.Col, p.img.Rows, p.img.Cols) {
				u.jumpShown = false
			}
		}
		if u.jumpShown {
			ov = append(ov, overlayBox{rect: r, lines: u.jumpLines()})
		}
	}
	for _, box := range ov {
		for i, l := range box.lines {
			fmt.Fprintf(&b, "\x1b[%d;%dH", box.row+i+1, box.col+1)
			u.writeLine(&b, l, u.t.Cols-box.col, nil)
		}
	}
	trail := fmt.Sprintf("\x1b[%d;%dH", curRow, curX+1)
	text := b.String()
	if u.intro != nil {
		text = u.introCompose(text)
	} else if u.cursorShown() {
		trail += "\x1b[?25h"
	}
	u.noteShown()
	u.paint(frame{text: text, gfx: g.String(), pics: pics, trail: trail})
}

// cursorShown : the input cursor is drawn; the preview or an open overlay
// keeps it hidden.
func (u *UI) cursorShown() bool { return u.viewer == nil && u.lead() == nil }

// drawScrollbar : column kept free at the right of the message area. Always
// written, with a space when there is no bar: no 2J clears the screen.
func (u *UI) drawScrollbar(b *strings.Builder, col, view, total, scroll int) {
	top, length, ok := scrollbar(total, view, scroll)
	u.barShown = ok
	acc := theme.Style{FG: u.th.Color(theme.Accent), BG: u.th.BG}.SGR()
	track, cur := theme.Style{FG: u.th.Color(theme.Dim), BG: u.th.BG}.SGR()+"│", "┃"
	if u.zone == zoneMsgs || u.zone == zoneBar { // follow-mouse: the column of the pointed area lights up
		track = acc + "│"
	}
	if u.drag == dragBar || u.zone == zoneBar { // grabbed, or pointer on the column: thicker
		cur = "█"
	}
	thumb := acc + cur
	blank := theme.Style{FG: u.th.FG, BG: u.th.BG}.SGR() + " "
	for r := 0; r < view; r++ {
		fmt.Fprintf(b, "\x1b[%d;%dH", r+1, col+1)
		switch {
		case !ok:
			b.WriteString(blank)
		case r >= top && r < top+length:
			b.WriteString(thumb)
		default:
			b.WriteString(track)
		}
	}
	b.WriteString("\x1b[0m")
}

// placeKitty places the image of the media at the cursor: it sends it on
// demand when the terminal does not have it (any more), and only places it
// otherwise. Sending at load time is not enough: the terminal drops on its
// quota, and an image sent while the window was hidden can be lost.
// ponytail: when the terminal drops it anyway (quota), the placement fails in
// silence until the next change of display mode (F4) or of cell size; to see
// it, one would have to read the answer of an a=p without q=2.
// crop: source sub-rectangle to show (zoomed preview), empty = the whole image.
func (u *UI) placeKitty(b *strings.Builder, cur map[kplace]bool, pid uint32, md *model.Media, png []byte, cols, rows int, crop ...image.Rectangle) {
	if md.KittyID == 0 {
		u.kittyID++
		md.KittyID = u.kittyID
		md.KittyAnim, md.KittyRun = 0, 0
		if u.animNative(md) {
			png, md.KittyAnim = md.Frames[0], 1 // the root frame: animate() sends the others
		}
		b.WriteString(media.KittyDisplay(md.KittyID, pid, png, cols, rows, u.kittyZ(), crop...))
	} else {
		b.WriteString(media.KittyPlace(md.KittyID, pid, cols, rows, u.kittyZ(), crop...))
	}
	cur[kplace{id: md.KittyID, pid: pid}] = true
	// The cap covers everything on the screen, so a media already placed in
	// this frame should not be dropped by a placement that follows. If it
	// happened, it heals itself: its id goes back to 0 and the next frame
	// sends it again as a=T.
	for _, old := range u.kittyLRU.touch(md) {
		b.WriteString(u.kittyFree(old))
	}
}

// kittyZ : the z-index of the placements. Under the demo, -2: under the text,
// so that the glyphs of its effects draw over the pictures, and under their
// veil (-1, placeVeils), which carries its dark and its tints. A sixel
// picture would be written over by each frame: it waits for the end.
func (u *UI) kittyZ() int {
	if u.intro != nil {
		return -2
	}
	return 0
}

// Pixels of a veil per cell: a sharp edge between two cells, whatever the
// scaling of the terminal, for little to send.
const veilSX, veilSY = 2, 4

// placeVeils lays a veil over each picture of the frame (placeKitty and
// the avatars): the dark and the tints the demo gives the backgrounds of its
// cells, which the picture hides. Made again at each frame, on two images per
// veil in turn: the new one is placed before the old one goes, never a blink.
func (u *UI) placeVeils(g *strings.Builder, cur map[kplace]bool, x0 int, avs []avPlace) {
	rects := make([]rect, 0, len(u.placed)+len(avs))
	for _, p := range u.placed {
		if len(p.img.Media.Frames) > 0 { // placed: not still loading
			rects = append(rects, rect{row: p.row, col: x0 + p.img.Col, h: p.img.Rows, w: p.img.Cols})
		}
	}
	for _, a := range avs {
		rects = append(rects, rect{row: a.row, col: a.col, h: 1, w: 2})
	}
	l, dark := u.introLayer()
	u.veilFlip = 1 - u.veilFlip
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	for k, r := range rects {
		if k == len(u.veils) {
			u.kittyID += 2
			u.veils = append(u.veils, [2]uint32{u.kittyID - 1, u.kittyID})
		}
		var buf bytes.Buffer
		if enc.Encode(&buf, intro.Veil(l, dark, r.col, r.row, r.w, r.h, veilSX, veilSY)) != nil {
			continue
		}
		id := u.veils[k][u.veilFlip]
		fmt.Fprintf(g, "\x1b[%d;%dH", r.row+1, r.col+1)
		g.WriteString(media.KittyDisplay(id, 1, buf.Bytes(), r.w, r.h, -1))
		cur[kplace{id: id, pid: 1}] = true
	}
}

// freeVeils drops the veils from the terminal, data and all.
func (u *UI) freeVeils() {
	for _, v := range u.veils {
		for _, id := range v {
			u.t.WriteString(media.KittyFree(id))
			u.forgetKitty(id)
		}
	}
	u.veils = nil
}

// kplace : one live kitty placement on the screen. The pids come from the
// position, so they are stable from one frame to the next: placing the same
// image again at the same pid replaces it in place, with no hole.
//
//	message image (and preview image): pid = screen line + 1 (1..rows)
//	avatar                          : pid = 1<<24 | line<<12 | column
//
// Two avatars can share a line (sidebar + message), hence the column in the
// pid; two message images cannot (a line of an image block carries nothing
// else).
type kplace struct{ id, pid uint32 }

func avatarPID(row, col int) uint32 {
	return 1<<24 | uint32(row&0xfff)<<12 | uint32(col&0xfff)
}

// placeDiff gives the placements of prev missing from cur, to drop one by one.
// Stable order so that the frame written is reproducible.
func placeDiff(prev, cur map[kplace]bool) []kplace {
	var out []kplace
	for k := range prev {
		if !cur[k] {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b kplace) int {
		if a.id != b.id {
			return cmp.Compare(a.id, b.id)
		}
		return cmp.Compare(a.pid, b.pid)
	})
	return out
}

// endFrameKitty closes a frame: the placements of the frame before that this
// one did not make again are dropped (never a=d,d=a at the head of a frame,
// which made every image blink at each repaint), then the images made stale by
// a new decoding are freed — after the new ones are placed, never before.
func (u *UI) endFrameKitty(b *strings.Builder, cur map[kplace]bool) {
	for _, k := range placeDiff(u.kplaced, cur) {
		b.WriteString(media.KittyDeletePlacement(k.id, k.pid))
	}
	for _, id := range u.kittyOld {
		b.WriteString(media.KittyFree(id))
	}
	u.kittyOld, u.kplaced = nil, cur
}

// viewSlice gives the lines drawn — [start, end) trimmed to view rows from
// start — for a drawing of len(lines) lines with scroll of them held back at
// the bottom. The bottom is the anchor: the last line drawn stays lines[end-1].
// An image block that the top or the bottom of the view cuts is placed
// cropped (imgPlace): the scroll moves line by line over it.
func viewSlice(lines []render.Line, scroll, view int) (start, end int) {
	end = len(lines) - scroll
	return max(0, end-view), end
}

// imgPlace gives the placement of a block from the line r of the view that
// carries it: the first line of the block, or the first line of the view
// when the top cuts the block. row and rows are the screen row and height of
// the part shown, top the rows of the block hidden above it. ok false: this
// line places nothing.
func imgPlace(img *render.Img, r, view int) (row, rows, top int, ok bool) {
	if img.Row != 0 && r != 0 {
		return 0, 0, 0, false
	}
	r0 := r - img.Row // screen row of the start of the block, negative when cut
	top = max(0, -r0)
	row = r0 + top
	rows = min(view, r0+img.Rows) - row
	return row, rows, top, rows > 0
}

// cropOf gives the source pixels of the cells c of a block of rows x cols
// cells, for an image of w×h pixels; empty for the whole block (no crop).
func cropOf(c rect, rows, cols, w, h int) image.Rectangle {
	if c == (rect{0, 0, rows, cols}) {
		return image.Rectangle{}
	}
	return image.Rect(c.col*w/cols, c.row*h/rows, (c.col+c.w)*w/cols, (c.row+c.h)*h/rows)
}

// showRows gives the Scroll that shows the lines first..last of the drawing
// (total lines in all, view lines on the screen). A block taller than the view
// shows its start.
func showRows(scroll, first, last, total, view, maxScroll int) int {
	scroll = min(scroll, total-1-last)
	scroll = max(scroll, total-view-first)
	return max(0, min(scroll, maxScroll))
}

// avPlace : avatar to place (2 cells x 1 line), never animated.
type avPlace struct {
	row, col int
	md       *model.Media
}

// hoverPID : kitty pid of the hover image on top. Outside the ranges of the
// message images (line+1, 1..rows) and of the avatars (≥ 1<<24): the end of
// frame diff drops it as soon as the hover leaves the message.
const hoverPID = 1 << 23 // under the avatar bit (1<<24), above any line

// drawHover draws the image of the hovered message over the text already
// written (images_hover mode). In kitty it is a placement like any other,
// pushed into u.placed so that animate() animates the GIFs; in half blocks the
// cells are written again in place. msgTop/msgBottom: screen lines of the
// whole block of the hovered message (reactions included);
// labelRow: line of the media label, where the image can sit at the right.
func (u *UI) drawHover(b *strings.Builder, hov *render.Img, msgTop, msgBottom, labelRow, x0, cols, view int, ov overlays) {
	col, row, ok := hoverImageBox(msgTop, msgBottom, labelRow, hov.Col, hov.Cols, hov.Rows, cols, view)
	if !ok || ov.hits(row, x0+col, hov.Rows, hov.Cols) {
		return
	}
	img := &render.Img{Media: hov.Media, Col: col, Cols: hov.Cols, Rows: hov.Rows}
	if u.images != "halfblock" { // kitty: animate() and the LRU read u.placed
		u.placed = append(u.placed, placed{row: row, pid: hoverPID, img: img})
		return
	}
	// ponytail: the PNG is decoded again at each repaint, for the hovered image
	// only; cache it if it ever shows.
	for k, l := range render.HalfblockFrame(hov.Media, hov.Cols, hov.Rows) {
		fmt.Fprintf(b, "\x1b[%d;%dH", row+k+1, x0+col+1)
		u.writeLine(b, l, cols-col, nil)
	}
}

// hoverImageBox gives the top left corner of the hover image on top. Screen
// coordinates of the message area, 0-based. msgTop..msgBottom: lines of the
// block of the hovered message (reactions included). Order of
// preference, each covering no line of the block (but labelRow, where the
// label leaves room at the right on purpose):
//
//	(a) at the right of the label, line labelRow — only when moving it up to
//	    stay in the area does not push the image onto another line of the
//	    block (above as well as under labelRow);
//	(b) under the whole block;
//	(c) above the whole block;
//	(d) last resort: at the right and trimmed, even if it covers.
//
// Each position is brought back into the area (moved up when it goes past the
// bottom). ok = false: empty area or empty image, nothing to draw.
func hoverImageBox(msgTop, msgBottom, labelRow, labelEndCol, imgCols, imgRows, areaCols, areaRows int) (col, row int, ok bool) {
	if imgCols < 1 || imgRows < 1 || areaCols < 1 || areaRows < 1 {
		return 0, 0, false
	}
	clampRow := func(r int) int { return max(0, min(r, areaRows-imgRows)) }
	clampCol := func(c int) int { return max(0, min(c, areaCols-imgCols)) }
	// safe : no line [r, r+imgRows) falls inside the block, but labelRow.
	safe := func(r int) bool {
		for i := r; i < r+imgRows; i++ {
			if i != labelRow && i >= msgTop && i <= msgBottom {
				return false
			}
		}
		return true
	}
	if r := clampRow(labelRow); labelEndCol+1+imgCols <= areaCols && safe(r) {
		return labelEndCol + 1, r, true
	}
	if msgBottom+1+imgRows <= areaRows {
		return 0, msgBottom + 1, true
	}
	if msgTop-imgRows >= 0 {
		return 0, msgTop - imgRows, true
	}
	return clampCol(areaCols - imgCols), clampRow(labelRow), true
}

// rect : screen rectangle in cells, origin 0.
type rect struct{ row, col, h, w int }

// hits : the given rectangle crosses another one that is not empty.
func (r rect) hits(row, col, h, w int) bool {
	return r.h > 0 && row < r.row+r.h && r.row < row+h && col < r.col+r.w && r.col < col+w
}

// overlayBox : one box on top and its content already drawn.
type overlayBox struct {
	rect
	lines []render.Line
}

// overlays : the boxes of the frame, in drawing order.
type overlays []overlayBox

// freeParts : the parts of a block of rows x cols cells at (row, col) of the
// screen that no box covers, as rectangles of cells counted from the block —
// one per run of free columns, over the rows the same boxes cross. The whole
// block alone when no box covers it.
func (o overlays) freeParts(row, col, rows, cols int) []rect {
	var out []rect
	for r := 0; r < rows; {
		segs := o.freeCols(row+r, col, cols)
		h := 1
		for r+h < rows && slices.Equal(o.freeCols(row+r+h, col, cols), segs) {
			h++
		}
		for _, s := range segs {
			out = append(out, rect{row: r, col: s[0], h: h, w: s[1] - s[0]})
		}
		r += h
	}
	return out
}

// freeCols : the runs [c0, c1) of the cols columns from col that no box
// covers on the screen row row, counted from col.
func (o overlays) freeCols(row, col, cols int) [][2]int {
	free := [][2]int{{0, cols}}
	for _, b := range o {
		if b.h <= 0 || row < b.row || row >= b.row+b.h {
			continue
		}
		c0, c1 := b.col-col, b.col+b.w-col
		var next [][2]int
		for _, s := range free {
			if c1 <= s[0] || c0 >= s[1] {
				next = append(next, s)
				continue
			}
			if c0 > s[0] {
				next = append(next, [2]int{s[0], c0})
			}
			if c1 < s[1] {
				next = append(next, [2]int{c1, s[1]})
			}
		}
		free = next
	}
	return free
}

// hits : the given rectangle crosses one of them.
func (o overlays) hits(row, col, h, w int) bool {
	for _, b := range o {
		if b.rect.hits(row, col, h, w) {
			return true
		}
	}
	return false
}

// overlay gives the boxes on top in drawing order: hover popup, members (F3),
// @… box, spell box, then the lead overlays; the last one wins when two
// overlap.
func (u *UI) overlay() overlays {
	var out overlays
	// Banner of the pinned message or of the note, first: every other box
	// draws over it, and no image is placed under it.
	if r, ok := u.pinRect(); ok {
		out = append(out, overlayBox{rect: r, lines: u.pinLines(r.w)})
	}
	// Hover popup (who read, who reacted): its message must still be shown.
	if u.who != nil && slices.Contains(u.view().Items, u.who.item) {
		r := u.whoRect()
		out = append(out, overlayBox{rect: r, lines: u.who.Lines(u.th, r.w, r.h)})
	}
	if r, ok := u.partsRect(); ok {
		out = append(out, overlayBox{rect: r, lines: u.parts.Lines(u.th, r.w, r.h)})
	}
	if u.pop != nil { // @… or :… box, above the input
		r := u.popRect()
		out = append(out, overlayBox{rect: r, lines: u.pop.Lines(u.th, r.w, r.h)})
	}
	if u.spellFix != nil { // correction box, above the input
		r := u.spellFixRect()
		out = append(out, overlayBox{rect: r, lines: u.spellFix.Lines(u.th, r.w, r.h, u.spellFixHelp())})
	}
	for i := len(leads) - 1; i >= 0; i-- { // the lead overlays, the one with the keys last: on top
		if o := leads[i]; o.open(u) {
			out = append(out, o.box(u))
		}
	}
	if u.qr != nil { // login running: nothing else counts
		r := u.qrRect()
		out = append(out, overlayBox{rect: r, lines: u.qr.Lines(u.th, u.t.Cols, u.t.Rows, u.images == "kitty")})
	}
	return out
}

// pickerRect gives the box of the picker, centred, without drawing its content
// (the mouse only needs its position).
func (u *UI) pickerRect() rect {
	return centerRect(u.t.Cols, u.t.Rows, u.picker.width(), u.picker.height())
}

// blockOf gives the first and last line of it in items, -1 when it is missing.
func blockOf(items []*Item, it *Item) (first, last int) {
	first, last = -1, -1
	if it == nil {
		return first, last
	}
	for i, x := range items {
		if x != it {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	return first, last
}

// writeLine writes one line; a non-nil rh: the link ranges are noted in it.
func (u *UI) writeLine(b *strings.Builder, l render.Line, cols int, rh *rowHit) {
	w := 0
	for _, sp := range l.Spans {
		st := sp.Style
		if st.FG.Kind == 0 {
			st.FG = u.th.FG
		}
		if st.BG.Kind == 0 {
			st.BG = u.th.BG
		}
		text := sp.Text
		tw := render.Width(text)
		if w+tw > cols {
			text = render.Truncate(text, cols-w, "")
			tw = render.Width(text)
		}
		if rh != nil && st.URL != "" {
			rh.urls = append(rh.urls, urlSpan{col0: w, col1: w + tw, url: st.URL, masked: st.Masked})
		}
		b.WriteString(u.sgr(st))
		// A masked link gets no OSC 8: the terminal opens it with no
		// question. The in-app click (rh.urls) asks first.
		link := st.URL != "" && !st.Masked
		if link {
			b.WriteString("\x1b]8;;" + st.URL + "\x1b\\")
		}
		b.WriteString(text)
		if link {
			b.WriteString("\x1b]8;;\x1b\\")
		}
		w += tw
		if w >= cols {
			break
		}
	}
	b.WriteString("\x1b[0m")
}

// sgr : st.SGR(), kept for the session — a frame draws a few dozen styles
// hundreds of times. The link fields play no part in the sequence; half
// blocks make one style per pixel pair, so the table is bounded.
func (u *UI) sgr(st theme.Style) string {
	st.URL, st.Masked = "", false
	if s, ok := u.sgrs[st]; ok {
		return s
	}
	if u.sgrs == nil || len(u.sgrs) >= 4096 {
		u.sgrs = map[theme.Style]string{}
	}
	s := st.SGR()
	u.sgrs[st] = s
	return s
}

// actHit : the columns of one window of [Act: …], or of one key of the
// sound, for the click.
type actHit struct {
	col0, col1 int // [col0, col1): from the start of its spans, then screen columns
	w          *Window
	key        rune // the sound: render.KeyPlay (pause or play), 's' (stop); 0 for a window
}

// actSpans : the [Act: …] list of the status bar, one span per window (a hot
// one in hotStyle), commas between them, and the columns of each window. Only
// the windows of the tab in tab mode: the other networks are summed up on
// their tab. A muted chat keeps its count in its own line only (/mute).
func (u *UI) actSpans(plain, act theme.Style) ([]render.Span, []actHit) {
	var out []render.Span
	var hits []actHit
	col := 0
	for i, w := range u.ws.List {
		rb := "" // a reaction to my messages not seen yet: "5👍", "5(3)👍"
		if w.Chat != nil && w.Search == "" {
			rb = reactBadge(w.Chat)
		}
		if (w.Act == 0 && rb == "" && !w.Quiet) || (u.tabsOn() && !u.winShown(w)) || u.mutedWin(w) {
			continue
		}
		if len(out) > 0 {
			out = append(out, render.Span{Text: ",", Style: plain})
			col++
		}
		st := act
		switch {
		case w.Hot:
			st = u.hotStyle(act)
		case w.Act == 0 && rb == "": // Quiet alone
			st = plain
		}
		s := fmt.Sprint(i)
		if w.Act > 0 {
			s += fmt.Sprintf("(%d)", w.Act)
		}
		out = append(out, render.Span{Text: s + rb, Style: st})
		n := render.Width(s + rb)
		hits = append(hits, actHit{col0: col, col1: col + n, w: w})
		col += n
	}
	return out, hits
}

// actAt : the window of [Act: …] under screen column x, nil when none.
func (u *UI) actAt(x int) *Window {
	for _, h := range u.actHits {
		if x >= h.col0 && x < h.col1 {
			return h.w
		}
	}
	return nil
}

// statusKeyAt : the key of the sound under screen column x, on the status
// line (render.KeyPlay, 's'); 0 when none.
func (u *UI) statusKeyAt(x int) rune {
	for _, h := range u.actHits {
		if x >= h.col0 && x < h.col1 {
			return h.key
		}
	}
	return 0
}

// tabHit : the columns of one tab of the bar, for the click.
type tabHit struct {
	col0, col1 int // [col0, col1), screen columns
	net        string
}

// tabRow : screen line (0-based) of the tabs — the status line carries them.
func (u *UI) tabRow() int { return u.t.Rows - u.inputRows() - 1 }

// tabSpans : the tabs — [*] for all the networks, then one tab per network in
// name order, the unread sum of its windows in brackets (hot when one of them
// is), the current tab in accent. x0: first screen column of the tabs, for the
// hits.
func (u *UI) tabSpans(x0 int) ([]render.Span, []tabHit) {
	st := u.th.Style(theme.StatusBG)
	acc, act := st, st
	acc.FG, acc.Bold = u.th.Color(theme.Accent), true
	act.FG = u.th.Color(theme.Act)
	var spans []render.Span
	var hits []tabHit
	col := x0
	add := func(s string, style theme.Style) {
		spans = append(spans, render.Span{Text: s, Style: style})
		col += render.Width(s)
	}
	for i, net := range append([]string{""}, u.netNames()...) {
		if i > 0 {
			add(" ", st)
		}
		label, n, hot := "*", 0, false
		if net != "" {
			label = net
			for _, w := range u.ws.List {
				if w.Chat != nil && w.Chat.Net == net && !u.mutedWin(w) {
					n += w.Act
					hot = hot || w.Hot
				}
			}
		}
		cur := st
		if net == u.netFilter {
			cur = acc
		}
		start := col
		add("["+label, cur)
		if n > 0 {
			cnt := act
			if hot {
				cnt = u.hotStyle(act)
			}
			add(fmt.Sprintf("(%d)", n), cnt)
		}
		add("]", cur)
		hits = append(hits, tabHit{col0: start, col1: col, net: net})
	}
	return spans, hits
}

// tabAt : the tab under screen column x, if any.
func (u *UI) tabAt(x int) (string, bool) {
	for _, h := range u.tabHits {
		if x >= h.col0 && x < h.col1 {
			return h.net, true
		}
	}
	return "", false
}

// statusSeg : one segment of the left part of the status line — what a
// bracketed group writes. The tabs take their room from the end of that part,
// segment by segment; keep marks the ones that never go (clock, account,
// window).
type statusSeg struct {
	spans []render.Span
	keep  bool
	acts  []actHit // [Act: …] and the sound: their clicks, columns from the start of the segment
}

// withTabs puts the tabs at the right end of the status line and keeps their
// hits at their real screen columns. The left part gives up whole segments to
// leave them room, plus one blank of separation; when the tabs alone do not
// fit, they are dropped and take no click. It gives the segments kept too.
func (u *UI) withTabs(left []statusSeg, x0, cols int, st theme.Style) ([]render.Span, []statusSeg) {
	tabs, hits := u.tabSpans(0)
	tw := spansWidth(tabs)
	if tw >= cols {
		return joinSegs(left), left
	}
	start := cols - tw // column of the first tab, relative to x0
	kept := fitSegs(left, start-1)
	spans, w := truncSpans(joinSegs(kept), start-1)
	for i := range hits {
		hits[i].col0 += x0 + start
		hits[i].col1 += x0 + start
	}
	u.tabHits = append(u.tabHits, hits...)
	spans = append(spans, render.Span{Text: strings.Repeat(" ", start-w), Style: st})
	return append(spans, tabs...), kept
}

// joinSegs : the spans of the segments, in order.
func joinSegs(segs []statusSeg) []render.Span {
	var out []render.Span
	for _, s := range segs {
		out = append(out, s.spans...)
	}
	return out
}

// spansWidth : cells taken by the spans.
func spansWidth(spans []render.Span) int {
	w := 0
	for _, sp := range spans {
		w += render.Width(sp.Text)
	}
	return w
}

// fitSegs gives the segments that fit into cols cells. A segment is dropped
// whole, from the end (the flash first, then the away message, the activity,
// …), so the line never ends in the middle of one; the kept segments stay,
// and are cut by cells (truncSpans) only when they overflow on their own.
func fitSegs(segs []statusSeg, cols int) []statusSeg {
	w := 0
	for _, s := range segs {
		w += spansWidth(s.spans)
	}
	drop := make([]bool, len(segs))
	for i := len(segs) - 1; i >= 0 && w > cols; i-- {
		if segs[i].keep {
			continue
		}
		drop[i], w = true, w-spansWidth(segs[i].spans)
	}
	var out []statusSeg
	for i, s := range segs {
		if !drop[i] {
			out = append(out, s)
		}
	}
	return out
}

// truncSpans cuts spans to at most cols cells and gives the width kept.
func truncSpans(spans []render.Span, cols int) ([]render.Span, int) {
	w := 0
	for i, sp := range spans {
		tw := render.Width(sp.Text)
		if w+tw <= cols {
			w += tw
			continue
		}
		sp.Text = render.Truncate(sp.Text, cols-w, "")
		out := spans[:i:i]
		if sp.Text == "" {
			return out, w
		}
		return append(out, sp), w + render.Width(sp.Text)
	}
	return spans, w
}

func (u *UI) drawStatus(b *strings.Builder, row, x0, cols int) {
	st := u.th.Style(theme.StatusBG)
	acc, act, errS := st, st, st
	acc.FG, acc.Bold = u.th.Color(theme.Accent), true
	act.FG = u.th.Color(theme.Act)
	errS.FG = u.th.Color(theme.Error)
	u.tabHits, u.actHits = u.tabHits[:0], u.actHits[:0] // made again at each repaint, like u.hits
	fmt.Fprintf(b, "\x1b[%d;%dH%s\x1b[K", row, x0+1, st.SGR())
	if u.pager != nil {
		msg := i18n.T("pager_more", len(u.pager.rest))
		u.writeLine(b, render.Line{Spans: []render.Span{{Text: msg, Style: acc}}}, cols, nil)
		return
	}
	w := u.view()
	var segs []statusSeg
	var cur []render.Span
	var acts []actHit
	add := func(s string, style theme.Style) { cur = append(cur, render.Span{Text: s, Style: style}) }
	// end closes the segment being written; keep: it survives the tabs.
	end := func(keep bool) {
		if len(cur) > 0 {
			segs = append(segs, statusSeg{spans: cur, keep: keep, acts: acts})
			cur, acts = nil, nil
		}
	}
	add(time.Now().Format("[15:04]"), st)
	end(true)
	if who := u.selfName(w.Chat); who != "" { // account of the network in front
		add(" [@"+who+"]", st)
		end(true)
	}
	add(fmt.Sprintf(" [%d:", u.ws.Cur), st)
	name := u.winName(w)
	switch w {
	case u.agg:
		name = i18n.T("status_aggregated")
	case u.debug:
		name = "debug"
	}
	add(render.CleanLine(name), acc) // remote title: never a raw sequence, only one line
	end(true)
	// Presence: only in a private chat, and bounded so as not to eat the bar.
	// Its own segment, between the name and the bracket that closes it: it goes
	// before them when the room runs out.
	if w.Chat != nil && w.Chat.Kind == model.ChatUser {
		if p := u.presence[w.Chat.Key()]; p != "" {
			add(" · "+render.Truncate(p, 20, "…"), st)
			end(false)
		}
	}
	add("]", st)
	end(true)
	// Network of the current chat, silent with one backend; in tab mode its
	// tab, in its own colour at the right, already names it.
	if u.multiNet() && w.Chat != nil && !u.tabsOn() {
		add(" ["+w.Chat.Net+"]", st)
		end(false)
	}
	if w.Log {
		add(" [log]", st)
		end(false)
	}
	mode := u.images // current mode, cycles with F4; ·hover = images_hover (F5)
	if u.cfg.ImagesHover && u.images != "off" {
		mode += i18n.T("status_hover_suffix")
	}
	add(" [img:"+mode+"]", st)
	end(false)
	if l := styleLabel([]rune(u.ed.String())[:u.ed.Cursor()]); l != "" { // Ctrl+B/I/U open at the cursor
		add(" ["+l+"]", acc)
		end(false)
	}
	if l, hits := u.actSpans(st, act); len(l) > 0 {
		add(" [Act: ", st)
		for _, h := range hits {
			h.col0, h.col1 = h.col0+spansWidth(cur), h.col1+spansWidth(cur)
			acts = append(acts, h)
		}
		cur = append(cur, l...)
		add("]", st)
		end(false)
	}
	// The sound held, in every window: it plays on in all of them. Its glyph
	// is the one of its label: a click on it pauses or plays, a click on ■
	// stops.
	if p := u.audio; p != nil {
		md := p.md
		glyph, pos, length := "⏸", md.AudioPos, "-:--"
		if md.Paused {
			glyph = "▶"
		}
		if md.Duration > 0 {
			pos, length = min(pos, md.Duration), render.Clock(md.Duration)
		}
		add(" [", st)
		c := spansWidth(cur) // the glyph, a blank, the ■: one cell each
		acts = append(acts, actHit{col0: c, col1: c + 1, key: render.KeyPlay}, actHit{col0: c + 2, col1: c + 3, key: 's'})
		add(glyph+" ■ "+render.Truncate(p.who, 20, "…")+" "+render.Clock(pos)+"/"+length+"]", st)
		end(false)
	}
	if s := u.search; s != nil {
		add(i18n.T("status_search", s.cur+1, len(s.hits)), acc)
		end(false)
	}
	if w.Chat != nil {
		if t, ok := u.typing[w.Chat.Key()]; ok {
			who := t.who
			if a := u.aliases[w.Chat.Key()]; a != "" && w.Chat.Kind == model.ChatUser {
				who = a // in a private chat the one who types is the peer: their local name
			}
			add(i18n.T("status_typing", who), st)
			end(false)
		}
	}
	if !u.focused {
		dim := st
		dim.FG = u.th.Color(theme.Dim)
		add(i18n.T("status_away"), dim)
		end(false)
	}
	if msg := u.awayOf(w.Chat); msg != "" {
		dim := st
		dim.FG = u.th.Color(theme.Dim)
		add(i18n.T("status_away_set", render.Truncate(msg, 20, "…")), dim)
		end(false)
	}
	if s := u.connStatus(); s != "" {
		add(s, errS)
		end(false)
	}
	if u.flashMsg != "" { // last of the left part: temporary, so it moves nothing
		fs := acc
		if u.flashErr {
			fs = errS
		}
		if u.flashURL == "" {
			add(" ["+u.flashMsg+"]", fs)
		} else { // flashMsg ends with it: the terminal may open it on a click, ttyloom never does
			link := fs
			link.URL = u.flashURL // the address alone: a text of the bot before it could name another site
			add(" ["+strings.TrimSuffix(u.flashMsg, u.flashURL), fs)
			add(u.flashURL, link)
			add("]", fs)
		}
		end(false)
	}
	spans, kept := joinSegs(segs), segs
	if u.tabsOn() {
		spans, kept = u.withTabs(segs, x0, cols, st)
	}
	col := x0
	for _, s := range kept {
		for _, h := range s.acts {
			h.col0, h.col1 = h.col0+col, h.col1+col
			u.actHits = append(u.actHits, h)
		}
		col += spansWidth(s.spans)
	}
	u.writeLine(b, render.Line{Spans: spans}, cols, nil)
}

// inputWindow : runes measured per available cell around the cursor. A real
// grapheme cluster stays far under it (a ZWJ family emoji is 7 runes for 2
// cells), so the visible window is always full.
// ponytail: a text made only of combining marks (many runes, one cell) would
// show a shorter window — cosmetic, and the line stays linear, which is the
// point.
const inputWindow = 8

// hwindow shows the runes around cur that fit into avail columns, and gives
// the width of what sits before the cursor. Only a window of runes around the
// cursor is measured: shifting one rune at a time and calling render.Width on
// the whole rest each time was quadratic, and it was done again at every
// repaint, so at every key press: a pasted single line of 16 000 characters
// gave 2.3 s per frame. Width is monotonic on a shrinking suffix, hence the
// binary search.
func hwindow(runes []rune, cur, avail int) (shown string, curW, first int) {
	cur = min(cur, len(runes))
	lo, hi := max(cur-inputWindow*avail, 0), min(cur+inputWindow*avail, len(runes))
	seg := runes[lo:cur]
	off := lo + sort.Search(len(seg), func(i int) bool { return render.Width(string(seg[i:])) <= avail })
	return render.Truncate(string(runes[off:hi]), avail, ""), render.Width(string(runes[off:cur])), off
}

// drawInput draws the input zone, whose last line is row, and gives back the
// screen row of the cursor and its column relative to the message area.
func (u *UI) drawInput(b *strings.Builder, row, x0, cols int) (curRow, curCol int) {
	prompt := "[status] "
	switch {
	case u.pasteAsk != "":
		n := strings.Count(u.pasteAsk, "\n") + 1
		key := "paste_ask"
		if u.pasteIns {
			key = "paste_ask_insert"
		}
		prompt = i18n.T(key, n)
	case u.ask != nil:
		prompt = u.ask.q + " (y/n) "
	case u.sendAsk != nil:
		prompt = u.sendAsk.prompt()
	case u.prompt != nil:
		prompt = u.prompt.Question + " " // it can carry a remote name (Discord QR): cleaned by stamp
	case u.search != nil:
		prompt = i18n.T("search_prompt")
	case u.edit != nil:
		prompt = fmt.Sprintf("✎ #%d › ", u.edit.Msg.ID)
	case u.reply != nil:
		prompt = fmt.Sprintf("↩ #%d › ", u.reply.Msg.ID)
	case u.queryPending(u.view()) != "":
		prompt = "[→ " + render.CleanLine(displayQuery(u.queryPending(u.view()))) + "…] "
	case u.view().Target != nil:
		c := u.view().Target
		label := kindPrefix(c.Kind) + bareTitle(c, render.CleanLine(u.title(c)))
		if u.multiNet() {
			label = c.Net + ":" + label
		}
		prompt = "[→ " + label + "] "
	case u.view() == u.agg:
		if c := u.aggTarget(); c != nil { // the input goes to the chat of the last message
			prompt = i18n.T("reply_to_prompt", render.CleanLine(u.title(c)))
		}
	case u.view().Chat != nil:
		prompt = "[" + render.CleanLine(u.title(u.view().Chat)) + "] "
	}
	acc := theme.Style{FG: u.th.Color(theme.Accent), Bold: true}
	lead, marks := u.marks(acc) // [≡ Menu] [⌨] of a bot, before the prompt
	lead = append(lead, render.Span{Text: prompt, Style: acc})
	if u.inputRows() > 1 {
		return u.drawInputMulti(b, row, x0, cols, lead, marks)
	}
	text := strings.ReplaceAll(u.ed.Shown(), "\n", "⏎")
	cursor := u.ed.Cursor()
	switch {
	case u.pasteAsk != "" || u.ask != nil || (u.sendAsk != nil && !u.sendAsk.caption):
		text = ""
	case u.search != nil: // the input line carries the query, not the message
		text, cursor = string(u.search.q), len(u.search.q)
	}
	if u.prompt != nil && u.prompt.Secret {
		text = strings.Repeat("*", len([]rune(text)))
	}
	runes := []rune(text)
	pw := spansWidth(lead)
	avail := max(cols-pw-1, 1)
	shown, curW, first := hwindow(runes, cursor, avail)
	fmt.Fprintf(b, "\x1b[%d;%dH%s\x1b[K", row, x0+1, theme.Style{FG: u.th.FG, BG: u.th.BG}.SGR())
	var bad []spell.Range
	if u.spellActive() {
		bad = u.spellBadRanges()
	}
	spans := u.inputSpans(runes[:first], []rune(shown), first, bad)
	u.inMap = inputMap{top: row, pw: pw, avail: avail, lo: first, marks: marks}
	u.writeLine(b, render.Line{Spans: append(lead, spans...)}, cols, nil)
	return row, pw + curW
}

// drawInputMulti : expanded editor (/set multiline). One screen line per line
// of the draft, the prompt (lead, the marks of marks first) on the first
// one, the following lines aligned under the text; a vertical window keeps
// the cursor visible when the draft is taller than the zone.
func (u *UI) drawInputMulti(b *strings.Builder, row, x0, cols int, lead []render.Span, marks []render.Action) (curRow, curCol int) {
	ir := u.inputRows()
	top := row - ir + 1
	draft := u.ed.Shown()
	lines := strings.Split(draft, "\n")
	// Line and column of the cursor, in runes.
	ci, ccol, left := 0, 0, u.ed.Cursor()
	for i, l := range lines {
		n := len([]rune(l))
		if left <= n {
			ci, ccol = i, left
			break
		}
		left -= n + 1 // the \n
	}
	start := 0
	if ci >= ir {
		start = ci - ir + 1
	}
	if s := len(lines) - ir; start > s && s >= 0 {
		start = s
	}
	pw := spansWidth(lead)
	avail := max(cols-pw-1, 1)
	bg := theme.Style{FG: u.th.FG, BG: u.th.BG}.SGR()
	var bad []spell.Range
	if u.spellActive() {
		bad = u.spellBadRanges()
	}
	all := []rune(draft)
	// Rune offset of each draft line in the whole buffer, for the ranges.
	offs := make([]int, len(lines))
	for i := 1; i < len(lines); i++ {
		offs[i] = offs[i-1] + len([]rune(lines[i-1])) + 1
	}
	curW, cliLo := 0, 0
	for r := 0; r < ir; r++ {
		fmt.Fprintf(b, "\x1b[%d;%dH%s\x1b[K", top+r, x0+1, bg)
		li := start + r
		if li >= len(lines) {
			continue
		}
		var shown string
		lo := 0
		if li == ci {
			shown, curW, lo = hwindow([]rune(lines[li]), ccol, avail)
			cliLo = lo
		} else {
			shown = render.Truncate(lines[li], avail, "")
		}
		spans := u.inputSpans(all[:offs[li]+lo], []rune(shown), offs[li]+lo, bad)
		pad := []render.Span{{Text: strings.Repeat(" ", pw)}}
		if r == 0 {
			pad = lead
		}
		u.writeLine(b, render.Line{Spans: slices.Concat(pad, spans)}, cols, nil)
	}
	u.inMap = inputMap{top: top, pw: pw, avail: avail, multi: true, start: start, cli: ci, cliLo: cliLo, marks: marks}
	return top + ci - start, pw + curW
}

// freeImages frees the frames and the kitty images of a window (closed, rebound).
// ponytail: a search window shares its media with the window of the chat:
// freeing them would break the other view, so nothing is freed here. The
// images of the messages seen in the search window only stay in the terminal,
// like the ones dropped by trim; the terminal clears them, framesBudget the frames.
func (u *UI) freeImages(w *Window) {
	if w.Search != "" {
		return
	}
	for _, it := range w.Items {
		if it.Msg != nil && it.Msg.Media != nil {
			u.dropFrames(it.Msg.Media)
		}
	}
	w.lineBuf, w.itemBuf = nil, nil // a window left: its drawing is made again at the next visit
}
