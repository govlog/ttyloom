//go:build demo

package demo

import (
	"context"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/govlog/ttyloom/internal/config"
	"github.com/govlog/ttyloom/internal/model"
)

// Backend : one demo network. It answers the client from its world; every
// method gives the hand back at once and posts its answer from a goroutine,
// like a real network does.
type Backend struct {
	model.Poster
	net string
	w   *world

	// The scene: steps, played by Run after wait gave the signal of the
	// recording script; sleep waits between two steps. Tests replace both.
	steps  []step
	wait   func(ctx context.Context) error
	sleep  func(ctx context.Context, d time.Duration)
	played chan struct{}
}

var (
	_ model.Backend       = (*Backend)(nil)
	_ model.MediaSearcher = (*Backend)(nil)
	_ model.Voter         = (*Backend)(nil)
)

func newBackend(net string, w *world, ev chan<- model.Event) *Backend {
	return &Backend{Poster: model.Poster{Events: ev}, net: net, w: w, played: make(chan struct{}),
		wait: waitFile(filepath.Join(config.Dir(), "demo-go")), sleep: sleep}
}

// Caps : what the real network of the same name can do, less what the demo
// has no answer for (a poll to create, bot buttons, a forward, a block).
func (b *Backend) Caps() model.Caps {
	switch model.NetModule(b.net) {
	case "telegram":
		c := model.AllCaps()
		c.PollCreate, c.Buttons, c.Forward, c.Sync, c.Block = false, false, false, false, false
		return c
	case "discord":
		return model.Caps{Reactions: true, AnyReaction: true, Edit: true, Delete: true, Gifs: true, Search: true, GlobalSearch: true, History: true, Pin: true}
	}
	return model.Caps{Whois: true, Resolve: true, Leave: true}
}

// Run says the account is there, plays the scene once the signal is there,
// then lasts as long as ctx.
func (b *Backend) Run(ctx context.Context) error {
	b.Post(model.EvReady{SelfID: selfID, SelfName: selfName})
	b.Post(model.EvConnected{})
	if model.NetModule(b.net) == "telegram" {
		b.Post(model.EvReactionsList{Emojis: []string{"👍", "❤", "🔥", "🎉", "😂", "👀", "🙏", "🤔"}})
		b.Post(model.EvReactionsTop{Emojis: []string{"👍", "🔥", "😂"}})
		b.Post(model.EvPresence{UserID: aliceID, Status: "online"})
	}
	if b.wait(ctx) == nil {
		b.play(ctx)
	}
	<-ctx.Done()
	return nil
}

// --- chats and history ---

func (b *Backend) LoadDialogs(context.Context) {
	b.Refuse("LoadDialogs", model.EvDialogs{Chats: b.w.chats, Complete: true})
}

// page copies the messages of chat that keep says to keep.
func (b *Backend) page(chat *model.Chat, keep func(m *model.Msg) bool) []model.Msg {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	var out []model.Msg
	for i := range b.w.hist[chat.ID] {
		if m := &b.w.hist[chat.ID][i]; keep(m) {
			out = append(out, *m)
		}
	}
	return out
}

func (b *Backend) LoadHistory(_ context.Context, chat *model.Chat, beforeID, limit int) {
	msgs := b.page(chat, func(m *model.Msg) bool { return beforeID == 0 || m.ID < beforeID })
	done := len(msgs) <= limit
	if !done {
		msgs = msgs[len(msgs)-limit:]
	}
	b.Refuse("LoadHistory", model.EvHistory{Started: time.Now(), ChatID: chat.ID, Msgs: msgs, Older: beforeID > 0, Done: done})
}

func (b *Backend) LoadHistoryAround(_ context.Context, chat *model.Chat, id, limit int) {
	msgs := b.page(chat, func(m *model.Msg) bool { return true })
	at, _ := slices.BinarySearchFunc(msgs, id, func(m model.Msg, id int) int { return m.ID - id })
	lo, hi := max(0, at-limit/2), min(len(msgs), at+limit/2+1)
	b.Refuse("LoadHistoryAround", model.EvHistory{Started: time.Now(), ChatID: chat.ID, Msgs: msgs[lo:hi], Around: true, AroundID: id, Done: lo == 0})
}

func (b *Backend) LoadHistorySince(_ context.Context, chat *model.Chat, minID, limit int) {
	msgs := b.page(chat, func(m *model.Msg) bool { return m.ID > minID })
	b.Refuse("LoadHistorySince", model.EvHistory{Started: time.Now(), ChatID: chat.ID, Msgs: msgs[:min(len(msgs), limit)], Since: true})
}

// --- sends: the message goes in the history, its id comes back ---

func (b *Backend) sent(name string, chat *model.Chat, tmpID int64, m model.Msg) {
	m.ChatID, m.Date, m.From, m.FromID, m.Out = chat.ID, time.Now(), selfName, selfID, true
	m = b.w.put(m)
	go func() {
		defer b.Guard(name, nil)
		b.Post(model.EvSent{ChatID: chat.ID, TmpID: tmpID, ID: m.ID})
		// A media comes back whole, as a real network sends it: the line the
		// client drew while it waited has no picture to show.
		if m.Media != nil {
			b.Post(model.EvNewMessage{Msg: m, Chat: chat})
		}
	}()
}

func (b *Backend) Send(_ context.Context, chat *model.Chat, text string, tmpID int64) {
	b.sent("Send", chat, tmpID, model.Msg{Text: text})
}

func (b *Backend) SendReply(_ context.Context, chat *model.Chat, text string, replyTo int, tmpID int64) {
	m := model.Msg{Text: text}
	b.w.mu.Lock()
	if to := b.w.find(chat.ID, replyTo); to != nil {
		m.Reply = &model.Quote{ID: to.ID, From: to.From, Text: to.Summary()}
	}
	b.w.mu.Unlock()
	b.sent("SendReply", chat, tmpID, m)
}

func (b *Backend) SendStyled(_ context.Context, chat *model.Chat, segs []model.Seg, tmpID int64) {
	var text strings.Builder
	for _, s := range segs {
		text.WriteString(s.Text)
	}
	b.sent("SendStyled", chat, tmpID, model.Msg{Text: text.String()})
}

func (b *Backend) SendPre(_ context.Context, chat *model.Chat, text string, tmpID int64) {
	b.sent("SendPre", chat, tmpID, model.Msg{Text: text})
}

func (b *Backend) SendPhoto(_ context.Context, chat *model.Chat, path, caption string, _ bool, tmpID int64) {
	b.sent("SendPhoto", chat, tmpID, model.Msg{Text: caption, Media: &model.Media{Kind: model.MediaPhoto, Label: "[photo]", Ext: filepath.Ext(path), Loc: path}})
}

func (b *Backend) SendFile(_ context.Context, chat *model.Chat, path, caption string, _ bool, tmpID int64) {
	name := filepath.Base(path)
	b.sent("SendFile", chat, tmpID, model.Msg{Text: caption, Media: &model.Media{Kind: model.MediaFile, Name: name, Label: "[file " + name + "]", Ext: filepath.Ext(path), Size: size(path), Loc: path}})
}

func (b *Backend) SendGif(_ context.Context, chat *model.Chat, g model.Gif, tmpID int64) {
	path, _ := g.Send.(string)
	b.sent("SendGif", chat, tmpID, model.Msg{Media: gif(path)})
}

func (b *Backend) SendSticker(_ context.Context, chat *model.Chat, s model.Sticker, tmpID int64) {
	path, _ := s.Send.(string)
	b.sent("SendSticker", chat, tmpID, model.Msg{Media: sticker(path)})
}

// --- changes to a message ---

func (b *Backend) Edit(_ context.Context, chat *model.Chat, id int, text string) {
	b.w.mu.Lock()
	if m := b.w.find(chat.ID, id); m != nil {
		m.Text, m.Edited = text, true
	}
	b.w.mu.Unlock()
	b.Refuse("Edit", model.EvEdited{ChatID: chat.ID, ID: id})
}

func (b *Backend) EditStyled(ctx context.Context, chat *model.Chat, id int, segs []model.Seg) {
	var text strings.Builder
	for _, s := range segs {
		text.WriteString(s.Text)
	}
	b.Edit(ctx, chat, id, text.String())
}

func (b *Backend) Delete(_ context.Context, chat *model.Chat, id int) {
	b.w.mu.Lock()
	b.w.hist[chat.ID] = slices.DeleteFunc(b.w.hist[chat.ID], func(m model.Msg) bool { return m.ID == id })
	b.w.mu.Unlock()
	b.Refuse("Delete", model.EvDeleted{ChatID: chat.ID, IDs: []int{id}})
}

// React puts my reaction e on the message, or takes it back.
func (b *Backend) React(_ context.Context, chat *model.Chat, id int, e string) {
	b.w.mu.Lock()
	var now []model.Reaction
	if m := b.w.find(chat.ID, id); m != nil {
		m.Reactions = toggle(m.Reactions, e)
		now = slices.Clone(m.Reactions)
	}
	b.w.mu.Unlock()
	b.Refuse("React", model.EvReactions{ChatID: chat.ID, ID: id, Reactions: now})
}

// toggle : rs with my reaction e added, or removed when it was there.
func toggle(rs []model.Reaction, e string) []model.Reaction {
	for i := range rs {
		if rs[i].Emoji != e {
			continue
		}
		if rs[i].Mine {
			rs[i].Mine, rs[i].Count = false, rs[i].Count-1
		} else {
			rs[i].Mine, rs[i].Count = true, rs[i].Count+1
		}
		return slices.DeleteFunc(rs, func(r model.Reaction) bool { return r.Count <= 0 })
	}
	return append(rs, model.Reaction{Emoji: e, Count: 1, Mine: true})
}

func (b *Backend) Pin(_ context.Context, chat *model.Chat, id int, pin bool) {
	b.Refuse("Pin", model.EvPinned{ChatID: chat.ID, IDs: []int{id}, Pinned: pin})
}

// Vote puts my vote on the options of the poll of message id.
func (b *Backend) Vote(_ context.Context, chat *model.Chat, id int, optionIDs []string) {
	b.w.mu.Lock()
	var poll *model.Poll
	if m := b.w.find(chat.ID, id); m != nil && m.Poll != nil {
		p := *m.Poll
		p.Options = slices.Clone(p.Options)
		for i := range p.Options {
			if slices.Contains(optionIDs, p.Options[i].ID) && !p.Options[i].Mine {
				p.Options[i].Mine, p.Options[i].Votes = true, p.Options[i].Votes+1
			}
		}
		p.Total, p.Results = p.Total+1, true
		m.Poll, poll = &p, &p
	}
	b.w.mu.Unlock()
	if poll != nil {
		b.Refuse("Vote", model.EvPoll{ChatID: chat.ID, ID: id, Poll: poll})
	}
}

func (b *Backend) Typing(context.Context, *model.Chat, bool)  {}
func (b *Backend) MarkRead(context.Context, *model.Chat, int) {}

// --- searches and lists ---

func has(text, q string) bool { return strings.Contains(strings.ToLower(text), strings.ToLower(q)) }

func (b *Backend) Search(_ context.Context, chat *model.Chat, q string, limit int) {
	msgs := b.page(chat, func(m *model.Msg) bool { return has(m.Text, q) })
	b.Refuse("Search", model.EvSearch{Started: time.Now(), ChatID: chat.ID, Query: q, Msgs: msgs[max(0, len(msgs)-limit):]})
}

func (b *Backend) SearchGlobal(_ context.Context, q string, limit int) {
	var hits []model.SearchHit
	for _, c := range b.w.chats {
		for _, m := range b.page(c, func(m *model.Msg) bool { return has(m.Text, q) }) {
			hits = append(hits, model.SearchHit{Chat: c, MsgID: m.ID, Date: m.Date, From: m.From, Text: m.Text})
		}
	}
	b.Refuse("SearchGlobal", model.EvSearchGlobal{Query: q, Hits: hits[:min(len(hits), limit)]})
}

// people : the private chats whose title or username holds q.
func (b *Backend) people(q string) []*model.Chat {
	var out []*model.Chat
	for _, c := range b.w.chats {
		if c.Kind == model.ChatUser && (has(c.Title, q) || has(c.Username, q)) {
			out = append(out, c)
		}
	}
	return out
}

func (b *Backend) Contacts(context.Context) {
	b.Refuse("Contacts", model.EvContacts{Peers: b.people("")})
}

func (b *Backend) SearchContacts(_ context.Context, q string, limit int) {
	b.Refuse("SearchContacts", model.EvContactsFound{Query: q, Peers: b.people(q)})
}

func (b *Backend) Resolve(_ context.Context, q string, _ bool, request uint64) {
	name := strings.TrimLeft(q, "@")
	for _, c := range b.w.chats {
		if strings.EqualFold(c.Title, name) || strings.EqualFold(c.Username, name) {
			b.Refuse("Resolve", model.EvChat{Request: request, Query: q, Chat: c})
			return
		}
	}
	b.Refuse("Resolve", model.EvChat{Request: request, Query: q, Err: "no chat of that name in the demo"})
}

// Participants : the people who wrote in the chat, me last.
func (b *Backend) Participants(_ context.Context, chat *model.Chat) {
	var lines []model.Participant
	seen := map[string]bool{selfName: true}
	for _, m := range b.page(chat, func(m *model.Msg) bool { return true }) {
		if !seen[m.From] {
			seen[m.From] = true
			lines = append(lines, model.Participant{Text: m.From, Name: m.From, Query: "@" + m.From, Online: len(lines)%2 == 0})
		}
	}
	lines = append(lines, model.Participant{Text: selfName + " (me)", Name: selfName, Online: true})
	b.Refuse("Participants", model.EvParticipants{ChatID: chat.ID, Lines: lines})
}

func (b *Backend) Whois(_ context.Context, chat *model.Chat) {
	b.Refuse("Whois", model.EvWhois{ChatID: chat.ID, Lines: []string{chat.Title, "a person of the demo network"}})
}

func (b *Backend) WhoRead(_ context.Context, chat *model.Chat, id, _ int) {
	b.Refuse("WhoRead", model.EvWho{ChatID: chat.ID, ID: id, Text: "alice, bob"})
}

func (b *Backend) WhoReacted(_ context.Context, chat *model.Chat, id int, _ []model.Reaction) {
	b.Refuse("WhoReacted", model.EvWho{ChatID: chat.ID, ID: id, React: true, Text: "alice, bob"})
}

func (b *Backend) Info(_ context.Context, chat *model.Chat, id, _, _ int) {
	b.Refuse("Info", model.EvInfo{ChatID: chat.ID, ID: id})
}

// SearchMedia : the media of the chat that belong to the tab, newest first,
// in one page.
func (b *Backend) SearchMedia(_ context.Context, chat *model.Chat, f model.MediaFilter, before int) {
	var items []model.MediaItem
	for _, m := range b.page(chat, func(m *model.Msg) bool { return f.Keeps(m.Media) && (before == 0 || m.ID < before) }) {
		items = append(items, model.MediaItem{Msg: m})
	}
	slices.Reverse(items)
	b.Refuse("SearchMedia", model.EvMedia{ChatID: chat.ID, Filter: f, Before: before, Items: items})
}

// What the demo has no equivalent of: a line in the debug log.
func (b *Backend) WhoisMember(context.Context, string)     { b.Warn(b.net, "WhoisMember") }
func (b *Backend) Block(context.Context, *model.Chat)      { b.Warn(b.net, "Block") }
func (b *Backend) BlockMember(context.Context, string)     { b.Warn(b.net, "BlockMember") }
func (b *Backend) Leave(context.Context, *model.Chat)      { b.Warn(b.net, "Leave") }
func (b *Backend) DeleteChat(context.Context, *model.Chat) { b.Warn(b.net, "DeleteChat") }

// --- media ---

// Download copies the local file the media names to path.
func (b *Backend) Download(_ context.Context, m *model.Media, path string) {
	go func() {
		defer b.Guard("Download", func(err string) { b.Post(model.EvDownloaded{Media: m, Err: err}) })
		src, _ := m.Loc.(string)
		if err := copyFile(src, path); err != nil {
			b.Post(model.EvDownloaded{Media: m, Err: err.Error()})
			return
		}
		b.Post(model.EvDownloaded{Media: m, Path: path})
	}()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func (b *Backend) DownloadMap(_ context.Context, m *model.Media, _ string) {
	b.Refuse("DownloadMap", model.EvDownloaded{Media: m, Err: "no map in the demo"})
}

// SearchGifs gives the clips of the network: in the order of their dates for
// the trending ones (q empty), and from a place that depends on q for a
// search, so that two queries do not show the same first row.
func (b *Backend) SearchGifs(_ context.Context, _ *model.Chat, q string) {
	clips := b.w.gifs
	if n := len(clips); q != "" && n > 0 {
		h := fnv.New32a()
		h.Write([]byte(strings.ToLower(q)))
		at := int(h.Sum32() % uint32(n))
		clips = append(slices.Clone(clips[at:]), clips[:at]...)
	}
	gifs := make([]model.Gif, len(clips))
	for i, p := range clips {
		gifs[i] = model.Gif{Preview: gif(p), Send: p}
	}
	b.Refuse("SearchGifs", model.EvGifs{Query: q, Gifs: gifs})
}

func (b *Backend) stickers() []model.Sticker {
	out := make([]model.Sticker, len(b.w.stickers))
	for i, p := range b.w.stickers {
		out[i] = model.Sticker{Preview: sticker(p), Send: p}
	}
	return out
}

func (b *Backend) LoadStickers(_ context.Context, chat *model.Chat) {
	ev := model.EvStickers{ChatID: chat.ID}
	if s := b.stickers(); len(s) > 0 {
		ev.Sections = []model.StickerSection{{Title: "Gophers", Stickers: s}}
	}
	b.Refuse("LoadStickers", ev)
}

func (b *Backend) LoadStickerPack(_ context.Context, chat *model.Chat, key string) {
	b.Refuse("LoadStickerPack", model.EvStickerPack{ChatID: chat.ID, Key: key, Stickers: b.stickers()})
}

func (b *Backend) SearchStickers(_ context.Context, chat *model.Chat, emoji string) {
	b.Refuse("SearchStickers", model.EvStickerSearch{ChatID: chat.ID, Query: emoji, Stickers: b.stickers()})
}
