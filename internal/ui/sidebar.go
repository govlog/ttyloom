package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/govlog/ttyloom/internal/config"
	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
	"github.com/govlog/ttyloom/internal/term"
	"github.com/govlog/ttyloom/internal/theme"
)

// sideMode : content of the sidebar (F2 cycles them).
type sideMode int

const (
	sideHidden sideMode = iota
	sideChats
	sideWindows
)

// sideNames : the modes as config.toml writes them (sidebar = …), by sideMode.
var sideNames = [...]string{sideHidden: "hidden", sideChats: "chats", sideWindows: "windows"}

// sideModeOf gives the mode of a sidebar value; an unknown one hides the panel.
func sideModeOf(s string) sideMode {
	if i := slices.Index(sideNames[:], s); i >= 0 {
		return sideMode(i)
	}
	return sideHidden
}

const (
	sideMinW = 12 // floor of the drag: under that nothing can be read
	sideKeep = 20 // columns left to the messages, otherwise the sidebar would eat them
)

// clampSideW gives the width of the sidebar content, bounded to [12, cols/2].
func clampSideW(w, cols int) int { return max(sideMinW, min(w, cols/2)) }

// sideOn : F2 shows the sidebar and the screen has room for it — drawn, or
// slid away by the auto-hide.
func (u *UI) sideOn() bool { return u.side != sideHidden && u.t.Cols >= u.sideW+1+sideKeep }

// sideNow : the width of the sidebar content on the screen now — sideW at
// rest, less during a slide of the auto-hide, 0 when it is hidden or has no
// room. The one width the layout, the drawing and the hit tests read.
func (u *UI) sideNow() int {
	if !u.sideOn() {
		return 0
	}
	return u.sideW * (hideSteps - u.hide.step) / hideSteps
}

// sideCol : first column of the message area (│ bar of the sidebar included).
func (u *UI) sideCol() int { return u.sideNow() + 1 }

// chatLess gives the comparator of a sort mode (F7, /set sidebar_sort) — the
// one ordering rule of the sidebar, shared by the chat mode (sortChats) and by
// the windows mode (sideWins).
// recent (default, unknown mode included): pinned first, then from the newest
// to the oldest — the old behaviour. alpha: pinned first (in entry order among
// them, not alphabetical), then by title (render.Fold, case and accents
// ignored), read from titles (foldedTitles). unread: unread first (count going
// down), then like recent (pinned first, then entry order). Ties give 0: with
// slices.SortStableFunc the caller keeps its own order.
func chatLess(mode string, titles map[*model.Chat]string) func(a, b *model.Chat) int {
	less := func(a, b *model.Chat) int { // recent
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		return b.LastDate.Compare(a.LastDate)
	}
	switch mode {
	case "alpha":
		less = func(a, b *model.Chat) int {
			if a.Pinned != b.Pinned {
				if a.Pinned {
					return -1
				}
				return 1
			}
			if a.Pinned {
				return 0
			}
			return strings.Compare(titles[a], titles[b])
		}
	case "unread":
		less = func(a, b *model.Chat) int {
			if a.Unread != b.Unread {
				if a.Unread > b.Unread {
					return -1
				}
				return 1
			}
			if a.Pinned != b.Pinned { // tie: falls back to the recent order
				if a.Pinned {
					return -1
				}
				return 1
			}
			return 0
		}
	}
	return less
}

// sortChats gives a new slice sorted by mode. Whatever the mode, groupGuilds
// then brings the channels of one Discord guild back together.
func sortChats(list []*model.Chat, mode string) []*model.Chat {
	out := slices.Clone(list)
	var titles map[*model.Chat]string
	if mode == "alpha" {
		titles = foldedTitles(out)
	}
	slices.SortStableFunc(out, chatLess(mode, titles))
	return groupGuilds(out, titles)
}

// foldedTitles : render.Fold of each title, once per sort — in a comparator it
// ran O(n log n) times, ten milliseconds a frame for a thousand chats.
func foldedTitles(list []*model.Chat) map[*model.Chat]string {
	out := make(map[*model.Chat]string, len(list))
	for _, c := range list {
		out[c] = render.Fold(c.Title)
	}
	return out
}

// guildOf gives the group of a chat inside its network (a Discord guild),
// set by its module; "" for anything else — a DM, a group DM, a chat read
// from a cache written before groups, until the network sends it again.
func guildOf(c *model.Chat) string { return c.Group }

// groupGuilds keeps the channels of one Discord guild next to each other
// whatever the primary sort: the guild takes the place of its best-ranked
// channel, and inside it the channels follow one another by title
// (render.Fold, like the alpha mode) — the same block in the same order at
// every sort, as an IRC client lists the channels of a server. Pinned
// channels make a group of their own: grouping never breaks the "pinned
// first" rule. Everything else keeps its place, so a list with no Discord
// guild in it comes out of the pass unchanged. titles : the folded titles
// when the caller has them, nil otherwise.
func groupGuilds(list []*model.Chat, titles map[*model.Chat]string) []*model.Chat {
	type key struct {
		pinned bool
		guild  string
	}
	groups := map[key][]*model.Chat{}
	for _, c := range list {
		if g := guildOf(c); g != "" {
			k := key{c.Pinned, g}
			groups[k] = append(groups[k], c)
		}
	}
	if len(groups) == 0 { // no guild channel: nothing to move
		return list
	}
	for _, g := range groups {
		keys := titles
		if keys == nil {
			keys = foldedTitles(g)
		}
		slices.SortStableFunc(g, func(a, b *model.Chat) int { return strings.Compare(keys[a], keys[b]) })
	}
	out := make([]*model.Chat, 0, len(list))
	for _, c := range list {
		k := key{c.Pinned, guildOf(c)}
		if k.guild == "" {
			out = append(out, c)
			continue
		}
		if g := groups[k]; g != nil {
			out = append(out, g...)
			delete(groups, k) // the whole guild went in with its first channel
		}
	}
	return out
}

// sideRow : one line of the chat list of the sidebar — a section header
// (chat nil) or a chat. sec is the section key of BOTH: "" means the sidebar
// carries no section at all, and a chat row then draws exactly as it did
// before sections existed (network badge kept, guild prefix kept).
type sideRow struct {
	chat   *model.Chat // chat line; nil on a header line
	sec    string      // section key: "telegram", "discord", "discord:Gophers"
	name   string      // header: name shown ("telegram", "Gophers")
	unread int         // header, folded: unread of the chats it hides
	window bool        // header, folded: one of them has an open window
	folded bool        // header: its chats are hidden
}

// sectionOf gives the section key of a chat: its network, plus the guild for
// a Discord guild channel. Same key as the one written in sidebar.toml.
// Peer is opaque to the UI (protocols/dsc holds the guild id), so the name is
// what names a guild here.
func sectionOf(c *model.Chat) string {
	if g := guildOf(c); g != "" {
		return c.Net + ":" + g
	}
	return c.Net
}

// sectionName gives the header text of a section key — the guild name for
// "discord:Gophers", the network name otherwise.
func sectionName(sec string) string {
	if _, g, ok := strings.Cut(sec, ":"); ok {
		return g
	}
	return sec
}

// sectionRows turns the sorted, filtered chat list into the lines of the
// sidebar. Fewer than two sections (mono-Telegram with no guild, /net on one
// network) gives one row per chat and NO header: a single section is not a
// section. folded holds the folded keys; a nil map means "no section at all"
// — the state of every caller outside sideBlock (the tests, a UI built by
// hand with no fold state).
func sectionRows(chats []*model.Chat, ws []*Window, folded map[string]bool) []sideRow {
	plain := func() []sideRow {
		out := make([]sideRow, len(chats))
		for i, c := range chats {
			out[i] = sideRow{chat: c}
		}
		return out
	}
	if folded == nil {
		return plain()
	}
	type sect struct {
		key   string
		first int // rank of its first chat: guild order of groupGuilds
		chats []*model.Chat
	}
	seen := map[string]*sect{}
	var secs []*sect
	for i, c := range chats {
		k := sectionOf(c)
		s := seen[k]
		if s == nil {
			s = &sect{key: k, first: i}
			seen[k], secs = s, append(secs, s)
		}
		s.chats = append(s.chats, c)
	}
	if len(secs) < 2 {
		return plain()
	}
	slices.SortStableFunc(secs, func(a, b *sect) int {
		an, ag, _ := strings.Cut(a.key, ":")
		bn, bg, _ := strings.Cut(b.key, ":")
		if an != bn { // networks in name order, like the /net cycle
			return strings.Compare(an, bn)
		}
		if (ag == "") != (bg == "") { // the DMs of a network before its guilds
			if ag == "" {
				return -1
			}
			return 1
		}
		return a.first - b.first
	})
	out := make([]sideRow, 0, len(chats)+len(secs))
	for _, s := range secs {
		h := sideRow{sec: s.key, name: sectionName(s.key), folded: folded[s.key]}
		if h.folded { // the header answers for what it hides
			for _, c := range s.chats {
				h.unread += c.Unread
				h.window = h.window || hasWindow(ws, c.Key())
			}
		}
		out = append(out, h)
		if h.folded {
			continue
		}
		for _, c := range s.chats {
			out = append(out, sideRow{chat: c, sec: s.key})
		}
	}
	return out
}

// nextSort gives the next mode of the F7 cycle (recent -> alpha -> unread -> recent).
func nextSort(mode string) string {
	switch mode {
	case "alpha":
		return "unread"
	case "unread":
		return "recent"
	default:
		return "alpha"
	}
}

// sortLabel : mode label shown in the status bar ([sort:…]).
func sortLabel(mode string) string {
	switch mode {
	case "alpha":
		return i18n.T("sort_alpha")
	case "unread":
		return i18n.T("sort_unread")
	default:
		return i18n.T("sort_recent")
	}
}

// sortedChats gives u.chatList sorted by cfg.SidebarSort — the only sort point
// for the sidebar display (drawing, click, current line).
// ponytail: computed again at each call, no cache; ≤ 1000 chats, so the cost
// is nothing — cache it if it ever gets noticeable.
func (u *UI) sortedChats() []*model.Chat {
	out := sortChats(u.chatList, u.cfg.SidebarSort)
	if len(u.mutedSecs) > 0 { // a muted section goes last whatever the sort (/mute)
		slices.SortStableFunc(out, func(a, b *model.Chat) int { return u.sunk(a) - u.sunk(b) })
	}
	return out
}

// sunk : 1 for a chat of a muted section, which sorts after every other chat;
// 0 otherwise.
func (u *UI) sunk(c *model.Chat) int {
	if u.mutedSecs[sectionOf(c)] {
		return 1
	}
	return 0
}

// sideChats : list shown in the sidebar — sorted, then cut to the /net filter
// and to the filter typed in the panel. The "new chat" overlay keeps
// sortedChats: it reaches every network whatever the filter.
func (u *UI) sideChats() []*model.Chat {
	sorted := u.sortedChats() // a fresh slice: DeleteFunc changes nothing shared
	q := render.Fold(u.find.q)
	if u.netFilter == "" && q == "" {
		return sorted
	}
	return slices.DeleteFunc(sorted, func(c *model.Chat) bool {
		return (u.netFilter != "" && c.Net != u.netFilter) || !ncMatch(c, q, u.title)
	})
}

// sideRowList : the rows of the chat sidebar — the one source of the click, of
// the wheel and of sideReveal. sideBlock builds the same list from the chats it
// already sorted for the drawing.
// ponytail: computed again at each call like sortedChats, no cache; fine below
// 1000 chats, cache the rows of the frame if a profile ever says otherwise.
func (u *UI) sideRowList() []sideRow { return sectionRows(u.sideChats(), u.ws.List, u.foldState()) }

// foldSections gives the header rows of the sidebar, in the order it draws
// them — nothing at all when the panel carries no section (a single network
// with no guild, no fold state loaded). The list /fold works on.
func (u *UI) foldSections() []sideRow {
	var out []sideRow
	for _, r := range u.sideRowList() {
		if r.chat == nil {
			out = append(out, r)
		}
	}
	return out
}

// sectionKeys gives the keys of the section rows — what /fold takes and what
// Tab completes after it.
func sectionKeys(secs []sideRow) []string {
	var out []string
	for _, r := range secs {
		out = append(out, r.sec)
	}
	return out
}

// matchSection resolves the argument of /fold against the sections drawn: the
// exact key first ("discord:Gophers"), then the name shown by prefix ("goph"
// -> "Gophers"), case and accents apart (render.Fold). It gives "" and the
// candidates when several names start the same way — a name that resolves to
// nothing must never be written to sidebar.toml.
func matchSection(secs []sideRow, name string) (string, []string) {
	n := render.Fold(strings.TrimSpace(name))
	var hits []string
	for _, r := range secs {
		if render.Fold(r.sec) == n {
			return r.sec, nil // an exact key wins over any prefix
		}
		if strings.HasPrefix(render.Fold(r.name), n) {
			hits = append(hits, r.sec)
		}
	}
	if len(hits) == 1 {
		return hits[0], nil
	}
	return "", hits
}

// sideWins : indices of the windows drawn in windows mode — the /net filter
// cuts the ones bound to a chat of another network. A window bound to no chat
// (window 0, unbound) stays whatever that filter: it belongs to no network.
// The filter typed in the panel cuts by name (winMatch).
// The order follows the sort of the chat mode (F7, /set sidebar_sort) on the
// chat of each window: window 0 first, then the bound windows in that order,
// then the windows bound to nothing in index order. The numbers drawn stay the
// real window indices — only their order moves.
func (u *UI) sideWins() []int {
	wins := make([]int, 0, len(u.ws.List))
	q := render.Fold(u.find.q)
	for i, w := range u.ws.List {
		if u.winShown(w) && u.winMatch(w, q) {
			wins = append(wins, i)
		}
	}
	var titles map[*model.Chat]string
	if u.cfg.SidebarSort == "alpha" {
		titles = make(map[*model.Chat]string, len(wins))
		for _, i := range wins {
			if c := u.ws.List[i].Chat; c != nil {
				titles[c] = render.Fold(c.Title)
			}
		}
	}
	less := chatLess(u.cfg.SidebarSort, titles)
	slices.SortStableFunc(wins, func(a, b int) int {
		if a == 0 || b == 0 { // window 0 stays at the head
			if a == 0 {
				return -1
			}
			return 1
		}
		ca, cb := u.ws.List[a].Chat, u.ws.List[b].Chat
		if ca == nil || cb == nil { // bound to nothing: at the end, index order
			if ca == nil && cb == nil {
				return 0
			}
			if ca == nil {
				return 1
			}
			return -1
		}
		if d := u.sunk(ca) - u.sunk(cb); d != 0 { // a muted section goes last here too
			return d
		}
		return less(ca, cb)
	})
	if !u.cfg.SidebarSplit {
		return wins
	}
	// Two sections, each in the order above: the channels (groups and
	// broadcasts), then the direct messages; window 0 stays at the head, the
	// unbound windows at the end. A header line is a negative index.
	var head, chans, directs, tail []int
	for _, i := range wins {
		c := u.ws.List[i].Chat
		switch {
		case i == 0:
			head = append(head, i)
		case c == nil:
			tail = append(tail, i)
		case c.Kind == model.ChatUser:
			directs = append(directs, i)
		default:
			chans = append(chans, i)
		}
	}
	if len(chans) > 0 {
		head = append(append(head, winSecChannels), chans...)
	}
	if len(directs) > 0 {
		head = append(append(head, winSecDirect), directs...)
	}
	return append(head, tail...)
}

// Header lines of the split windows list (sidebar_split), as indices of wins.
const (
	winSecChannels = -1
	winSecDirect   = -2
)

// winSecName : title of a header line of the split windows list.
func winSecName(i int) string {
	if i == winSecChannels {
		return i18n.T("sidebar_sec_channels")
	}
	return i18n.T("sidebar_sec_direct")
}

// toggleSplit : the ⊟ of the header — the windows list in two sections or in one.
func (u *UI) toggleSplit() {
	u.cfg.SidebarSplit = !u.cfg.SidebarSplit
	u.sideScroll = 0
	u.marquee = marqueeState{}
	u.saveCfg()
}

// nextSide : F2 — hidden → chats → windows → hidden. In windows mode with
// several networks the /net filter comes first: windows of every network, then
// of each one in name order, and the wrap of that cycle hides the panel again.
// With a single network, the three plain stops.
func (u *UI) nextSide() {
	if u.side == sideWindows && u.multiNet() {
		if net := nextNet(u.netNames(), u.netFilter); net != "" {
			u.applyNet(net)
			return
		}
		u.applyNet("")
	}
	u.side, u.sideScroll = (u.side+1)%3, 0
}

// netSup : superscript small letters, a→z. "q" has no modifier letter, so it
// keeps its plain form.
var netSup = []rune("ᵃᵇᶜᵈᵉᶠᵍʰⁱʲᵏˡᵐⁿᵒᵖqʳˢᵗᵘᵛʷˣʸᶻ")

// netBadge : the network of a chat in one cell — its first letter in
// superscript ("telegram" → "ᵗ"). A space when the network is unknown: the
// column keeps its width.
func netBadge(net string) string {
	if net == "" {
		return " "
	}
	c := strings.ToLower(net)[0]
	if c < 'a' || c > 'z' {
		return " "
	}
	return string(netSup[c-'a'])
}

// sideOffset gives the first entry shown, a plain bound of the scroll asked
// for. The current line is brought back into the view by sideReveal, at a
// window change only: otherwise the wheel would be reset at each repaint.
func sideOffset(n, height, scroll int) int {
	if height < 1 || n <= height {
		return 0
	}
	return max(0, min(scroll, n-height))
}

// kindPrefix gives an ircii style marker for the kind of chat, in front of the
// title — # group/supergroup, & channel (broadcast), @ private chat (name).
func kindPrefix(k model.ChatKind) string {
	switch k {
	case model.ChatGroup:
		return "#"
	case model.ChatChannel:
		return "&"
	}
	return "@"
}

// bareTitle : the title of c without the marker kindPrefix draws — Discord
// names its channels "#general", and "##general" is one # too many.
func bareTitle(c *model.Chat, t string) string { return strings.TrimPrefix(t, kindPrefix(c.Kind)) }

// sideRows gives the list lines of the sidebar — the last one of the chat mode
// is taken by "+ new message", outside the scroll.
func (u *UI) sideRows() int {
	if u.side == sideChats {
		return max(0, u.t.Rows-1-sideHdr)
	}
	return max(0, u.t.Rows-sideHdr)
}

// sideHdr : lines taken by the sidebar header (title + rule), above the list.
const sideHdr = 2

// cycleSort : F7 and the click on the header — next sort mode, scroll and
// marquee reset.
func (u *UI) cycleSort() {
	u.cfg.SidebarSort = nextSort(u.cfg.SidebarSort)
	u.sideScroll = 0
	u.marquee = marqueeState{}
	u.saveCfg()
}

// foldFile : TOML form of sidebar.toml — [folded] "<section key>" = true.
type foldFile struct {
	Folded map[string]bool `toml:"folded"`
}

// sidebarPath gives sidebar.toml, beside aliases.toml and config.toml
// (TTYLOOM_DIR included).
func sidebarPath() string { return filepath.Join(config.Dir(), "sidebar.toml") }

// loadFolds gives the folded sections. A missing file = nothing folded, not an
// error; a key at false (file edited by hand) is dropped, unfolded being the
// default. The map comes back non nil even on an error: the interface starts
// with everything unfolded, and a click can still fold.
func loadFolds(path string) (map[string]bool, error) {
	out := map[string]bool{}
	var f foldFile
	if err := loadTOML(path, &f); err != nil {
		return out, err
	}
	for k, v := range f.Folded {
		if v && k != "" {
			out[k] = true
		}
	}
	return out, nil
}

// saveFolds writes the whole file again: only the folded sections land in it,
// so an unfolded section (sideToggle drops its key) leaves the file instead of
// piling up in it.
func saveFolds(path string, folded map[string]bool) error {
	return saveTOML(path, foldFile{Folded: folded})
}

// sideToggle folds or unfolds the section sec — click on its header, /fold.
// Single entry point of the fold: the scroll comes back inside the new length
// and the marquee is reset, like cycleSort.
func (u *UI) sideToggle(sec string) {
	if u.folded == nil {
		return // no fold state: the sidebar carries no section to fold
	}
	if u.folded[sec] {
		delete(u.folded, sec) // unfolded is the default: only the folded keys are kept
	} else {
		u.folded[sec] = true
	}
	u.sideWheel(0) // new length: the scroll bounds itself again
	u.marquee = marqueeState{}
	if err := saveFolds(sidebarPath(), u.folded); err != nil {
		u.sys(i18n.T("sidebar_error", err)) // the fold holds on the screen anyway
	}
}

// sideHeader gives the two header lines of the sidebar: the title of the mode
// with the sort between brackets — the sort rules both modes, and the line
// answers the click (cycleSort) in both — then a ─ rule. Same width+│ build as
// sidebarLines.
func sideHeader(mode sideMode, sort string, split bool, th theme.Theme, width int, hot bool) []render.Line {
	acc := theme.Style{FG: th.Color(theme.Accent), Bold: true}
	sep := render.Span{Text: "│", Style: th.Style(theme.Sep)}
	if hot {
		sep.Style = acc
	}
	title := sideTitleText(mode, sort)
	head := []render.Span{{Text: padTo(title, width), Style: acc}}
	if col := sideIconCol(mode, sort); mode == sideWindows && col+render.Width(sideIcon) <= width {
		// The ⊟ answers the click (toggleSplit): dim while the list is in one
		// piece, inverted once it is split.
		st := th.Style(theme.Dim)
		if split {
			st = theme.Style{FG: th.Color(theme.Accent), Reverse: true}
		}
		head = []render.Span{{Text: padTo(title, col), Style: acc}, {Text: sideIcon, Style: st},
			{Text: strings.Repeat(" ", width-col-render.Width(sideIcon)), Style: acc}}
	}
	rule := render.Span{Text: strings.Repeat("─", max(0, width)), Style: th.Style(theme.Sep)}
	return []render.Line{
		{Spans: append(head, sep)},
		{Spans: []render.Span{rule, sep}},
	}
}

// sideIcon : the split toggle of the windows header.
const sideIcon = "⊟"

// sideTitleText : "Windows [recent]" — the title of the header of mode.
func sideTitleText(mode sideMode, sort string) string {
	title := i18n.T("sidebar_title_windows")
	if mode == sideChats {
		title = i18n.T("sidebar_title_chats")
	}
	return title + " [" + sortLabel(sort) + "]"
}

// sideIconCol : column of sideIcon on the header line, one space after the title.
func sideIconCol(mode sideMode, sort string) int { return render.Width(sideTitleText(mode, sort)) + 1 }

// sideNewLine : fixed "+ new message" line, last line of the sidebar in chat
// mode. It comes after the message separator (sepRow), which always falls
// higher: the sidebar runs over the whole height of the screen, and cutting it
// would cost three chat lines.
// ponytail: written by draw() rather than by sidebarLines — one more
// parameter on that signature is not worth it.
func sideNewLine(th theme.Theme, width int, hot bool) render.Line {
	acc := theme.Style{FG: th.Color(theme.Accent), Bold: true}
	sep := render.Span{Text: "│", Style: th.Style(theme.Sep)}
	if hot { // bar grabbed: same highlight as the rest of the sidebar
		sep.Style = acc
	}
	label := i18n.T("sidebar_new_message")
	if render.Width(label) > width { // narrow sidebar (floor of 12 columns)
		label = i18n.T("sidebar_new_message_short")
	}
	return render.Line{Spans: []render.Span{{Text: padTo(label, width), Style: acc}, sep}}
}

// sideState : the state of the UI one frame of sidebarLines reads.
type sideState struct {
	// folded : the folded sections. nil means "no section header at all" —
	// what the tests and a UI with no fold state loaded want.
	folded   map[string]bool
	pulse    bool        // phase of the hot pulse
	menuChat *model.Chat // chat whose line stays highlighted while its context menu is open
	// now : time of the frame, for the age colour of the windows mode; zero
	// means no age colour.
	now time.Time
	q   string // filter typed in the panel: its hits are set apart (hitSpans)
	// sel, selWin : cursor of the typing in the panel, chat mode and windows
	// mode; nil = no cursor drawn.
	sel    *model.Chat
	selWin *Window
	muted  map[model.ChatKey]bool // their unread counts are dimmed
	// mutedSecs : sections muted as a whole; their chats count as muted.
	mutedSecs map[string]bool
	hov       int // list line on the screen under the pointer, counted from 1; 0 = none
	// shown : when not nil, takes the text and the width of the current line
	// if the frame draws it — the only line marqueeTick scrolls.
	shown *marqueeLine
	// rows : when not nil, takes the rows of the chat mode, which the avatar
	// loop of draw() reads; they are built once a frame.
	rows *[]sideRow
}

// isMuted : c is muted, by itself or with its section.
func (s sideState) isMuted(c *model.Chat) bool { return chatMuted(s.muted, s.mutedSecs, c) }

// marqueeLine : the scrolling part of the current line, and its width.
type marqueeLine struct {
	text  string
	width int
}

// saw notes the current line as the frame draws it.
func (s sideState) saw(text string, width int) {
	if s.shown != nil {
		*s.shown = marqueeLine{text, width}
	}
}

// ageFG : colour of a chat name in windows mode, from the text colour (last
// activity less than an hour ago) to Dim (a week or more), in four steps. A
// theme with no RGB colours has two: the text colour for the last 24 hours,
// Dim before. No date known: the text colour.
func ageFG(th theme.Theme, last, now time.Time) theme.Color {
	fg, dim := th.FG, th.Color(theme.Dim)
	if last.IsZero() {
		return fg
	}
	step := 0
	for _, d := range []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour} {
		if now.Sub(last) >= d {
			step++
		}
	}
	if fg.Kind != 2 || dim.Kind != 2 {
		if step >= 2 {
			return dim
		}
		return fg
	}
	return theme.Mix(fg, dim, float64(step)/3)
}

// sideSecLine : spans of a section header — "── name ───────[-]" laid over the
// same mark and unread columns as the chat lines, so the titles stay aligned;
// folded, those two columns carry what the section hides ([·] and the unread
// total in red). muted: the section is muted as a whole (/mute), its header
// and its total are dimmed.
func sideSecLine(r sideRow, th theme.Theme, width, gut int, muted bool) []render.Span {
	dim := th.Style(theme.Dim)
	un, rule := theme.Style{FG: th.Color(theme.Error), Bold: true}, th.Style(theme.Sep)
	if muted {
		un, rule = dim, dim
	}
	mark, unread := "   ", "  "
	if r.window {
		mark = "[·]"
	}
	if r.unread > 0 {
		unread = fmt.Sprintf("%2d", min(r.unread, 99))
	}
	marker := "[-]"
	if r.folded {
		marker = "[+]"
	}
	textW := width - 5 - gut
	// The name is cut first: the marker and at least one ─ of rule always stay.
	head := render.Truncate("── "+render.CleanLine(r.name)+" ", max(0, textW-4), "")
	text := padTo(head+strings.Repeat("─", max(1, textW-render.Width(head)-3))+marker, textW)
	var sp []render.Span
	if gut > 0 {
		sp = append(sp, render.Span{Text: strings.Repeat(" ", gut)})
	}
	return append(sp, render.Span{Text: mark, Style: dim},
		render.Span{Text: unread, Style: un},
		render.Span{Text: text, Style: rule})
}

// sideTitle gives the title drawn on a chat row. Under the header of its own
// guild, a channel drops the "Guild / #" the header already names
// ("Gophers / #general" -> "general", the # of kindPrefix taking its place);
// with no section (r.sec == "") the title is the one of before, untouched.
func sideTitle(r sideRow, name func(*model.Chat) string) string {
	t := render.CleanLine(chatTitle(r.chat, name))
	if strings.Contains(r.sec, ":") && r.chat.Group != "" { // group section: its name is on the header
		return bareTitle(r.chat, strings.TrimPrefix(t, r.chat.Group+" / "))
	}
	return t
}

// sidebarLines draws the sidebar: height lines of width columns followed by
// the separator. cur = index of the current window in ws. avatars: gutter of 3
// cells at the head of the chat lines, with Line.Avatar carrying the chat id.
// wins: indices of ws drawn in windows mode (the /net filter cuts the others),
// nil = every window.
// sepRow: line (0-based) of the message separator line, -1 when it is missing;
// on that line the vertical bar of the sidebar becomes ├. hot: bar grabbed
// with the mouse (resize running) — it goes to the accent colour. title: shown
// name of a chat (u.title, local names included); nil = Telegram title. nets:
// one badge cell for the network in front of each chat title (multi-network only).
// state: folded sections, pulse and open menu of the frame (see sideState).
func sidebarLines(mode sideMode, chats []*model.Chat, ws []*Window, wins []int, cur int, th theme.Theme,
	width, height, scroll int, avatars, nets bool, step int, sepRow int, hot bool, title func(*model.Chat) string, state sideState) []render.Line {
	dim := th.Style(theme.Dim)
	acc := theme.Style{FG: th.Color(theme.Accent), Bold: true}
	red := theme.Style{FG: th.Color(theme.Error), Bold: true}     // unread badge
	react := theme.Style{FG: th.Color(theme.Mention), Bold: true} // reaction to my messages not seen yet
	sep := render.Span{Text: "│", Style: th.Style(theme.Sep)}
	if hot { // bar grabbed: highlight while the drag lasts
		sep.Style = acc
	}
	// Current line: one single style on every column, otherwise each span
	// inverts on a different background and the bar looks patchy.
	on := theme.Style{FG: th.FG, Reverse: true}
	sel := theme.Style{FG: th.Color(theme.Accent), Reverse: true} // cursor of the typing in the panel: another colour

	gut := 0
	if avatars {
		gut = 3
	}
	// Only the height rows on the screen are formatted: with hundreds of chats
	// the sidebar cost more than the messages, for lines nobody saw.
	var n int
	var row func(k int) ([]render.Span, int64)
	switch mode {
	case sideChats:
		var curChat *model.Chat
		if cur >= 0 && cur < len(ws) {
			curChat = ws[cur].Chat
		}
		// Rows, not chats: sectionRows adds the headers when sections are on
		// (state.folded not nil, two sections at least) and gives one row per
		// chat otherwise — the drawing of before, untouched.
		secs := sectionRows(chats, ws, state.folded)
		if state.rows != nil {
			*state.rows = secs
		}
		n = len(secs)
		row = func(k int) ([]render.Span, int64) {
			r := secs[k]
			if r.chat == nil { // section header
				return sideSecLine(r, th, width, gut, state.mutedSecs[r.sec]), 0
			}
			c := r.chat
			mark, unread := "   ", "  "
			if hasWindow(ws, c.Key()) {
				mark = "[·]"
			}
			if c.Unread > 0 {
				unread = fmt.Sprintf("%2d", min(c.Unread, 99))
			}
			pfx := kindPrefix(c.Kind)
			label := " " + sideTitle(r, title)
			m, u, t := dim, red, theme.Style{}
			if state.isMuted(c) {
				u = dim
			}
			isCur := c == curChat
			if isCur || c == state.menuChat { // current line, or line of the open menu
				m, u, t = on, on, on
				u.Bold = true
			}
			if c == state.sel {
				m, u, t = sel, sel, sel
				u.Bold = true
			}
			var sp []render.Span
			id := int64(0)
			if avatars { // same style as the rest of the line: the bar stays in one piece
				sp, id = append(sp, render.Span{Text: "   ", Style: t}), c.ID
			}
			badge := ""
			if nets && r.sec == "" { // under a header the network is already named
				badge = netBadge(c.Net)
			}
			rb := reactBadge(c) // last reaction to my messages, at the end of the line
			if rb != "" {
				rb = " " + rb
			}
			// pfx, badge and rb are outside the scrolling string: they stay fixed,
			// only the title scrolls. A narrow panel drops rb, then badge, to keep
			// the space and one cell of the title; the row never gets wider than
			// the panel.
			textW := width - 5 - gut - render.Width(pfx) - render.Width(badge) - render.Width(rb)
			if textW < 2 && rb != "" {
				textW, rb = textW+render.Width(rb), ""
			}
			if textW < 2 && badge != "" {
				textW, badge = textW+render.Width(badge), ""
			}
			textW = max(0, textW)
			text := padTo(label, textW)
			if isCur { // only the current line scrolls
				text = marquee(label, textW, step)
				state.saw(label, textW)
			}
			sp = append(sp, render.Span{Text: mark, Style: m}, render.Span{Text: unread, Style: u}, render.Span{Text: pfx, Style: m})
			if badge != "" {
				sp = append(sp, render.Span{Text: badge, Style: m})
			}
			sp = append(sp, hitSpans(render.Span{Text: text, Style: t}, state.q, th)...)
			if rb != "" {
				rs := react
				switch {
				case isCur, c == state.menuChat, c == state.sel:
					rs = t
				case state.isMuted(c):
					rs = dim
				}
				sp = append(sp, render.Span{Text: rb, Style: rs})
			}
			return sp, id
		}
	case sideWindows:
		if wins == nil {
			for i := range ws {
				wins = append(wins, i)
			}
		}
		n = len(wins)
		idW := len(strconv.Itoa(max(0, len(ws)-1)))
		row = func(k int) ([]render.Span, int64) {
			i := wins[k]
			if i < 0 { // header of the split list (sidebar_split): a rule, no window
				head := "── " + winSecName(i) + " "
				return []render.Span{{Text: padTo(head+strings.Repeat("─", max(0, width-render.Width(head))), width), Style: dim}}, 0
			}
			w := ws[i]
			pfx := ""
			if w.Chat == nil && w.Search == "" { // status window: ircii style marker
				pfx = "*"
			} else if w.Chat != nil && w.Search == "" { // no prefix on "?search"
				pfx = kindPrefix(w.Chat.Kind)
			}
			// Numbers right-aligned on the widest id, the kind marker glued to the name.
			num := fmt.Sprintf("%*d: ", idW, i)
			s := render.CleanLine(winName(w, title))
			if w.Chat != nil {
				s = bareTitle(w.Chat, s)
			}
			act := "" // activity counter: the unread badge of this mode, red too
			if w.Act > 0 {
				act = fmt.Sprintf(" (%d)", w.Act)
			}
			rb := "" // last reaction to my messages not seen yet
			if w.Chat != nil && w.Search == "" {
				if rb = reactBadge(w.Chat); rb != "" {
					rb = " " + rb
				}
			}
			textW := width - render.Width(num)
			st, p, a := theme.Style{}, dim, red
			if state.isMuted(w.Chat) {
				a = dim
			}
			if !state.now.IsZero() && w.Chat != nil && w.Search == "" {
				st.FG = ageFG(th, w.Chat.LastDate, state.now)
			}
			if w.Chat != nil && state.mutedSecs[sectionOf(w.Chat)] { // sorted last, with the old ones: their colour too
				st.FG = th.Color(theme.Dim)
			}
			if w.Hot { // private message or mention waiting: the mention colour pulses
				a = theme.Style{FG: th.Color(theme.Mention), Bold: true, Reverse: state.pulse}
			}
			switch {
			case i == cur, w == state.selWin: // one style on the whole line: the counter scrolls with the name
				ls, k := on, step
				if w == state.selWin {
					ls = sel
				}
				if i != cur { // only the current line scrolls
					k = 0
				} else {
					state.saw(pfx+s+act+rb, textW)
				}
				return append([]render.Span{{Text: num, Style: ls}}, hitSpans(render.Span{Text: marquee(pfx+s+act+rb, textW, k), Style: ls}, state.q, th)...), 0
			case w.Chat != nil && w.Chat == state.menuChat: // line of the open menu
				st, p, a = on, on, on
			}
			// As in the chats mode: rb, then act, go when they leave no room for
			// the name; the row never gets wider than the panel.
			if textW-render.Width(pfx)-render.Width(act)-render.Width(rb) < 1 {
				rb = ""
			}
			if textW-render.Width(pfx)-render.Width(act) < 1 {
				act = ""
			}
			name := render.Truncate(s, textW-render.Width(pfx)-render.Width(act)-render.Width(rb), "")
			sp := append([]render.Span{{Text: num, Style: st}, {Text: pfx, Style: p}}, hitSpans(render.Span{Text: name, Style: st}, state.q, th)...)
			if act != "" { // the space keeps the line style: the pulse inverts "(n)" only
				sp = append(sp, render.Span{Text: " ", Style: st}, render.Span{Text: act[1:], Style: a})
			}
			if rb != "" {
				rs := react
				if state.isMuted(w.Chat) {
					rs = dim
				}
				sp = append(sp, render.Span{Text: " ", Style: st}, render.Span{Text: rb[1:], Style: rs})
			}
			pad := strings.Repeat(" ", max(0, textW-render.Width(pfx)-render.Width(name)-render.Width(act)-render.Width(rb)))
			return append(sp, render.Span{Text: pad, Style: st}), 0
		}
	}

	off := sideOffset(n, height, scroll)
	blank := strings.Repeat(" ", max(0, width))
	out := make([]render.Line, 0, max(0, height))
	for i := 0; i < height; i++ {
		spans, id := []render.Span{{Text: blank}}, int64(0)
		if k := off + i; k < n {
			spans, id = row(k)
			if i+1 == state.hov && (mode != sideWindows || wins[k] >= 0) { // a split header opens nothing
				for j := range spans { // background of a hovered message; an inverted span (current line, cursor) keeps its own
					if st := &spans[j].Style; st.BG.Kind == 0 && !st.Reverse {
						st.BG = th.Color(theme.CodeBG)
					}
				}
			}
		}
		s := sep
		if i == sepRow {
			s = render.Span{Text: "├", Style: sep.Style}
		}
		out = append(out, render.Line{Spans: append(spans, s), Avatar: id})
	}
	return out
}

// sideBlock : the whole sidebar of a frame — header, list, "+ new message"
// line — and the rows it was drawn from, headers included, which the avatar
// loop of draw() reads again line by line. sepRow: line of the message
// separator, -1 when there is none.
func (u *UI) sideBlock(sepRow int) ([]render.Line, []sideRow) {
	// The work of the mode shown only: sorted and filtered once per frame.
	var sorted []*model.Chat
	var wins []int
	if u.side == sideChats {
		sorted = u.sideChats()
	} else {
		wins = u.sideWins()
	}
	hot := u.sideHot()
	side := sideHeader(u.side, u.cfg.SidebarSort, u.cfg.SidebarSplit, u.th, u.sideW, hot)
	var shown marqueeLine
	var rows []sideRow
	state := sideState{folded: u.foldState(), pulse: u.pulse, now: time.Now(), q: u.find.q, muted: u.muted, mutedSecs: u.mutedSecs, hov: u.sideHov, shown: &shown, rows: &rows}
	if m := u.menu; m != nil && m.member == "" {
		state.menuChat = m.chat // menu of a sidebar line (nil for the menu of a message)
	}
	if u.sideHasKeys() {
		state.sel, state.selWin = u.find.chat, u.find.win
	}
	if u.find.q != "" || u.sideHasKeys() { // the rule under the title gives way to the filter
		text, _ := u.sideFindText()
		acc := theme.Style{FG: u.th.Color(theme.Accent), Bold: true}
		side[1].Spans = []render.Span{{Text: padTo(text, u.sideW), Style: acc}, side[1].Spans[len(side[1].Spans)-1]}
	}
	side = append(side, sidebarLines(u.side, sorted, u.ws.List, wins, u.ws.Cur, u.th, u.sideW, u.sideRows(),
		u.sideScroll, u.avatarsOn(), u.multiNet(), u.marquee.step, sepRow, hot, u.title, state)...)
	if shown.text != u.marquee.title || shown.width != u.marquee.width {
		u.marquee = marqueeState{title: shown.text, width: shown.width} // another line: a new cycle
	}
	if u.side != sideChats {
		return u.sideCut(side), nil
	}
	side = append(side, sideNewLine(u.th, u.sideW, hot)) // last line, outside the scroll
	return u.sideCut(side), rows
}

// sideHot : the │ bar of the panel goes to the accent colour — while it is
// dragged to resize, while the pointer sits over the panel (follow-mouse) and
// while the panel has the keyboard.
func (u *UI) sideHot() bool { return u.drag == dragSide || u.zone == zoneSide || u.sideHasKeys() }

// marqueeClusters gives title cut into graphemes. Unit of the marquee shift
// and cut: never a cluster (ZWJ emoji, vs16…) cut in two.
func marqueeClusters(title string) []string {
	var cl []string
	g := graphemes.FromString(title)
	for g.Next() {
		cl = append(cl, g.Value())
	}
	return cl
}

// marqueeMax gives the last useful shift of marquee(title, width, ·). Above
// that, the window already shows the whole end of the title: going further
// would change only the filling, never the content shown.
func marqueeMax(title string, width int) int {
	if render.Width(title) <= width {
		return 0
	}
	cl := marqueeClusters(title)
	w := 0
	for i := len(cl) - 1; i >= 0; i-- {
		w += render.Width(cl[i])
		if w > width {
			return i + 1
		}
	}
	return 0
}

// marquee gives the scrolling title, a window of width cells from the grapheme
// step. title already fits in width → unchanged (padTo). Otherwise: never a cut
// in the middle of a cluster, and a cluster that no longer fits whole leaves
// filling rather than being cut; step capped at marqueeMax.
func marquee(title string, width, step int) string {
	if render.Width(title) <= width {
		return padTo(title, width)
	}
	if m := marqueeMax(title, width); step > m {
		step = m
	}
	if step < 0 {
		step = 0
	}
	cl := marqueeClusters(title)
	var b strings.Builder
	w := 0
	for _, c := range cl[step:] {
		cw := render.Width(c)
		if w+cw > width {
			break
		}
		b.WriteString(c)
		w += cw
	}
	b.WriteString(strings.Repeat(" ", max(0, width-w)))
	return b.String()
}

// marqueeState : scrolling of the title of the current sidebar line. next:
// time of the next step (rate 300 ms). pause: 300 ms ticks left to wait at the
// end before going back. title/width: the line the last frame drew (sideBlock),
// "" when it drew none; a change starts a new cycle, whatever changed it
// (window, sidebar mode, sort, fold, avatars…). done: the cycle ran, the line
// rests at its start until it changes.
type marqueeState struct {
	step, pause int
	next        time.Time
	title       string
	width       int
	done        bool
}

// marqueeTick moves the title of the current line on or pauses it, at a rate
// of 300 ms — apart from the real period of the ticker of tick() (100 ms, not
// 150: a counter was dropped for a timestamp, which does not care about that
// setting). One cycle per line: to its end, a pause, back to its start, and
// rest — an idle client repaints nothing. true when the shift shown changed
// (repaint worth it).
func (u *UI) marqueeTick(now time.Time) bool {
	m := &u.marquee
	if x0, _ := u.layout(); x0 == 0 || m.done || render.Width(m.title) <= m.width || now.Before(m.next) {
		return false // no panel drawn, nothing left to scroll, or not yet
	}
	m.next = now.Add(300 * time.Millisecond)
	if m.pause > 0 {
		m.pause--
		return false
	}
	maxStep := marqueeMax(m.title, m.width)
	if m.step >= maxStep {
		m.step, m.done = 0, true
		return true
	}
	if m.step++; m.step == maxStep {
		m.pause = 5 // 5 * 300 ms = 1.5 s at the end
	}
	return true
}

func hasWindow(ws []*Window, k model.ChatKey) bool {
	for _, w := range ws {
		if w.Chat != nil && w.Chat.Key() == k {
			return true
		}
	}
	return false
}

// layout gives the first column of the message area (0 = no sidebar) and its
// width. The last column of the screen is kept for the scrollbar, bar shown or
// not: the wrap width thus never changes and nothing is to be wrapped again
// when the bar shows up.
func (u *UI) layout() (x0, width int) {
	if u.sideNow() == 0 {
		return 0, max(1, u.t.Cols-1)
	}
	return u.sideCol(), max(1, u.t.Cols-u.sideCol()-1)
}

func (u *UI) width() int { _, w := u.layout(); return w }

// viewRows gives the height of the message area: areaRows, less the
// keyboard panel of a bot.
func (u *UI) viewRows() int { return u.areaRows() - u.kbRows() }

// areaRows gives the rows the message area shares with the keyboard panel —
// one line less with the separator line above the status bar (/set
// separator), and less again when the expanded input zone is open.
func (u *UI) areaRows() int {
	v := u.t.Rows - 1 - u.inputRows()
	if u.cfg.Separator {
		v--
	}
	return v
}

// inputRows : height of the input zone. One line, or in the expanded editor
// one screen line per line of the draft, between 3 and half the screen. The
// search takes the line for its query: one line again.
func (u *UI) inputRows() int {
	if !u.multi || u.search != nil {
		return 1
	}
	n := strings.Count(u.ed.String(), "\n") + 1
	return max(min(max(n, 3), u.t.Rows/2), 1)
}

// sideDragTo : the width of the sidebar follows the mouse (x = column aimed at
// for the bar). The reflow is at once: the message area changes width.
func (u *UI) sideDragTo(x int) {
	if w := clampSideW(x, u.t.Cols); w != u.sideW {
		u.sideW = w
		u.clear()
	}
}

// sideDragEnd : release — the width reached becomes the one of the config.
func (u *UI) sideDragEnd() {
	u.drag = dragNone
	if u.sideW == u.cfg.SidebarWidth {
		return // click with no move: nothing to save
	}
	u.cfg.SidebarWidth = u.sideW
	u.saveCfg()
}

// sideMouse : wheel and click in the sidebar.
func (u *UI) sideMouse(m term.MouseEvent) {
	switch m.Button {
	case 64, 65:
		d := 1
		if m.Button == 64 {
			d = -1
		}
		if u.find.q != "" {
			u.sideDone() // a filter typed unseen must not block the wheel
		}
		// Zone read at the event, never u.zone: that one is what the last move
		// painted and a clear() may have dropped it. Off the follow-mouse zone
		// (hover off, overlay on top), the wheel scrolls the list as before.
		if u.zoneOf(m.X, m.Y) != zoneSide {
			u.sideWheel(d) // one row a notch: term already folds the bursts of the terminal
			return
		}
		u.sideStep(d)
	case 0:
		u.sideClick(m.X, m.Y)
	case 2:
		u.openMenu(m.X, m.Y) // context menu of the line, anchored at the click
	}
}

// sideStep goes to the previous (d < 0) or the next (d > 0) window of the
// sidebar as it is drawn — the wheel over the panel (follow-mouse). It never
// opens a window: a notch must cost no network. In chat mode the steps are
// therefore only the rows whose chat already has a window; a section header
// carries no chat, a folded row is not drawn any more, and a chat never opened
// is walked past; a search window on that chat is not a step either (ForChat
// skips them, as openChat does). In windows mode the steps are the drawn
// windows (/net filter, F7 sort). The ends clamp, and a current window that is not one of
// the steps has the wheel enter the list by the end it comes from. goTo calls
// sideReveal: the list follows on its own.
func (u *UI) sideStep(d int) {
	var wins []int
	if u.side == sideWindows {
		wins = slices.DeleteFunc(u.sideWins(), func(i int) bool { return i < 0 }) // header lines are no step
	} else {
		for _, r := range u.sideRowList() {
			if r.chat == nil {
				continue // section header: no chat, no step
			}
			if i := u.ws.ForChat(r.chat.Key()); i >= 0 {
				wins = append(wins, i)
			}
		}
	}
	if j := stepIdx(slices.Index(wins, u.ws.Cur), d, len(wins)); j >= 0 && wins[j] != u.ws.Cur {
		u.goTo(wins[j])
	}
}

// stepIdx : rank i moved by d, bounded to [0, n-1] — clamp, never a wrap.
// i < 0 (nothing current, or the current row not in the list) enters the list
// by the end the wheel comes from. n == 0 gives -1: nothing to go to.
func stepIdx(i, d, n int) int {
	if n == 0 {
		return -1
	}
	if i < 0 {
		if d < 0 {
			return n - 1
		}
		return 0
	}
	return min(max(i+d, 0), n-1)
}

func (u *UI) sideWheel(d int) {
	var n int
	if u.side == sideWindows {
		n = len(u.sideWins())
	} else {
		n = len(u.sideRowList()) // rows, not chats: a header scrolls, a folded line is gone
	}
	u.sideScroll = max(0, min(u.sideScroll+d, max(0, n-u.sideRows())))
}

// sideReveal brings the line of the current window back into the view of the
// sidebar: called at window changes, never at a repaint.
func (u *UI) sideReveal() {
	i := -1
	switch u.side {
	case sideChats:
		if c := u.ws.Current().Chat; c != nil { // no chat: no line, never the first header
			i = slices.IndexFunc(u.sideRowList(), func(r sideRow) bool { return r.chat == c })
		}
	case sideWindows:
		i = slices.Index(u.sideWins(), u.ws.Cur) // filtered out: no line to bring back
	}
	if i >= 0 {
		u.sideShow(i)
	}
}

// sideShow scrolls the sidebar list so that its line i is in view.
func (u *UI) sideShow(i int) { u.sideScroll = followTop(u.sideScroll, i, u.sideRows()) }

// sideClick opens the window of the line y of the sidebar; the last line of
// the chat mode opens "new chat".
func (u *UI) sideClick(x, y int) {
	if y < 0 || y >= u.t.Rows {
		return
	}
	if u.side == sideChats && y == u.t.Rows-1 {
		u.openNewChat()
		return
	}
	if y < sideHdr { // header: the title line cycles the sort, in both modes; its ⊟ splits the windows
		if y != 0 {
			return
		}
		if col := sideIconCol(u.side, u.cfg.SidebarSort); u.side == sideWindows && x >= col && x < col+render.Width(sideIcon) {
			u.toggleSplit()
			return
		}
		u.cycleSort()
		return
	}
	switch u.side {
	case sideChats:
		switch r, ok := u.sideRowIn(u.sideRowList(), y); {
		case !ok:
		case r.chat != nil:
			u.sideDone() // a pick, like Enter: the keyboard goes back to the input line
			u.openChat(r.chat)
		default:
			u.sideDone()        // the filter draws every section open: the fold shows once it ends
			u.sideToggle(r.sec) // header line: it folds its section, it opens nothing
		}
	case sideWindows:
		wins := u.sideWins()
		if i := sideOffset(len(wins), u.sideRows(), u.sideScroll) + y - sideHdr; i < len(wins) && wins[i] >= 0 {
			u.sideDone()
			u.goTo(wins[i])
		}
	}
}

// sideChatAt gives the chat carried by the line y of the sidebar, nil when it
// carries none (empty line, "+ new message" line, unbound window, hidden sidebar).
func (u *UI) sideChatAt(y int) *model.Chat {
	var rows []sideRow
	if u.side == sideChats { // the windows mode reads its own list
		rows = u.sideRowList()
	}
	return u.sideChatIn(rows, y)
}

// sideRowIn gives the row drawn on the screen line y, ok=false when the line
// carries none (panel header, empty line, "+ new message" line, window mode).
func (u *UI) sideRowIn(rows []sideRow, y int) (sideRow, bool) {
	y -= sideHdr // screen row -> list line
	if u.side != sideChats || y < 0 || y >= u.sideRows() {
		return sideRow{}, false
	}
	if i := sideOffset(len(rows), u.sideRows(), u.sideScroll) + y; i < len(rows) {
		return rows[i], true
	}
	return sideRow{}, false
}

// sideChatIn : same, on the rows of the sidebar already built. draw() holds
// them and would otherwise sort the whole list again on every avatar line. A
// section header carries no chat.
func (u *UI) sideChatIn(rows []sideRow, y int) *model.Chat {
	if u.side == sideChats {
		r, ok := u.sideRowIn(rows, y)
		if !ok {
			return nil
		}
		return r.chat
	}
	y -= sideHdr // screen row -> list line
	if u.side != sideWindows || y < 0 || y >= u.sideRows() {
		return nil
	}
	wins := u.sideWins()
	if i := sideOffset(len(wins), u.sideRows(), u.sideScroll) + y; i < len(wins) && wins[i] >= 0 {
		return u.ws.List[wins[i]].Chat
	}
	return nil
}
