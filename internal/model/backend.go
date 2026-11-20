package model

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync/atomic"

	"github.com/govlog/ttyloom/internal/i18n"
)

// Backend : one chat network. Every method other than Run and Caps is
// non-blocking (goroutine + event); Run blocks until the connection ends.
type Backend interface {
	Run(ctx context.Context) error
	Caps() Caps
	LoadDialogs(ctx context.Context)
	LoadHistory(ctx context.Context, chat *Chat, beforeID, limit int)
	LoadHistoryAround(ctx context.Context, chat *Chat, id, limit int)
	LoadHistorySince(ctx context.Context, chat *Chat, minID, limit int)
	Send(ctx context.Context, chat *Chat, text string, tmpID int64)
	SendReply(ctx context.Context, chat *Chat, text string, replyTo int, tmpID int64)
	SendStyled(ctx context.Context, chat *Chat, segs []Seg, tmpID int64)
	SendPre(ctx context.Context, chat *Chat, text string, tmpID int64)
	SendPhoto(ctx context.Context, chat *Chat, path, caption string, removeAfter bool, tmpID int64)
	SendFile(ctx context.Context, chat *Chat, path, caption string, removeAfter bool, tmpID int64)
	Edit(ctx context.Context, chat *Chat, id int, text string)
	EditStyled(ctx context.Context, chat *Chat, id int, segs []Seg)
	Delete(ctx context.Context, chat *Chat, id int)
	React(ctx context.Context, chat *Chat, id int, e string)
	// Pin pins (pin true) or unpins a message on the server. The state up to
	// date comes back through EvPinned, like a reaction does.
	Pin(ctx context.Context, chat *Chat, id int, pin bool)
	Typing(ctx context.Context, chat *Chat, cancel bool)
	MarkRead(ctx context.Context, chat *Chat, maxID int)
	Search(ctx context.Context, chat *Chat, q string, limit int)
	SearchGlobal(ctx context.Context, q string, limit int)
	SearchContacts(ctx context.Context, q string, limit int)
	Contacts(ctx context.Context)
	Resolve(ctx context.Context, q string, join bool, request uint64)
	Participants(ctx context.Context, chat *Chat)
	Whois(ctx context.Context, chat *Chat)
	WhoisMember(ctx context.Context, token string)
	WhoRead(ctx context.Context, chat *Chat, id, readMax int)
	WhoReacted(ctx context.Context, chat *Chat, id int, rs []Reaction)
	Info(ctx context.Context, chat *Chat, id, readMax, readInboxMax int)
	Block(ctx context.Context, chat *Chat)
	BlockMember(ctx context.Context, token string)
	Leave(ctx context.Context, chat *Chat)
	DeleteChat(ctx context.Context, chat *Chat)
	Download(ctx context.Context, m *Media, path string)
	DownloadMap(ctx context.Context, m *Media, path string)
	// SearchGifs : the GIF box (Ctrl+G) — q empty asks for the trending ones.
	// chat is the conversation the box was opened from (the inline peer on
	// Telegram). SendGif posts a result of it, EvSent back like a text send.
	SearchGifs(ctx context.Context, chat *Chat, q string)
	SendGif(ctx context.Context, chat *Chat, g Gif, tmpID int64)
	// LoadStickers : the Stickers tab of the GIF box — the sections the
	// account can send in chat (EvStickers). LoadStickerPack fills a section
	// left empty (EvStickerPack); SearchStickers asks the network for the
	// stickers of an emoji (EvStickerSearch, Caps.StickerSearch only).
	// SendSticker posts one, EvSent back like a text send.
	LoadStickers(ctx context.Context, chat *Chat)
	LoadStickerPack(ctx context.Context, chat *Chat, key string)
	SearchStickers(ctx context.Context, chat *Chat, emoji string)
	SendSticker(ctx context.Context, chat *Chat, s Sticker, tmpID int64)
}

// Launcher builds the backend of one configured network and runs it: the
// backend comes back at once, Run goes on under ctx, and an EvStopped reaches
// the UI when it ends. An error (a token command that fails) means nothing
// was started. Called at start for each network, then by /<net> login.
type Launcher func(ctx context.Context, net string) (Backend, error)

// Logouter : a backend that can end the account session on the server
// (Telegram: auth.logOut). Optional — /<net> logout only disconnects a
// network without it.
type Logouter interface {
	Logout(ctx context.Context) error
}

// Caps : what the network can do; the UI hides what is false. The zero value
// allows nothing — a backend that is gone gates everything off rather than
// offering an action that would go nowhere.
type Caps struct {
	ReadReceipts bool // ✓✓ ticks + "who read" popup
	Reactions    bool
	// AnyReaction : every Unicode emoji is a reaction (Discord), no list of
	// the account: the picker is the whole table, with the search. A custom
	// emoji of the room goes as ":name:".
	AnyReaction  bool
	Edit         bool
	Delete       bool // deleting my own message (IRC cannot)
	Whois        bool
	Search       bool // search inside a chat (/search)
	GlobalSearch bool
	Contacts     bool
	Resolve      bool // an @name or a link turned into a chat (/query, /join)
	Sync         bool // startup sweep of the whole chat list (see UI.syncStart)
	Leave        bool // leaving a room (a private chat only closes its window)
	Block        bool // blocking or reporting a chat or a member of a room
	Gifs         bool // GIF search and send (Ctrl+G)
	Stickers     bool // Stickers tab of the GIF box
	// StickerSearch : the search of the Stickers tab goes to the network
	// (SearchStickers); false: the box filters what it holds.
	StickerSearch bool
	Forward       bool // forwarding a message to a chat of the same network (Forwarder)
	Pin           bool // pinning a message of a chat (menu entry, key "n", banner)
	Buttons       bool // pressing the buttons of a bot (Presser)
	Polls         bool // voting in a poll
	PollCreate    bool // creating a poll (/poll)
	// History : the server keeps the history, the disk cache is a copy of it.
	// Off (IRC), the cache is the only copy: the UI never drops or replaces
	// it as a side effect — account change, chat gone, older cache format.
	History bool
	// NickWhois : /whois takes a bare nick with no chat (IRC): the network
	// answers on the name alone.
	NickWhois bool
	// NameIsID : the name of a person is its identity (IRC: the nick; the id
	// is only a hash of it). A hook compares from with the name there, and a
	// bare name in a message counts as a mention.
	NameIsID bool
}

// ChatIDer : a backend whose chat ids come from their names (IRC): the UI
// moves its cache keys when the mapping of the server changes. The name of a
// chat is the one its Peer gives through a ServerName() string method, else
// its Title: the UI cleans the Title for display.
type ChatIDer interface{ ChatID(title string) int64 }

// MemberLister : a backend that knows who is in a chat, for the Tab
// completion of the names in a message.
type MemberLister interface{ Members(chat *Chat) []string }

// Actioner : a backend with an action message of its own (IRC CTCP ACTION).
// /me gives it segs, the text after "* nick", sent as one; EvSent back like a
// text send.
type Actioner interface {
	SendAction(ctx context.Context, chat *Chat, segs []Seg, tmpID int64)
}

// Forwarder : a backend that forwards a message natively — the network shows
// its origin. Message id of chat from goes to chat to, both of this network;
// EvSent back like a text send.
type Forwarder interface {
	Forward(ctx context.Context, from *Chat, id int, to *Chat, tmpID int64)
}

// MediaSearcher : a backend that lists the media of a chat (Ctrl+M).
// SearchMedia posts one EvMedia: a page of the media of tab f older than the
// message before (0: from the newest).
type MediaSearcher interface {
	SearchMedia(ctx context.Context, chat *Chat, f MediaFilter, before int)
}

// Presser : a backend that presses the buttons of a bot. Press sends b
// itself (its Data), never its place in the grid: a bot that edited its
// message meanwhile would shift the grid. EvAnswer back.
type Presser interface {
	Press(ctx context.Context, chat *Chat, id int, b Button)
}

// Voter : a backend that votes in polls. Vote sends my answer to the poll of
// message id: the PollOption.ID of each option chosen, none to take my vote
// back. The new state comes back through EvPoll, a refusal through an
// EvAnswer with Err.
type Voter interface {
	Vote(ctx context.Context, chat *Chat, id int, optionIDs []string)
}

// PollSender : a backend that creates polls (/poll). EvSent back like a text
// send.
type PollSender interface {
	SendPoll(ctx context.Context, chat *Chat, p PollSpec, tmpID int64)
}

// BotMenu : a backend that reads the menu of a bot, for its private chat
// (Chat.Bot). EvBotMenu back; nothing when the read fails: no menu to show.
type BotMenu interface {
	LoadBotMenu(ctx context.Context, chat *Chat)
}

// AllCaps : every capability on — Telegram, and the tests that draw a message
// with nothing gated off.
func AllCaps() Caps {
	return Caps{ReadReceipts: true, Reactions: true, Edit: true, Delete: true, Whois: true, Search: true,
		GlobalSearch: true, Contacts: true, Resolve: true, Sync: true, Leave: true, Block: true, Gifs: true, Stickers: true, StickerSearch: true, History: true, Forward: true, Pin: true,
		Buttons: true, Polls: true, PollCreate: true}
}

// Poster : how a backend talks to the UI — the event channel, a blocking and
// a non-blocking send, the panic guard of its goroutines, and the answer of a
// method with no network work (Refuse, Warn). Embedded by every backend: one
// copy of each, not one per network.
type Poster struct {
	Events chan<- Event
	Done   <-chan struct{}
}

// SetContext is called before the backend starts.
func (p *Poster) SetContext(ctx context.Context) { p.Done = ctx.Done() }

func (p Poster) Post(e Event) {
	select {
	case p.Events <- e:
	case <-p.Done:
	}
}

// PostNB : non-blocking send for the callbacks that must not block.
func (p Poster) PostNB(e Event) {
	select {
	case p.Events <- e:
	default:
	}
}

// Progress counts the bytes of a download and posts EvDownloadProgress at
// each whole percent of Total, without blocking: a report lost is caught up
// by the next one, and EvDownloaded ends it anyway. Safe for the parts of a
// parallel download; Total <= 0 posts nothing.
type Progress struct {
	Poster
	Media     *Media
	Total     int64
	done, pct atomic.Int64
}

// Add counts n bytes written.
func (p *Progress) Add(n int) {
	if p == nil || p.Total <= 0 {
		return
	}
	done := p.done.Add(int64(n))
	pct := done * 100 / p.Total
	for last := p.pct.Load(); pct > last; last = p.pct.Load() {
		if p.pct.CompareAndSwap(last, pct) {
			p.PostNB(EvDownloadProgress{Media: p.Media, Done: done, Total: p.Total})
			return
		}
	}
}

// Refuse posts ev from a goroutine of its own, the shape of every other
// answer, for a method with no network work (one the network has no
// equivalent of, or an answer already at hand): the method gives the hand
// back at once, and Post, unlike PostNB, never drops the event the window
// waits for when the UI channel is full.
func (p Poster) Refuse(name string, ev Event) {
	go func() {
		defer p.Guard(name, nil)
		p.Post(ev)
	}()
}

// Warn : Refuse for a method the UI waits no event from — a WARN line of the
// debug log (/debug) is all it leaves.
func (p Poster) Warn(net, name string) {
	p.Refuse(name, EvLog{Level: "WARN", Msg: net + ": " + name + " not supported"})
}

// Guard, deferred in a goroutine: a panic would kill the terminal and leave
// the UI waiting for a terminal event that never comes. onPanic gets its text.
func (p Poster) Guard(name string, onPanic func(err string)) {
	r := recover()
	if r == nil {
		return
	}
	p.PostNB(EvLog{Level: "ERROR", Msg: i18n.T("panic_in", name, r)})
	p.PostNB(EvLog{Level: "DEBUG", Msg: name + ": " + string(debug.Stack())}) // /debug keeps the trace
	if onPanic != nil {
		onPanic(fmt.Sprint(r))
	}
}
