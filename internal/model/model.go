// Package model holds the types shared by the backends (tgc, dsc, irc) and the UI.
package model

import (
	"context"
	"strings"
	"time"
)

type ChatKind int

const (
	ChatUser ChatKind = iota
	ChatGroup
	ChatChannel
)

// NetModule : the module of a network key, the part before ":" ("irc" for
// "irc:libera"); a network of one account is its own module ("telegram").
func NetModule(net string) string {
	m, _, _ := strings.Cut(net, ":")
	return m
}

// ChatKey identifies a chat across networks: Discord snowflakes and TDLib
// ids can collide, the net disambiguates.
type ChatKey struct {
	Net string
	ID  int64
}

// Peer, PhotoLoc, Media.Loc and Msg.FromPhoto: opaque backend handles — the
// UI carries them, only the owning backend reads them.
type Chat struct {
	// Net : network that owns this chat; stamped by the UI dispatch, never
	// empty afterwards.
	Net   string
	ID    int64 // TDLib id, unique across all kinds
	Kind  ChatKind
	Title string
	// Group : section of the sidebar inside the network (a Discord guild);
	// the Title of a grouped chat starts with Group + " / ".
	Group    string
	Username string
	Peer     any
	// Channel : peer backed by a Telegram channel — broadcast AND megagroup
	// (a megagroup keeps Kind ChatGroup). Its message ids never show up in a
	// global delete update.
	Channel bool
	// Bot : the private chat is with a bot (its menu of commands).
	Bot bool
	// Undeletable : the network cannot delete this chat (a Discord guild
	// channel); the menu does not offer it.
	Undeletable bool
	Unread      int
	// UnreadReactions : reactions to my messages not read yet — the badge of
	// the official Telegram clients. Set by the dialog list and by a live
	// reaction, cleared on the server when the window is looked at (markRead).
	UnreadReactions bool
	// UnreadMentions : mentions of me not read yet — the @ badge of the
	// official Telegram clients, which reading the history leaves on. Set by
	// the dialog list and by a message with Msg.Mentioned, cleared on the
	// server by markRead.
	UnreadMentions bool
	// LastReaction : the last reaction of someone else to my messages not
	// seen yet — its emoji, or a generic one when the network only says there
	// are some (the dialog list); ReactedMsg : the message it went to, 0 when
	// unknown. Cleared by markRead.
	LastReaction    string
	ReactedMsg      int
	ReadInboxMaxID  int
	ReadOutboxMaxID int // last of my messages read by the chat (✓✓ tick)
	Pinned          bool
	// Reactions : reactions allowed in this chat. nil = every reaction of the
	// account (ChatReactionsAll, or full record never read); empty non-nil =
	// none (ChatReactionsNone).
	Reactions []string
	// Customs : custom emojis of the room (Discord guild), ":name:" each —
	// offered by the picker, sent as they are (the backend knows the ids).
	Customs    []string
	CustomLocs map[string]any // image of each custom emoji, keyed like Customs (Discord CDN); nil with none
	TopMessage int
	LastDate   time.Time
	PhotoLoc   any // profile photo (small size), nil with no photo
}

func (c *Chat) Key() ChatKey { return ChatKey{Net: c.Net, ID: c.ID} }

type MediaKind int

const (
	MediaPhoto MediaKind = iota
	MediaSticker
	MediaGIF
	MediaVideo
	MediaVoice
	MediaAudio
	MediaFile
	MediaOther  // geo, contact, poll…: label only
	MediaAvatar // profile photo: 2 cells x 1 line, never inside a message
	// MediaWebPage : link preview. Added at the end of the list — the cache keeps
	// Kind as an integer, a new number would change the meaning of written messages.
	MediaWebPage
	MediaMap // location, live position, venue: OSM map (same rule: end of the list)
)

type MediaState int

const (
	MediaNone MediaState = iota
	MediaLoading
	MediaReady
	MediaFailed
)

type Media struct {
	Kind     MediaKind
	Label    string // "[photo 640x480 · 42 KB]"
	W, H     int
	Size     int64
	Duration float64
	Name     string // link preview: the description
	Mime     string
	Ext      string
	Loc      any // nil for MediaOther
	// Full : larger variant of a photo (Telegram size above 800 px), nil when
	// the line already has the largest. The preview and "o" take it, to a
	// file of its own; the line keeps Loc.
	Full      *Media
	Emoji     string  // sticker
	URL       string  // link preview: the page ("o" opens it, not the file)
	Animated  bool    // .tgs / webm sticker: text only
	Lat, Long float64 // MediaMap : coordinates of the point
	Wave      []byte  // voice/audio: waveform, values 0–31, at most 100 points; nil = not known yet

	// Filled by the UI from the events.
	Path   string
	State  MediaState
	Err    string
	Frames [][]byte // PNG; 1 frame if still
	FrameW int
	FrameH int
	Delay  time.Duration
	Frame  int
	Next   time.Time // next frame (animation)
	Paused bool      // video, or the sound of AudioOn: play stopped (keys l and s)
	// AudioOn : this voice/audio holds the sound player, playing or paused
	// (Paused). AudioPos : where the play is, in seconds.
	AudioOn  bool
	AudioPos float64
	// Want : frames asked of the current decoding; > len(Frames) while a video
	// decodes step by step (the "decoding 42 %" label).
	Want     int
	KittyID  uint32 // current image in the terminal (0 = not sent)
	KittyAlt uint32 // second animation buffer: the next frame goes there
	// KittyAnim : frames of Frames the terminal holds under KittyID and plays
	// itself (kitty, Ghostty 1.4); 0 = ttyloom sends each frame (KittyAlt).
	// KittyRun : play state last sent for KittyID (media.KittyAnimate), 0 none.
	KittyAnim int
	KittyRun  int
	// DLDone/DLTotal : bytes of the download on its way and bytes expected
	// (EvDownloadProgress), 0 when the network gives no size.
	DLDone, DLTotal int64
	// CellW/CellH : cell size used to decode the frames. Different from the cell
	// size of the terminal (font zoom) = stale frames, to decode again.
	CellW int
	CellH int
	// Refused : with State MediaFailed, the file came whole and the decoder
	// refused it (too large, out of proportion, not an image); Err says why.
	// A fresh location of its message does not download it again. False:
	// the download itself failed.
	Refused bool
}

func (m *Media) Previewable() bool {
	switch m.Kind {
	case MediaPhoto, MediaGIF, MediaVideo, MediaAvatar, MediaWebPage:
		return m.Loc != nil
	case MediaMap: // no Telegram Loc: the map comes from OSM, not from the Telegram network
		return true
	case MediaSticker:
		return m.Loc != nil && !m.Animated
	}
	return false
}

type Quote struct {
	ID   int
	From string
	Text string
}

type Reaction struct {
	Emoji string
	Count int
	Mine  bool
}

// ButtonKind : what pressing a Button does. A new kind goes at the end of the
// list: the cache keeps Kind as an integer.
type ButtonKind int

const (
	BtnOff      ButtonKind = iota // an action ttyloom does not handle: drawn, a press only says so
	BtnCallback                   // Data goes back to the bot (Presser)
	BtnURL                        // opens URL
	BtnCopy                       // copies Data, a text
	BtnProfile                    // opens the private chat of a user: Data holds its id, in decimal
	BtnText                       // bot keyboard: sends Label as a message
)

// Button : one button of a bot, under a message (Msg.Buttons) or on its
// keyboard (Keyboard.Rows). Label is the raw text of the network: the UI
// cleans it. URL and Data serve the Kind.
type Button struct {
	Label string
	Kind  ButtonKind
	URL   string
	Data  []byte
}

// Keyboard : the keyboard a bot sends with a message, a panel of buttons
// above the input line of the chat. SingleUse : hidden after one press.
// Hide : the bot takes its keyboard back (no Rows).
type Keyboard struct {
	Rows            [][]Button
	SingleUse, Hide bool
}

// PollOption : one answer of a Poll. ID is the handle of the network for a
// vote (Voter). Text is raw: the UI cleans it. Mine : I chose it. Correct :
// the right answer of a quiz, once the network says it.
type PollOption struct {
	ID, Text      string
	Votes         int
	Mine, Correct bool
}

// Poll : the poll of a message (Msg.Poll). Question and Solution are raw:
// the UI cleans them. Results : the counts of the options are known (I
// voted, or the poll is closed); Total counts the voters either way. Multi :
// more than one answer allowed. Quiz : one answer is right, Solution says why.
type Poll struct {
	Question                     string
	Options                      []PollOption
	Total                        int
	Multi, Quiz, Closed, Results bool
	Solution                     string
}

// PollSpec : a poll to create (PollSender), a question and its answers.
type PollSpec struct {
	Question string
	Options  []string
	Multi    bool
}

type SpanKind int

const (
	SpanBold SpanKind = iota + 1
	SpanItalic
	SpanUnderline
	SpanStrike
	SpanCode
	SpanPre // Lang: language of the block
	SpanSpoiler
	SpanQuote   // blockquote
	SpanURL     // URL: the target (render still SafeURL-filters it)
	SpanMention // UserID: the peer when known (mention by id), 0 otherwise
)

// Span : one style range of Msg.Text, offsets in runes [Start, End).
type Span struct {
	Start, End int
	Kind       SpanKind
	URL        string
	UserID     int64
	Lang       string
}

type SegKind int

const (
	SegPlain   SegKind = iota
	SegPre             // Lang
	SegMention         // UserID: a member with no @username, mentioned by id
)

// Seg : one block of a styled send (fences, /me, Ctrl+B/I/U runs), in
// document order. Bold/Italic/Underline stack on a plain segment.
type Seg struct {
	Text                    string
	Kind                    SegKind
	Lang                    string
	Bold, Italic, Underline bool
	UserID                  int64 // SegMention
	// Literal : the text shows as it is — a network whose plain text is
	// markup (Discord) escapes its markers (the arm of ¯\_(ツ)_/¯).
	Literal bool
}

// SegBreak : a line break sits between two segments only around a fence;
// the styled runs of one line (Ctrl+B/I/U) follow one another.
func SegBreak(segs []Seg, i int) bool {
	return i > 0 && (segs[i-1].Kind == SegPre || segs[i].Kind == SegPre)
}

type Msg struct {
	LiveAt time.Time // Last live UI update; history requests cannot replace later updates.
	// Net : network that owns this message; stamped by the UI dispatch, never
	// empty afterwards.
	Net       string
	ID        int
	TmpID     int64 // local message waiting to be sent
	ChatID    int64
	ChatLabel string // chat title, shown by the aggregated view
	Date      time.Time
	From      string
	FromID    int64
	FromPhoto any // profile photo of the author, nil with no photo
	Out       bool
	Text      string
	Entities  []Span
	Media     *Media
	// More : the media after Media, for a network that sends several with one
	// message (Discord attachments). The UI shows each on lines of its own.
	More []*Media
	// Poll : the poll the message carries, nil with none. A poll is not a
	// media: Media stays nil.
	Poll    *Poll
	Reply   *Quote
	FwdFrom string
	Edited  bool
	Deleted bool
	// Pinned : the message is pinned in its chat. Set by the backends from the
	// server data; a live change comes through EvPinned.
	Pinned    bool
	Reactions []Reaction
	// Buttons : rows of bot buttons under the message. Keyboard : the bot
	// keyboard the message carries, nil with none. ForceReply : the bot asks
	// for a reply to the message.
	Buttons    [][]Button
	Keyboard   *Keyboard
	ForceReply bool
	Service    string // service message ("alice joined"); Text is ignored
	// Notice : a message no program answers (IRC NOTICE): it fires no hook.
	Notice bool
	// Mentioned : the network counts the message as an unread mention of me
	// (Telegram: a mention or a reply to me, not read yet).
	Mentioned bool
	// Action : IRC /me line; Text already reads "* nick does", so no <nick>.
	Action bool
	// HoleBelow : the history between this message and the one before it in
	// the disk cache is not loaded. Only the UI sets it (a backend never
	// does): the cache keeps a hole marked until a window fills it.
	HoleBelow bool
	Pending   bool
	Err       string
}

// Key : the chat the message belongs to, not the message itself.
func (m *Msg) Key() ChatKey { return ChatKey{Net: m.Net, ID: m.ChatID} }

// Summary : what a one-line view shows of m (a quote, a search hit) — its
// service line, else its text, else the label of its media, else the
// question of its poll.
func (m *Msg) Summary() string {
	switch {
	case m.Service != "":
		return m.Service
	case m.Text != "":
		return m.Text
	case m.Media != nil:
		return m.Media.Label
	case m.Poll != nil:
		return "📊 " + m.Poll.Question
	}
	return ""
}

// Event : events posted by the backends (and by the UI for its own goroutines).
type Event any

// Envelope tags a backend event with the network it came from. Backends
// post bare Events; the per-backend forwarder in main wraps them.
type Envelope struct {
	Net     string
	Ev      Event
	Session context.Context
}

// EvLines : lines of text to show — the answer of an IRC command (WHO,
// MOTD…). ChatID names the chat of the window the command came from; 0 =
// the status window.
type EvLines struct {
	ChatID int64
	Lines  []string
	// Quiet : lines nobody waits for (MOTD, notice of the server, login
	// done): window 0 takes them without counting them as activity.
	Quiet bool
}

type EvAuthPrompt struct {
	Question string
	Secret   bool
	Reply    chan string
}

// EvQR : QR login token to show. The URL is built locally
// (tg://login?token=…): it is worth a session, so it is never logged.
type EvQR struct {
	URL     string
	Expires time.Time
	// Hint, Keys : keys of the catalogue of the network for the two lines of
	// the box — where the phone finds the scanner, what Enter does. Keys, not
	// texts: the box translates them at each drawing (/set lang).
	Hint, Keys string
}

// EvQRDone : the QR has no reason to stay (scanned, dropped, failed) —
// the overlay and the prompt beside it close.
type EvQRDone struct{}

type EvReady struct {
	SelfID   int64
	SelfName string
	Bot      bool
}

// EvSelfName : the account goes by a new name on its network (IRC: a NICK of
// ours, a nick taken back after a 433) — the one of mentions, hooks and /me.
type EvSelfName struct{ Name string }

type EvConnected struct{}
type EvDisconnected struct{}

// EvStopped : the Run of the backend is over. Err is empty when it was asked
// to end (logout, quit), the error otherwise — the network is gone either
// way, until the next /<net> login.
type EvStopped struct{ Err string }
type EvLog struct{ Level, Msg string }
type EvDialogs struct {
	Chats []*Chat
	Err   string
	// Complete : the list is the whole account; chats of this network missing
	// from it are gone.
	Complete bool
	// Started : when a list read page by page began (zero: a snapshot). A chat
	// active since then may have moved past the pages: it is not gone.
	Started time.Time
}
type EvNewMessage struct {
	Msg  Msg
	Chat *Chat
}
type EvEditMessage struct{ Msg Msg }
type EvDeleted struct {
	ChatID int64 // 0 = unknown, look everywhere
	IDs    []int
}
type EvTyping struct {
	ChatID int64
	Who    string
}
type EvHistory struct {
	Started time.Time
	ChatID  int64
	Msgs    []Msg // from the oldest to the newest
	Older   bool  // loading upwards
	Since   bool  // sync step: messages newer than a known id
	Done    bool  // nothing left before
	// Around : page centred on AroundID (precise jump) — neither the top nor the
	// bottom of the window, it slots in.
	Around   bool
	AroundID int
	Err      string
}
type EvSearch struct {
	Started time.Time
	ChatID  int64
	Query   string
	Msgs    []Msg // from the oldest to the newest
	Err     string
}

// SearchHit : one global search result. A Chat and not an id: it carries the
// Peer, the only way to open the chat, and the UI replaces it with the pointer
// it already knows when there is one.
type SearchHit struct {
	Chat  *Chat
	MsgID int
	Date  time.Time
	From  string
	Text  string
}

// EvSearchGlobal : answer of messages.searchGlobal (Ctrl+F twice). Query is
// the query sent: the UI drops the answers of a query it gave up.
type EvSearchGlobal struct {
	Query string
	Hits  []SearchHit
	Err   string
}

// EvContacts : contacts of the account (contacts.getContacts), asked only
// once per session, when "new chat" opens for the first time.
type EvContacts struct {
	Peers []*Chat
	Err   string
}

// EvContactsFound : answer of contacts.search (the "on Telegram" section of
// "new chat"). Query is the query sent: the UI drops the answers of a query
// it gave up.
type EvContactsFound struct {
	Query string
	Peers []*Chat
	Err   string
}

// EvDownloadProgress : bytes of a download received so far, posted at each
// whole percent of Total (Progress).
type EvDownloadProgress struct {
	Media       *Media
	Done, Total int64
}

// EvPinned : the pinned messages of a chat changed. A live update names the
// messages (IDs) and their new state. A fetch (chat opened, pin list re-read)
// posts Fetched true with the newest pinned message whole (Top), nil when the
// chat has none; IDs is then empty.
type EvPinned struct {
	ChatID  int64
	IDs     []int
	Pinned  bool
	Fetched bool
	Top     *Msg
}

type EvEdited struct {
	ChatID int64
	ID     int
	Err    string
}
type EvSent struct {
	ChatID int64
	TmpID  int64
	ID     int
	Err    string
}
type EvChat struct {
	Request uint64
	Query   string
	Chat    *Chat
	Err     string
}

// EvUpload : progress of a file upload, for the status bar.
type EvUpload struct{ Text string }
type EvDownloaded struct {
	Media *Media
	Path  string
	Err   string
}
type EvReactions struct {
	ChatID    int64
	ID        int
	Reactions []Reaction
	// Refetch : state that comes from a re-read of the message, not from an
	// update. The server can answer before it applies the reaction: an empty
	// list from there never wipes the one already shown.
	Refetch bool
	// New : the emoji someone else just reacted with to one of my messages —
	// "" when the change is not that (a removal, my own, another's message);
	// By : who, "" when unknown.
	New, By string
}

// EvReactionsList : reactions the account can use (global Telegram list),
// posted at connection time.
type EvReactionsList struct{ Emojis []string }

// EvReactionsTop : the reactions the account uses most, most used first, as
// the network counts them (synced with the other apps of the account), posted
// at connection time. A new one replaces the one before.
type EvReactionsTop struct{ Emojis []string }

// EvChatReactions : reactions allowed in a chat. Emojis nil and None false
// = no restriction (every reaction of the account).
type EvChatReactions struct {
	ChatID int64
	Emojis []string
	None   bool
}

// EvWho : answer of WhoRead (React false) or WhoReacted (React true) — one
// line for the hover popup of the tick or of the reactions.
type EvWho struct {
	ChatID int64
	ID     int
	React  bool
	Text   string
}

// EvReactionFailed : reaction refused by the server. Reason is the text to
// show in the chat window, the log is not enough.
type EvReactionFailed struct {
	ChatID int64
	ID     int
	Emoji  string
	Reason string
}

// EvAnswer : the answer to a bot button pressed (Presser) on message ID.
// Text : what the bot says, Alert true when it wants it acknowledged. URL : a
// link the bot gives, shown and never opened by itself. Err : the press
// failed. All empty: no answer, the button is free again.
type EvAnswer struct {
	ChatID int64
	ID     int
	Text   string
	Alert  bool
	URL    string
	Err    string
}

// EvPoll : the new state of the poll of message ID (a vote, mine or
// another's; the poll closed). Min : the network left my votes out, Mine is
// false on every option: the UI keeps the Mine it has.
type EvPoll struct {
	ChatID int64
	ID     int
	Poll   *Poll
	Min    bool
}

// BotCmd : one command of the menu of a bot. Cmd has no leading "/". Both are
// raw: the UI cleans them.
type BotCmd struct{ Cmd, Desc string }

// EvBotMenu : the menu of the bot of a private chat (BotMenu). Web : the menu
// button of the bot opens a web app, which ttyloom does not show.
type EvBotMenu struct {
	ChatID   int64
	Commands []BotCmd
	Web      bool
}
type EvInfo struct {
	ChatID int64
	ID     int
	Lines  []string
}
type EvReadOutbox struct {
	ChatID int64
	MaxID  int
}
type EvReadInbox struct {
	ChatID int64
	MaxID  int
	// Unread : StillUnreadCount of the server, valid only if HasUnread.
	Unread    int
	HasUnread bool
}
type EvWhois struct {
	ChatID int64
	Lines  []string
	Err    string
}
type EvPresence struct {
	UserID int64 // user id = TDLib id of the private chat
	Status string
}

// Participant : one line of the member box (F3). The backend sends Text and
// Name raw: the UI cleans them when the event comes in. An empty Query = the
// line is not clickable (a counter, a state message).
type Participant struct {
	Text   string
	Name   string // the name alone, without the marks of Text (★, " (me)", @+): what a mention inserts
	Query  string // /query on click: @username, or user id when there is none
	Online bool   // shown in the accent colour
}

type EvParticipants struct {
	ChatID int64
	Lines  []Participant
	Err    string
}

// Gif : one result of the GIF search (Ctrl+G). Preview is what the box shows,
// downloaded and decoded like any media; Send is the opaque handle the owning
// backend reads to post it (an inline result on Telegram, a page URL on
// Discord).
type Gif struct {
	Preview *Media
	Send    any
}

// Sticker : one sticker the account can send. Preview is its still picture
// (nil: none to show), Send the handle of its network for SendSticker; Emoji,
// Name and Tags serve the search of the box.
type Sticker struct {
	Preview           *Media
	Send              any
	Emoji, Name, Tags string
}

// StickerSection : a titled run of stickers of the box (recents, favorites, a
// pack, a server). Key set and Stickers nil: a pack not loaded yet, that
// LoadStickerPack fills.
type StickerSection struct {
	Title    string
	Key      string
	Stickers []Sticker
}

// EvStickers : answer of LoadStickers, the sections of the box.
type EvStickers struct {
	ChatID   int64
	Sections []StickerSection
	Err      string
}

// EvStickerPack : answer of LoadStickerPack, the stickers of the pack Key.
type EvStickerPack struct {
	ChatID   int64
	Key      string
	Stickers []Sticker
	Err      string
}

// EvStickerSearch : answer of SearchStickers. Query is the emoji asked: the UI
// drops the answers of a query it gave up.
type EvStickerSearch struct {
	ChatID   int64
	Query    string
	Stickers []Sticker
	Err      string
}

// EvGifs : answer of SearchGifs. Query is the query sent: the UI drops the
// answers of a query it gave up.
type EvGifs struct {
	Query string
	Gifs  []Gif
	Err   string
}

// EvQuote : the quote of a reply, read after the reply was posted (Telegram
// reads it off the update loop). Only the quote changes: a delete or
// reactions that came meanwhile stay.
type EvQuote struct {
	ChatID int64
	ID     int
	Quote  Quote
}

// MediaFilter : a tab of the media browser (Ctrl+M).
type MediaFilter int

const (
	TabMedia MediaFilter = iota // photos and videos
	TabGIFs
	TabFiles // files, audio, voice
)

// Keeps tells whether md belongs to tab f. The networks filter on their
// server as close as they can, then keep what this says.
func (f MediaFilter) Keeps(md *Media) bool {
	if md == nil || md.Loc == nil {
		return false
	}
	switch f {
	case TabMedia:
		return md.Kind == MediaPhoto || md.Kind == MediaVideo
	case TabGIFs:
		return md.Kind == MediaGIF
	case TabFiles:
		return md.Kind == MediaFile || md.Kind == MediaAudio || md.Kind == MediaVoice
	}
	return false
}

// MediaItem : one entry of the media browser — the message, and a small
// picture for its cell when the network has one (nil: the media of the
// message itself, or a label).
type MediaItem struct {
	Msg   Msg
	Thumb *Media
}

// EvMedia : a page of SearchMedia, newest first. Before is the page asked (a
// stale answer is dropped); Next the message to ask the next page before, 0
// once the list is over.
type EvMedia struct {
	ChatID int64
	Filter MediaFilter
	Before int
	Items  []MediaItem
	Next   int
	Err    string
}

// EvChatGone : chat left or blocked — the UI drops the entry from the
// sidebar and closes the bound windows. The cached history goes with them
// only on a network with server history (Caps.History); on IRC the file is
// the only copy, it stays and plays again when the chat opens again.
type EvChatGone struct{ ChatID int64 }

// DefaultReactions : fallback when the backend cannot give the list of the
// reactions of the account (call failed or slow) — the most common ones, taken
// by every chat with no restriction. The UI starts from them, otherwise
// nothing could be reacted to before the answer.
var DefaultReactions = []string{"👍", "👎", "❤", "🔥", "🥰", "👏", "😁", "🤔", "🤯", "😱", "🤬", "😢", "🎉", "🤩", "🙏", "👌", "😍", "💯", "🤣", "😭"}
