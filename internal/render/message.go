package render

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/media"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/theme"
)

type Opts struct {
	echo         bool // local transcript: [msg(target)] or *nick* instead of <nick>
	Width        int
	Theme        theme.Theme
	Timestamps   bool
	Seconds      bool   // timestamps with the seconds (15:04:05)
	LinkPreviews bool   // link previews: a "│" block with title and description
	Images       string // kitty | halfblock | off
	ImagesHover  bool   // image on hover only (F5): no line kept free
	Video        string // inline video: show | hidden (label alone) | autoplay
	CellW, CellH int    // px per cell (halfblock: 1 and 2)
	MaxImgCols   int
	MaxImgRows   int
	// Self : my id on the network of the message — Own() reads it. A function
	// and not an integer: the aggregated view and the search results mix
	// networks, and each one has an identity of its own. nil = no identity
	// (id 0): only the messages sent from here are mine.
	Self     func(m *model.Msg) int64
	Avatars  bool       // gutter of 3 cells before the nick (kitty)
	ShowChat bool       // aggregated view: put the chat title in front
	Selected *model.Msg // selected message: marker and background
	// Reveal : a deleted message shows its content (text, media, reactions)
	// with the "(deleted)" marker after it, instead of the marker alone.
	Reveal bool
	Hover  *model.Msg // message under the mouse: background, no marker
	// HoverBtn : the mouse on the grid of bot buttons of Hover, or on the ▶
	// or the wave of its media. Anywhere on them, Hover gets no background;
	// the cell or the ▶ under it alone lights, in ButtonHover.
	HoverBtn Hot
	// Part : m is one more media of a message (Msg.More), drawn under it — its
	// label and its image alone, at the indent of the text.
	Part bool
	// ReadOutbox : last of my messages read by the chat of the message. nil: no
	// "read" tick (a function and not an integer: the aggregated view mixes
	// chats). The whole message is handed over and not its ChatID: the chat is
	// named by (Net, ChatID) on the UI side, and the aggregate mixes networks.
	ReadOutbox func(m *model.Msg) int
	// ReadInbox : last received message I read in the chat of the message. nil:
	// no tick on the messages of other people.
	ReadInbox func(m *model.Msg) int
	// ChatKind : kind of the chat of the message. It is the avatar/colour
	// fallback for an incoming message with no FromID in a private chat (cache
	// written before the 30/08 fix, or any future MTProto case with no from_id):
	// the TDLib id of the peer is then the one of the chat itself. nil = no fallback.
	ChatKind func(m *model.Msg) model.ChatKind
	// Alias : local name of the chat of the message (/rename), "" with no alias.
	// It replaces the title of the [chat] prefix of the aggregate and, in a
	// private chat, the name of the peer. nil = no renaming.
	Alias func(m *model.Msg) string
	// Redline : /set redline. The last-read line (LineItems) shows only when
	// this is true.
	Redline bool
	// Caps : what the network of the message can do — a function and not a
	// value, the aggregated view mixes networks and each message carries its
	// own. nil = nothing allowed: the UI always poses it (opts()), and a
	// missing one must not turn a gone backend into a full-featured network.
	Caps func(m *model.Msg) model.Caps
	// Pressed : the button b of m waits for the answer of its bot, drawn in
	// inverse video. nil: nothing pressed.
	Pressed func(m *model.Msg, b *model.Button) bool
	// Checked : the boxes I checked in the poll of m and did not send yet,
	// by rank of option. nil, or shorter than the options: not checked.
	Checked func(m *model.Msg) []bool
}

// Stamp : the time prefix of a line ("15:04 ", with seconds on o.Seconds).
func (o Opts) Stamp(t time.Time) string {
	f := "15:04"
	if o.Seconds {
		f = "15:04:05"
	}
	return t.Format(f) + " "
}

// caps : capabilities of the network of m, nothing allowed with no Caps posed.
func (o Opts) caps(m *model.Msg) model.Caps {
	if o.Caps == nil {
		return model.Caps{}
	}
	return o.Caps(m)
}

// self : my id on the network of m, 0 when the caller gave no identity.
func (o Opts) self(m *model.Msg) int64 {
	if o.Self == nil {
		return 0
	}
	return o.Self(m)
}

// selMark : column of the selection marker.
const selMark = "▌"

// Echo uses the same body, wrapping and error display with an IRC-style
// label: [msg(target)] for what I sent, *nick* for a message received, none
// for a notice (its text reads "-nick- …"). The caller decides whether this
// is a history item or only a local transcript (which must not allocate media
// placements).
func Echo(m *model.Msg, o Opts) []Line {
	o.echo, o.Avatars, o.ShowChat = true, false, false
	return Message(m, o)
}

// Message draws a whole message (prefix, body, media, reactions).
func Message(m *model.Msg, o Opts) []Line {
	th := o.Theme
	if m.Service != "" { // never selectable
		return Plain("*** "+Clean(m.Service), th.Style(theme.System), o.Width)
	}
	sel := o.Selected == m
	var hot Hot // the mouse on the bot buttons of m, or on the ▶ or the wave of its media
	if o.Hover == m {
		hot = o.HoverBtn
	}
	// Hover: same background as the selection, without the marker. The selection
	// wins; on the bot buttons or the player, the button or the ▶ under the
	// mouse lights alone.
	hov := !sel && o.Hover == m && hot == (Hot{})
	if sel {
		o.Width-- // column of the marker
	}
	caps := o.caps(m)
	own := Own(m, o.self(m))
	fromID := m.FromID
	if fromID == 0 && !m.Out && o.ChatKind != nil && o.ChatKind(m) == model.ChatUser {
		fromID = m.ChatID // private chat: the incoming peer, for lack of from_id
	}
	tick, tickStyle := msgTick(m, o, caps)
	prefix, indent, avCol := msgPrefix(m, o, fromID, own)
	body := m
	if o.Part { // blanks in place of the prefix: the label lines up with the text
		tick, body = "", &model.Msg{Media: m.Media}
		prefix = []Span{{strings.Repeat(" ", indent), theme.Style{}}}
	}
	bw := o.Width - indent - Width(tick)
	if bw < 10 { // screen too narrow: no prefix
		bw, indent, prefix = o.Width-Width(tick), 0, nil
	}

	// The ▶ and the wave take clicks when "l" plays m: on a part too (m has
	// the id, body has not), never on an echo transcript (a copy).
	lines, mk, quote := msgBody(body, o, bw, hot, Actionable(m) && Playable(m) && !o.echo)
	// --- image block ---
	if md := m.Media; md != nil && md.Kind == model.MediaWebPage {
		o.MaxImgRows = min(o.MaxImgRows, MaxLinkRows) // link thumbnail: never a big picture, inline or on hover
	}
	for i := range lines {
		lines[i].TextCol = indent // the prefix and the padding below are put in front
	}
	for i := mk.reactFirst; i < mk.reactLast; i++ {
		lines[i].Text = false // the reactions are buttons, not text to copy
	}
	img, hoverMedia := msgImage(m, o, indent)
	lines = append(lines, img...)
	// --- bot buttons: the last lines, under the reactions and the image ---
	// Not on a media part: it is a copy of its message, buttons included. Nor
	// on an echo transcript: a local copy, nothing there can press them.
	if len(m.Buttons) > 0 && !o.Part && !o.echo && (!m.Deleted || o.Reveal) {
		pressed := func(b *model.Button) bool { return o.Pressed != nil && o.Pressed(m, b) }
		for _, l := range ButtonRows(m.Buttons, bw, th, pressed, hot) {
			l.TextCol = indent // not text to copy: Text stays false
			lines = append(lines, l)
		}
	}
	// --- avatar, padding and tick ---
	if o.Avatars && len(prefix) > 0 && !o.Part { // screen not too narrow
		lines[0].Avatar, lines[0].AvatarCol = fromID, avCol
	}
	pad := Span{strings.Repeat(" ", indent), theme.Style{}}
	for i := range lines {
		switch {
		case i == 0:
			lines[i].Spans = append(append([]Span{}, prefix...), lines[i].Spans...)
		case indent > 0 && lines[i].Img == nil:
			lines[i].Spans = append([]Span{pad}, lines[i].Spans...)
		}
	}
	if tick != "" {
		lines[0].Spans = append(lines[0].Spans, Span{tick, tickStyle})
	}
	// --- selection mark ---
	if sel || hov {
		paintMark(lines, th, sel)
	}
	// --- actions ---
	// msgBody placed the reactions, the poll and the ▶ and the wave of the
	// media, and ButtonRows the buttons, from the start of the body: the
	// prefix or the indent, and the marker, push them by TextCol. They are
	// the only actions so far.
	for i := range lines {
		for k := range lines[i].Actions {
			lines[i].Actions[k].Col0 += lines[i].TextCol
			lines[i].Actions[k].Col1 += lines[i].TextCol
		}
	}
	// The tick of my messages is a hover zone (who read the message). After
	// the selection marker: the columns count it.
	if tick != "" && m.Out {
		w := lineWidth(lines[0])
		lines[0].Actions = append(lines[0].Actions, Action{Col0: w - Width(tick), Col1: w, Key: KeyTicks})
	}
	// The "│ …" line of a reply points back to the quoted message.
	if mk.reply >= 0 && m.Reply.ID != 0 {
		lines[mk.reply].Actions = actionsIn(lines[mk.reply], []Act{{KeyJump, quote, "", m.Reply.ID}})
	}
	// A click on the label of a media with a file opens the menu of its file
	// (view, copy, open); on the label of a map, the preview. A link preview
	// keeps its URL (the page). The ▶ and the wave come before it in Actions:
	// hitAt takes the first zone that holds the click.
	if md := m.Media; mk.label >= 0 && md.Kind != model.MediaWebPage && Actionable(m) {
		key := rune(0)
		switch {
		case md.Kind != model.MediaMap && md.Loc != nil:
			key = KeyFile
		case md.Previewable():
			key = KeyView
		}
		if key != 0 {
			lines[mk.label].Actions = append(lines[mk.label].Actions, actionsIn(lines[mk.label], []Act{{key, mk.labelText, "", 0}})...)
		}
	}
	// After the indent and the marker: Col is the end of the label as it is
	// drawn.
	if hoverMedia != nil && mk.label >= 0 {
		if cols, rows := imgBox(hoverMedia, indent, o); cols > 0 && rows > 0 {
			lines[mk.label].Hover = &Img{Media: hoverMedia, Col: lineWidth(lines[mk.label]), Cols: cols, Rows: rows}
		}
	}
	return lines
}

// msgTick : end of the first line — sent/read for my messages, read/unread for
// the others. "" when the network has no read receipts.
func msgTick(m *model.Msg, o Opts, caps model.Caps) (tick string, st theme.Style) {
	tick, st = "", o.Theme.Style(theme.Dim)
	switch { // end of the first line: sent/read (mine) or read/unread (someone else)
	case !caps.ReadReceipts: // network with no receipts: neither tick nor KeyTicks zone
	case m.Out && m.ID != 0:
		tick = " ✓"
		if o.ReadOutbox != nil && m.ID <= o.ReadOutbox(m) {
			tick = " ✓✓"
		}
	case !m.Out && m.ID != 0 && o.ReadInbox != nil:
		if m.ID <= o.ReadInbox(m) {
			tick = " ✓✓"
		} else {
			tick, st = " •", o.Theme.Style(theme.Accent)
		}
	}
	return tick, st
}

// msgPrefix : what comes before the body — time, [chat] label, avatar gutter
// and <nick>. indent is the width it takes (the columns the following lines are
// padded with), avCol the column of the avatar in it. fromID is the author
// already settled by Message (a private chat with no from_id falls back on the
// peer), own says the message is mine.
func msgPrefix(m *model.Msg, o Opts, fromID int64, own bool) (prefix []Span, indent, avCol int) {
	th := o.Theme
	dim := th.Style(theme.Dim)
	// Local name (/rename): it counts for the label of the aggregate and, in a
	// private chat (the peer has the id of the chat), for the peer name.
	label, from := m.ChatLabel, m.From
	if o.Alias != nil {
		if a := o.Alias(m); a != "" {
			label = a
			if !m.Out && fromID == m.ChatID {
				from = a
			}
		}
	}
	if o.Timestamps {
		prefix = append(prefix, Span{o.Stamp(m.Date), dim})
	}
	if o.echo {
		switch {
		case m.Out:
			prefix = append(prefix, Span{"[msg(", dim}, Span{CleanLine(label), th.Style(theme.Own)}, Span{")] ", dim})
		case !m.Notice:
			prefix = append(prefix, Span{"*" + CleanLine(from) + "* ", theme.Style{FG: th.Nick(fromID)}})
		}
		for _, s := range prefix {
			indent += Width(s.Text)
		}
		return prefix, indent, 0
	}
	if o.ShowChat && label != "" {
		prefix = append(prefix, Span{"[" + Clean(label) + "] ", theme.Style{FG: th.Nick(m.ChatID)}})
	}
	nick := theme.Style{FG: th.Nick(fromID)}
	if own {
		nick = th.Style(theme.Own)
	}
	if o.Avatars { // 3 image cells, before the nick
		for _, s := range prefix {
			avCol += Width(s.Text)
		}
		prefix = append(prefix, Span{"   ", theme.Style{}})
	}
	if !m.Action {
		prefix = append(prefix, Span{"<", dim}, Span{Clean(from), nick}, Span{"> ", dim})
	}
	for _, s := range prefix {
		indent += Width(s.Text)
	}
	return prefix, indent, avCol
}

// msgMarks : the lines the tail of Message has to find again. Every field is a
// rank in the lines given back, -1 when the section is not there.
type msgMarks struct {
	reply      int    // last line of the "│ …" quote: it links back to the message
	label      int    // last line of the media label: the hover image hangs there
	labelText  string // the label as drawn, ▶ and wave included: the click zone of KeyFile or KeyView
	reactFirst int    // first line of the reactions
	reactLast  int    // line after the last one of the reactions
}

// msgBody : the sections of a message (quote, forward, text or "deleted",
// media label, poll, error, reactions) wrapped to bw columns, with the marks
// the actions need and the raw quote, which is the label of its link back.
// The reaction and poll lines carry their actions, columns from the start of
// the body, and so does the media label for its ▶ and its wave when play is
// true. hot: the pointer on that ▶ or that wave.
func msgBody(m *model.Msg, o Opts, bw int, hot Hot, play bool) (lines []Line, mk msgMarks, quote string) {
	th := o.Theme
	dim := th.Style(theme.Dim)
	shown := !m.Deleted || o.Reveal // content of a deleted message: on reveal only
	var sections [][]Span
	labelSec := -1 // section of the media label (hover mode)
	replySec := -1
	if m.Reply != nil {
		q := Clean(m.Reply.Text)
		if m.Reply.From != "" {
			q = Clean(m.Reply.From) + ": " + q
		}
		if q == "" {
			q = "…"
		}
		quote = "│ " + truncate(q, bw-2)
		replySec = len(sections)
		sections = append(sections, []Span{{quote, dim}})
	}
	if m.FwdFrom != "" {
		sections = append(sections, []Span{{i18n.T("fwd_from", Clean(m.FwdFrom)), dim}})
	}
	switch {
	case !shown:
		sections = append(sections, []Span{{i18n.T("msg_deleted"), dim}})
	case m.Text != "":
		body := Runs(m.Text, m.Entities, theme.Style{}, th)
		if m.Pending {
			body = append([]Span{{"… ", dim}}, body...)
		}
		if m.Edited {
			body = append(body, Span{i18n.T("msg_edited"), dim})
		}
		if m.Deleted {
			body = append(body, Span{" " + i18n.T("msg_deleted"), dim})
		}
		sections = append(sections, body)
	case m.Deleted: // revealed, no text: the marker stands alone above the media
		sections = append(sections, []Span{{i18n.T("msg_deleted"), dim}})
	}
	labelText := ""
	var zones []Action // the ▶ and the wave of the media label, from its start
	if md := m.Media; md != nil && shown {
		st := linkStyle(md, dim)
		label, zs := mediaLabel(md, th, st, bw, hot)
		labelText = LineText(Line{Spans: label})
		if play {
			zones = zs
		}
		tail := "" // the download, the decoding or the error, after the label
		switch md.State {
		case model.MediaLoading:
			if pct, ok := LoadPercent(md); ok {
				tail = i18n.T("media_loading_pct", pct)
			} else {
				tail = i18n.T("media_loading")
			}
		case model.MediaReady:
			if md.Kind == model.MediaVideo && md.Want > len(md.Frames) {
				tail = i18n.T("media_decoding_pct", 100*len(md.Frames)/md.Want)
			}
		case model.MediaFailed:
			tail = i18n.T("media_error", Clean(md.Err))
		}
		labelSec = len(sections)
		if md.Kind == model.MediaWebPage && o.LinkPreviews && bw >= 10 { // too narrow: label only
			sections = append(sections, linkSections(labelText+tail, Clean(md.Name), bw, dim, st)...)
		} else {
			if tail != "" {
				label = append(label, Span{tail, st})
			}
			sections = append(sections, label)
		}
		if md.Kind == model.MediaMap {
			credit := theme.Style{FG: th.FG, Underline: true, URL: media.MapCopyrightURL}
			sections = append(sections, []Span{{media.MapAttribution, credit}})
		}
	}
	pollSec := -1 // its lines come from PollLines, not from Wrap
	if m.Poll != nil && shown {
		pollSec = len(sections)
		sections = append(sections, nil)
	}
	if m.Err != "" {
		sections = append(sections, []Span{{i18n.T("msg_failed", Clean(m.Err)), th.Style(theme.Error)}})
	}
	// ra : clickable reactions, placed once the section is wrapped; the label
	// of ra[k] starts at the rune at[k] of the section.
	reactSec := -1
	var ra []Act
	var at []int
	if len(m.Reactions) > 0 && shown {
		ra = reactActs(m.Reactions)
		accent := th.Style(theme.Accent)
		var spans []Span
		n := 0
		for i, a := range ra {
			if i > 0 {
				spans = append(spans, Span{"  ", dim})
				n += 2
			}
			st := dim
			if m.Reactions[i].Mine {
				st = accent
			}
			spans = append(spans, Span{a.Label, st})
			at = append(at, n)
			n += utf8.RuneCountInString(a.Label)
		}
		reactSec = len(sections)
		sections = append(sections, spans)
	}
	if len(sections) == 0 {
		sections = [][]Span{{}}
	}

	mk = msgMarks{reply: -1, label: -1, reactFirst: -1, reactLast: -1}
	for i, sec := range sections {
		var ls []Line
		if i == pollSec {
			ls = msgPoll(m, o, bw)
		} else {
			ls = Wrap(sec, bw)
		}
		if i == reactSec {
			mk.reactFirst = len(lines)
			placeActs(ls, sec, ra, at)
		}
		if i == labelSec && len(zones) > 0 {
			// The zones hold when the first line starts with the label up to
			// the end of the last one: Wrap may have cut it before.
			if lead := Truncate(labelText, zones[len(zones)-1].Col1, ""); strings.HasPrefix(LineText(ls[0]), lead) {
				ls[0].Actions = append(ls[0].Actions, zones...)
			}
		}
		lines = append(lines, ls...)
		if i == reactSec {
			mk.reactLast = len(lines)
		}
		if i == labelSec {
			mk.label = len(lines) - 1
			mk.labelText = labelText
		}
		if i == replySec {
			mk.reply = len(lines) - 1
		}
	}
	return lines, mk, quote
}

// msgImage : the media block of a message — the lines to add under the body, or
// the media to paint on top on hover (images_hover, no line kept free). Both are
// empty when nothing is to be shown (no media, images off, hidden video, cut
// link preview).
func msgImage(m *model.Msg, o Opts, indent int) (lines []Line, hover *model.Media) {
	if md := m.Media; md != nil && (!m.Deleted || o.Reveal) && md.State == model.MediaReady && len(md.Frames) > 0 && o.Images != "off" &&
		(md.Kind != model.MediaWebPage || o.LinkPreviews) && // cut previews: the thumbnail goes with the block
		(md.Kind != model.MediaVideo || o.Video != "hidden") { // video = hidden: the label alone, "v" and "o" still work
		if o.ImagesHover {
			hover = md // painted on top on hover: nothing is kept free here
		} else {
			lines = imageLines(md, indent, o)
		}
	}
	return lines, hover
}

// paintMark : background of a selected or hovered message, and the
// ▌ column of the selected one alone. The image blocks and the avatars move with
// it. Half block spans keep their own background: it carries the bottom pixel.
func paintMark(lines []Line, th theme.Theme, sel bool) {
	mark := Span{selMark, theme.Style{FG: th.Color(theme.Accent), BG: th.Color(theme.CodeBG)}}
	for i := range lines {
		for k := range lines[i].Spans {
			// Kind 0 = no explicit background; never the one of the half
			// blocks, which carries the bottom pixel.
			if lines[i].Spans[k].Style.BG.Kind == 0 {
				lines[i].Spans[k].Style.BG = mark.Style.BG
			}
		}
		if !sel {
			continue // hover: the background is enough, the marker stays for the selection
		}
		lines[i].Spans = append([]Span{mark}, lines[i].Spans...)
		lines[i].TextCol++
		if lines[i].Img != nil {
			lines[i].Img.Col++ // the image block moves with the rest
		}
		if lines[i].Avatar != 0 {
			lines[i].AvatarCol++
		}
	}
}

const (
	maxLinkDesc = 4 // description lines of a link preview
	// MaxLinkRows : lines of the image block of a link preview. Exported: the UI
	// decodes the thumbnail in that box.
	MaxLinkRows = 20
)

// linkStyle : style of the label of a link preview — it carries the URL, and
// so the click (and the OSC 8 link). SafeURL filters: the URL goes out as it
// is in the terminal sequence as well as under xdg-open. The label (site name
// and title, given by the page) never shows the URL: masked.
func linkStyle(md *model.Media, st theme.Style) theme.Style {
	if md.Kind == model.MediaWebPage && SafeURL(md.URL) {
		st.URL, st.Masked = md.URL, true
	}
	return st
}

// linkSections : "│" block of a link preview — label (clickable: it carries
// the URL) then description, maxLinkDesc lines at most. The lines are wrapped
// here and joined with '\n' so that each keeps its bar: the Wrap of the
// sections then only cuts where it is told to.
func linkSections(label, desc string, w int, st, head theme.Style) [][]Span {
	dw := max(w-2, 1)
	quote := func(ls []Line) string {
		out := make([]string, len(ls))
		for i, l := range ls {
			out[i] = "│ " + LineText(l)
		}
		return strings.Join(out, "\n")
	}
	secs := [][]Span{{{quote(Wrap([]Span{{label, head}}, dw)), head}}}
	if desc == "" {
		return secs
	}
	ls := Wrap([]Span{{desc, st}}, dw)
	if len(ls) > maxLinkDesc {
		ls = ls[:maxLinkDesc]
		last := &ls[maxLinkDesc-1]
		last.Spans = []Span{{truncate(LineText(*last)+"…", dw), st}}
	}
	return append(secs, []Span{{quote(ls), st}})
}

// Own tells whether m is my message (it can be edited and deleted).
func Own(m *model.Msg, myID int64) bool {
	return m.Out || (myID != 0 && m.FromID == myID)
}

// Actionable tells whether m takes the actions of the palette. A message
// still in flight (no id) or deleted cannot be edited, deleted nor quoted.
func Actionable(m *model.Msg) bool { return m.ID != 0 && !m.Deleted }

// Openable tells whether "o" has a target — a file to download, or the page
// of a link preview.
func Openable(md *model.Media) bool { return md != nil && (md.Loc != nil || SafeURL(md.URL)) }

// LoadPercent : the share of the download of md received so far
// (EvDownloadProgress); false when the network gave no size.
func LoadPercent(md *model.Media) (int, bool) {
	if md.DLTotal <= 0 {
		return 0, false
	}
	return int(min(md.DLDone, md.DLTotal) * 100 / md.DLTotal), true
}

// Playable : "l" and the ▶ of the label have something to play — a
// downloaded video, or a voice or an audio file with a file to get (the play
// downloads it first).
func Playable(m *model.Msg) bool {
	md := m.Media
	return md != nil && (md.Kind == model.MediaVideo && md.Path != "" || Sound(md) && Openable(md))
}

// Playing : inline play started — frames decoded or decoding running.
func Playing(md *model.Media) bool {
	return md != nil && md.Kind == model.MediaVideo && (len(md.Frames) > 1 || md.Want > 1)
}

// Stoppable : the play can be stopped ("s"). A sound: it holds the player,
// playing or paused. A video: running, or paused somewhere other than the
// first frame. After "s" the video is at rest: "l" plays it again from the
// start and "s" has nothing left to do.
func Stoppable(md *model.Media) bool {
	if Sound(md) {
		return md.AudioOn
	}
	return Playing(md) && !(md.Paused && md.Frame == 0)
}

// Act : action of a message before the columns are made; Label is the text
// shown ("e edit"), Key the key that runs it.
type Act struct {
	Key   rune
	Label string
	Emoji string
	ID    int // KeyJump : message aimed at
}

// SelActs : actions of a message — the entries of its context menu (right
// click), each one the key of the selection. jump: search window, the result
// points back to its chat rather than to the message it quotes. caps: what the
// network of the message can do — an entry it has not is left out.
func SelActs(m *model.Msg, own, jump bool, caps model.Caps) []Act {
	var out []Act
	switch {
	case jump && m.ID != 0:
		out = append(out, Act{KeyJump, i18n.T("act_jump"), "", m.ID})
	case m.Reply != nil && m.Reply.ID != 0:
		out = append(out, Act{KeyJump, i18n.T("act_quoted"), "", m.Reply.ID})
	}
	if Actionable(m) {
		if len(m.Buttons) > 0 && caps.Buttons { // the list of the buttons of a bot
			out = append(out, Act{'b', i18n.T("act_buttons"), "", 0})
		}
		if Votable(m.Poll) && caps.Polls { // the options of a poll, or my vote to take back
			out = append(out, Act{'x', i18n.T("act_vote"), "", 0})
		}
		if own {
			if caps.Edit {
				out = append(out, Act{'e', i18n.T("act_edit"), "", 0})
			}
			if caps.Delete {
				out = append(out, Act{'d', i18n.T("act_delete"), "", 0})
			}
		}
		out = append(out, Act{'p', i18n.T("act_reply"), "", 0})
		if caps.Forward {
			out = append(out, Act{'f', i18n.T("act_forward"), "", 0})
		}
		if caps.Reactions {
			out = append(out, Act{'r', i18n.T("act_react"), "", 0})
		}
		if caps.Pin {
			if m.Pinned {
				out = append(out, Act{'n', i18n.T("act_unpin"), "", 0})
			} else {
				out = append(out, Act{'n', i18n.T("act_pin"), "", 0})
			}
		}
		// "i info" stays whatever the network: every backend answers what it can.
		out = append(out, Act{'c', i18n.T("act_copy"), "", 0}, Act{'i', i18n.T("act_info"), "", 0})
		if md := m.Media; Openable(md) {
			out = append(out, Act{'o', i18n.T("act_open"), "", 0})
			if md.Previewable() {
				out = append(out, Act{'v', i18n.T("act_view"), "", 0})
			}
			switch {
			case !Playable(m):
			case !Stoppable(md): // at rest
				out = append(out, Act{'l', i18n.T("act_play"), "", 0})
			case md.Paused:
				out = append(out, Act{'l', i18n.T("act_resume"), "", 0}, Act{'s', i18n.T("act_stop"), "", 0})
			default:
				out = append(out, Act{'l', i18n.T("act_pause"), "", 0}, Act{'s', i18n.T("act_stop"), "", 0})
			}
		}
	}
	return out
}

// reactActs : one action per reaction; raw emoji (the one sent back to the
// server), clean label (the one drawn).
func reactActs(rs []model.Reaction) []Act {
	out := make([]Act, 0, len(rs))
	for _, r := range rs {
		out = append(out, Act{KeyReact, fmt.Sprintf("%s %d", Clean(r.Emoji), r.Count), r.Emoji, 0})
	}
	return out
}

// actionsIn gives the columns of the labels of acts in the drawn line. A
// label cut by the line break simply is not clickable.
func actionsIn(l Line, acts []Act) []Action {
	text := ""
	for _, sp := range l.Spans {
		text += sp.Text
	}
	var out []Action
	from := 0
	for _, a := range acts {
		i := strings.Index(text[from:], a.Label)
		if i < 0 {
			continue
		}
		i += from
		from = i + len(a.Label)
		col := Width(text[:i])
		out = append(out, Action{Col0: col, Col1: col + Width(a.Label), Key: a.Key, Emoji: a.Emoji, ID: a.ID})
	}
	return out
}

// placeActs gives each act the columns of its label in the line of ls that
// holds it whole, from the start of the line. It does not search the text:
// ls is the Wrap of sec, and the label of acts[k] (never empty) starts at the
// rune at[k] of sec. Wrap keeps the runes in order and drops only spaces and
// breaks, so each rune of a line is the next rune of sec that is equal to it.
// A label cut by the line break is not clickable.
func placeActs(ls []Line, sec []Span, acts []Act, at []int) {
	var text []rune
	for _, sp := range sec {
		text = append(text, []rune(sp.Text)...)
	}
	p, k := 0, 0 // next rune of text, next act
	for i := range ls {
		lr := []rune(LineText(ls[i]))
		pos := make([]int, len(lr)) // rune of text that each rune of the line shows
		for j, r := range lr {
			for p < len(text) && text[p] != r {
				p++ // a space or a break that Wrap dropped
			}
			pos[j], p = p, p+1
		}
		for j := 0; k < len(acts) && at[k] < p; k++ { // the labels that start up to the end of this line
			a, n := acts[k], utf8.RuneCountInString(acts[k].Label)
			for j < len(lr) && pos[j] < at[k] {
				j++
			}
			if j+n <= len(lr) && pos[j] == at[k] && pos[j+n-1] == at[k]+n-1 { // all its runes, side by side
				col := Width(string(lr[:j]))
				ls[i].Actions = append(ls[i].Actions, Action{Col0: col, Col1: col + Width(a.Label), Key: a.Key, Emoji: a.Emoji, ID: a.ID})
			}
		}
	}
}

// LineText : text of a line, styles flattened.
func LineText(l Line) string {
	var b strings.Builder
	for _, sp := range l.Spans {
		b.WriteString(sp.Text)
	}
	return b.String()
}

// lineWidth : drawn width of a line, in cells.
func lineWidth(l Line) int { return Width(LineText(l)) }

// imgBox : size in cells of the image block of a message indented by indent.
func imgBox(md *model.Media, indent int, o Opts) (cols, rows int) {
	return Box(md.FrameW, md.FrameH, min(o.MaxImgCols, o.Width-indent), o.MaxImgRows, o.CellW, o.CellH)
}

// HalfblockFrame : current frame of the media in half blocks, nil when the
// decoding fails. Used inline as well as on top (hover).
func HalfblockFrame(md *model.Media, cols, rows int) []Line {
	if len(md.Frames) == 0 {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(md.Frames[md.Frame%len(md.Frames)]))
	if err != nil {
		return nil
	}
	return Halfblocks(img, cols, rows)
}

func imageLines(md *model.Media, indent int, o Opts) []Line {
	cols, rows := imgBox(md, indent, o)
	if cols < 1 || rows < 1 {
		return nil
	}
	if o.Images == "halfblock" {
		return HalfblockFrame(md, cols, rows)
	}
	// Img on each line of the block: the view can go back to its first line, and
	// no line of the block gets the indent of the prefix.
	lines := make([]Line, rows)
	for k := range lines {
		lines[k].Img = &Img{Media: md, Col: indent, Cols: cols, Rows: rows, Row: k}
	}
	return lines
}

// Box : size in cells of a w x h px image in maxCols x maxRows, aspect kept,
// never made bigger.
func Box(w, h, maxCols, maxRows, cellW, cellH int) (cols, rows int) {
	if w <= 0 || h <= 0 || cellW <= 0 || cellH <= 0 || maxCols <= 0 || maxRows <= 0 {
		return 0, 0
	}
	s := 1.0
	if f := float64(maxCols*cellW) / float64(w); f < s {
		s = f
	}
	if f := float64(maxRows*cellH) / float64(h); f < s {
		s = f
	}
	cols = int(math.Ceil(float64(w) * s / float64(cellW)))
	rows = int(math.Ceil(float64(h) * s / float64(cellH)))
	return min(max(cols, 1), maxCols), min(max(rows, 1), maxRows)
}

func Plain(text string, st theme.Style, width int) []Line {
	return Wrap([]Span{{Clean(text), st}}, width)
}

// Separator : ──── text ────
func Separator(text string, o Opts) Line {
	return sepLine(text, o.Theme.Style(theme.Sep), o.Width)
}

// Redline : last-read line (/set redline), red (theme.Error = palette[1])
// rather than grey, full width like the other separators.
func Redline(o Opts) Line {
	return sepLine(i18n.T("redline_label"), o.Theme.Style(theme.Error), o.Width)
}

func sepLine(text string, st theme.Style, width int) Line {
	w := width - Width(text) - 2
	if w < 2 {
		return Line{Spans: []Span{{text, st}}}
	}
	left := w / 2
	return Line{Spans: []Span{{strings.Repeat("─", left) + " " + text + " " + strings.Repeat("─", w-left), st}}}
}

func truncate(s string, w int) string {
	if w < 1 {
		w = 1
	}
	return Truncate(s, w, "…")
}

// LongDate gives the long form of a date, in the language in use.
func LongDate(t time.Time) string {
	months := strings.Split(i18n.T("months"), ",")
	return i18n.T("long_date", t.Day(), months[t.Month()-1], t.Year())
}

// HumanSize gives a readable size ("240 KB"), used by the backends and the UI.
func HumanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return strings.Replace(i18n.T("size_mb", float64(n)/(1<<20)), ".", i18n.T("decimal_sep"), 1)
	case n >= 1<<10:
		return i18n.T("size_kb", n>>10)
	}
	return i18n.T("size_b", n)
}
