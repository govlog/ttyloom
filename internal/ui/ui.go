// Package ui : ircii engine. Only one goroutine touches the state.
package ui

import (
	"context"
	"fmt"
	"image"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/govlog/ttyloom/internal/cache"
	"github.com/govlog/ttyloom/internal/config"
	"github.com/govlog/ttyloom/internal/hook"
	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/media"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/module"
	"github.com/govlog/ttyloom/internal/render"
	"github.com/govlog/ttyloom/internal/spell"
	"github.com/govlog/ttyloom/internal/term"
	"github.com/govlog/ttyloom/internal/theme"
	"github.com/govlog/ttyloom/internal/update"
)

type typing struct {
	who   string
	until time.Time
}

type placed struct {
	row  int
	pid  uint32 // kitty placement: line+1 inline, hoverPID on top
	img  *render.Img
	crop image.Rectangle // zoomed preview: source sub-rectangle, empty elsewhere
}

type UI struct {
	ctx       context.Context
	jumpShown bool // pill "↓ last message" drawn by the last repaint (jump.go)
	cancel    context.CancelFunc
	t         *term.Term
	cfg       *config.Config
	th        theme.Theme
	build     update.Build // what this binary was built from (banner, update check)
	intro     *introRun    // the demo of the start while it plays (intro.go)
	lastInput time.Time    // last key, click, wheel or paste: the screensaver counts from it
	saverFrom time.Time    // lastInput when the screensaver last started: once per idle spell
	focusSeen bool         // the terminal reports the focus (a FocusIn or FocusOut came)
	focusOut  bool         // ... and the last report was FocusOut: the terminal is hidden
	// prevRows, prevPics, prevTrail : what the last frame put on the screen,
	// by row (paint); nil after repaint, so the next frame goes whole.
	prevRows  map[int]string
	prevPics  []cellPic
	prevTrail string
	prevGfx   string                        // kitty commands of the last frame (paint); sent again with a whole frame only
	pics      map[picKey]string             // sixel or file of the pictures shown in the cells (picOf)
	picDir    string                        // private directory of the files of Terminology, made at first use
	picN      int                           // last file number there
	picBytes  int                           // size of the files there (tmpfs: memory)
	picBusy   map[picKey]bool               // pictures being made outside the loop (picStart)
	picSem    chan struct{}                 // lanes of those, picSlots
	picRuns   sync.WaitGroup                // the same, for a test to wait on
	alertNext *alertNote                    // hot message waiting for its bell and notification (alert)
	alertAt   time.Time                     // last bell and notification given
	sgrs      map[theme.Style]string        // SGR sequence of each style drawn (sgr)
	nets      map[string]model.Backend      // network name → live backend (started, not stopped)
	netList   []string                      // configured networks, sorted: the ones /<net> login can start
	launch    model.Launcher                // builds and runs one of them, given by Run
	mods      []module.Module               // the network modules
	envs      chan model.Envelope           // the events of the backends, stamped with their network
	netCancel map[string]context.CancelFunc // ends the Run of a live network (/<net> logout)
	netCtx    map[string]context.Context
	events    chan model.Event
	ws        *Windows
	agg       *Window // aggregated view of window 0: never in ws.List
	aggregate bool    // window 0 shows the aggregate (Alt+A)
	debug     *Window // internal log (backend WARN/ERROR, panics): never in ws.List
	showDebug bool    // window 0 shows the log (/debug), with no saving
	// cycleHome : window left by the first Ctrl+X of a last_unread tour, taken
	// back once nothing is unread any more (nil outside a tour).
	cycleHome   *Window
	ed          Editor
	chats       map[model.ChatKey]*model.Chat
	chatList    []*model.Chat
	aliases     map[model.ChatKey]string // local names (/rename), saved in aliases.toml
	lookups     map[uint64]*lookup
	lookupID    uint64
	prompt      *model.EvAuthPrompt
	promptNet   string // network that asked u.prompt: its stop takes the prompt away
	authPending []authPrompt
	authQR      map[string]model.EvQR
	authDraft   *Editor
	authWindow  *Window
	authDebug   bool
	// authClosed : a prompt closed with typed text and no submit at this time
	// (authDone); authGuard drops the next keys for a moment.
	authClosed time.Time
	qr         *qrBox // QR code login running: passive overlay
	// self : identity of the account per network (EvReady). Zero value while
	// the network has not answered yet — id 0 owns nothing, name empty, not a
	// bot, which is what the interface showed before any connection.
	self      map[string]selfInfo
	accountID map[string]int64
	away      map[string]string // away message set by /away, per network
	images    string            // effective mode: kitty | halfblock | off
	// cellWait : the mode fell back to half blocks only because the cell size
	// is not known yet. Some terminals give it neither in the answer to
	// CSI 16 t nor in the pixels of TIOCGWINSZ before the window is really
	// laid out, which is the very first start in a new window: the wanted
	// mode is taken back at the first size that carries the cell.
	cellWait   bool
	typing     map[model.ChatKey]typing
	lastTyping map[model.ChatKey]time.Time // chat → last typing signal sent (throttle 5 s)
	// presence and avatars are keyed by peer, not by chat: user ids collide
	// between networks just like chat ids, so the ChatKey there carries the net
	// and the id of the peer.
	presence   map[model.ChatKey]string       // peer → online, seen yesterday… (status bar)
	avatars    map[model.ChatKey]*model.Media // peer → avatar; nil = no photo
	partsCache map[model.ChatKey]partsEntry   // members per chat, valid for 5 min
	kittyID    uint32                         // last kitty id given out; it never goes back down
	veils      [][2]uint32                    // kitty ids of the veils of the demo, two per picture (placeVeils)
	veilFlip   int                            // which of the two the frame places
	kittyLRU   lru                            // images alive in the terminal, cap kitty_images
	framesLRU  lru                            // media holding decoded frames, least recently shown first (framesBudget)
	kplaced    map[kplace]bool                // kitty placements on the screen (frame before), for the diff
	kittyOld   []uint32                       // ids made stale by a new decoding, freed at the end of the frame
	tmpID      int64
	conn       map[string]bool // connection state per network, keyed like u.self
	focused    bool            // terminal in front (CSI ?1004): otherwise the read is put off
	blurAt     time.Time       // focus lost at, while not away yet (see awayTick); zero otherwise
	pulse      bool            // phase of the hot-window pulse (tick), one second in two
	placed     []placed
	hits       []rowHit            // map of the clicks of the message area, made again at each draw
	drag       dragMode            // drag running: scrollbar or text selection
	selA, selB selPos              // text selection drag: press cell and pointer cell; selB.item nil = not moved yet (click)
	selX, selY int                 // last pointer cell of the drag, on screen: the tick scrolls while it sits on an edge row
	hover      *Item               // message under the pointer (hover), window shown
	hoverBtn   render.Hot          // the pointer on the bot buttons of hover, or on the ▶ or the wave of its media: no background, the button or the ▶ under it lit alone
	zone       zone                // area under the pointer: what the wheel acts on (follow-mouse)
	barShown   bool                // the last frame drew a scrollbar, which the zone colours
	who        *whoBox             // hover popup: who read (tick) or who reacted
	whoCache   map[whoKey]whoEntry // its answers, valid whoTTL
	lastClick  struct {            // last left button press on a message, double click detection
		item *Item
		at   time.Time
	}
	// fileNext : what to do with the file of a media once it is downloaded (withFile).
	fileNext map[*model.Media]func(*model.Media)
	fulls    map[*model.Media]bool // larger variants (Media.Full) being downloaded: no line shows them
	// dls : the downloads on their way (fetch); refs, refreshed : the media
	// waiting for a fresh Telegram reference, the ones already asked once (refetch).
	dls       map[*model.Media]dlOf
	refs      map[model.ChatKey][]refAsk
	refreshed map[*model.Media]bool
	// decodes : decoding running per media, to be ended when nobody waits for
	// it any more ("s", window closed, media freed, preview closed).
	decodes     map[*model.Media]context.CancelFunc
	decodeSlots chan struct{}
	clock       string
	flashMsg    string                  // temporary message of the status bar (copy)
	flashUntil  time.Time               // end of the display of flashMsg
	flashErr    bool                    // flashMsg in the error colour (a failed press)
	flashURL    string                  // link of flashMsg (a bot's answer): the terminal opens it on a click, never ttyloom
	pressing    map[pressKey]time.Time  // bot buttons waiting for their answer, since (buttons.go)
	checks      map[msgKey][]bool       // boxes of a multiple-choice poll checked and not sent yet, by rank (poll.go)
	kbHidden    map[model.ChatKey]bool  // keyboard panels of bots hidden ([⌨], a single-use key pressed), by chat (botkb.go)
	kbTop       int                     // first line of the keyboard panel shown: the wheel scrolls it
	kbDrawn     []rowHit                // lines of the keyboard panel of the last frame, for the mouse
	kbHot       render.Hot              // key of the keyboard panel under the pointer, lit (kbHotAt)
	pager       *pager                  // page waiting to be shown, only one at a time
	pasteAsk    string                  // multiline paste waiting for a decision (e/c/a)
	pasteAt     time.Time               // when pasteAsk opened (typedAhead)
	pasteIns    bool                    // pasteAsk in the expanded editor: the choice inserts, it never sends
	multi       bool                    // expanded input zone (/set multiline + Shift+Enter)
	sendAsk     *sendAsk                // pasted image waiting for a decision (e/l/a)
	selShow     bool                    // next draw: move the view to the selected message
	edit        *Item                   // message being edited (the input carries its text)
	editText    string                  // text of the last edit sent, taken back when it fails
	reply       *Item                   // message the next input answers
	ask         *confirm                // confirmation (y/n) waiting: delete, block…
	menu        *ctxMenu                // context menu of the sidebar (right click): it takes everything
	parts       *partsBox               // member box shown (F3), nil = nothing to show
	pop         *popBox                 // @… or :… box above the input, nil = closed
	cmdAlias    map[string]string       // /alias: name → text it runs (commands.toml)
	popMute     int                     // 1+start of the @ or :word muted by Esc; 0 = none
	completion  *completionState        // repeated Tab on the current input
	spell       spellChecker            // nil = off (config, error, or nospell build)
	spellText   string                  // input of the last spell scan
	spellCache  []spell.Range           // its wrong words
	spellFix    *spellFixBox            // correction box (Ctrl+R or right click)
	inMap       inputMap                // input geometry of the last frame (mouse)
	partsOn     bool                    // box asked for: it follows the shown window
	picker      *picker                 // emoji picker open: it takes every key
	themePick   *themePicker            // theme picker open: it takes every key
	reactList   map[string][]string     // reactions the account can use per network (EvReactionsList)
	reactTop    map[string][]string     // reactions the account uses most per network (EvReactionsTop)
	viewer      *viewer                 // full screen preview open: it takes every key
	search      *searchState            // Ctrl+F search running in the shown window
	gsearch     *globalSearch           // 2nd Ctrl+F: overlay of the server results, it takes everything
	newChat     *newChatBox             // "new chat" overlay: it takes everything
	form        *formBox                // form overlay (/irc add): it takes everything
	hub         *hubBox                 // hub "Networks" open: it takes everything but its page (form)
	hubReturn   map[string]bool         // networks started from the hub: it comes back at their EvReady or EvStopped
	gifs        *gifBox                 // GIF box (Ctrl+G): it takes everything
	stickers    *stickerBox             // its Stickers tab (Tab, /sticker)
	mbox        *mediaBox               // media browser (Ctrl+M): it takes everything
	files       *filesBox               // file browser (Ctrl+D): it takes everything but the menu of a file
	fileRuns    sync.WaitGroup          // its reading of the disk, for a test to wait on
	customs     map[string]*model.Media // images of the custom emojis, by URL, kept for the session (customs.go)
	gridOrphan  map[*model.Media]bool   // pictures of a closed GIF box or media browser whose download still comes
	contacts    []*model.Chat           // contacts of the account (contacts.getContacts), source of the overlay
	gotContacts bool                    // contacts already asked for: once per session
	jump        struct {                // message to join at the next history (global result)
		chat  model.ChatKey
		msgID int
		glow  bool // lit for a moment (glowOn) rather than selected
	}
	glow struct { // a message lit for a moment, with the look of the selection
		w     *Window
		it    *Item
		until time.Time
		show  bool // next draw: the view moves to it
	}
	glowNext *Window // its recent page lights its first unread message (actGo)
	// netFilter : network the sidebar and the aggregate are cut to (/net),
	// "" = all. Always empty with a single backend.
	netFilter string
	// tabLast : last window shown per network — where a tab comes back to.
	tabLast map[string]*Window
	// tabHits : column range of each tab of the bar, made again at each repaint.
	tabHits    []tabHit
	actHits    []actHit                  // same for each window of [Act: …], and for the two keys of the sound held (⏸ or ▶, ■)
	side       sideMode                  // sidebar (F2)
	sideW      int                       // width of its content (sidebar_width, drag of the bar)
	sideScroll int                       // first entry shown in the sidebar
	sideHov    int                       // list line of the sidebar under the pointer, counted from 1; 0 = none
	hide       sideHide                  // auto-hide of the sidebar: its slide and its delay (autohide.go)
	folded     map[string]bool           // folded sidebar sections, by key (sidebar.toml); nil = no section
	muted      map[model.ChatKey]bool    // chats with no bell nor notification (muted.toml)
	mutedSecs  map[string]bool           // sections muted as a whole, by key (muted.toml)
	notes      map[noteKey]string        // local note per chat and account (/note), saved in notes.toml
	noteAcct   map[string]int64          // per network, the account whose notes show (noteKey); none: not known yet
	pins       map[model.ChatKey]pinInfo // newest pinned message known per chat (EvPinned)
	marquee    marqueeState              // scrolling title of the current sidebar line
	find       sideFind                  // typing in the sidebar: keyboard, filter, cursor
	lastChat   model.ChatKey             // chat left at the last exit (last.toml), until its network lists its chats
	// dialogsSeen : networks whose first chat list has come. It fires the
	// once-per-session triggers (automatic opening, sync) per network, and not
	// once for the whole session.
	dialogsSeen  map[string]bool
	caches       map[string]*cache.Cache // one disk cache per network, empty: cache off (cache = false)
	cacheSelf    map[string]int64        // per network, account that wrote the cache read at start
	cached       map[model.ChatKey]bool
	dirty        map[model.ChatKey]bool
	dialogsDirty bool
	// bgWait : the cache writes in flight (bg). Waiting on it is what lets a
	// test read back what a write left, instead of racing it.
	bgWait    sync.WaitGroup
	bgTail    chan struct{}
	flushed   time.Time     // last write of the cache
	syncQueue []*model.Chat // chats left to sync
	syncCur   *model.Chat   // step in flight (nil: none)
	syncTotal int           // size of the queue at the start, for the progress
	syncNew   int           // messages brought back by the sync

	hooks     []hook.Hook          // hooks.toml (hooks.go)
	hookStats map[string]*hookStat // their counters, by name
	// hookWait : the hook runs in flight. Waiting on it is what lets a test
	// read what a run left, as bgWait does for the cache.
	hookWait sync.WaitGroup

	// botMenus : the menu of commands of the bot of a private chat, by chat
	// (EvBotMenu, botkb.go).
	botMenus map[model.ChatKey]model.EvBotMenu

	// audio : the sound held, playing or paused, nil with none: one at a time
	// (audio.go). audioGen : the gen of the last one started. waveTried : the
	// sounds whose wave was asked of ffmpeg, once each. waveSlots : the lanes
	// of these decodes, two at a time (showWave).
	audio     *audioPlay
	audioGen  int
	waveTried map[*model.Media]bool
	waveSlots chan struct{}
	// audioLive : the players, each from the launch of its start to its done
	// report: the end of Run waits for them (audioQuit). audioRuns : the
	// starts of a player and the decodes of a wave in flight, for a test to
	// wait on, as hookWait.
	audioLive sync.WaitGroup
	audioRuns sync.WaitGroup

	// dispatchNet : network of the envelope being dispatched. The events that
	// name a chat by a bare id read it back. UI goroutine only.
	dispatchNet string
}

// Run drives the UI. netList names the configured networks, launch starts one
// of them (at start here, then on /<net> login); caches are keyed by network
// name and events carries the envelopes of every backend, fanned in by main.
func Run(ctx context.Context, cancel context.CancelFunc, t *term.Term, cfg *config.Config, th theme.Theme, build update.Build, mods ...module.Module) error {
	u := newUI(ctx, cancel, t, cfg, th, mods)
	u.build = build
	u.status0(i18n.T("banner_build", build.Version, build.ID()))
	if cfg.UpdateCheck {
		u.checkUpdate(false)
	}
	// Exit (/quit, Ctrl+C, end of the terminal): the cache goes to the disk
	// before main gives the terminal back.
	defer u.flushCache(true)
	defer u.saveLast() // the chat shown comes back at the next start
	defer u.dropPics(true)
	defer u.audioQuit() // runs first: the sound stops at once, and no player lives on after ttyloom
	u.lastInput = time.Now()
	if cfg.Intro {
		u.introStart(time.Now())
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case k, ok := <-t.Keys():
			if !ok {
				return nil
			}
			u.noteInput(k, time.Now())
			if u.intro != nil && u.introKey(k, time.Now()) {
				break // the demo's key: never typed
			}
			switch {
			case k.Code == term.Mouse && (k.Mouse.Motion || !k.Mouse.Press) && u.drag == dragNone:
				// Dropped by key(): only a hover, popup or zone change is worth a
				// repaint (?1003 sends dozens of moves per second).
				hov, who := u.hoverAt(k.Mouse.X, k.Mouse.Y), u.whoAt(k.Mouse.X, k.Mouse.Y)
				side := u.sideHoverAt(k.Mouse.X, k.Mouse.Y)                // the sidebar line under the pointer
				menu := u.menu != nil && u.menuHover(k.Mouse.X, k.Mouse.Y) // the entry follows the pointer
				grid := u.gridHover(k.Mouse.X, k.Mouse.Y)                  // the picture under the pointer plays
				if zon := u.zoneAt(k.Mouse.X, k.Mouse.Y); !k.Mouse.Motion || (!hov && !side && !who && !zon && !menu && !grid) {
					continue
				}
			case k.Code == term.Mouse && k.Mouse.Motion && k.Mouse.Button == 0 && u.drag == dragText:
				// Same rule for the selection drag: repaint only on a range
				// change.
				if !u.selDragTo(k.Mouse) {
					continue
				}
			default:
				u.key(k)
				u.popScan() // the @… or :… box follows the input
			}
		case env := <-u.envs:
			u.dispatch(env)
			u.drain()
		case ev := <-u.events:
			u.event(ev)
			u.drain()
		case <-t.Resized():
			t.Size()
			// First size that carries the cell: the mode had fallen back to half
			// blocks at start with nothing to place an image in. We take the
			// wanted mode back and decode again, the way F4 does by hand.
			if u.cellWait && t.CellW > 0 && t.CellH > 0 {
				u.applyImages(cfg.Images)
			}
			// Nothing is freed nor decoded again here: the images in place stay
			// shown, and the next frame puts them at their new position (end of
			// frame diff). When the cell size changed (zoom), draw() starts the
			// decoding again for the placed images only, the terminal stretching
			// the old ones meanwhile.
			if u.viewer != nil {
				u.viewLoad() // new box: full screen decoding again
			}
			// Width wanted bounded again to the screen: it comes back as it was
			// as soon as the room is there.
			u.sideW = clampSideW(cfg.SidebarWidth, t.Cols)
			u.clear()
		case <-tick.C:
			if !u.tick() {
				continue
			}
		case now := <-u.hideC(): // a step of the slide of the sidebar (auto-hide)
			if !u.hideTick(now) {
				continue
			}
		case now := <-u.introC():
			start := time.Now()
			u.introStep(now)
			u.draw()
			u.introPace(time.Since(start)) // what the frame cost, its write included
			continue
		}
		u.draw()
	}
}

// dispatch : sole way in for a backend event. The net of the envelope is put
// on everything the event carries, and stays readable in u.dispatchNet for
// the events that only name a chat by its id.
func (u *UI) dispatch(env model.Envelope) {
	if env.Session != nil && env.Session != u.netCtx[env.Net] {
		return
	}
	u.dispatchNet = env.Net
	u.event(stamp(env.Net, env.Ev))
}

// drain groups the bursts: everything already queued is handled before the
// next repaint, backends and UI goroutines alike.
//
// No ordering is promised between the two channels: an envelope of a backend
// and an event the UI posted to itself (evSyncTick, evFrames, evClipText…)
// come in the order select picks them. They never talk about the same thing,
// so nothing depends on it — but u.dispatchNet keeps the net of the last
// envelope through an interleaved UI event, and is only to be read inside a
// dispatch.
func (u *UI) drain() {
	// Return to input and rendering even when network events keep arriving.
	for range 256 {
		select {
		case env := <-u.envs:
			u.dispatch(env)
		case ev := <-u.events:
			u.event(ev)
		default:
			return
		}
	}
}

// net gives the backend that owns chat; nil when the chat is nil, un-stamped
// or its network is gone. Callers skip the call on nil — the old nil-tg guard
// of who.go, now at every call site.
func (u *UI) net(c *model.Chat) model.Backend {
	if c == nil {
		return nil
	}
	return u.nets[c.Net]
}

// netOf : by name, for the sites that hold a net rather than a chat (a Msg
// already stamped, u.dispatchNet).
func (u *UI) netOf(name string) model.Backend { return u.nets[name] }

// selfInfo : what EvReady told us about our account on one network.
type selfInfo struct {
	ID   int64
	Name string
	Bot  bool
}

// selfOf : our identity on net. Zero value when the network has not said who
// we are yet — id 0 owns no message and gates nothing off.
func (u *UI) selfOf(net string) selfInfo { return u.self[net] }

// selfID : our id on the network of m, for render.Opts.Self. A message of the
// aggregate or of a search result carries its network, so the mixed views read
// the right identity.
func (u *UI) selfID(m *model.Msg) int64 { return u.selfOf(m.Net).ID }

// own tells whether m is mine, on its own network.
func (u *UI) own(m *model.Msg) bool { return render.Own(m, u.selfID(m)) }

// selfName : name shown in the status bar — our name on the network of the
// chat in front. With no chat (window 0, aggregated view) the only network up
// answers for us; with several, nothing says which one, so nothing is shown.
func (u *UI) selfName(c *model.Chat) string {
	if c != nil {
		return u.selfOf(c.Net).Name
	}
	if len(u.self) == 1 {
		for _, s := range u.self {
			return s.Name
		}
	}
	return ""
}

// awayer : a backend that can mark the account away with a message (IRC
// AWAY, Discord idle + custom status). Optional: Telegram has none.
type awayer interface {
	Away(ctx context.Context, msg string)
}

// reactionReader : a backend whose server counts the reactions to my messages
// as unread until told otherwise (Telegram). Optional: the others have no such badge.
type reactionReader interface {
	ReadReactions(ctx context.Context, chat *model.Chat)
}

// mentionReader : the same for the mentions of me (Telegram), which reading
// the history does not clear.
type mentionReader interface {
	ReadMentions(ctx context.Context, chat *model.Chat)
}

// setAway keeps the away message of net ("" = back).
func (u *UI) setAway(net, msg string) {
	if u.away == nil {
		u.away = map[string]string{}
	}
	if msg == "" {
		delete(u.away, net)
		return
	}
	u.away[net] = msg
}

// awayOf : the away message of the network of c; with no chat, the one of any
// network away (name order), "" when none.
func (u *UI) awayOf(c *model.Chat) string {
	if c != nil {
		return u.away[c.Net]
	}
	if len(u.away) == 0 {
		return ""
	}
	return u.away[slices.Min(slices.Collect(maps.Keys(u.away)))]
}

// botOnly : every network that answered is a bot account. The account-level
// gates (/chats, new chat, global search) close only then: one human network
// is enough to keep them open, and nothing is closed before the first EvReady.
func (u *UI) botOnly() bool {
	for _, s := range u.self {
		if !s.Bot {
			return false
		}
	}
	return len(u.self) > 0
}

// evKey : key of a chat named by a bare id in a backend event. The net is the
// one of the envelope being dispatched — to be called from an event handler only.
func (u *UI) evKey(chatID int64) model.ChatKey {
	return model.ChatKey{Net: u.dispatchNet, ID: chatID}
}

// eachNetCap runs f on the backends that carry the capability has reads. false
// when none of them does: the caller then says net_unsupported rather than
// waiting for an answer that will never come.
func (u *UI) eachNetCap(has func(model.Caps) bool, f func(model.Backend)) bool {
	any := false
	for _, b := range u.nets {
		if has(b.Caps()) {
			f(b)
			any = true
		}
	}
	return any
}

// caps : what the network of the chat can do. Nil chat or network gone: the
// zero Caps, everything gated off.
func (u *UI) caps(c *model.Chat) model.Caps { return backendCaps(u.net(c)) }

// capsOf : same, from the net stamped on a message — a message of the
// aggregate or of a search result has no chat of the sidebar to go through.
func (u *UI) capsOf(m *model.Msg) model.Caps { return backendCaps(u.netOf(m.Net)) }

func backendCaps(b model.Backend) model.Caps {
	if b == nil {
		return model.Caps{}
	}
	return b.Caps()
}

// netUnsupported says in the current window that the network cannot do what
// was asked.
func (u *UI) netUnsupported(net string) { u.sys(i18n.T("net_unsupported", net)) }

// connStatus : status segment of the networks that are not connected, "" when
// every one of them is. A network with no EvConnected yet counts as down, as
// the single flag did before. With two backends the segment names them:
// "disconnected" alone would leave the user guessing which one dropped.
func (u *UI) connStatus() string {
	var down []string
	for _, n := range u.netNames() {
		if !u.conn[n] {
			down = append(down, n)
		}
	}
	switch {
	case len(down) == 0:
		return ""
	case u.multiNet():
		return i18n.T("status_disconnected_net", strings.Join(down, ", "))
	}
	return i18n.T("status_disconnected")
}

// startNet : /<net> login, and the start of every configured network. The
// launcher runs the token command of Discord again: a token renewed in the
// password manager is taken without a restart. A failure shows like the
// start-up error did (window 0 and the log) and nothing is started.
func (u *UI) startNet(net string) {
	if u.nets[net] != nil {
		u.sys(i18n.T("net_already_up", net))
		return
	}
	ctx, cancel := context.WithCancel(u.ctx)
	b, err := u.launch(ctx, net)
	if err != nil {
		cancel()
		u.event(model.EvLog{Level: "ERROR", Msg: err.Error()})
		u.status0(i18n.T("net_status_off", net, net)) // says how to retry
		return
	}
	u.nets[net], u.netCancel[net] = b, cancel
	if u.netCtx == nil {
		u.netCtx = map[string]context.Context{}
	}
	u.netCtx[net] = ctx
}

func (u *UI) netContext(net string) context.Context {
	if ctx := u.netCtx[net]; ctx != nil {
		return ctx
	}
	return u.ctx
}

func (u *UI) backendContext(b model.Backend) context.Context {
	for net, live := range u.nets {
		if live == b {
			return u.netContext(net)
		}
	}
	return u.ctx
}

// stopNet : /<net> logout and /<net> disconnect. With logout the account
// session ends on the server when the backend knows how (Telegram); then
// its context is cancelled either way; the backend leaves u.nets at the
// EvStopped its Run posts on the way out.
func (u *UI) stopNet(net string, logout bool) {
	b := u.nets[net]
	if b == nil {
		u.sys(i18n.T("net_not_up", net))
		return
	}
	cancel := u.netCancel[net]
	l, ok := b.(model.Logouter)
	if !ok || !logout {
		cancel()
		return
	}
	ctx := u.netContext(net)
	go func() {
		if err := l.Logout(ctx); err != nil {
			select {
			case u.events <- model.Envelope{Net: net, Session: ctx, Ev: model.EvLog{Level: "ERROR", Msg: i18n.T("net_logout_error", net, err)}}:
			case <-ctx.Done():
			}
		}
		cancel()
	}()
}

// netStatus : /<net> [status] — one line: not started, disconnected,
// connecting (no account yet: the login is in progress), or connected as X.
func (u *UI) netStatus(w *Window, net string) {
	s := u.self[net]
	switch {
	case u.nets[net] == nil:
		w.AddSys(i18n.T("net_status_off", net, net))
	case !u.conn[net]:
		w.AddSys(i18n.T("disconnected_net", net))
	case s.Name == "":
		w.AddSys(i18n.T("net_status_connecting", net))
	default:
		w.AddSys(i18n.T("net_status_up", net, s.Name))
	}
}

// netAction : /telegram and /discord — status (the default), login, logout,
// disconnect (the session is kept: login connects again without a question).
func (u *UI) netAction(w *Window, net, sub string) {
	if !slices.Contains(u.netList, net) {
		w.AddSys(i18n.T("net_unconfigured", net))
		return
	}
	switch sub {
	case "", "status":
		u.netStatus(w, net)
	case "login":
		u.startNet(net)
	case "logout":
		u.stopNet(net, true)
	case "disconnect":
		u.stopNet(net, false)
	default:
		w.AddSys(i18n.T("usage_net_cmd", net))
	}
}

// multiNet : more than one backend. Sole gate of everything the networks show
// — badge, /net filter, status segment. With a single one, nothing changes.
func (u *UI) multiNet() bool { return len(u.nets) > 1 }

// netNames : network names, sorted. Order of the /net cycle and of its completion.
func (u *UI) netNames() []string { return slices.Sorted(maps.Keys(u.nets)) }

// netShown : m passes the /net filter. No filter (the single network case
// included): everything shows.
func (u *UI) netShown(m *model.Msg) bool { return u.netFilter == "" || m.Net == u.netFilter }

// winShown : w passes the network filter — an unbound window (window 0)
// belongs to every network. The sidebar list of windows and, in tab mode, the
// window cycle read it.
func (u *UI) winShown(w *Window) bool {
	return u.netFilter == "" || w.Chat == nil || w.Chat.Net == u.netFilter
}

// tabsOn : the tab bar shows and the window cycle stays in the network of the
// tab — the option, and more than one network (one network has no tab).
func (u *UI) tabsOn() bool { return u.cfg.Tabs && u.multiNet() }

// applyNet : /net, Shift+F2, the F2 cycle of the window list. In tab mode a
// network is a tab, so the view moves to it; otherwise only the filter moves.
func (u *UI) applyNet(net string) {
	if u.tabsOn() {
		u.tabTo(net)
		return
	}
	u.setNetFilter(net)
}

// tabTo shows the tab of net ("" = all): the filter moves, and a network tab
// goes back to the window it was left on, else the first window of the
// network, else window 0. The "all" tab stays on the current window.
func (u *UI) tabTo(net string) {
	u.setNetFilter(net)
	if net == "" {
		return
	}
	target := -1
	if w := u.tabLast[net]; w != nil {
		target = slices.Index(u.ws.List, w)
	}
	if target < 0 {
		target = 0
		for i, w := range u.ws.List {
			if w.Chat != nil && w.Chat.Net == net {
				target = i
				break
			}
		}
	}
	if target != u.ws.Cur {
		u.goTo(target)
	}
}

// tabNext : F9 — turns the tab mode on when it is off (saved), then the next
// tab of the cycle all → networks in name order → all. Silent and inert with a
// single network, like Shift+F2.
func (u *UI) tabNext() {
	if !u.multiNet() {
		return
	}
	if !u.cfg.Tabs {
		u.cfg.Tabs = true
		u.saveCfg()
		u.clear() // the bar takes a line: the view changes height
	}
	u.tabTo(nextNet(u.netNames(), u.netFilter))
}

// stepWin : Alt+← / Alt+→ — the window before or after; in tab mode the ones
// of other networks are skipped (window 0 is in every tab).
func (u *UI) stepWin(dir int) {
	n := len(u.ws.List)
	for i := 1; i < n; i++ {
		j := (u.ws.Cur + dir*i + n) % n
		if !u.tabsOn() || u.winShown(u.ws.List[j]) {
			u.goTo(j)
			return
		}
	}
}

// anyHot : a window waits with a private message or a mention (the pulse only
// repaints for them).
func (u *UI) anyHot() bool {
	for _, w := range u.ws.List {
		if w.Hot {
			return true
		}
	}
	return false
}

// hotStyle : the style of a hot activity counter — the mention colour, bold,
// and the pulse phase as reverse video.
func (u *UI) hotStyle(base theme.Style) theme.Style {
	base.FG, base.Bold, base.Reverse = u.th.Color(theme.Mention), true, u.pulse
	return base
}

// setNetFilter applies /net: the sidebar and the aggregate cut to that network
// ("" = all). The aggregate carries the predicate, so its drawing, its clicks
// and its search all read the same list.
func (u *UI) setNetFilter(net string) {
	u.netFilter = net
	u.agg.Filter = nil
	if net != "" {
		u.agg.Filter = u.netShown
	}
	if !u.agg.shown(u.agg.Sel) { // the filter just hid the selected message
		u.setSel(u.agg, nil)
	}
	u.sideScroll = 0
	u.marquee = marqueeState{}
}

// nextNet gives the next value of the /net cycle: all -> names in order -> all.
func nextNet(names []string, cur string) string {
	if i := slices.Index(names, cur) + 1; i < len(names) {
		return names[i]
	}
	return ""
}

// resolveImages gives the mode drawn for the mode asked: auto takes the best
// the terminal has — kitty, sixel, Terminology —, else half blocks. Each of
// the three needs the cell size in pixels.
func (u *UI) resolveImages(mode string) string {
	has := map[string]bool{"kitty": u.t.Kitty, "sixel": u.t.Sixel, "terminology": u.t.Terminology}
	cells := u.t.CellW > 0 && u.t.CellH > 0
	switch mode {
	case "off", "halfblock":
		return mode
	case "kitty", "sixel", "terminology":
		if has[mode] && cells {
			u.cellWait = false
			return mode
		}
		u.cellWait = has[mode]
		u.status0(i18n.T("images_unavailable", mode))
		return "halfblock"
	}
	if best := u.bestImages(); best != "" && cells {
		u.cellWait = false
		return best
	}
	u.cellWait = u.bestImages() != ""
	return "halfblock"
}

// bestImages : the best picture protocol of the terminal, "" for none.
func (u *UI) bestImages() string {
	switch {
	case u.t.Kitty:
		return "kitty"
	case u.t.Sixel:
		return "sixel"
	case u.t.Terminology:
		return "terminology"
	}
	return ""
}

// nextImages gives the next mode for F4 (cycle of the resolved mode; best:
// the protocol of the terminal, "" for none). best→halfblock→off→best;
// without one: halfblock↔off.
func nextImages(cur, best string) string {
	if best == "" {
		if cur == "off" {
			return "halfblock"
		}
		return "off"
	}
	switch cur {
	case "halfblock":
		return "off"
	case "off":
		return best
	}
	return "halfblock"
}

// applyImages changes the display mode, a path shared by /set images and F4.
// v is a mode already checked (auto/kitty/halfblock/off); saving it
// (cfg.Save) is up to the caller.
func (u *UI) applyImages(v string) {
	u.cfg.Images = v
	u.images = u.resolveImages(v)
	u.reloadMedia()
	u.clear()
}

// status0 : line in window 0. AddSys goes through render.Plain, which
// neutralises the control characters: safe for remote text.
func (u *UI) status0(s string) { u.status0Lines([]string{s}) }

// status0Lines : the lines of one event in window 0, counted as a single
// activity — a 40-line MOTD is one thing that happened, not forty.
func (u *UI) status0Lines(lines []string) { u.put0(lines, false) }

// info0 : lines of window 0 nobody waits for (connected, synced, MOTD): no
// count, window 0 only shows in the plain colour (Window.Quiet).
func (u *UI) info0(lines ...string) { u.put0(lines, true) }

func (u *UI) put0(lines []string, quiet bool) {
	if len(lines) == 0 {
		return
	}
	for _, s := range lines {
		u.ws.List[0].AddSys(s)
		// The aggregated view replaces window 0: with no copy, a state message
		// (disconnection, fatal error) would not show there.
		u.agg.AddSys(s)
	}
	switch {
	case u.ws.Cur == 0:
	case quiet:
		u.ws.List[0].Quiet = true
	default:
		u.ws.List[0].Act++
	}
}

func (u *UI) sys(s string) { u.view().AddSys(s) }

// saveCfg writes the configuration; a failure shows in the current window.
// false: nothing was written.
func (u *UI) saveCfg() bool {
	if err := u.cfg.Save(); err != nil {
		u.sys(i18n.T("config_error", err))
		return false
	}
	return true
}

// flash : status bar message erased after 2 s (tick).
func (u *UI) flash(s string) {
	u.flashMsg, u.flashUntil = render.CleanLine(s), time.Now().Add(2*time.Second)
	u.flashErr, u.flashURL = false, ""
}

// repaint : the next frame is sent whole even when it looks like the last
// one — the screen carried something else (the preview, the QR box) or the
// user asks for a repair (Ctrl+L).
func (u *UI) repaint() { u.prevRows, u.prevPics, u.prevTrail = nil, nil, "" }

// view gives the shown window. In window 0, the log (/debug) wins over the
// aggregate (Alt+A).
func (u *UI) view() *Window {
	if u.ws.Cur == 0 {
		if u.showDebug {
			return u.debug
		}
		if u.aggregate {
			return u.agg
		}
	}
	return u.ws.Current()
}

// setAggregate toggles the aggregated view (Alt+A, /set aggregate); the caller saves it.
// It also closes the debug view: the two fight over window 0.
func (u *UI) setAggregate(on bool) {
	u.aggregate, u.cfg.Aggregate, u.showDebug = on, on, false
	if u.ws.Cur != 0 {
		return // the view does not change: neither the edit mode nor the selection moves
	}
	u.cancelMode()
	u.setSel(u.view(), nil)
}

// setDebug toggles the debug view of window 0 (/debug); unlike the aggregate,
// it is never saved.
func (u *UI) setDebug(on bool) {
	u.showDebug = on
	if u.ws.Cur != 0 {
		return
	}
	u.cancelMode()
	u.setSel(u.view(), nil)
}

// aggTarget gives the explicit query/join target when one is active. Without
// one, it falls back to the last message visible under the /net filter.
func (u *UI) aggTarget() *model.Chat {
	if u.agg.Target != nil {
		return u.agg.Target
	}
	for i := len(u.agg.Items) - 1; i >= 0; i-- {
		if m := u.agg.Items[i].Msg; m != nil && u.netShown(m) {
			return u.chats[m.Key()]
		}
	}
	return nil
}

// sendWin gives the window the input goes to. From the aggregate, the one of
// the chat of the last message; failing that the aggregate itself ("window not
// bound" error). An explicit query target wins over those defaults; replies
// keep the chat of the selected message. A pending lookup reports why it
// cannot send yet and returns nil.
func (u *UI) sendWin() *Window {
	w := u.view()
	if c := u.inputChat(w); c != nil {
		return u.winFor(c)
	}
	if name := u.queryPending(w); name != "" {
		w.AddSys(i18n.T("query_waiting", displayQuery(name)))
		return nil
	}
	return w
}

// winFor gives the window of the chat, opening a hidden one when there is
// none: a send receipt is routed by chat, and only that window can take it.
func (u *UI) winFor(c *model.Chat) *Window {
	if i := u.ws.ForChat(c.Key()); i >= 0 {
		return u.ws.List[i]
	}
	x := u.ws.New(true) // hidden window: Loaded stays false, the history comes at the visit
	u.bindChat(x, c)    // same reason as when a message comes: do not wipe the cache
	return x
}

// chatOf gives the chat of a message; an action (edit, delete, reaction) aims
// at the chat of the message, not at the one of the window — the aggregate has none.
func (u *UI) chatOf(m *model.Msg) *model.Chat {
	if m == nil {
		return nil
	}
	return u.chats[m.Key()]
}

// views gives every view — the windows and the aggregate, which is not in
// ws.List. The views of one chat only: viewsOf.
func (u *UI) views() []*Window { return append([]*Window{u.agg}, u.ws.List...) }

// viewsOf gives the views where a message of the chat k can show: the
// aggregate, the window of the chat and its /search results, which keep their
// Chat — with the same pointer or, when a view loaded it apart, one pointer
// per view. The sweeps of an event (read receipt, edit, reaction) go through
// it: a sweep of every window cost 10^5 comparisons and more per event with
// hundreds of windows open.
func (u *UI) viewsOf(k model.ChatKey) []*Window {
	out := []*Window{u.agg}
	for _, w := range u.ws.List {
		if w.Chat != nil && w.Chat.Key() == k {
			out = append(out, w)
		}
	}
	return out
}

// eachMsg gives, view by view (viewsOf), each item that holds a message of
// the chat k: every loaded copy of its messages, with the view that holds it.
func (u *UI) eachMsg(k model.ChatKey) iter.Seq2[*Window, *Item] {
	return func(yield func(*Window, *Item) bool) {
		for _, w := range u.viewsOf(k) {
			for _, it := range w.Items {
				if it.Msg != nil && it.Msg.Key() == k && !yield(w, it) {
					return
				}
			}
		}
	}
}

// updateShared replaces m everywhere it shows: a remote edit comes with a new
// pointer, and each view must take it. false when no view holds it.
func (u *UI) updateShared(m *model.Msg) bool {
	m.LiveAt = time.Now()
	held := false
	for _, w := range u.viewsOf(m.Key()) {
		held = w.Update(m) || held
	}
	return held
}

// touchShared does the same for a change in place (reaction, edit receipt) —
// only the cached drawing is to be made again.
func (u *UI) touchShared(m *model.Msg) {
	for _, w := range u.viewsOf(m.Key()) {
		w.Touch(m)
	}
}

// clear invalidates every drawing, and the next draw() repaints everything. No
// screen clear: ED (CSI 2 J) destroys the DATA of the kitty images (Ghostty:
// eraseDisplay complete → kitty_images.clearScreen → deleteVisiblePlacements +
// deleteIfUnused) while the ids stay on the media, and the a=p that follows
// would fail in silence (q=2). draw() covers each cell without it: message
// area, status bar and input erased line by line (\x1b[K), sidebar filled up to
// the separator, alternate screen (CSI ?1049h) already blank at opening time.
func (u *UI) clear() {
	u.repaint()
	u.zone = zoneNone // the zones moved: nothing under the pointer until it moves again
	for _, w := range u.ws.List {
		w.Invalidate()
	}
	u.agg.Invalidate()
	u.debug.Invalidate()
}

func (u *UI) opts() render.Opts {
	cellW, cellH, maxCols, maxRows := u.cells()
	v := u.view()
	o := render.Opts{Width: u.width(), Theme: u.th, Timestamps: u.cfg.Timestamps, Seconds: u.cfg.TimestampsSeconds, Images: u.images, LinkPreviews: u.cfg.LinkPreviews,
		CellW: cellW, CellH: cellH, MaxImgCols: maxCols, MaxImgRows: maxRows, Self: u.selfID,
		Avatars: u.avatarsOn(), ShowChat: v == u.agg, ReadOutbox: u.readOutboxOf, ReadInbox: u.readInboxOf,
		ImagesHover: u.cfg.ImagesHover, Video: u.cfg.Video, ChatKind: u.chatKindOf,
		Alias: u.aliasOf, Redline: u.cfg.Redline, Caps: u.capsOf, Pressed: u.pressedBtn, Checked: u.checked}
	o.Selected = u.selMsg(v) // every view draws the shown window
	// The hover counts only for the shown window: after a window change at the
	// keyboard, the item pointed at is no longer its own (the aggregate shares
	// the *model.Msg, it would highlight the wrong message).
	if u.hover != nil && slices.Contains(v.Items, u.hover) {
		o.Hover, o.HoverBtn = u.hover.Msg, u.hoverBtn
	}
	return o
}

// optsFor gives the same options as opts(), but ShowChat/Selected are about w
// and not about the shown window — to draw a window that is not the current
// view (the read position when a background window loads, say).
func (u *UI) optsFor(w *Window) render.Opts {
	o := u.opts()
	o.ShowChat, o.Selected, o.Hover = w == u.agg, u.selMsg(w), nil
	return o
}

// selMsg : the message w draws as selected — its selection, else the one lit
// for a moment.
func (u *UI) selMsg(w *Window) *model.Msg {
	switch {
	case w.Sel != nil:
		return w.Sel.Msg
	case u.glow.it != nil && u.glow.w == w:
		return u.glow.it.Msg
	}
	return nil
}

// glowFor : how long a message reached from [Act: …] stays lit.
const glowFor = 2 * time.Second

// glowOn lights it, in w, for glowFor; the next draw moves the view to it.
func (u *UI) glowOn(w *Window, it *Item) {
	u.glow.it.Invalidate()
	u.glow.w, u.glow.it, u.glow.until, u.glow.show = w, it, time.Now().Add(glowFor), true
	it.Invalidate()
}

// land : a jump reached its message — selected, or lit for a moment.
func (u *UI) land(w *Window, it *Item, glow bool) {
	if glow {
		u.glowOn(w, it)
		return
	}
	u.setSel(w, it)
}

// firstUnread : the first message of w past its redline, nil when it is not
// in the messages loaded.
// ponytail: more unread messages than one page leaves the first one out of
// the recent page: nothing lit, the view stays on the redline. Load around
// MarkID if that ever matters.
func firstUnread(w *Window) *Item {
	if w.MarkID <= 0 {
		return nil
	}
	for _, it := range w.Items {
		if it.Msg != nil && !it.part && w.shown(it) && it.Msg.ID > w.MarkID && !it.Msg.Out {
			return it
		}
	}
	return nil
}

// actGo : a click on a window of [Act: …]. The window comes, settled on what
// waits there and lit for a moment: the message that got a reaction (goTo),
// else the first unread one — read once shown, as any visit does.
func (u *UI) actGo(w *Window) {
	i := slices.Index(u.ws.List, w)
	if i < 0 {
		return
	}
	reacted := w.Chat != nil && w.Search == "" && w.Chat.ReactedMsg != 0
	u.goTo(i)
	if reacted || u.ws.Current() != w {
		return
	}
	if it := firstUnread(w); it != nil {
		u.glowOn(w, it)
	}
	if w.Loading { // the recent page lights it, or lights it again (Merge may change the items)
		u.glowNext = w
	}
}

// chatKindOf gives the kind of the chat of a message, for render.Opts.ChatKind
// (avatar fallback in a private chat). Unknown chat: ChatGroup, with no bad
// effect (no fallback).
func (u *UI) chatKindOf(m *model.Msg) model.ChatKind {
	if c := u.chatOf(m); c != nil {
		return c.Kind
	}
	return model.ChatGroup
}

// readOutboxOf gives the last of my messages read in the chat of the message
// (✓✓ tick). Per chat and not per window: the aggregated view mixes several.
func (u *UI) readOutboxOf(m *model.Msg) int {
	if c := u.chatOf(m); c != nil {
		return c.ReadOutboxMaxID
	}
	return 0
}

// readInboxOf gives the last received message I read in the chat of the
// message (tick on the messages of other people).
func (u *UI) readInboxOf(m *model.Msg) int {
	if c := u.chatOf(m); c != nil {
		return c.ReadInboxMaxID
	}
	return 0
}

func (u *UI) cells() (cellW, cellH, maxCols, maxRows int) {
	cellW, cellH = 1, 2
	if pixelMode(u.images) {
		cellW, cellH = u.t.CellW, u.t.CellH
	}
	// areaRows, not viewRows: an image keeps its size when the keyboard panel
	// of a bot shows or hides.
	return cellW, cellH, min(60, u.width()-8), max(u.areaRows()*40/100, 3)
}

// --- events ---

// isDebugLog tells whether an EvLog is to stay debug-only (never in window 0).
// The rule kept: the level — WARN/DEBUG/INFO (with the backend "unknown peer"
// flood) matter only for the full log; ERROR stays shown in window 0 (direct
// result of a user action: delete, reaction…), besides the log. Every EvLog
// lands in u.debug whatever the level.
func isDebugLog(ev model.Event) bool {
	e, ok := ev.(model.EvLog)
	return ok && e.Level != "ERROR"
}

func (u *UI) event(ev model.Event) {
	if e, ok := ev.(model.EvLog); ok {
		u.debug.AddSys(e.Level + " " + e.Msg) // full log, never Act
		if !isDebugLog(ev) {                  // ERROR: also shown in window 0, as before
			u.status0(e.Level + " " + e.Msg)
		}
		return
	}
	switch e := ev.(type) {
	case evDo:
		e.f()
	case model.Envelope:
		u.dispatch(e)
	case model.EvLines:
		u.lines(e)
	case model.EvAuthPrompt:
		u.authStart(u.dispatchNet, e)
	case model.EvQR:
		u.authShowQR(u.dispatchNet, e)
	case model.EvQRDone:
		u.authDone(u.dispatchNet)
	case model.EvReady:
		net := u.dispatchNet
		old := u.accountID[net]
		if old == 0 {
			old = u.cacheSelf[net]
		}
		// Not on a network without server history (IRC): its id is the nick
		// of the moment, not an account, and its cache is the only copy.
		if old != 0 && old != e.SelfID && backendCaps(u.netOf(net)).History {
			u.dropCache(net)
		}
		if u.accountID == nil {
			u.accountID = map[string]int64{}
		}
		u.accountID[net] = e.SelfID
		u.self[net] = selfInfo{ID: e.SelfID, Name: render.CleanLine(e.SelfName), Bot: e.Bot}
		u.attachNotes(net, e.SelfID)
		if b, ok := u.nets[net].(model.ChatIDer); ok {
			u.rekeyChats(net, b.ChatID)
		}
		u.info0(i18n.T("connected_as", e.SelfName))
		// Only the cache of THAT network: another one keeps the account that
		// wrote it, and its history with it.
		if e.Bot {
			u.info0(i18n.T("bot_mode_notice"))
		} else if b := u.netOf(net); b != nil {
			// Not a broadcast although the call is account-level: EvReady is
			// per network, and each one asks for its own dialogs when it comes
			// up. A call to every backend would ask one not connected yet.
			b.LoadDialogs(u.backendContext(b))
		}
		u.hubBack(net)
	case model.EvSelfName:
		s := u.self[u.dispatchNet]
		s.Name = render.CleanLine(e.Name)
		u.self[u.dispatchNet] = s
	case model.EvConnected:
		u.conn[u.dispatchNet] = true
		// Nothing promises the gateway replays what came while it was down
		// (Discord after a sleep of the laptop opens a fresh session): every
		// loaded window of the network reads its recent page again, the
		// current one now, the others at their next visit. Merge inserts new messages
		// and refreshes the messages already there.
		for _, w := range u.ws.List {
			if w.Chat == nil || w.Chat.Net != u.dispatchNet || w.Search != "" || !w.Loaded {
				continue
			}
			w.Loaded = false
			if w == u.view() && !w.Loading && !u.selfOf(w.Chat.Net).Bot {
				u.loadHistory(w, 0)
			}
		}
	case model.EvDisconnected:
		u.conn[u.dispatchNet] = false
		// Quiet: the gateway drops at every sleep of the laptop, and the
		// status bar says "disconnected" live (connStatus). The line stays in
		// window 0 for the record; a network that stops counts (EvStopped).
		if u.multiNet() { // with two networks, "disconnected" alone says nothing
			u.info0(i18n.T("disconnected_net", u.dispatchNet))
			return
		}
		u.info0(i18n.T("disconnected"))
	case model.EvStopped:
		// Run is over, on its own or after /<net> logout: the network leaves
		// the live map (every call site treats a missing one as gone) and
		// /<net> login may start it again.
		net := u.dispatchNet
		if c := u.netCancel[net]; c != nil {
			c() // Run ended on its own: frees the forwarder of its events
		}
		delete(u.nets, net)
		delete(u.netCancel, net)
		delete(u.netCtx, net)
		u.clearNetWork(net)
		delete(u.self, net)
		delete(u.away, net)
		delete(u.dialogsSeen, net) // the next login auto-opens and syncs again
		u.conn[net] = false
		u.authDone(net)
		u.hubBack(net) // before the return of an error: a failed start brings it back too
		if e.Err != "" {
			u.status0(i18n.T("net_stopped_error", net, e.Err, net))
			u.goTo(0)
			return
		}
		u.status0(i18n.T("net_stopped", net))
	case model.EvDialogs:
		if e.Err != "" {
			u.status0(i18n.T("dialogs_error", e.Err))
			return
		}
		fresh := make([]*model.Chat, 0, len(e.Chats))
		for _, c := range e.Chats {
			r := u.remember(c)
			if c.UnreadReactions && r.LastReaction == "" {
				r.LastReaction = genericReaction // the list says there are some, not which
			}
			fresh = append(fresh, r)
		}
		u.chatList = mergeDialogs(u.chatList, fresh)
		net := u.dispatchNet
		if e.Complete {
			u.pruneChats(net, fresh, e.Started)
		}
		u.info0(i18n.T("chats_count", len(u.chatList)))
		// Automatic opening and sync fire once per network, at ITS first chat
		// list: a network that comes up late must still get them.
		first := !u.dialogsSeen[net]
		u.dialogsSeen[net] = true
		if first {
			u.autoOpen(net)
			u.restoreLast(net)
		}
		u.saveDialogs()
		if first {
			u.syncStart(net)
		}
	case model.EvNewMessage:
		u.newMessage(e)
	case model.EvSearch:
		u.searchResult(e)
	case model.EvSearchGlobal:
		u.searchGlobalResult(e)
	case model.EvContacts:
		u.contactsList(e)
	case model.EvContactsFound:
		u.contactsFound(e)
	case model.EvGifs:
		u.gifsResult(e)
	case model.EvStickers:
		u.stickersLoaded(e)
	case model.EvStickerPack:
		u.stickerPack(e)
	case model.EvStickerSearch:
		u.stickerSearch(e)
	case model.EvMedia:
		u.mediaResult(e)
	case model.EvEditMessage:
		u.unpress(e.Msg.Key(), e.Msg.ID) // a bot changed its message: none of its buttons waits any more
		if i := u.ws.ForChat(e.Msg.Key()); i >= 0 {
			m := e.Msg
			m.LiveAt = time.Now()
			if c := u.chats[m.Key()]; c != nil {
				m.ChatLabel = c.Title
			}
			// Never Upsert: Discord also updates old messages (a link unfurled
			// again, a thread under it), and one no view holds would show up as
			// a new line at the bottom of the window.
			if u.updateShared(&m) {
				u.autoMedia(&m, false)
				u.markDirty(m.Key())
			}
		}
	case model.EvQuote:
		u.quoted(e)
	case model.EvDeleted:
		// A global delete carries up to 100 ids and sweeps every window: one
		// set of the ids, and one sweep of the aggregate at the end.
		del := make(map[int]bool, len(e.IDs))
		for _, id := range e.IDs {
			del[id] = true
		}
		u.audioDeleted(u.dispatchNet, e.ChatID, del) // by its ids: the sound of a window closed since stops too
		gone := map[*model.Msg]bool{}
		now := time.Now()
		for _, w := range u.ws.List {
			// Net first: a global delete (ChatID 0) sweeps every window, and the
			// ids of one network mean nothing in another.
			if w.Chat == nil || w.Chat.Net != u.dispatchNet {
				continue
			}
			if e.ChatID != 0 && w.Chat.ID != e.ChatID {
				continue
			}
			if w.Chat.Channel && e.ChatID == 0 {
				continue // ids of a channel: never in a global UpdateDeleteMessages
			}
			found := false
			for _, it := range w.Items {
				if it.Msg != nil && del[it.Msg.ID] {
					it.Msg.Deleted, it.lines = true, nil
					it.Msg.LiveAt = now
					gone[it.Msg], found = true, true
				}
			}
			if found {
				u.markDirty(w.Chat.Key())
			}
		}
		if len(gone) > 0 {
			for _, it := range u.agg.Items { // the aggregate shares the *model.Msg
				if gone[it.Msg] {
					it.lines = nil
				}
			}
		}
	case model.EvTyping:
		u.typing[u.evKey(e.ChatID)] = typing{e.Who, time.Now().Add(6 * time.Second)}
	case model.EvPresence:
		u.presence[u.evKey(e.UserID)] = e.Status
	case model.EvParticipants:
		u.participants(e)
	case model.EvChatGone:
		u.chatGone(u.evKey(e.ChatID))
	case model.EvWhois:
		u.whois(e)
	case model.EvHistory:
		if e.Since {
			u.syncHistory(e)
			return
		}
		u.history(e)
	case evSyncTick:
		u.syncNext()
	case model.EvEdited:
		u.edited(e)
	case model.EvReactions:
		u.reactions(e)
	case model.EvPinned:
		u.pinned(e)
	case model.EvReactionsList:
		u.reactList[u.dispatchNet] = baseAll(e.Emojis)
	case model.EvReactionsTop:
		u.reactTop[u.dispatchNet] = e.Emojis
	case model.EvChatReactions:
		if c := u.chats[u.evKey(e.ChatID)]; c != nil {
			c.Reactions = baseAll(e.Emojis) // nil = no restriction left
			if e.None {
				c.Reactions = []string{}
			}
		}
	case model.EvReactionFailed:
		u.reactFailed(u.evKey(e.ChatID), e)
	case model.EvAnswer:
		u.answer(e)
	case model.EvPoll:
		u.pollUpdate(e)
	case model.EvBotMenu:
		u.botMenu(e)
	case model.EvInfo:
		u.info(e)
	case model.EvWho:
		u.whoEv(e)
	case model.EvReadOutbox:
		u.readOutbox(u.chats[u.evKey(e.ChatID)], e.MaxID)
	case model.EvReadInbox:
		u.readInbox(u.chats[u.evKey(e.ChatID)], e.MaxID, e.Unread, e.HasUnread)
	case model.EvSent:
		u.sent(e)
	case model.EvChat:
		u.chatResolved(e)
	case model.EvDownloaded:
		u.downloaded(e)
	case model.EvDownloadProgress:
		u.downloadProgress(e)
	case evFrames:
		u.framesLoaded(e)
	case evPlayed:
		u.played(e)
	case evAudioStart:
		u.audioStarted(e)
	case evAudio:
		u.audioReport(e)
	case evWave:
		u.waveDone(e)
	case model.EvUpload:
		u.flash(e.Text)
	case evClipImage:
		u.clipImage(e)
	case evClipText:
		if u.prompt == nil {
			u.pasteText(u.view(), normalizePaste(e.Text))
		}
	case evFlash:
		u.flash(e.Text)
	case evPic:
		u.picKeep(e)
	case evFiles:
		u.filesLoaded(e)
	case evHook:
		u.hookDone(e)
	case evUpdate:
		u.updateDone(e)
	}
}

// remember keeps only one *Chat per id (the windows point at it).
func (u *UI) remember(c *model.Chat) *model.Chat {
	if old := u.chats[c.Key()]; old != nil {
		// Never ID nor Peer: the windows and the running RPCs point at them.
		old.Title, old.Username, old.Kind, old.Group = c.Title, c.Username, c.Kind, c.Group
		old.Pinned, old.Channel, old.Undeletable, old.Bot = c.Pinned, c.Channel, c.Undeletable, c.Bot
		// max: a read update that came before the dialog list does not get
		// wiped by an older value (Unread included). A chat with no read state
		// (an IRC list, a /query resolve, a Discord channel never opened) says
		// 0 and 0 for lack of news: the count kept stays.
		u.readOutbox(old, c.ReadOutboxMaxID)
		u.readInbox(old, c.ReadInboxMaxID, c.Unread, c.ReadInboxMaxID != 0 || c.Unread != 0)
		old.TopMessage = max(old.TopMessage, c.TopMessage)
		old.UnreadReactions = old.UnreadReactions || c.UnreadReactions // a live reaction before the list is not wiped
		old.UnreadMentions = old.UnreadMentions || c.UnreadMentions
		if c.LastDate.After(old.LastDate) {
			old.LastDate = c.LastDate
		}
		old.PhotoLoc = c.PhotoLoc // photo refreshed; the avatar already loaded does not move
		old.Customs, old.CustomLocs = c.Customs, c.CustomLocs
		return old
	}
	u.chats[c.Key()] = c
	return c
}

// listChat brings the chat into the sidebar — and so into /chats, the cache,
// the sync and the completion. Single point of passage: dialogs of the cache,
// /query resolved, window opened (attach), incoming message. A chat only
// listed (search result, contact) stays out of the sidebar as long as it has
// neither a window nor a message.
func (u *UI) listChat(c *model.Chat) {
	if c != nil && !slices.Contains(u.chatList, c) {
		u.chatList = append(u.chatList, c)
	}
}

func (u *UI) newMessage(e model.EvNewMessage) {
	m := e.Msg
	// A notice to us opens no window (ircii): it joins the private chat with
	// its sender when that one has a window, window 0 otherwise.
	if m.Notice && e.Chat != nil && e.Chat.Kind == model.ChatUser && u.ws.ForChat(m.Key()) < 0 {
		u.status0(m.Net + ": " + m.Text)
		return
	}
	m.LiveAt = time.Now()
	chat := u.chats[m.Key()]
	if chat == nil {
		chat = u.remember(e.Chat)
	}
	// Always: the chat can be known to u.chats without being in the sidebar
	// (seen in a global search result, or in the contacts).
	u.listChat(chat)
	u.noteActivity(chat, &m)
	m.ChatLabel = chat.Title // the aggregate labels each message with its chat
	w := u.winFor(chat)
	added := w.Upsert(&m)
	if added {
		u.logMsg(w, &m)
	}
	u.agg.Upsert(&m)        // same pointer: edits, deletes and reactions follow
	hidden := hiddenMsg(&m) // /hide: never shown, so never counted nor signalled
	if added && !m.Out {
		for _, x := range u.ws.List { // a window in query on the chat (/q) shows its replies too
			if x != w && x.Target != nil && x.Target.Key() == chat.Key() && !hidden {
				x.AddEcho(&m)
			}
		}
		u.kbLive(w, &m) // the keyboard of a bot, its request for a reply
	}
	// Read on the screen: current window or aggregated view, and only when
	// the terminal has the focus — away, nobody reads.
	seen := u.seenNow(chat, &m)
	if added && m.Mentioned {
		chat.UnreadMentions = true // read on the server with the window (markRead)
	}
	if added && !m.Out && !hidden {
		// A muted chat counts its unread messages and nothing more.
		hot := (chat.Kind == model.ChatUser || u.mentioned(chat, &m)) && !u.isMuted(chat)
		if !seen { // shown and read in the aggregate too: no bell either
			w.Act++
			chat.Unread++
			if hot {
				w.Hot = true
				u.alert(chat, &m)
			}
		}
	}
	if seen {
		u.markRead(w)
	}
	u.autoMedia(&m, false)
	u.markDirty(m.Key())
	if added {
		u.runHooks(chat, &m)
	}
}

// quoted : the quote of a reply, read after it (EvQuote). Only the quote
// changes: what came since — a delete, reactions — stays.
func (u *UI) quoted(e model.EvQuote) {
	key := u.evKey(e.ChatID)
	found := false
	for _, it := range u.eachMsg(key) {
		if it.Msg.ID == e.ID && it.Msg.Reply != nil {
			q := e.Quote
			it.Msg.Reply, it.lines, found = &q, nil, true
		}
	}
	if found {
		u.markDirty(key)
	}
}

// logLine formats m for the window log: its one-line summary (text, media
// label, poll question), cleaned and on a single line; a service message as
// "*** text", with no timestamp and no name, as on the screen (render.Message).
func logLine(m *model.Msg, now time.Time) string {
	if m.Service != "" {
		return "*** " + render.CleanLine(m.Service)
	}
	return fmt.Sprintf("%s <%s> %s", now.Format("2006-01-02 15:04"), render.CleanLine(m.From), render.CleanLine(m.Summary()))
}

// logTitleRunes : readable part of a journal file name. Cut on runes, not on
// bytes: an accented title never comes out half a character.
const logTitleRunes = 40

// logName gives the journal file name of w — the head of the title, then the
// stable key of the chat (network and id). The title alone would not do: two
// long titles sharing their first characters used to write into the same file,
// silently mixing two chats in one journal. Renaming a chat still starts a new
// file, the price of a name one can read in an ls; the journals of two chats
// can no longer merge. A window bound to no chat (never logged by /log, only
// by log = true) keeps its bare name.
func logName(w *Window) string {
	title := []rune(w.Name())
	if len(title) > logTitleRunes {
		title = title[:logTitleRunes]
	}
	name := media.SafeName(string(title))
	if w.Chat == nil {
		return name + ".log"
	}
	return fmt.Sprintf("%s-%s-%d.log", name, w.Chat.Net, w.Chat.ID)
}

// logMsg adds m to the log of w when w.Log is on.
// ponytail: no cache of the file descriptor, open/close at each write — a
// logged chat stays far from the rate that would make that costly; to be
// looked at again only if the log becomes a measured bottleneck.
func (u *UI) logMsg(w *Window, m *model.Msg) {
	if !w.Log {
		return
	}
	dir := config.Expand(u.cfg.LogDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		u.status0(i18n.T("log_error", err))
		return
	}
	path := filepath.Join(dir, logName(w))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		u.status0(i18n.T("log_error", err))
		return
	}
	defer f.Close()
	if _, err := f.WriteString(logLine(m, time.Now()) + "\n"); err != nil {
		u.status0(i18n.T("log_error", err))
	}
}

// mentionsMe : @username as a whole word (case insensitive), or a mention by
// id (a SpanMention that carries a UserID, the form the Telegram clients send
// when the sender types a contact without going through their @username).
func mentionsMe(m *model.Msg, me int64, username string) bool {
	for _, e := range m.Entities {
		// UserID 0 = mention with no id (@username, hashtag): never a match,
		// not even before the self id is known.
		if e.Kind == model.SpanMention && e.UserID != 0 && e.UserID == me {
			return true
		}
	}
	return username != "" && saidWord(m.Text, "@"+username)
}

// netChats : the chats of one network, in the order of the sidebar. The
// per-network triggers (automatic opening, sync) work on that alone: a network
// that comes up late must not move the windows of the others.
func (u *UI) netChats(net string) []*model.Chat {
	out := make([]*model.Chat, 0, len(u.chatList))
	for _, c := range u.chatList {
		if c.Net == net {
			out = append(out, c)
		}
	}
	return out
}

// autoOpenChats gives the chats active for less than days days, sorted from
// the newest to the oldest. days <= 0: automatic opening off.
func autoOpenChats(chats []*model.Chat, now time.Time, days int) []*model.Chat {
	if days <= 0 {
		return nil
	}
	cutoff := now.AddDate(0, 0, -days)
	var out []*model.Chat
	for _, c := range chats {
		if !c.LastDate.Before(cutoff) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b *model.Chat) int { return b.LastDate.Compare(a.LastDate) })
	return out
}

// autoOpen pre-opens (hidden windows, with no history) the recently active
// chats, at the first chat list of the session.
func (u *UI) autoOpen(net string) {
	for _, c := range autoOpenChats(u.netChats(net), time.Now(), u.cfg.AutoOpenDays) {
		w := u.winFor(c)
		if w == u.ws.Current() {
			continue // window already visited: its counters are up to date
		}
		// The window may already exist (disk cache): its counters still come
		// from the network list, the only one up to date.
		w.Act, w.scrolledToMark = c.Unread, false
		if w.Act == 0 {
			w.Hot = false // read elsewhere: nothing hot waits any more
		}
		u.markRefresh(w)
	}
}

// jumpDone forgets the appointment set by gsOpen when it aimed at this chat:
// with no page to come, nobody would keep it any more.
func (u *UI) jumpDone(k model.ChatKey) {
	if u.jump.chat == k {
		u.jump.chat, u.jump.msgID = model.ChatKey{}, 0
	}
}

func (u *UI) history(e model.EvHistory) {
	key := u.evKey(e.ChatID)
	u.refreshRefs(key, e)
	i := u.ws.ForChat(key)
	if i < 0 {
		u.jumpDone(key) // window closed meanwhile
		return
	}
	w := u.ws.List[i]
	w.endLoad(e)
	if !e.Older || e.Err != "" { // not the page of a hole: a later page asks it again
		w.fillAsked = 0
	}
	if e.Err != "" {
		if e.Err != w.histErr {
			w.AddSys(i18n.T("history_error", e.Err))
			w.histErr = e.Err
		}
		u.jumpDone(key)
		return
	}
	w.histErr = ""
	w.dropCacheMark() // the network answered: the history is no longer the one of the disk
	ptrs := make([]*model.Msg, len(e.Msgs))
	for k := range e.Msgs {
		ptrs[k] = &e.Msgs[k]
	}
	below, gaps := 0, w.fillGaps()
	if len(ptrs) > 0 {
		below = w.heldBelow(ptrs[0].ID)
	}
	if e.Around {
		w.MergeAround(ptrs, e.Started)
	} else {
		w.Merge(ptrs, e.Started)
	}
	u.markHole(w, e, ptrs, below, gaps)
	u.markDirty(key)
	if e.Done {
		w.Full = true
	}
	// recent : page of the last messages. A page centred on a message (jump)
	// is not one: neither "loaded", nor read, nor a move to the mark —
	// which would fight the jump.
	recent := !e.Older && !e.Around
	if recent {
		w.Loaded = true
	}
	// Merge keeps shared message and media pointers. Start downloads on those
	// objects, which are the ones the windows display.
	ids := make(map[int]bool, len(ptrs))
	for _, m := range ptrs {
		ids[m.ID] = true
	}
	for _, it := range w.Items {
		if it.Msg != nil && ids[it.Msg.ID] {
			u.autoMedia(it.Msg, false)
		}
	}
	// No repaint of every window: the new items have no drawing yet, and the
	// day separators and the redline are laid out at each frame. Only the
	// messages Merge refreshed in place are drawn again, in each view that
	// shares them (aggregate, /search results).
	for _, v := range u.viewsOf(key) {
		v.syncParts() // a More changed by a reconcile in place shows in each view
		for _, it := range v.Items {
			if it.Msg != nil && ids[it.Msg.ID] && it.Msg.Key() == key {
				it.Invalidate()
			}
		}
	}
	if recent && u.focused && u.view() == w {
		u.markRead(w)
	}
	// Read position: at the first EvHistory (not a load upwards) of a window
	// with unread messages, it settles the view on the "new messages"
	// separator rather than on the very last message. Once per opening:
	// MarkID stays for the separator itself.
	if recent && w.MarkID > 0 && !w.scrolledToMark {
		w.scrolledToMark = true
		lines, _, idx := w.LineItems(u.optsFor(w))
		if idx >= 0 {
			w.Scroll, w.top = scrollTo(len(lines), idx, u.viewRows()), nil // the redline, not the row read before (anchor)
		}
	}
	if recent && u.glowNext == w {
		u.glowNext = nil
		if it := firstUnread(w); it != nil {
			u.glowOn(w, it)
		}
	}
	// Appointment of a jump (search, quote): the selection is set as soon as
	// the message is there (selShow moves the view at the next draw). Any
	// other page that leaves the window free starts the centred page again —
	// including the answer of a scroll up in flight at the time of the jump,
	// which had held it. Only the page centred on the target, back without
	// it, closes the appointment.
	if u.jump.msgID != 0 && u.jump.chat == key {
		switch it := itemByID(w, u.jump.msgID); {
		case it != nil:
			glow := u.jump.glow
			u.jumpDone(key)
			u.land(w, it, glow)
		case e.Around && e.AroundID == u.jump.msgID:
			u.jumpDone(key) // page centred on it, without it: message gone
			w.AddSys(i18n.T("message_gone"))
		case !w.Loading:
			u.loadAround(w, u.jump.msgID)
		}
	}
	// The next page of a hole (markHole), the newest hole first. One load at
	// a time: the next one goes when this page is in, at the pace of the
	// network (its FLOOD_WAIT guard). The same hole is not asked twice for
	// one answer; a page in error stops the fill until the next page of the
	// window comes (reconnection, scroll, sync). A hole whose old side left
	// the window (its cap, /clear) is not loaded: it is the top of the
	// window, and the scroll goes on from there.
	if !w.Loading {
		for _, g := range slices.Backward(w.fillGaps()) {
			if itemByID(w, g[0]) == nil {
				continue
			}
			if g[1] != w.fillAsked {
				w.fillAsked = g[1]
				u.loadHistory(w, g[1])
			}
			break
		}
	}
}

// markHole marks the hole a history page leaves, for history() to load it.
// A full page (the network has older messages) of the recent messages or of
// the sync whose oldest message the window did not hold leaves a hole
// between it and below, the newest message the window held under it (a live
// message that came meanwhile can be above the page). An older page that
// holds an id of a hole (gaps: the holes before the merge) or its old side is
// the answer for it: full and above the old side, it leaves the rest of the
// hole; otherwise the hole is closed. A page centred on a message (Around)
// inside a hole leaves a hole on each side. Only on a network that keeps the
// history: nothing would fill it elsewhere (IRC). The marker reaches the
// disk cache as Msg.HoleBelow (Window.Msgs): a stop before the fill ends
// loses nothing, and the next start marks the hole again (bindChat).
// ponytail: ids say nothing about what lies between two messages: a page
// that ends just on the old side gives one more load, which closes the hole.
// If that old side was deleted on the server meanwhile, the answer holds no
// id of the hole and the marker stays (fillAsked stops a loop).
func (u *UI) markHole(w *Window, e model.EvHistory, ptrs []*model.Msg, below int, gaps [][2]int) {
	if len(ptrs) == 0 || !u.caps(w.Chat).History {
		return
	}
	full := !e.Done && (!e.Since || len(ptrs) >= syncLimit) // a sync page never says Done
	first, last := ptrs[0].ID, ptrs[len(ptrs)-1].ID
	hi := max(first, w.OldestID()) // the oldest message of the page the window kept (its cap cuts the head)
	if e.Older || e.Around {
		for _, g := range gaps {
			if !slices.ContainsFunc(ptrs, func(m *model.Msg) bool { return m.ID >= g[0] && m.ID < g[1] }) {
				continue // a page above the oldest message (scroll), or a jump: not for this hole
			}
			w.Items = slices.DeleteFunc(w.Items, func(it *Item) bool { return it.fill && it.gap == g })
			if (full || e.Around) && first > g[0] && hi <= last {
				w.markGap(g[0], hi, true)
			}
			if e.Around && last < g[1] {
				w.markGap(last, g[1], true)
			}
		}
		return
	}
	if full && below != 0 && hi <= last {
		w.markGap(below, hi, true)
	}
}

// scrollTo gives the Scroll (physical lines from the bottom, see
// Window.Scroll) that brings the line idx (of total) to the 3rd line of the
// view (rank 2, 0-based) — see draw(): start = total-Scroll-view, line shown
// at rank idx-start. idx already visible in the last view lines: 0, nothing to
// do. idx too close to the start to leave 2 lines above: clamped to the top of
// the content.
func scrollTo(total, idx, view int) int {
	if idx >= total-view {
		return 0
	}
	return min(total-(idx-2)-view, max(0, total-view))
}

func (u *UI) sent(e model.EvSent) {
	if e.TmpID == 0 {
		return
	}
	u.settleUpload(e)
	for _, w := range u.ws.List {
		w.echoSent(e.TmpID, e.ID, e.Err)
	}
	if u.debug != nil {
		u.debug.echoSent(e.TmpID, e.ID, e.Err)
	}
	u.agg.Sent(e.TmpID, e.ID, e.Err)
	if i := u.ws.ForChat(u.evKey(e.ChatID)); i >= 0 {
		w := u.ws.List[i]
		// Captured before Sent(): on a server duplicate (channel/supergroup),
		// Sent() drops the pending item instead of stamping it — pend.ID then
		// stays at 0, the message being already logged through newMessage.
		var pend *model.Msg
		for _, it := range w.Items {
			if it.Msg != nil && it.Msg.TmpID == e.TmpID {
				pend = it.Msg
				break
			}
		}
		if w.Sent(e.TmpID, e.ID, e.Err) {
			if e.Err == "" && pend != nil && pend.ID != 0 {
				u.noteActivity(w.Chat, pend)
				u.logMsg(w, pend)
			}
			u.markDirty(u.evKey(e.ChatID))
			return
		}
	}
}

// markRefresh freezes w.MarkID (position of the redline) on the current
// ReadInboxMaxID of the chat. To be called before markRead(w), which moves it
// on: otherwise the redline would freeze after the last message already. One
// single point for the three ways into a window: opening (attach, autoOpen),
// coming back (goTo) and end of being away (FocusIn).
func (u *UI) markRefresh(w *Window) {
	if w.Chat != nil {
		w.MarkID = w.Chat.ReadInboxMaxID
	}
}

func (u *UI) markRead(w *Window) {
	if w.Search != "" {
		return // search result: nothing to mark read, the ids are not the last of the chat
	}
	if !u.focused {
		return // away: the messages stay unread until we come back
	}
	w.Act, w.Hot, w.Quiet = 0, false, false
	if w.Chat != nil {
		w.Chat.Unread = 0
		w.Chat.LastReaction, w.Chat.ReactedMsg = "", 0
	}
	if w.Chat == nil || u.selfOf(w.Chat.Net).Bot {
		return
	}
	b := u.net(w.Chat)
	if b == nil {
		return
	}
	if w.Chat.UnreadReactions {
		w.Chat.UnreadReactions = false
		if rr, ok := b.(reactionReader); ok {
			rr.ReadReactions(u.backendContext(b), w.Chat)
		}
	}
	if w.Chat.UnreadMentions {
		w.Chat.UnreadMentions = false
		if mr, ok := b.(mentionReader); ok {
			mr.ReadMentions(u.backendContext(b), w.Chat)
		}
	}
	if last := w.LastID(); last > w.ReadSent {
		w.ReadSent = last
		b.MarkRead(u.backendContext(b), w.Chat, last)
		// ticks to ✓✓ and badge to 0 at once, without waiting for the server echo.
		u.readInbox(w.Chat, last, 0, true)
	}
}

// --- windows ---

// cycleTarget : the window Ctrl+X goes to. Mode next: the one after the
// current, wrapping. Mode last_unread: the next window with activity in number
// order after the current one; the window left at the first jump is kept as
// home and taken back once nothing is unread any more — with no home left (or
// home closed, or already shown), the classic cycle.
func (u *UI) cycleTarget() int {
	n := len(u.ws.List)
	shown := func(j int) bool { return !u.tabsOn() || u.winShown(u.ws.List[j]) }
	next := u.ws.Cur
	for i := 1; i < n; i++ {
		if j := (u.ws.Cur + i) % n; shown(j) {
			next = j
			break
		}
	}
	if u.cfg.CycleMode != "last_unread" {
		return next
	}
	for i := 1; i < n; i++ {
		if j := (u.ws.Cur + i) % n; shown(j) && u.ws.List[j].Act > 0 {
			if u.cycleHome == nil {
				u.cycleHome = u.ws.Current()
			}
			return j
		}
	}
	home := u.cycleHome
	u.cycleHome = nil
	if j := slices.Index(u.ws.List, home); j >= 0 && j != u.ws.Cur && shown(j) {
		return j
	}
	return next
}

func (u *UI) goTo(n int) {
	u.completion = nil
	u.selCancel()   // before the change: the range is about the window we leave
	u.closeViewer() // every window change frees the preview
	old := u.ws.Current()
	if !u.ws.Switch(n) {
		u.sys(i18n.T("no_window_n", n))
		return
	}
	u.showDebug = false // every window change closes the log again (/debug)
	w := u.ws.Current()
	if w.Chat != nil {
		if u.tabLast == nil {
			u.tabLast = map[string]*Window{}
		}
		u.tabLast[w.Chat.Net] = w
		// The tab follows the window: reached by Alt+N, /win, a click, the
		// window of another network moves the filter onto that network.
		if u.tabsOn() && u.netFilter != "" && w.Chat.Net != u.netFilter {
			u.setNetFilter(w.Chat.Net)
		}
	}
	// A mode running (edit, reply, login prompt, paste decision) drops the
	// draft rather than saving it: cancelMode() stays unconditional (Esc,
	// search, delete confirmation); only the draft swap is gated, and it comes
	// before cancelMode() so as not to be wiped (cancelMode() empties u.ed
	// only when edit/reply was on, never in this branch). The image prompt
	// goes first: a caption gives back the draft of the window left, which
	// that window keeps.
	u.cancelSend()
	if u.edit == nil && u.reply == nil && u.prompt == nil && u.pasteAsk == "" {
		u.ed.Load(swapDraft(old, w, u.ed.String()))
	}
	u.cancelMode()
	u.setSel(u.view(), nil)
	u.sideReveal()
	u.loadParts() // box asked for: it follows the new window (cache per chat)
	if w.Chat != nil && !w.Loaded && !w.Loading {
		if u.selfOf(w.Chat.Net).Bot {
			w.Loaded, w.Full = true, true // a bot has no access to the history
		} else {
			u.loadHistory(w, 0)
		}
	}
	u.botShow(w)
	// Media of the history replayed from the disk cache: no EvHistory covers
	// them when the window is already loaded (sync with nothing new), and
	// freeImages left them at MediaNone.
	u.autoMediaWin(w)
	// Back in the window: redline set again on its ReadInboxMaxID before
	// markRead() moves it on (it may have stayed out of the current window
	// while messages came).
	u.markRefresh(w)
	if c := w.Chat; c != nil && c.ReactedMsg != 0 {
		u.jumpMsg(c, c.ReactedMsg, true) // the message that got the reaction, before markRead forgets it
	}
	u.markRead(w)
}

// loadHistory : network page, when a window opens (beforeID = 0) as well as
// when scrolling up in it (beforeID = OldestID, see scroll). w.Loading stops
// any overlap: only one load in flight per window.
func (u *UI) loadHistory(w *Window, beforeID int) {
	b := u.net(w.Chat)
	if b == nil {
		return // no network: w.Loading stays false, the window is not stuck
	}
	w.startLoad(beforeID, 0)
	b.LoadHistory(u.backendContext(b), w.Chat, beforeID, 100)
}

// loadAround : network page centred on a message (precise jump). Same lock as
// loadHistory: only one load in flight per window.
func (u *UI) loadAround(w *Window, id int) {
	b := u.net(w.Chat)
	if b == nil {
		return
	}
	w.startLoad(0, id)
	b.LoadHistoryAround(u.backendContext(b), w.Chat, id, 100)
}

// jumpTo brings the window of the chat to the message id. Already loaded:
// selection (selShow moves the view at the next draw). Missing: appointment
// u.jump and a page centred on it, kept by history(). A window that has just
// opened is already loading its recent page: we wait for it rather than call
// in parallel.
// ponytail: the centred page and the recent messages stay apart with a gap
// that NOTHING fills — scrolling up loads before the oldest one shown, so
// above the gap and never inside it. The seam is marked (Window.markGap), the
// hole itself is still nobody's job.
func (u *UI) jumpTo(c *model.Chat, id int) { u.jumpMsg(c, id, false) }

// jumpMsg : jumpTo, the message lit for a moment rather than selected when glow.
func (u *UI) jumpMsg(c *model.Chat, id int, glow bool) {
	if id == 0 {
		return // send not confirmed yet: no id to aim at
	}
	if c == nil {
		u.sys(i18n.T("jump_unknown_chat"))
		return
	}
	u.jump.chat, u.jump.msgID, u.jump.glow = model.ChatKey{}, 0, false
	if i := u.ws.ForChat(c.Key()); i != u.ws.Cur {
		// goTo → cancelMode() gives the input back and closes the local search;
		// useless (and rough) when the window aimed at is already the current one.
		u.openChat(c)
	}
	i := u.ws.ForChat(c.Key())
	if i < 0 {
		return // opening refused: nothing to settle
	}
	w := u.ws.List[i]
	if it := itemByID(w, id); it != nil {
		u.land(w, it, glow)
		return
	}
	if u.selfOf(c.Net).Bot {
		w.AddSys(i18n.T("jump_bot_no_history"))
		return
	}
	u.jump.chat, u.jump.msgID, u.jump.glow = c.Key(), id, glow
	if !w.Loading {
		u.loadAround(w, id)
	}
}

// attach binds a window to a chat (or switches when the chat already has its window).
func (u *UI) attach(w *Window, c *model.Chat) {
	if i := u.ws.ForChat(c.Key()); i >= 0 && u.ws.List[i] != w {
		u.goTo(i)
		return
	}
	u.freeImages(w)
	u.cancelMode()
	w.Items, w.Sel, w.Scroll, w.Full, w.ReadSent = nil, nil, 0, false, 0
	// Binding a real conversation clears a previous search view.
	w.MarkID, w.Loaded, w.Search, w.scrolledToMark = 0, false, "", false
	u.bindChat(w, c)  // cached history while waiting for the network answer
	u.autoMediaWin(w) // its media: the network page may cover none of them (bot, error)
	u.listChat(c)     // opened from a search or from the contacts: it enters the sidebar
	u.markRefresh(w)
	u.sideReveal()
	if w == u.view() { // hidden window: the scroll of the shown box stays
		u.loadParts()
		u.botShow(w)
	}
	if u.selfOf(c.Net).Bot {
		w.Loaded, w.Full = true, true // a bot has no access to the history
		return
	}
	u.loadHistory(w, 0)
}

// whois : result of /whois, in the shown window.
// ponytail: the answer goes where the user looks, not into the window that
// ran the command (one server round trip, they have not changed window). If
// that ever gets in the way, keep the source window as /query does.
func (u *UI) whois(e model.EvWhois) {
	if e.Err != "" {
		title := "?"
		if c := u.chats[u.evKey(e.ChatID)]; c != nil {
			title = u.title(c)
		}
		u.sys(i18n.T("whois_error", title, e.Err))
		return
	}
	// Renamed locally: the real title stays visible here.
	if c := u.chats[u.evKey(e.ChatID)]; c != nil && u.aliases[u.evKey(e.ChatID)] != "" {
		u.sys(i18n.T("whois_real_title", c.Net, render.CleanLine(c.Title)))
	}
	for _, l := range e.Lines {
		u.sys(l)
	}
}

// lines : the answer of an IRC command. ChatID 0: the status window (the
// aggregate too, as status0 does). Otherwise the window of that chat, else
// the shown one; a window that is not shown counts the lines as activity.
func (u *UI) lines(e model.EvLines) {
	if e.ChatID == 0 {
		u.put0(e.Lines, e.Quiet)
		return
	}
	w := u.view()
	if i := u.ws.ForChat(u.evKey(e.ChatID)); i >= 0 {
		w = u.ws.List[i]
	}
	for _, l := range e.Lines {
		w.AddSys(l)
	}
	if w != u.view() {
		w.Act++
	}
}

// chatName : the names of a listed chat — username, title, local name — folded
// once for a lookup (render.Fold: case and accents apart, as the sidebar filter).
type chatName struct {
	c          *model.Chat
	un, ti, al string
}

func (u *UI) chatNames() []chatName {
	out := make([]chatName, len(u.chatList))
	for i, c := range u.chatList {
		out[i] = chatName{c, render.Fold(c.Username), render.Fold(c.Title), render.Fold(u.aliases[c.Key()])}
	}
	return out
}

// matchNames : the chats q names — exactly, by the start of a name, by a piece
// inside one. No side effect: the caller says what an ambiguous name means.
func matchNames(names []chatName, q string) (exact, pref, inside []*model.Chat) {
	q = render.Fold(strings.TrimPrefix(q, "@"))
	for _, n := range names {
		switch {
		case n.un == q || n.ti == q || n.al == q:
			exact = append(exact, n.c)
		case (n.un != "" && strings.HasPrefix(n.un, q)) || strings.HasPrefix(n.ti, q) || (n.al != "" && strings.HasPrefix(n.al, q)):
			pref = append(pref, n.c)
		case q != "" && (strings.Contains(n.un, q) || strings.Contains(n.ti, q) || strings.Contains(n.al, q)):
			inside = append(inside, n.c) // "copains du foot", as the completion hands it over
		}
	}
	return exact, pref, inside
}

// leadingChat : the chat whose exact name opens text — the most words first,
// one word at least left after it — and the text after that name; nil when no
// run of words names exactly one chat. Tab puts a whole title in the line.
func (u *UI) leadingChat(text string) (*model.Chat, string) {
	words, names := strings.Fields(text), u.chatNames()
	for i := len(words) - 1; i >= 1; i-- {
		if ex, _, _ := matchNames(names, strings.Join(words[:i], " ")); len(ex) == 1 {
			return ex[0], afterWords(text, i)
		}
	}
	return nil, ""
}

// findChat : exact name (username, title or local name) then unique prefix,
// case and accents apart, then a unique piece inside a name. strict stops at
// the prefix: a command that sends at once (/msg) never guesses its chat.
func (u *UI) findChat(q string, strict bool) (chat *model.Chat, ambiguous bool) {
	exact, pref, inside := matchNames(u.chatNames(), q)
	// An exact name wins over the prefixes, a prefix over a piece inside; two
	// chats with the same exact name (a local name that copies the title of
	// another) stay ambiguous.
	switch {
	case len(exact) > 0:
		pref = exact
	case len(pref) == 0 && !strict:
		pref = inside
	}
	if len(pref) == 1 {
		return pref[0], false
	}
	if len(pref) > 1 {
		var names []string
		for _, c := range pref {
			names = append(names, u.title(c))
		}
		u.sys(i18n.T("ambiguous", strings.Join(names, ", ")))
		return nil, true
	}
	return nil, false
}

// olderDelay : rest at the top before the older page goes out. A scrollbar
// thumb dragged up and down fast passes by the top without a page each time:
// a burst of pages brings a FLOOD_WAIT from Telegram.
const olderDelay = 400 * time.Millisecond

func (u *UI) scroll(w *Window, delta int) {
	lines := w.Lines(u.opts())
	maxScroll := max(0, len(lines)-u.viewRows())
	w.Scroll = max(0, min(w.Scroll+delta, maxScroll))
	switch {
	case w.Scroll < maxScroll:
		w.olderAt = time.Time{} // left the top before the delay: no page
	case delta > 0 && w.olderAt.IsZero():
		w.olderAt = time.Now()
	}
}

// olderDue sends the older page of the shown window once its scroll has
// rested at the top olderDelay (see scroll).
func (u *UI) olderDue(now time.Time) bool {
	w := u.view()
	if w.olderAt.IsZero() || now.Sub(w.olderAt) < olderDelay {
		return false
	}
	w.olderAt = time.Time{}
	atTop := w.Scroll >= len(w.Lines(u.opts()))-u.viewRows()
	if !atTop || w.Chat == nil || w.Full || w.Loading {
		return false
	}
	u.loadHistory(w, w.OldestID())
	return true
}

// --- keyboard ---

func (u *UI) key(k term.Key) {
	if k.Code != term.Tab && k.Code != term.Mouse && k.Code != term.FocusIn && k.Code != term.FocusOut {
		u.completion = nil
		if k.Code == term.Esc {
			u.dropChoices()
		}
	}
	// Neither the release of a click nor a move is an action: otherwise they
	// would close the overlay (emoji picker, pager, preview) that the press
	// has just opened, which treats every mouse event as a click. They go
	// through during a drag of the bar, which they alone keep alive.
	if k.Code == term.Mouse && (k.Mouse.Motion || !k.Mouse.Press) && u.drag == dragNone {
		return
	}
	// The focus is not a key: no mode (picker, pager, search, confirmation)
	// must swallow it.
	switch k.Code {
	case term.FocusOut:
		// Away only after awayDelay (awayTick): a quick switch of window and
		// back keeps the redline, the counters and the bell where they are.
		if u.focused && u.blurAt.IsZero() {
			u.blurAt = time.Now()
		}
		if u.hover != nil { // the pointer left with no motion
			u.hover.lines = nil
			u.hover = nil
		}
		u.hoverBtn, u.kbHot = render.Hot{}, render.Hot{}
		if u.zone == zoneSide { // the keyboard the pointer gave goes back with it
			u.find.keys = false
		}
		u.who, u.zone = nil, zoneNone
		return
	case term.FocusIn:
		if !u.blurAt.IsZero() { // back before being away: nothing changed
			u.blurAt = time.Time{}
			return
		}
		u.focused = true
		// Catches up with what came while we were away. markRefresh before
		// markRead: when messages came while we were away, the redline settles
		// on them instead of going away at once.
		// ponytail: in the aggregated view, markRead touches only the aggregate
		// (Chat nil) and the counters of the shown windows stay; emptying them would
		// mean walking the messages of the aggregate.
		u.markRefresh(u.view())
		u.markRead(u.view())
		return
	}
	if u.authGuard(k) {
		return
	}
	if u.prompt != nil {
		u.authKey(k)
		return
	}
	if u.viewer != nil { // the full screen preview comes before everything else
		u.viewerKey(k)
		return
	}
	// Overlays that take everything until they close: the one on top (leads).
	if o := u.lead(); o != nil {
		if k.Code == term.Mouse {
			o.mouse(u, k.Mouse)
		} else {
			o.key(u, k)
		}
		return
	}
	if u.pasteAsk != "" && u.pasteKey(k) {
		return
	}
	if u.sendAsk != nil && u.sendKey(k) {
		return
	}
	if u.pager != nil && u.pagerKey(k) {
		return
	}
	if u.ask != nil && u.askKey(k) {
		return
	}
	if u.search != nil && u.searchKey(k) {
		return
	}
	if u.spellFix != nil && k.Code != term.Mouse && u.spellFixKey(k) {
		return
	}
	if u.pop != nil && k.Code != term.Mouse && u.popKey(k) {
		return
	}
	if u.sideHasKeys() && u.sideKey(k) {
		return
	}
	w := u.view()
	switch {
	case k.Code == term.Mouse:
		u.mouse(k.Mouse)
	case k.Code == term.F2 && k.Shift: // /net cycle, like /net with no argument
		u.hideShow(time.Now())
		u.cycleNet()
	case k.Code == term.F2:
		if u.hide.out { // slid away by the auto-hide: F2 brings the panel back first, in its mode
			u.hideShow(time.Now())
			return
		}
		// The width of the message area changes: everything is wrapped again.
		u.nextSide()
		u.clear()
		u.cfg.Sidebar = sideNames[u.side] // the next start opens the panel the same way
		u.saveCfg()
	case k.Code == term.Tab && k.Shift: // keyboard to the sidebar (filter, arrows, Enter) and back
		u.hideShow(time.Now())
		u.sideFocus()
	case k.Code == term.F3: // members of the chat, on top
		u.toggleParts()
	case k.Code == term.F6, k.Alt && k.Rune == 'a': // aggregated view (Alt+A kept, taken by some window managers)
		u.setAggregate(!u.aggregate)
		u.saveCfg()
	case k.Code == term.F9: // tab mode, like /set tabs
		u.tabNext()
	case k.Code == term.F4: // cycle of the image display mode, like /set images
		u.applyImages(nextImages(u.images, u.bestImages()))
		u.saveCfg()
	case k.Code == term.F5: // image on hover, like /set images_hover
		u.cfg.ImagesHover = !u.cfg.ImagesHover
		u.clear()                                                // the lines kept free show or go
		if u.cfg.ImagesHover && u.cfg.Hover == config.HoverOff { // with no hover, no image shows any more
			u.sys(i18n.T("hover_images_disabled"))
		}
		u.saveCfg()
	case k.Code == term.F7: // sidebar sort, like /set sidebar_sort
		u.hideShow(time.Now()) // the panel slid away comes back to show it
		u.cycleSort()
	case k.Code == term.Ctrl:
		switch k.Rune {
		case 'x':
			u.goTo(u.cycleTarget())
		case 'a':
			u.edHome()
		case 'e':
			u.edEnd()
		case 't':
			u.openPicker(u.view().Chat, func(s string) { u.ed.Insert(s) })
		case 'v': // Ctrl+V (Ctrl+Insert sends it too): image from the clipboard
			u.pasteClip()
		case 'f':
			// The selection running stays: the search changes only the view.
			u.search = &searchState{cur: -1}
		case 'n': // free outside a search (Ctrl+N goes to the next hit there)
			u.openNewChat()
		case 'g':
			u.openGifs("")
		case 'm': // kitty keyboard protocol only: Ctrl+M is Enter elsewhere (/media)
			u.openMediaBox("")
		case 'd':
			u.openFiles()
		case 'k':
			u.edKill()
		case 'b', 'i', 'u': // style toggles of the draft (Ctrl+I needs the kitty keyboard protocol: Tab elsewhere)
			u.ed.Insert(string(map[rune]rune{'b': markBold, 'i': markItalic, 'u': markUnderline}[k.Rune]))
		case 'w':
			u.ed.KillWord()
		case 'r': // spell check walk (Enter fixes, i ignores, a adds)
			u.spellFixStart()
		case 'l': // clear of the window, the lines come back with PgUp
			w.HideBacklog()
			u.repaint()
		case 'c':
			u.cancel()
		}
	case k.Alt && k.Rune >= '0' && k.Rune <= '9':
		u.goTo(int(k.Rune - '0'))
	case k.Alt && k.Code == term.Left:
		u.stepWin(-1)
	case k.Alt && k.Code == term.Right:
		u.stepWin(1)
	case k.Alt && k.Code == term.Up:
		u.selMove(w, -1)
	case k.Alt && k.Code == term.Down:
		u.selMove(w, 1)
	case k.Ctrl && k.Code == term.Up:
		u.editStep(w, -1)
	case k.Ctrl && k.Code == term.Down:
		u.editStep(w, 1)
	case k.Alt && k.Code == term.Backspace:
		u.ed.KillWord()
	case k.Code == term.Esc:
		if u.multi {
			// The draft stays: the fold only changes the shape of the zone.
			u.multi = false
			u.flash(i18n.T("multiline_hint"))
			return
		}
		u.cancelMode()
		u.setSel(w, nil)
	case k.Code == term.Enter && (k.Shift || k.Alt) && u.prompt == nil:
		// Shift/Alt+Enter: line break (shown as ⏎), Enter sends everything.
		// It needs the kitty keyboard protocol; on a login answer, no.
		// With /set multiline on, it also expands the input zone.
		if u.multilineOn() {
			u.multi = true
		}
		u.ed.Insert("\n")
		u.sendTyping(w)
	case k.Code == term.Enter:
		u.submit()
		if u.ed.String() == "" { // input consumed (a refused command puts it back)
			u.multi = false
		}
	case k.Code == term.Backspace:
		u.ed.Backspace()
	case k.Code == term.Delete:
		u.ed.Delete()
	case k.Ctrl && k.Code == term.Left:
		u.ed.WordLeft()
	case k.Ctrl && k.Code == term.Right:
		u.ed.WordRight()
	case k.Code == term.Left:
		u.ed.Left()
	case k.Code == term.Right:
		u.ed.Right()
	case k.Code == term.Home:
		u.edHome()
	case k.Code == term.End:
		u.edEnd()
	case k.Code == term.Up:
		if u.multi {
			u.ed.CursorUp()
			return
		}
		// While editing, the input history does not wipe the preloaded text.
		if u.edit == nil && !u.editLast(w) {
			u.ed.Up()
		}
	case k.Code == term.Down:
		if u.multi {
			u.ed.CursorDown()
			return
		}
		if u.edit == nil {
			u.ed.Down()
		}
	case k.Code == term.PgUp:
		u.scroll(w, u.viewRows()/2)
	case k.Code == term.PgDn:
		u.scroll(w, -u.viewRows()/2)
	case k.Code == term.Tab:
		u.completeTab()
	case k.Code == term.Paste:
		u.pasteText(w, normalizePaste(k.Text))
	case k.Code == term.None && k.Rune != 0 && !k.Alt:
		if !u.selKey(w, k.Rune) {
			u.ed.Insert(string(k.Rune))
			u.sendTyping(w)
		}
	}
}

// multilineOn : /set multiline, nil-safe (tests build a UI with no config).
func (u *UI) multilineOn() bool { return u.cfg != nil && u.cfg.Multiline }

// edHome / edEnd / edKill : Home/End, Ctrl+A/E and Ctrl+K stay on the current
// line in the expanded editor, and act on the whole buffer elsewhere.
func (u *UI) edHome() {
	if u.multi {
		u.ed.LineHome()
		return
	}
	u.ed.Home()
}

func (u *UI) edEnd() {
	if u.multi {
		u.ed.LineEnd()
		return
	}
	u.ed.End()
}

func (u *UI) edKill() {
	if u.multi {
		u.ed.KillLine()
		return
	}
	u.ed.KillToEnd()
}

// sendTyping tells "typing" in w, at most once every 5 s per chat
// (u.lastTyping). Nothing in the aggregate (w.Chat nil), a /search result
// (w.Search) or the authentication prompt (u.prompt): no real message being
// typed.
func (u *UI) sendTyping(w *Window) {
	if u.prompt != nil {
		return
	}
	c := u.inputChat(w)
	if c == nil {
		return
	}
	b := u.net(c)
	if b == nil {
		return
	}
	if u.lastTyping == nil {
		u.lastTyping = map[model.ChatKey]time.Time{}
	}
	if now := time.Now(); now.Sub(u.lastTyping[c.Key()]) >= 5*time.Second {
		u.lastTyping[c.Key()] = now
		b.Typing(u.backendContext(b), c, false)
	}
}

// openPicker opens the centred emoji picker; onPick gets the choice. c (nil
// in the aggregate) brings the custom emojis of its room.
func (u *UI) openPicker(c *model.Chat, onPick func(string)) {
	u.picker = newPicker(min(60, u.t.Cols-4), min(14, u.t.Rows-4), onPick)
	if c != nil && len(c.Customs) > 0 {
		u.picker.customs, u.picker.chat, u.picker.imgShown = c.Customs, c, u.customShown
		u.picker.filter()
	}
}

func (u *UI) submit() {
	if p := u.prompt; p != nil { // login answer, never in the history
		line := u.ed.String()
		u.ed = Editor{} // answered: no typed text left for authDone to guard
		ctx := u.netContext(u.promptNet)
		u.authDone(u.promptNet)
		go func() {
			select {
			case p.Reply <- line:
			case <-ctx.Done():
			}
		}()
		return
	}
	line := u.ed.Submit()
	if it := u.edit; it != nil { // while editing, the text is never a command
		u.edit = nil
		u.applyEdit(u.view(), it, strings.TrimSpace(line))
		return
	}
	if a := u.sendAsk; a != nil && a.caption { // Enter sends; an empty caption = no caption
		u.sendAsk = nil
		u.sendPath(a.chat, a.path, strings.TrimSpace(line), a.tmp) // the paste is dropped after the send
		u.ed.Set(a.draft)                                          // draft broken off by the "l"
		return
	}
	if strings.TrimSpace(line) == "" {
		// Search window: nothing to send, Enter joins the selected result in
		// the chat.
		if w := u.view(); w.Search != "" && w.Sel != nil && w.Sel.Msg != nil {
			u.jumpTo(u.chatOf(w.Sel.Msg), w.Sel.Msg.ID)
		}
		return
	}
	if s, ok := u.expandAlias(line); ok {
		line = s
	}
	name, args, text, ok := ParseCommand(line, u.commandNames())
	if ok {
		if strings.Contains(line, "\n") { // a command fits on one line
			u.sys(i18n.T("multiline_command_refused"))
			u.ed.Set(line)
			return
		}
		u.command(name, args, text)
		return
	}
	if w := u.sendWin(); w != nil {
		u.send(w, text)
	} else {
		u.ed.Set(line) // still resolving: keep the unsent draft
	}
}

func (u *UI) send(w *Window, text string) {
	u.sendWith(w, text, false)
}

// sendWith : pre=true sends text as a code block (multiline paste).
func (u *UI) sendWith(w *Window, text string, pre bool) {
	if w == nil {
		return
	}
	if w.Chat == nil {
		w.AddSys(i18n.T("window_not_bound"))
		return
	}
	// Before the pending message is put in the window: nothing is shown as on
	// its way when nobody can send it. No user message here — a chat always
	// carries its network, so this is a guard, not a case to explain.
	b := u.net(w.Chat)
	if b == nil {
		return
	}
	b.Typing(u.backendContext(b), w.Chat, true)
	m := u.pendingMsg(w.Chat, text)
	// The pending reply counts only for the chat aimed at: /msg aims at
	// another chat and does not use it up.
	replyTo := 0
	if it := u.reply; it != nil && it.Msg != nil && it.Msg.Key() == w.Chat.Key() {
		u.reply = nil
		if q := quoteOf(it); q.ID != 0 {
			m.Reply, replyTo = &q, q.ID
		}
	}
	if pre && replyTo == 0 {
		m.Entities = []model.Span{{End: len([]rune(text)), Kind: model.SpanPre}}
	}
	if styled := parseStyle(text); styled != nil && (pre || replyTo != 0) {
		text = fenceText(styled) // ponytail: a reply or a paste goes out plain, the markers dropped
		m.Text = text
	}
	var segs []model.Seg
	if !pre && replyTo == 0 {
		segs = parseDraft(text)
		plain := segs
		if plain == nil {
			plain = []model.Seg{{Text: text}}
		}
		if ms, ok := u.mentionSegs(w.Chat, plain); ok { // @Name of a member with no username
			segs = ms
		}
		if segs != nil {
			m.Text, m.Entities = fenceText(segs), fenceEntities(segs)
		}
	}
	// w is never the aggregate here: with no chat, the function has already given the lead back.
	u.insertPending(w, m)
	switch {
	case replyTo != 0:
		// ponytail: reply + paste as a code block: the reply wins, the text
		// goes out raw; SendReply would otherwise take one mode more.
		b.SendReply(u.backendContext(b), w.Chat, text, replyTo, u.tmpID)
	case pre:
		b.SendPre(u.backendContext(b), w.Chat, text, u.tmpID)
	case segs != nil:
		b.SendStyled(u.backendContext(b), w.Chat, segs, u.tmpID)
	default:
		b.Send(u.backendContext(b), w.Chat, text, u.tmpID)
	}
}

// pendingMsg : my message on its way to c, shown at once until its receipt —
// the fields every send fills the same way, with the next tmpID.
func (u *UI) pendingMsg(c *model.Chat, text string) *model.Msg {
	u.tmpID++
	me := u.selfOf(c.Net)
	return &model.Msg{Net: c.Net, ChatID: c.ID, ChatLabel: c.Title, Date: time.Now(), From: me.Name, FromID: me.ID,
		Out: true, Text: text, Pending: true, TmpID: u.tmpID}
}

// insertPending puts the message sent locally into w and into the aggregate
// (my sends show there too), and settles the selection and the scroll. Sent
// from a view of another chat (/q, /msg), it leaves an IRC-style local echo
// there as well, outside the history of the viewed chat; a search view of
// the same chat gets nothing, the message is its own.
func (u *UI) insertPending(w *Window, m *model.Msg) {
	u.noteActivity(w.Chat, m)
	w.Upsert(m)
	u.setSel(w, nil)
	w.Scroll = 0
	u.agg.Upsert(m)
	source := u.view()
	switch {
	case source == u.agg:
		u.setSel(u.agg, nil)
		u.agg.Scroll = 0
	case source != w && (source.Chat == nil || source.Chat.Key() != w.Chat.Key()):
		source.AddEcho(m)
		u.setSel(source, nil)
		source.Scroll = 0
	}
}

// meSegs : the runs of /me, all italic; the Ctrl+B/U markers of arg add
// their style on top (Ctrl+I changes nothing: the action is italic already).
func meSegs(meName, arg string) []model.Seg {
	segs := parseStyle(arg)
	if segs == nil {
		return []model.Seg{{Text: "* " + meName + " " + arg, Italic: true}}
	}
	segs = append([]model.Seg{{Text: "* " + meName + " "}}, segs...)
	for i := range segs {
		segs[i].Italic = true
	}
	return segs
}

// shrugSegs : /shrug [text] — the text, then ¯\_(ツ)_/¯ sent Literal.
func shrugSegs(text string) []model.Seg {
	shrug := model.Seg{Text: `¯\_(ツ)_/¯`, Literal: true}
	if text == "" {
		return []model.Seg{shrug}
	}
	segs := parseStyle(text + " ")
	if segs == nil {
		segs = []model.Seg{{Text: text + " "}}
	}
	return append(segs, shrug)
}

// sendMe : /me <text>. A network with an action message of its own (IRC)
// gets the text alone, its Ctrl+B/U styles kept; the others the italic runs
// of meSegs.
func (u *UI) sendMe(w *Window, arg string) {
	act := parseStyle(arg)
	if act == nil {
		act = []model.Seg{{Text: arg}}
	}
	u.sendSegs(w, func(me string) []model.Seg { return meSegs(me, arg) }, act)
}

// sendSegs sends runs built by the caller (/me, /shrug), with no draft to
// read; segs gets the name of the account on the network of the chat. act,
// for /me only, is what a network with actions sends instead.
func (u *UI) sendSegs(w *Window, segs func(me string) []model.Seg, act []model.Seg) {
	if w == nil {
		return
	}
	if w.Chat == nil {
		w.AddSys(i18n.T("window_not_bound"))
		return
	}
	b := u.net(w.Chat)
	if b == nil {
		return // same guard as sendWith: no pending message with no sender
	}
	m := u.pendingMsg(w.Chat, "")
	runs := segs(m.From)
	m.Text, m.Entities = fenceText(runs), fenceEntities(runs)
	a, ok := b.(model.Actioner)
	m.Action = ok && act != nil // an action line, like the ones received: no <nick> before it
	u.insertPending(w, m)
	if m.Action {
		a.SendAction(u.backendContext(b), w.Chat, act, m.TmpID)
		return
	}
	b.SendStyled(u.backendContext(b), w.Chat, runs, m.TmpID)
}

// memberNames : the members of the room of the shown window — its send
// target when it is a room, else its chat — for a backend that lists them. A
// copy, cleaned: the list comes by a direct call, stamp never saw it.
func (u *UI) memberNames() []string {
	w := u.view()
	for _, room := range []bool{true, false} { // the room first: a query target must not hide it
		for _, c := range []*model.Chat{w.Target, w.Chat} {
			if c == nil || (room && c.Kind == model.ChatUser) {
				continue
			}
			if l, ok := u.nets[c.Net].(model.MemberLister); ok {
				names := slices.Clone(l.Members(c))
				cleanLines(names)
				return names
			}
		}
	}
	return nil
}

// candidates for Tab: dispatch by command context (complContext).
func (u *UI) candidates(word string, atStart bool) []string {
	src, tail, setKey := complContext(u.ed.String(), u.ed.Cursor(), u.commandNames())
	switch src {
	case complCommands:
		return append(u.commandNames().all(), u.aliasNames()...)
	case complAliases:
		var out []string
		for _, n := range u.aliasNames() {
			out = append(out, n[1:])
		}
		return out
	case complModule:
		return u.modComplete(setKey, tail, word)
	case complChats:
		out := u.chatCandidates(word, tail)
		nicks := u.memberNames()
		if atStart { // irssi style: a nick opening a message addresses it
			for i, n := range nicks {
				nicks[i] = n + ":" // the editor adds the space of a finished word
			}
		}
		for _, n := range multiWord(word, tail, nicks) {
			if !slices.ContainsFunc(out, func(s string) bool { return strings.EqualFold(s, n) }) {
				out = append(out, n)
			}
		}
		return out
	case complWindows:
		out := []string{"new", "close", "list"}
		for i, w := range u.ws.List {
			out = append(out, strconv.Itoa(i))
			if w.Chat != nil {
				out = append(out, u.winName(w))
			}
		}
		return out
	case complWindowNewArg:
		return []string{"hide"}
	case complSetKey:
		return setKeys
	case complSetValue:
		return setValues(setKey)
	case complTheme:
		return multiWord(word, tail, theme.Names())
	case complHelp:
		return helpCandidates(u.topics())
	case complNet:
		return append(u.netNames(), netAll)
	case complWords:
		return argWords[setKey]
	case complPath:
		// The editor completes its last word; a quoted path with a space is
		// longer than that word, so the candidates are cut to the part after
		// the last space of what was typed. In quotes, a file closes them.
		cut := len(tail) - len(word)
		p, quoted := strings.CutPrefix(tail, `"`)
		var out []string
		for _, c := range pathCandidates(p) {
			if quoted {
				c = `"` + c
				if !strings.HasSuffix(c, "/") {
					c += `"`
				}
			}
			if len(c) >= cut {
				out = append(out, c[cut:])
			}
		}
		return out
	case complFold:
		return multiWord(word, tail, sectionKeys(u.foldSections()))
	case complMute:
		return append(u.chatCandidates(word, tail), multiWord(word, tail, u.muteSections())...)
	default:
		return nil
	}
}

// tick : typing timeout, clock, animation. true when a repaint is worth it.
func (u *UI) tick() bool { return u.tickAt(time.Now()) }

func (u *UI) tickAt(now time.Time) bool {
	redraw := u.saverCheck(now)
	if (len(u.dirty) > 0 || u.dialogsDirty) && now.Sub(u.flushed) >= flushEvery {
		u.flushCache(false)
	}
	for k, t := range u.typing {
		if now.After(t.until) {
			delete(u.typing, k)
			redraw = true
		}
	}
	if c := now.Format("15:04"); c != u.clock {
		u.clock, redraw = c, true
	}
	if u.flashMsg != "" && now.After(u.flashUntil) {
		u.flashMsg, redraw = "", true
	}
	if u.glow.it != nil && now.After(u.glow.until) {
		u.glow.it.Invalidate()
		u.glow.w, u.glow.it, redraw = nil, nil, true
	}
	if u.pressTick(now) { // a bot that never answered: its button goes back to plain
		redraw = true
	}
	if u.selEdge() { // the terminal sends no event while the pointer rests on the edge
		redraw = true
	}
	if t := u.thumbBox(); t != nil && gridBusy(t) { // the spinners of its cells turn
		redraw = true
	}
	if u.flushAlert(now) { // the bell goes out with a frame
		redraw = true
	}
	if q := u.qr; q != nil { // countdown of the token
		if n := q.left(now); n != q.shown {
			q.shown, redraw = n, true
		}
	}
	// The boxes that ask a network: the query goes out once the typing has settled.
	if g := u.gsearch; g != nil && g.due(now) {
		u.gsSend()
		redraw = true
	}
	if u.olderDue(now) {
		redraw = true
	}
	if n := u.newChat; n != nil && n.due(now) {
		u.ncSend()
		redraw = true
	}
	if s := u.stickers; s != nil && s.due(now) {
		u.stickerAsk()
		redraw = true
	}
	if g := u.gifs; g != nil && g.due(now) {
		u.gifQuery()
		redraw = true
	}
	if p := now.Second()%2 == 1; p != u.pulse { // hot windows pulse once a second
		u.pulse = p
		if u.anyHot() {
			redraw = true
		}
	}
	if u.hideTick(now) { // before the marquee: the width of the sidebar moves
		redraw = true
	}
	if u.marqueeTick(now) { // always called (no lazy ||): its rate depends on it
		redraw = true
	}
	if u.awayTick(now) {
		redraw = true
	}
	return u.animate(now) || redraw
}

// awayDelay : time out of focus before we count as away.
const awayDelay = 1500 * time.Millisecond

// awayTick : the focus has been gone for awayDelay — away from now on. true
// when the state changed (the status segment shows it).
func (u *UI) awayTick(now time.Time) bool {
	if u.blurAt.IsZero() || now.Sub(u.blurAt) < awayDelay {
		return false
	}
	u.blurAt = time.Time{}
	u.focused = false
	return true
}
