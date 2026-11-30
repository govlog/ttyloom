package ui

import (
	"cmp"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
	"github.com/govlog/ttyloom/internal/theme"
)

// defaultMaxItems : items kept per window in memory when nothing else is
// asked. setMaxItems lines the limit up with cache_messages when the config
// keeps more (otherwise the window would cut again what the cache kept).
const defaultMaxItems = 2000

// Item : a message, a system line, or lines already drawn (/chats…).
type Item struct {
	Msg *model.Msg
	Sys string
	// Echo : local transcript of a send made from here to another chat (/q,
	// /msg), drawn as [msg(target)] text. Not part of this chat's history:
	// no id, no read marker, no cache, no message action.
	Echo *model.Msg
	// Timed : a conversation-mode notice, timestamped in a chat window too.
	Timed bool
	// At : arrival of a system line, shown before it in the status windows
	// (window 0, aggregate, log) when timestamps are on. Zero on the lines
	// that are not events (cache mark, history gap): no time on those.
	At time.Time
	// Info : information line of a message (key "i"), dropped when the
	// message is deselected. ponytail: a mark on the item, no list to keep.
	Info bool
	// Choices : list of the Tab completion, dropped by Esc. Same mark as Info.
	Choices bool
	// Reveal : deleted message whose content is shown (click on it).
	Reveal bool
	// part : one more media of the message right above it (Msg.More); Msg is
	// a copy of that message whose Media is this one. Never in the cache.
	part bool
	// gap : hole marker of the history — the two ids the hole lies between
	// (see markGap). Zero on every other item.
	gap [2]int
	// fill : the UI loads the hole of this marker page by page (see
	// UI.history). The hole of a jump (MergeAround) has no fill.
	fill  bool
	Text  []render.Line
	w     int
	lines []render.Line
	// hideGen, hideText, hid : the last verdict of /hide on Msg (Item.hidden).
	hideGen  uint64
	hideText string
	hid      bool
}

type Window struct {
	Chat *model.Chat
	// Target overrides outgoing messages while keeping this window's feed.
	// /query and /join set it; either command without a name clears it.
	Target *model.Chat
	// hidden : last item cleared by Ctrl+L. At the bottom of the window
	// (Scroll 0) the lines up to it are not drawn; PgUp shows them again.
	// Dropped with the item (trim, /clear, reload).
	hidden *Item
	Items  []*Item
	Sel    *Item // selected message (never a sys item)
	Scroll int   // physical lines from the bottom
	Act    int   // messages received while the window was not the current one
	// Quiet : window 0 only — status lines nobody waits for came while it was
	// not shown (connection, sync, MOTD). Shown in [Act: …] in the plain
	// colour, with no count, so the status bar stays calm.
	Quiet bool
	// Hot : among the unread ones, a private message or a mention of me
	// (the same test as the bell) — shown apart until the window is visited.
	Hot bool
	// MarkID : last message read, frozen at each (re)entry into the window
	// (attach, goTo, focus back) — position of the redline (/set redline).
	MarkID int
	// scrolledToMark : Scroll already set on the redline (once per opening).
	// MarkID stays: the line goes on showing through the EvHistory that follow,
	// without moving while the window stays shown.
	scrolledToMark bool
	ReadSent       int // last id reported read to the server
	Full           bool
	Loading        bool
	Loaded         bool   // recent history loaded at least once
	Draft          string // input in progress, kept for the time of leaving the window
	Log            bool   // /log: added messages logged to disk
	// olderAt : the scroll reached the top at this time; the older page goes
	// out once it has rested there olderDelay (scroll, tickAt).
	olderAt time.Time
	// histErr : last history error shown. Under a FLOOD_WAIT each page asked
	// is refused: one line is enough.
	histErr string
	// fillAsked : upper id of the hole whose page was asked last (UI.history);
	// 0 when no answer is due.
	fillAsked int
	// loadOlder, loadAround : the page of the load that holds Loading, as its
	// answer says it (startLoad, endLoad).
	loadOlder  bool
	loadAround int
	// Search : result of /search on Chat, not a history. The window is invisible
	// to ForChat (the live messages go to the window of the chat) and to the
	// cache, and its *model.Msg are shared with the window of the chat.
	Search string
	// max : items kept in memory, 0 = defaultMaxItems. Taken from Windows.max
	// at creation and lined up live by setMaxItems (/set cache_messages).
	max int
	// Filter : messages left out of the drawing (/net on the aggregate). nil =
	// everything. The items stay in memory: the filter moves with no reload.
	Filter func(*model.Msg) bool
	// lineBuf, itemBuf : the slices of the last LineItems, filled again by the
	// next one — a frame, a wheel step and a drag each draw the window.
	lineBuf []render.Line
	itemBuf []*Item
	// seps : day separators already drawn — LongDate and its i18n lookups ran
	// for each separator at each frame. Invalidate drops them (theme change).
	seps map[sepKey]render.Line
	// top, topOff : the item on the top row of the view at the last draw, and
	// that row counted from the first line of the item (below 0: a day
	// separator above it). topScroll : Scroll then. See anchor.
	top               *Item
	topOff, topScroll int
}

// sepKey : what a day separator depends on, the theme aside.
type sepKey struct {
	day   [3]int // year, month, day
	width int
	lang  string
}

// startLoad : a history load of w goes out — a page before beforeID (0: the
// recent page) or a page centred on the message around. Loading stops a
// second load of w until endLoad gets its answer, or the network stops
// (clearNetWork).
func (w *Window) startLoad(beforeID, around int) {
	w.Loading, w.loadOlder, w.loadAround = true, beforeID > 0, around
}

// endLoad frees Loading when e answers the load that took it: its page, or
// its error. A sync page (Since) and the page of a media refresh (refetch)
// come from loads that never take the gate, and leave it as it is.
// ponytail: EvHistory has no request id, so the kind of the page is the
// match: two loads of one kind in flight on one window (attach to the chat
// it already shows, a jump and a media refresh around the same message) let
// the first answer free the gate, at worst one page asked twice. An id that
// the UI gives and the three backends echo in EvHistory would make it exact.
func (w *Window) endLoad(e model.EvHistory) {
	if !e.Since && e.Older == w.loadOlder && e.AroundID == w.loadAround {
		w.Loading = false
	}
}

func (w *Window) Name() string {
	if w.Search != "" {
		return "?" + w.Search
	}
	if w.Chat == nil {
		return "(none)"
	}
	return w.Chat.Title
}

// Update replaces the message with the same ID/TmpID. false when it is missing:
// the aggregated view thus follows the edits without getting a history message.
func (w *Window) Update(m *model.Msg) bool {
	for i := len(w.Items) - 1; i >= 0; i-- {
		it := w.Items[i]
		if it.part {
			continue // the parts come after their message, with its id
		}
		if it.Msg == nil || it.Msg.Key() != m.Key() {
			continue // message ids are per chat, and the aggregate mixes chats and networks
		}
		if (m.ID != 0 && it.Msg.ID == m.ID) || (m.TmpID != 0 && it.Msg.TmpID == m.TmpID) {
			// TmpID != 0 : local send, whose media is only a placeholder — the
			// real one comes with the echo and must take its place.
			if it.Msg.Media != nil && m.Media != nil && m.Media.State == model.MediaNone && it.Msg.TmpID == 0 &&
				identOf(it.Msg.Media) == identOf(m.Media) {
				refreshMedia(it.Msg.Media, m.Media)
				m.Media = it.Msg.Media // keeps the media already loaded
			}
			keepSent(it.Msg.Media, m.Media)
			m.More = keepMore(it.Msg.More, m.More)
			it.Msg, it.lines = m, nil
			w.syncParts()
			return true
		}
	}
	return false
}

// keepSent : the real media of a send takes the file that went out, when the
// placeholder kept its path (sendPath) and the network holds the same bytes:
// a file of 50 MB just sent is not downloaded again to be played. A file
// changed or gone since the send is downloaded as any other.
func keepSent(pend, real *model.Media) {
	if pend == nil || real == nil || pend.Loc != nil || pend.Path == "" || real.Path != "" {
		return
	}
	if st, err := os.Stat(pend.Path); err == nil && st.Size() == real.Size {
		real.Path = pend.Path
	}
}

// mediaIdent : what tells two media of the same message apart without
// reading the opaque handle — a Telegram file reference rotates between two
// reads of the same photo, so Loc itself is no identity. An edit that swaps
// the photo changes at least the size.
type mediaIdent struct {
	kind      model.MediaKind
	size      int64
	w, h      int
	name, url string
}

func identOf(md *model.Media) mediaIdent {
	return mediaIdent{md.Kind, md.Size, md.W, md.H, md.Name, md.URL}
}

// reconcileMsg refreshes server fields while keeping shared pointers and local
// media state. A live change after the request started has priority.
func reconcileMsg(old, fresh *model.Msg, started ...time.Time) {
	if old == fresh || old.Pending {
		return
	}
	if len(started) > 0 && !started[0].IsZero() && old.LiveAt.After(started[0]) {
		return
	}
	next := *fresh
	next.LiveAt = old.LiveAt
	if old.Media != nil && next.Media != nil && identOf(old.Media) == identOf(next.Media) {
		refreshMedia(old.Media, next.Media)
		next.Media = old.Media
	}
	next.More = keepMore(old.More, next.More)
	*old = next
}

// keepMore : the media of fresh that old already has (same ident) stay the
// loaded ones, as Media does. It changes nothing but the media of old and
// never writes into fresh: mergeHistory runs it on copies, off the UI
// goroutine.
func keepMore(old, fresh []*model.Media) []*model.Media {
	if len(old) == 0 || len(fresh) == 0 {
		return fresh
	}
	out := slices.Clone(fresh)
	used := make([]bool, len(old)) // two attachments alike keep one media each
	for k, md := range fresh {
		for j, o := range old {
			if used[j] || identOf(o) != identOf(md) {
				continue
			}
			if o != md { // one Msg goes to every view (updateShared): the next ones already hold o
				refreshMedia(o, md)
			}
			out[k], used[j] = o, true
			break
		}
	}
	return out
}

func refreshMedia(old, fresh *model.Media) {
	old.Loc = fresh.Loc
	if old.Full != nil && fresh.Full != nil {
		old.Full.Loc = fresh.Full.Loc // the variant keeps its path and state too
	} else {
		old.Full = fresh.Full
	}
	// A failed download can work with a fresh location; a file the decoder
	// refused would come back the same: it stays refused.
	if old.State == model.MediaFailed && !old.Refused && fresh.Loc != nil {
		old.State, old.Err = model.MediaNone, ""
	}
	// A sound keeps the wave and the length it has (a decode gave them, the
	// network none); one with none takes the ones fresh brings. Not the
	// length while it holds the player: a length gives its label another
	// width. It takes one at rest: the one of its decode (UI.audioRest), or
	// the one fresh brings the next time.
	if old.Wave == nil {
		old.Wave = fresh.Wave
	}
	if old.Duration == 0 && !old.AudioOn {
		old.Duration = fresh.Duration
	}
}

// Upsert adds the message or replaces the one with the same ID/TmpID. true when added.
func (w *Window) Upsert(m *model.Msg) bool {
	if w.Update(m) {
		return false
	}
	w.Items = append(w.Items, &Item{Msg: m})
	w.trim()
	w.syncParts()
	return true
}

// Touch invalidates the drawing of the message m (compared by pointer): the
// views share the *model.Msg, but each has its own line cache.
func (w *Window) Touch(m *model.Msg) {
	for i := len(w.Items) - 1; i >= 0; i-- {
		if w.Items[i].Msg == m {
			w.Items[i].lines = nil
			return
		}
	}
}

// Sent applies the send receipt to the pending item. false when it is gone.
// The backend handles the update of our own send during the RPC itself:
// in a channel or supergroup the server copy thus comes before the receipt.
// When it is already there, we drop the pending item instead of doubling the message.
func (w *Window) Sent(tmpID int64, id int, errText string) bool {
	k := -1
	for i, it := range w.Items {
		if it.Msg != nil && it.Msg.TmpID == tmpID {
			k = i
			break
		}
	}
	if k < 0 {
		return false
	}
	pend := w.Items[k]
	if id != 0 {
		for _, it := range w.Items {
			// The duplicate is looked for in the chat of the send only: in the
			// aggregate, the same id elsewhere is another message.
			if it.Msg != nil && it.Msg.ID == id && it.Msg.Key() == pend.Msg.Key() && it.Msg.TmpID != tmpID {
				if w.Sel == pend {
					w.Sel = nil
				}
				keepSent(pend.Msg.Media, it.Msg.Media)
				w.Items = slices.Delete(w.Items, k, k+1)
				return true
			}
		}
	}
	pend.Msg.ID, pend.Msg.Pending, pend.Msg.Err, pend.lines = id, false, errText, nil
	return true
}

// Merge inserts messages with no duplicate ID: the older ones at the head,
// the ones newer than the last message of the window at the tail. The second
// case is the cached history filled by the network — without it, the new
// messages would end up above the old ones.
func (w *Window) Merge(ms []*model.Msg, started ...time.Time) {
	have := map[int]*Item{}
	for _, it := range w.Items {
		if it.Msg != nil && !it.part {
			have[it.Msg.ID] = it
		}
	}
	first, last := w.OldestID(), w.LastID()
	var older, newer []*Item
	var hole []*model.Msg
	for _, m := range ms {
		switch {
		case have[m.ID] != nil:
			reconcileMsg(have[m.ID].Msg, m, started...)
			have[m.ID].Invalidate()
		case m.ID > last: // ms comes from the oldest to the newest: the order holds
			newer = append(newer, &Item{Msg: m})
		case m.ID < first:
			older = append(older, &Item{Msg: m})
		default:
			hole = append(hole, m)
		}
	}
	w.Items = append(append(older, w.Items...), newer...)
	// Inside the range of the window: messages missed while the gateway was
	// down, brought back by the recent page. Each goes before the first
	// message above it — at the top of the window nobody would see them.
	for _, m := range hole {
		i := slices.IndexFunc(w.Items, func(it *Item) bool { return it.Msg != nil && it.Msg.ID > m.ID })
		w.Items = slices.Insert(w.Items, i, &Item{Msg: m})
	}
	w.dropFilledGaps()
	w.trim()
	w.syncParts()
}

// idRange gives the smallest and the largest message id of the window; 0, 0
// when it holds no message.
func (w *Window) idRange() (lo, hi int) {
	for _, it := range w.Items {
		if it.Msg == nil || it.Msg.ID <= 0 {
			continue
		}
		if lo == 0 || it.Msg.ID < lo {
			lo = it.Msg.ID
		}
		if it.Msg.ID > hi {
			hi = it.Msg.ID
		}
	}
	return lo, hi
}

// markGap puts the hole marker between the messages loID and hiID, which the
// window now holds one after the other with everything between them missing.
// Nothing is inserted twice for the same hole. fill: see Item.fill.
func (w *Window) markGap(loID, hiID int, fill bool) {
	for i, it := range w.Items {
		if it.gap == [2]int{loID, hiID} {
			return
		}
		if it.Msg != nil && it.Msg.ID == hiID {
			w.Items = slices.Insert(w.Items, i, &Item{Sys: i18n.T("history_gap"), gap: [2]int{loID, hiID}, fill: fill})
			return
		}
	}
}

// fillGaps gives the holes the UI fills (Item.fill), from the oldest to the
// newest.
func (w *Window) fillGaps() [][2]int {
	var out [][2]int
	for _, it := range w.Items {
		if it.fill {
			out = append(out, it.gap)
		}
	}
	return out
}

// dropFilledGaps drops the markers whose hole a later page has filled: a
// message now stands between the two boundary ids.
// ponytail: a page that fills only part of a hole drops the marker all the
// same — no code path loads a bounded range today. Split the marker in two if
// one ever does. UI.history marks again the rest of a hole it fills.
func (w *Window) dropFilledGaps() {
	for i := 0; i < len(w.Items); i++ {
		g := w.Items[i].gap
		if g == [2]int{} || !w.hasBetween(g[0], g[1]) {
			continue
		}
		w.Items = slices.Delete(w.Items, i, i+1)
		i--
	}
}

// heldBelow gives the newest message id the window holds under id; 0 when it
// holds id itself or nothing under it.
func (w *Window) heldBelow(id int) int {
	below := 0
	for _, it := range w.Items {
		switch {
		case it.Msg == nil || it.Msg.ID <= 0:
		case it.Msg.ID == id:
			return 0
		case it.Msg.ID < id:
			below = max(below, it.Msg.ID)
		}
	}
	return below
}

func (w *Window) hasBetween(loID, hiID int) bool {
	for _, it := range w.Items {
		if it.Msg != nil && it.Msg.ID > loID && it.Msg.ID < hiID {
			return true
		}
	}
	return false
}

// MergeAround inserts a page centred on a message: each new id takes its rank
// among the ones already there, instead of going as a block to the head (such a
// page falls in the middle of the window, not at its edges). ms is sorted from
// the oldest to the newest; the items with no message (system lines) stay put.
func (w *Window) MergeAround(ms []*model.Msg, started ...time.Time) {
	defer w.syncParts() // the messages reconciled in place too
	have := map[int]*Item{}
	for _, it := range w.Items {
		if it.Msg != nil && !it.part {
			have[it.Msg.ID] = it
		}
	}
	var add []*Item
	for _, m := range ms {
		if it := have[m.ID]; it != nil {
			reconcileMsg(it.Msg, m, started...)
			it.Invalidate()
		} else {
			it = &Item{Msg: m}
			have[m.ID] = it
			add = append(add, it)
		}
	}
	if len(add) == 0 {
		return
	}
	// Hole: the page and what the window holds do not overlap and do not touch
	// — a jump to a far away message. Nothing fills it (a scroll up loads above
	// the oldest message shown, thus above the hole), so the seam is marked.
	//
	// The range is that of the page ms, not that of add: add drops the messages
	// already there, so a page that overlaps the window would come out of it
	// disjoint and get a marker that nothing could ever drop.
	// ponytail: ids are read as a dense line — a message deleted right under lo
	// still leaves a marker for a page that stopped one id short. The exact
	// answer is a bounded server query; the marker only misleads by being there.
	lo, hi := w.idRange()
	plo, phi := ms[0].ID, ms[len(ms)-1].ID
	gapLo, gapHi := 0, 0
	switch {
	case lo == 0 || plo <= 0:
	case plo > hi:
		gapLo, gapHi = hi, plo
	case phi < lo:
		gapLo, gapHi = phi, lo
	}
	out := make([]*Item, 0, len(w.Items)+len(add))
	k := 0
	for _, it := range w.Items {
		for k < len(add) && it.Msg != nil && it.Msg.ID > 0 && add[k].Msg.ID < it.Msg.ID {
			out = append(out, add[k])
			k++
		}
		out = append(out, it)
	}
	w.Items = append(out, add[k:]...)
	if gapLo != 0 {
		w.markGap(gapLo, gapHi, false)
	}
	w.dropFilledGaps()
	// ponytail: no trim here — it cuts from the head and would drop exactly the
	// page just inserted (window at its cap, jump to an old message). The next
	// Merge/Upsert will bring the window back to its limit.
}

// Msgs gives a copy of the messages of the window for the cache. The sends
// never confirmed (zero ID) are left aside, and so are the parts: More of
// their message holds their media. The copy shares nothing with the item any
// more: Media and the media of More are copied without their frames, because
// the goroutine that writes the cache reads them while the UI goes on
// changing them (animation, download). Msg.HoleBelow comes from the fill
// markers (Item.fill), not from the message: the message right above a
// marker carries it, so the cache keeps the hole until it is filled.
func (w *Window) Msgs() []model.Msg {
	out := make([]model.Msg, 0, len(w.Items))
	hole := false
	for _, it := range w.Items {
		if it.fill {
			hole = true
			continue
		}
		if it.part || it.Msg == nil || it.Msg.ID == 0 {
			continue
		}
		m := *it.Msg
		m.HoleBelow, hole = hole, false
		if m.Media != nil {
			m.Media = cacheCopy(m.Media)
		}
		if m.More != nil {
			more := make([]*model.Media, len(m.More))
			for k, md := range m.More {
				more[k] = cacheCopy(md)
			}
			m.More = more
		}
		out = append(out, m)
	}
	return out
}

// cacheCopy : md without its frames, for Msgs.
func cacheCopy(md *model.Media) *model.Media {
	c := *md
	c.Frames = nil
	if c.Full != nil { // the larger variant too: a download fills it meanwhile
		f := *c.Full
		f.Frames = nil
		c.Full = &f
	}
	return &c
}

func (w *Window) AddSys(s string)           { w.Items = append(w.Items, &Item{Sys: s, At: time.Now()}); w.trim() }
func (w *Window) AddLines(ls []render.Line) { w.Items = append(w.Items, &Item{Text: ls}); w.trim() }

func (w *Window) AddEvent(s string) {
	w.Items = append(w.Items, &Item{Sys: s, At: time.Now(), Timed: true})
	w.trim()
}

func (w *Window) AddEcho(m *model.Msg) {
	echo := *m // this transcript keeps the text as sent, independently of history
	w.Items = append(w.Items, &Item{Echo: &echo})
	w.trim()
}

func (w *Window) echoSent(tmpID int64, id int, errText string) {
	for _, it := range w.Items {
		if m := it.Echo; m != nil && m.TmpID == tmpID {
			m.ID, m.Pending, m.Err, it.lines = id, false, errText, nil
		}
	}
}

// Invalidate of an item: its drawing will be made again at the next draw.
func (it *Item) Invalidate() {
	if it != nil {
		it.lines = nil
	}
}

func (w *Window) Invalidate() {
	w.seps = nil
	for _, it := range w.Items {
		it.lines = nil
	}
}

func (w *Window) InvalidateMedia(md *model.Media) {
	for _, it := range w.Items {
		if it.Msg != nil && it.Msg.Media == md {
			it.lines = nil
		}
	}
}

// ponytail: trim does not free the kitty images of the dropped items; the terminal clears them.
// ponytail: the parts count against the cap, so a window of albums holds
// fewer messages; count the messages alone if that ever shows.
func (w *Window) trim() {
	if n := len(w.Items) - cmp.Or(w.max, defaultMaxItems); n > 0 {
		for n < len(w.Items) && w.Items[n].part {
			n++ // a part goes with its message
		}
		w.Items = w.Items[n:]
		if w.Sel != nil && !slices.Contains(w.Items, w.Sel) {
			w.Sel = nil
		}
	}
}

// selectable : a shown message, neither a sys item nor a service message.
func selectable(it *Item) bool { return it.Msg != nil && it.Msg.Service == "" }

// shown : the item is drawn — Filter (/net on the aggregate) keeps it, no
// /hide pattern matches it, and a part of a deleted message shows only with
// its content (Reveal). The walks over w.Items (selection, last message of
// mine) go through it: a message the user cannot see is no target for an
// edit or a reaction.
func (w *Window) shown(it *Item) bool {
	if it != nil && it.part && it.Msg.Deleted && !it.Reveal {
		return false
	}
	if it != nil && it.hidden() {
		return false
	}
	return it == nil || w.Filter == nil || it.Msg == nil || w.Filter(it.Msg)
}

// syncParts keeps, right after each message, one part per media of its More,
// in order. A part already there stays: the selection, the hover, the edit,
// the reply and the preview hold its pointers. Any other part goes (message
// trimmed, media no longer in More).
func (w *Window) syncParts() {
	if !slices.ContainsFunc(w.Items, func(it *Item) bool { return it.part || it.Msg != nil && len(it.Msg.More) > 0 }) {
		return // no message with several media: Telegram and IRC windows pay nothing
	}
	out := make([]*Item, 0, len(w.Items))
	for i := 0; i < len(w.Items); i++ {
		it := w.Items[i]
		if it.part {
			continue // its message is not right above it any more
		}
		out = append(out, it)
		if it.Msg == nil || it.Msg.Service != "" { // a service line shows no media
			continue
		}
		j := i + 1
		for j < len(w.Items) && w.Items[j].part {
			j++
		}
		had := w.Items[i+1 : j] // the parts right after it
		for _, md := range it.Msg.More {
			if k := slices.IndexFunc(had, func(p *Item) bool { return p.Msg.Media == md }); k >= 0 {
				out = append(out, had[k])
				continue
			}
			p := *it.Msg
			p.Media = md
			out = append(out, &Item{Msg: &p, part: true})
		}
		i = j - 1
	}
	w.Items = out
	if w.Sel != nil && w.Sel.part && !slices.Contains(w.Items, w.Sel) {
		w.Sel = nil
	}
}

// msgItem : the message of it — it itself, or the item above its parts.
func (w *Window) msgItem(it *Item) *Item {
	for i := slices.Index(w.Items, it); i > 0 && w.Items[i].part; i-- {
		it = w.Items[i-1]
	}
	return it
}

// SelectNext moves Sel one message up (dir < 0) or down (dir > 0). From
// nothing, only up selects: the last message shown, failing that the last
// message at all. Past the last message, down deselects. true when the
// selection changed.
func (w *Window) SelectNext(dir int, visible func(*Item) bool) bool {
	i := slices.Index(w.Items, w.Sel) // -1: nothing, or item gone
	if i < 0 {
		old := w.Sel
		w.Sel = nil
		if dir > 0 {
			return old != nil
		}
		for _, pick := range []func(*Item) bool{visible, nil} {
			for k := len(w.Items) - 1; k >= 0; k-- {
				if it := w.Items[k]; selectable(it) && w.shown(it) && (pick == nil || pick(it)) {
					w.Sel = it
					return true
				}
			}
		}
		return old != nil
	}
	for k := i + dir; k >= 0 && k < len(w.Items); k += dir {
		if selectable(w.Items[k]) && w.shown(w.Items[k]) {
			w.Sel = w.Items[k]
			return true
		}
	}
	if dir > 0 { // past the last message
		w.Sel = nil
		return true
	}
	return false
}

func (w *Window) OldestID() int {
	for _, it := range w.Items {
		if it.Msg != nil && it.Msg.ID > 0 {
			return it.Msg.ID
		}
	}
	return 0
}

func (w *Window) LastID() int {
	for i := len(w.Items) - 1; i >= 0; i-- {
		if it := w.Items[i]; it.Msg != nil && it.Msg.ID > 0 {
			return it.Msg.ID
		}
	}
	return 0
}

// HideBacklog : Ctrl+L, like the clear of a terminal. The lines stay in the
// window and in the history.
func (w *Window) HideBacklog() {
	if n := len(w.Items); n > 0 {
		for n > 1 && w.Items[n-1].part {
			n-- // the parts go with their message
		}
		w.hidden = w.Items[n-1]
	}
}

// Visible : the lines to draw and their items. After Ctrl+L, at the bottom
// of the window, only what came after the clear; Scroll > 0 (PgUp, wheel)
// shows the whole backlog again.
func (w *Window) Visible(o render.Opts) ([]render.Line, []*Item) {
	lines, items, _ := w.LineItems(o)
	if w.hidden == nil || w.Scroll > 0 {
		return lines, items
	}
	for i := len(items) - 1; i >= 0; i-- {
		if items[i] == w.hidden {
			for i+1 < len(items) && items[i+1] != nil && items[i+1].part {
				i++ // the parts of hidden go with it
			}
			return lines[i+1:], items[i+1:]
		}
	}
	w.hidden = nil // the item went away
	return lines, items
}

// anchor gives the Scroll that puts the row read at the last draw (keepTop)
// on top again: Scroll counts from the bottom, so lines added, filled in or
// drawn again under that row, or a new width, would move the reader. Scroll
// as it is when something moved it since (wheel, keys, a jump, the redline),
// at the bottom (0: the new messages show) and when the item went (trim,
// filter). items: those of Visible, one per line.
func (w *Window) anchor(items []*Item, view int) int {
	if w.Scroll <= 0 || w.Scroll != w.topScroll {
		return w.Scroll
	}
	first, last := blockOf(items, w.top)
	if last < 0 {
		return w.Scroll
	}
	return len(items) - view - min(first+w.topOff, last)
}

// keepTop notes the row on top of a view that starts at line start, for
// anchor: the first item drawn from there, under a day separator if need be.
func (w *Window) keepTop(items []*Item, start int) {
	w.top, w.topScroll = nil, w.Scroll
	if w.Scroll <= 0 {
		return // at the bottom the view follows the new messages
	}
	for i := start; i < len(items); i++ {
		if items[i] != nil {
			w.top, w.topOff = items[i], start-(i-lineRank(items, i))
			return
		}
	}
}

// Lines draws the whole window (cache per item and width), with day
// separators and the redline (last read, /set redline).
func (w *Window) Lines(o render.Opts) []render.Line {
	lines, _, _ := w.LineItems(o)
	return lines
}

// LineItems draws like Lines and also gives back the item of each line (nil
// for the separators), and the rank of the redline (-1 when it is missing or
// off, o.Redline): map of the clicks + first read position. The slices are
// the window's own, valid until its next call.
func (w *Window) LineItems(o render.Opts) ([]render.Line, []*Item, int) {
	out, items := w.lineBuf[:0], w.itemBuf[:0]
	var lastDay [3]int // year, month, day: no time.Format per message per frame
	marked := false
	markIdx := -1
	lang := i18n.Lang()
	sep := func(l render.Line) { out, items = append(out, l), append(items, nil) }
	var msg *Item   // the last message: its parts take its state again
	redraw := false // msg is drawn again: its parts with it
	for _, it := range w.Items {
		switch {
		case it.part && msg != nil:
			// A delete marks the copies of the chat window by id; the aggregate,
			// and a reconcile in place, reach the message alone.
			md := it.Msg.Media
			*it.Msg = *msg.Msg
			it.Msg.Media, it.Reveal = md, msg.Reveal
			if redraw {
				it.lines = nil
			}
		case it.Msg != nil && !it.part:
			msg, redraw = it, it.lines == nil
		}
		if !w.shown(it) {
			continue
		}
		if it.Msg != nil {
			y, m, d := it.Msg.Date.Date()
			if day := [3]int{y, int(m), d}; day != lastDay {
				k := sepKey{day, o.Width, lang}
				l, ok := w.seps[k]
				if !ok {
					l = render.Separator(render.LongDate(it.Msg.Date), o)
					if w.seps == nil {
						w.seps = map[sepKey]render.Line{}
					}
					w.seps[k] = l
				}
				sep(l)
				lastDay = day
			}
			if o.Redline && w.MarkID > 0 && !marked && it.Msg.ID > w.MarkID && !it.Msg.Out {
				markIdx = len(out)
				sep(render.Redline(o))
				marked = true
			}
		}
		if it.lines == nil || it.w != o.Width {
			switch {
			case it.Echo != nil:
				echoOpts := o
				echoOpts.Images, echoOpts.ImagesHover, echoOpts.LinkPreviews = "off", false, false
				it.lines = render.Echo(it.Echo, echoOpts)
			case it.Msg != nil:
				mo := o
				mo.Reveal, mo.Part = it.Reveal, it.part
				it.lines = render.Message(it.Msg, mo)
			case it.Text != nil:
				it.lines = it.Text
			default:
				s := "*** " + it.Sys
				if o.Timestamps && !it.At.IsZero() && (it.Timed || w.Chat == nil && w.Search == "") {
					s = o.Stamp(it.At) + s
				}
				it.lines = render.Plain(s, o.Theme.Style(theme.System), o.Width)
			}
			it.w = o.Width
		}
		out = append(out, it.lines...)
		for range it.lines {
			items = append(items, it)
		}
	}
	w.lineBuf, w.itemBuf = out, items
	return out, items, markIdx
}

// swapDraft swaps the draft being typed (cur) for the one of the window
// reached, filing cur into the one of the window left. Pure, tested with no
// UI; when old and target are the same window (refresh of the current
// window), cur comes back unchanged.
func swapDraft(old, target *Window, cur string) string {
	old.Draft = cur
	next := target.Draft
	target.Draft = ""
	return next
}

// Windows : ordered list, index 0 = status window.
type Windows struct {
	List []*Window
	Cur  int
	Log  bool // current cfg.Log: the windows made later take this setting
	max  int  // items kept per window; the windows made later take it too
}

func NewWindows() *Windows           { return &Windows{List: []*Window{{}}} }
func (ws *Windows) Current() *Window { return ws.List[ws.Cur] }

func (ws *Windows) New(hide bool) *Window {
	w := &Window{Log: ws.Log, max: ws.max}
	ws.List = append(ws.List, w)
	if !hide {
		ws.Cur = len(ws.List) - 1
	}
	return w
}

// CloseAt closes the window i (never window 0, never an index outside the
// list) and resets Cur: the shown window stays the same, or the one before
// when it is the one being closed. nil when nothing was closed.
func (ws *Windows) CloseAt(i int) *Window {
	if i <= 0 || i >= len(ws.List) {
		return nil
	}
	w := ws.List[i]
	ws.List = slices.Delete(ws.List, i, i+1)
	if ws.Cur >= i {
		ws.Cur--
	}
	return w
}

// setMaxItems lines the memory of every window up with cache_messages, never
// under defaultMaxItems: the window must not cut again what the cache kept.
// Read at start and at each /set cache_messages; the trim comes at the next
// Merge/Upsert.
func (u *UI) setMaxItems(n int) {
	n = max(defaultMaxItems, n)
	u.ws.max = n
	for _, w := range u.ws.List {
		w.max = n
	}
	u.agg.max, u.debug.max = n, n
}

func (ws *Windows) Switch(n int) bool {
	if n < 0 || n >= len(ws.List) {
		return false
	}
	ws.Cur = n
	return true
}

// ForChat gives the window bound to the chat k, -1 when there is none. Keyed
// by (net, id): a bare id is not a chat identity any more.
func (ws *Windows) ForChat(k model.ChatKey) int {
	for i, w := range ws.List {
		if w.Chat != nil && w.Chat.Key() == k && w.Search == "" {
			return i
		}
	}
	return -1
}

// ByName : title resolves the shown name of a chat (local names of /rename);
// nil = Telegram title.
func (ws *Windows) ByName(prefix string, title func(*model.Chat) string) int {
	p := render.Fold(prefix) // case and accents apart, as the sidebar filter
	for i, w := range ws.List {
		if w.Chat == nil {
			continue
		}
		// winName and not Chat.Title: "/win ?text" reaches a search window, and a
		// local name is a target too.
		if strings.HasPrefix(render.Fold(winName(w, title)), p) || strings.HasPrefix(render.Fold(w.Chat.Username), p) {
			return i
		}
	}
	return -1
}
