package dsc

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/diamondburned/arikawa/v3/api"
	"github.com/diamondburned/arikawa/v3/discord"
	"github.com/diamondburned/arikawa/v3/gateway"
	"github.com/diamondburned/arikawa/v3/utils/httputil"
	"github.com/diamondburned/arikawa/v3/utils/json/option"
	"github.com/diamondburned/arikawa/v3/utils/sendpart"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/media"
	"github.com/govlog/ttyloom/internal/model"
	rend "github.com/govlog/ttyloom/internal/render"
)

// The rest of the Backend interface: sends, edits, reactions, history,
// members, transfers — and the plain answers of what Discord does not do.
// Every method gives the hand back at once (goroutine + event), and every
// goroutine is guarded: a panic on remote data must not take the terminal
// down with it.

// ids reads the opaque handle of a chat: its channel, and the guild it
// belongs to (invalid for a DM). A chat whose Peer was lost still gives its
// channel — the id of a Discord chat is its channel id.
func ids(chat *model.Chat) (discord.ChannelID, discord.GuildID) {
	if p, ok := chat.Peer.(peer); ok {
		return discord.ChannelID(p.Channel), discord.GuildID(p.Guild)
	}
	return discord.ChannelID(chat.ID), 0
}

// rest gives the REST client bound to ctx: arikawa carries the context on the
// client, not on each call.
func (c *Client) rest(ctx context.Context) *api.Client { return c.state().Client.WithContext(ctx) }

// --- what Discord does not do ---

// unsupported : text shown in the window of a chat for an action Discord has
// no equivalent of.
func unsupported() string { return i18n.T("net_unsupported", Net) }

func (c *Client) SearchContacts(_ context.Context, q string, _ int) {
	c.Refuse("SearchContacts", model.EvContactsFound{Query: q, Err: unsupported()})
}

func (c *Client) Contacts(context.Context) {
	c.Refuse("Contacts", model.EvContacts{Err: unsupported()})
}

func (c *Client) Resolve(_ context.Context, q string, _ bool, request uint64) {
	c.Refuse("Resolve", model.EvChat{Request: request, Query: q, Err: unsupported()})
}

func (c *Client) Whois(_ context.Context, chat *model.Chat) {
	c.Refuse("Whois", model.EvWhois{ChatID: chat.ID, Err: unsupported()})
}

func (c *Client) WhoisMember(context.Context, string) {
	c.Refuse("WhoisMember", model.EvWhois{Err: unsupported()})
}

// WhoRead : Discord has no read receipt (Caps.ReadReceipts false), so the
// popup of the tick never opens on its own. The line says so all the same.
func (c *Client) WhoRead(_ context.Context, chat *model.Chat, id, _ int) {
	c.Refuse("WhoRead", model.EvWho{ChatID: chat.ID, ID: id, Text: unsupported()})
}

// Block, BlockMember and Leave are out of the v1: nothing half done, and no
// event that would drop the chat from the sidebar for an action that never
// happened.
func (c *Client) Block(context.Context, *model.Chat)  { c.Warn(Net, "Block") }
func (c *Client) BlockMember(context.Context, string) { c.Warn(Net, "BlockMember") }
func (c *Client) Leave(context.Context, *model.Chat)  { c.Warn(Net, "Leave") }

// DownloadMap : no Discord media carries coordinates, the UI never asks. The
// event still comes back — without it the media would spin for ever.
func (c *Client) DownloadMap(_ context.Context, m *model.Media, _ string) {
	c.Refuse("DownloadMap", model.EvDownloaded{Media: m, Err: unsupported()})
}

// --- sends ---

// send is the one path of every text send. The REST answer only gives the id
// back (EvSent unpends the local line); the message itself comes in through
// MessageCreate, like tgc.
func (c *Client) send(ctx context.Context, name string, chat *model.Chat, tmpID int64, data api.SendMessageData) {
	go func() {
		ev := model.EvSent{ChatID: chat.ID, TmpID: tmpID}
		defer c.Guard(name, func(err string) { c.Post(model.EvSent{ChatID: chat.ID, TmpID: tmpID, Err: err}) })
		chID, guild := ids(chat)
		data.Content = c.markup(data.Content, guild)
		m, err := c.rest(ctx).SendMessageComplex(chID, data)
		switch {
		case err != nil:
			ev.Err = err.Error()
		case m != nil:
			ev.ID = int(m.ID)
		}
		c.Post(ev)
	}()
}

func (c *Client) Send(ctx context.Context, chat *model.Chat, text string, tmpID int64) {
	c.send(ctx, "Send", chat, tmpID, api.SendMessageData{Content: text})
}

// SendReply : like Send, as a reply to the message replyTo. Only MessageID is
// needed, the channel is the one of the call.
func (c *Client) SendReply(ctx context.Context, chat *model.Chat, text string, replyTo int, tmpID int64) {
	c.send(ctx, "SendReply", chat, tmpID, api.SendMessageData{Content: text,
		Reference: &discord.MessageReference{MessageID: discord.MessageID(replyTo)}})
}

// Forward : a message with no content and a forward reference to id. Not
// through send: SendMessageComplex refuses a message with no content.
func (c *Client) Forward(ctx context.Context, from *model.Chat, id int, to *model.Chat, tmpID int64) {
	go func() {
		ev := model.EvSent{ChatID: to.ID, TmpID: tmpID}
		defer c.Guard("Forward", func(err string) { c.Post(model.EvSent{ChatID: to.ID, TmpID: tmpID, Err: err}) })
		fromCh, fromGuild := ids(from)
		toCh, _ := ids(to)
		var m *discord.Message
		err := c.rest(ctx).RequestJSON(&m, http.MethodPost, api.EndpointChannels+toCh.String()+"/messages",
			httputil.WithJSONBody(api.SendMessageData{Reference: &discord.MessageReference{
				Type: discord.MessageReferenceTypeForward, MessageID: discord.MessageID(id), ChannelID: fromCh, GuildID: fromGuild}}))
		switch {
		case err != nil:
			ev.Err = err.Error()
		case m != nil:
			ev.ID = int(m.ID)
		}
		c.Post(ev)
	}()
}

// SendStyled : like Send, the segments rendered back into Discord markdown.
func (c *Client) SendStyled(ctx context.Context, chat *model.Chat, segs []model.Seg, tmpID int64) {
	c.send(ctx, "SendStyled", chat, tmpID, api.SendMessageData{Content: render(segs)})
}

// SendPre : like Send, but text goes as a code block (multiline paste).
func (c *Client) SendPre(ctx context.Context, chat *model.Chat, text string, tmpID int64) {
	c.SendStyled(ctx, chat, []model.Seg{{Text: text, Kind: model.SegPre}}, tmpID)
}

// SendPhoto and SendFile are the same call: Discord makes no difference at
// the send, it decides from the type of the file it receives.
func (c *Client) SendPhoto(ctx context.Context, chat *model.Chat, path, caption string, removeAfter bool, tmpID int64) {
	c.upload(ctx, chat, path, caption, removeAfter, tmpID)
}

func (c *Client) SendFile(ctx context.Context, chat *model.Chat, path, caption string, removeAfter bool, tmpID int64) {
	c.upload(ctx, chat, path, caption, removeAfter, tmpID)
}

// upload sends a local file. EvSent like the text sends, since the UI shows
// the send as a pending line: the receipt unpends it, and the echo of the
// message comes in besides through MessageCreate.
// removeAfter : work file (pasted image), erased once the send worked.
func (c *Client) upload(ctx context.Context, chat *model.Chat, path, caption string, removeAfter bool, tmpID int64) {
	go func() {
		fail := func(err string) {
			c.Post(model.EvSent{ChatID: chat.ID, TmpID: tmpID,
				Err: i18n.T("upload_error", filepath.Base(path), err)})
		}
		defer c.Guard("upload", fail)
		// Own semaphore: a send never waits behind three downloads.
		select {
		case c.ulSem <- struct{}{}:
		case <-ctx.Done():
			fail(ctx.Err().Error())
			return
		}
		defer func() { <-c.ulSem }()
		f, err := os.Open(path)
		if err != nil {
			fail(err.Error())
			return
		}
		defer f.Close()
		var size int64
		if st, err := f.Stat(); err == nil {
			size = st.Size()
		}
		chID, guild := ids(chat)
		m, err := c.rest(ctx).SendMessageComplex(chID, api.SendMessageData{Content: c.markup(caption, guild),
			Files: []sendpart.File{{Name: filepath.Base(path), Reader: c.upReader(f, filepath.Base(path), size)}}})
		if err != nil {
			fail(err.Error()) // the file stays: the send can be tried again
			return
		}
		if removeAfter {
			os.Remove(path)
		}
		ev := model.EvSent{ChatID: chat.ID, TmpID: tmpID}
		if m != nil {
			ev.ID = int(m.ID)
		}
		c.Post(ev)
	}()
}

// upReader : the file of an upload, read by the multipart body as it goes
// out. Each whole percent posts the status bar text, as tgc and irc do.
// PostNB: a late status bar is better than a blocked upload. Nothing on an
// empty file.
func (c *Client) upReader(r io.Reader, name string, total int64) io.Reader {
	return &upProgress{c: c, r: r, name: name, total: total, last: -1}
}

type upProgress struct {
	c           *Client
	r           io.Reader
	name        string
	done, total int64
	last        int
}

func (p *upProgress) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	if p.total > 0 {
		if pct := int(min(p.done, p.total) * 100 / p.total); pct != p.last {
			p.last = pct
			p.c.PostNB(model.EvUpload{Text: i18n.T("upload_progress", p.name, pct)})
		}
	}
	return n, err
}

// reCustom : ":name:" as typed, the shape of a custom emoji name.
var reCustom = regexp.MustCompile(`:([A-Za-z0-9_~]+):`)

// markup turns the typed text into what Discord reads — the mirror of parse:
// every ":name:" the guild knows as a custom emoji into the <:name:id> shown
// as the image, every "@username" of a member into the <@id> of a mention (a
// plain "@username" stays text on Discord, nobody is notified). An unknown
// name stays text, and outside a guild nothing changes. Inside code Discord
// shows <:name:id> as it is: the text there stays as typed. A run of
// backticks opens code and the next run of the same length closes it (a
// block is a run of three); a run never closed and an escaped backtick are
// text.
// ponytail: the emojis of the other guilds are not looked at; add them when
// somebody with Nitro asks.
func (c *Client) markup(text string, guild discord.GuildID) string {
	if !guild.IsValid() {
		return text
	}
	var es []discord.Emoji
	if strings.Contains(text, ":") {
		es, _ = c.state().Cabinet.Emojis(guild) // not cached: none
	}
	var users map[string]discord.UserID
	if strings.Contains(text, "@") {
		users = c.usernames(guild)
	}
	if len(es) == 0 && len(users) == 0 {
		return text
	}
	sub := func(s string) string {
		s = reCustom.ReplaceAllStringFunc(s, func(m string) string {
			name := m[1 : len(m)-1]
			for _, e := range es {
				if e.Name == name {
					return e.String() // <:name:id>, <a:name:id> when animated
				}
			}
			return m
		})
		return mentionIDs(s, users)
	}
	var b strings.Builder
	from := 0 // start of the text not written yet
	for i := 0; i < len(text); {
		n := ticks(text[i:])
		switch {
		case text[i] == '\\':
			i += 2 // the escaped character is text
		case n == 0:
			i++
		default:
			end := closing(text[i+n:], n)
			if end < 0 {
				i += n
				break
			}
			end += i + 2*n
			b.WriteString(sub(text[from:i]))
			b.WriteString(text[i:end])
			i, from = end, end
		}
	}
	b.WriteString(sub(text[from:]))
	return b.String()
}

// reMention : "@name" as typed, the characters of a Discord username.
var reMention = regexp.MustCompile(`@[\w.]+`)

// usernames : the members of the guild cache by username, in lower case.
// ponytail: a member the cache never saw (not in the member list, never
// spoke) stays text; ask the gateway first (MemberState.SearchMember) when
// that happens.
func (c *Client) usernames(guild discord.GuildID) map[string]discord.UserID {
	ms, err := c.state().Cabinet.Members(guild)
	if err != nil {
		return nil
	}
	out := make(map[string]discord.UserID, len(ms))
	for _, m := range ms {
		if m.User.Username != "" {
			out[strings.ToLower(m.User.Username)] = m.User.ID
		}
	}
	return out
}

// mentionIDs turns every "@username" of users into <@id>, the case ignored.
// The dots that end a sentence are not part of the name; an "@" glued to a
// word (a mail address) or escaped stays text.
func mentionIDs(s string, users map[string]discord.UserID) string {
	if len(users) == 0 {
		return s
	}
	var b strings.Builder
	from := 0 // start of the text not written yet
	for _, m := range reMention.FindAllStringIndex(s, -1) {
		if r, _ := utf8.DecodeLastRuneInString(s[:m[0]]); r == '\\' || r == '_' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			continue
		}
		name := s[m[0]+1 : m[1]]
		id, ok := users[strings.ToLower(name)]
		if !ok {
			name = strings.TrimRight(name, ".")
			id, ok = users[strings.ToLower(name)]
		}
		if !ok {
			continue
		}
		b.WriteString(s[from:m[0]])
		b.WriteString(id.Mention())
		from = m[0] + 1 + len(name)
	}
	b.WriteString(s[from:])
	return b.String()
}

// ticks : the number of backticks at the start of s.
func ticks(s string) int { return len(s) - len(strings.TrimLeft(s, "`")) }

// closing : where the first run of exactly n backticks starts in s, -1 when
// there is none.
func closing(s string, n int) int {
	for i := 0; i < len(s); {
		switch k := ticks(s[i:]); k {
		case n:
			return i
		case 0:
			i++
		default:
			i += k // a run of another length is text of the code
		}
	}
	return -1
}

// --- edit, delete ---

func (c *Client) Edit(ctx context.Context, chat *model.Chat, id int, text string) {
	c.edit(ctx, "Edit", chat, id, text)
}

// EditStyled : like Edit, the segments rendered back into Discord markdown.
func (c *Client) EditStyled(ctx context.Context, chat *model.Chat, id int, segs []model.Seg) {
	c.edit(ctx, "EditStyled", chat, id, render(segs))
}

// edit : nullable content, not the plain EditMessage — that one leaves an
// empty text untouched, and an edit down to nothing would then look like it
// worked while nothing changed.
func (c *Client) edit(ctx context.Context, name string, chat *model.Chat, id int, text string) {
	go func() {
		ev := model.EvEdited{ChatID: chat.ID, ID: id}
		defer c.Guard(name, func(err string) { c.Post(model.EvEdited{ChatID: chat.ID, ID: id, Err: err}) })
		chID, guild := ids(chat)
		text = c.markup(text, guild)
		_, err := c.rest(ctx).EditMessageComplex(chID, discord.MessageID(id),
			api.EditMessageData{Content: option.NewNullableString(text)})
		if err != nil {
			ev.Err = err.Error()
		}
		c.Post(ev)
	}()
}

// Delete deletes a message. The gateway update comes too: the UI drops the
// duplicate on Deleted.
func (c *Client) Delete(ctx context.Context, chat *model.Chat, id int) {
	go func() {
		defer c.Guard("Delete", nil)
		chID, _ := ids(chat)
		if err := c.rest(ctx).DeleteMessage(chID, discord.MessageID(id), ""); err != nil {
			c.Post(model.EvLog{Level: "ERROR", Msg: i18n.T("delete_error", err)})
			return
		}
		c.Post(model.EvDeleted{ChatID: chat.ID, IDs: []int{id}})
	}()
}

// DeleteChat closes a DM: Discord drops it from the list, the history stays
// and writing again brings it back. On a group DM the same route means
// leaving the group, which is what "delete the chat" says there.
//
// The type of the channel decides, never the guild id of the handle: a chat
// the cache did not hold when it was made carries Peer{Guild: 0} (see
// chatFor), and DeleteChannel on a guild channel with MANAGE_CHANNELS would
// delete the channel for everybody. Unknown channel = refused.
func (c *Client) DeleteChat(ctx context.Context, chat *model.Chat) {
	chID, _ := ids(chat)
	ch, err := c.state().Cabinet.Channel(chID)
	if err != nil || (ch.Type != discord.DirectMessage && ch.Type != discord.GroupDM) {
		// The menu does not offer it (Chat.Undeletable): the line of Warn,
		// in the debug log only (/debug), is a guard, not a message.
		c.Warn(Net, "DeleteChat")
		return
	}
	title := chat.Title // read here: the goroutine never touches the state of the UI
	go func() {
		defer c.Guard("DeleteChat", nil)
		if err := c.rest(ctx).DeleteChannel(chID, ""); err != nil {
			c.Post(model.EvLog{Level: "ERROR",
				Msg: i18n.T("chat_action_error", i18n.T("action_delete"), title, err)})
			return
		}
		c.Post(model.EvChatGone{ChatID: chat.ID})
	}()
}

// --- reactions ---

// message : the copy of the store, else one read of the page around id — a
// user account cannot GET one message (a bot route). The store keeps the
// newest 100 messages of a channel: an older one, a search hit or a message
// replayed from the cache is not there.
func (c *Client) message(ctx context.Context, ch discord.ChannelID, id discord.MessageID) (*discord.Message, error) {
	if m, err := c.state().Cabinet.Message(ch, id); err == nil {
		return m, nil
	}
	ms, err := c.rest(ctx).MessagesAround(ch, id, 1)
	for i := range ms {
		if ms[i].ID == id {
			return &ms[i], nil
		}
	}
	return nil, cmp.Or(err, errors.New(i18n.T("message_gone")))
}

// React sets or drops my reaction on a message. The list up to date comes
// back on its own through MessageReactionAdd/Remove, so nothing is posted
// here beyond the errors.
func (c *Client) React(ctx context.Context, chat *model.Chat, id int, e string) {
	go func() {
		defer c.Guard("React", nil)
		chID, guild := ids(chat)
		mid := discord.MessageID(id)
		// The message names my reaction to drop, and tells a click on my own
		// reaction (a removal) from a new one: a read on a store miss is one
		// request per click.
		m, err := c.message(ctx, chID, mid)
		e, add := toggleReaction(m, e)
		if e == "" {
			if err != nil {
				c.Post(model.EvLog{Level: "ERROR", Msg: i18n.T("react_error", err)})
			}
			return // nothing of mine to drop
		}
		ae, ok := c.apiEmoji(e, m, guild)
		if !ok {
			c.Post(model.EvReactionFailed{ChatID: chat.ID, ID: id, Emoji: e,
				Reason: i18n.T("reaction_not_available")})
			return
		}
		if add {
			err = c.rest(ctx).React(chID, mid, ae)
		} else {
			err = c.rest(ctx).Unreact(chID, mid, ae)
		}
		if err != nil {
			c.Post(model.EvLog{Level: "ERROR", Msg: i18n.T("react_error", err)})
		}
	}()
}

// toggleReaction decides what one React call does on m: a reaction the
// account already set goes away, any other one is added — clicking one's own
// reaction again removes it, like the Discord client. e "" means "drop my
// reaction": the UI counts one reaction per message (Telegram) and does not
// name it, so it is read from the message. m nil = message not in the cache.
//
// ponytail: with several reactions of mine on the same message (set from
// another client — Discord allows it, the UI does not), a "" drops the first
// one found. Name the emoji in the Backend call if that ever shows in use.
func toggleReaction(m *discord.Message, e string) (string, bool) {
	if m != nil {
		for _, r := range m.Reactions {
			switch {
			case e == "" && r.Me:
				return emojiOf(r.Emoji), false
			case e != "" && emojiOf(r.Emoji) == e:
				return e, !r.Me
			}
		}
	}
	return e, e != ""
}

// apiEmoji turns what the UI carries (":name:" for a custom emoji, the glyph
// itself otherwise) into what the REST route wants — "name:id" for a custom
// one. The reactions already on the message come first: clicking one of them
// is the usual way in, and each carries its own id. Failing that the emojis
// of the guild are read from the cache. false = nothing that can be sent.
func (c *Client) apiEmoji(e string, m *discord.Message, guild discord.GuildID) (discord.APIEmoji, bool) {
	name, ok := strings.CutPrefix(e, ":")
	if !ok {
		return discord.APIEmoji(e), e != "" // unicode: the glyph is the identifier
	}
	name, ok = strings.CutSuffix(name, ":")
	if !ok || name == "" {
		return discord.APIEmoji(e), true // a lone ":" is text, not a custom emoji
	}
	if m != nil {
		for _, r := range m.Reactions {
			if r.Emoji.ID.IsValid() && r.Emoji.Name == name {
				return discord.NewAPIEmoji(r.Emoji.ID, name), true
			}
		}
	}
	if guild.IsValid() {
		es, err := c.state().Cabinet.Emojis(guild)
		if err == nil {
			for _, em := range es {
				if em.Name == name {
					return discord.NewAPIEmoji(em.ID, name), true
				}
			}
		}
	}
	return "", false
}

// reactorsLimit : people named per reaction.
// ponytail: the first 50, no paging — page only if somebody asks for the full
// list, like the same cap in tgc.
const reactorsLimit = 50

// reactors gives the "who reacted" line: one group per emoji, names joined.
// One call per emoji of the message — it only happens on the key that asks
// for it, and a message with many different reactions is rare.
func (c *Client) reactors(ctx context.Context, chID discord.ChannelID, guild discord.GuildID, m *discord.Message, rs []model.Reaction) string {
	rest := c.rest(ctx)
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		e, ok := c.apiEmoji(r.Emoji, m, guild)
		if !ok {
			continue // custom emoji of another guild: no id to ask with
		}
		us, err := rest.Reactions(chID, m.ID, e, reactorsLimit)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(us))
		for _, u := range us {
			if int64(u.ID) == c.self.Load() {
				names = append(names, i18n.T("me"))
				continue
			}
			names = append(names, u.DisplayOrUsername())
		}
		out = append(out, r.Emoji+" "+strings.Join(names, ", "))
	}
	if len(out) == 0 {
		return i18n.T("unavailable")
	}
	return strings.Join(out, " · ")
}

// WhoReacted gives the "who reacted" line of the hover popup of a reaction.
func (c *Client) WhoReacted(ctx context.Context, chat *model.Chat, id int, rs []model.Reaction) {
	go func() {
		defer c.Guard("WhoReacted", nil)
		chID, guild := ids(chat)
		mid := discord.MessageID(id)
		m, err := c.message(ctx, chID, mid) // for the ids of the custom emojis
		if err != nil {
			m = &discord.Message{ID: mid, ChannelID: chID}
		}
		c.Post(model.EvWho{ChatID: chat.ID, ID: id, React: true,
			Text: c.reactors(ctx, chID, guild, m, rs)})
	}()
}

// --- history ---

// history is the one path of the three loads. The three Discord routes all
// answer newest first; msgsOf turns the page around. minID drops what the
// window already holds (sync), 0 keeps the whole page.
func (c *Client) history(ctx context.Context, name string, chat *model.Chat, ev model.EvHistory, limit, minID int, fetch func(*api.Client, discord.ChannelID) ([]discord.Message, error)) {
	go func() {
		defer c.Guard(name, func(err string) {
			ev.Err = err
			c.Post(ev)
		})
		chID, guild := ids(chat)
		ms, err := fetch(c.rest(ctx), chID)
		if err != nil {
			ev.Err = err.Error()
			c.Post(ev)
			return
		}
		// A REST page is the only way a message reaches the store outside the
		// gateway, and the whole package reads the store: without this, an ack
		// (ningen refuses to ack a message it does not hold), dropping one's
		// own reaction and the ids of the custom emojis all miss on everything
		// the window loaded at opening. Seeded before the filter: a message
		// already shown is one the user can still act on.
		//
		// The guild goes back on first: a REST message object carries no
		// guild_id, only a gateway event does, and without it nameOf reads the
		// display name instead of the nickname of the member — on the page
		// shown here, and on the store copy an edit or a reaction re-converts
		// later.
		//
		// The store holds one run of messages, newest first, and adds a message
		// only at one end of it: newer than its first one (at its limit of 100,
		// the oldest one goes), or older than its last one (refused at the
		// limit). It drops a message in between. So the page (newest first)
		// goes in at both ends: its messages newer than the head oldest first,
		// then its messages older than the tail newest first. A message in
		// between is already held when the page overlaps the run. A jump page
		// that does not reach the tail stays out: glued below it, it would
		// leave a hole the store cannot see, and the store would drop every
		// message of the hole later, the newest page included.
		for i := range ms {
			ms[i].GuildID = guild
		}
		cab := c.state().Cabinet
		held, _ := cab.Messages(chID)
		for i := len(ms) - 1; i >= 0; i-- {
			if len(held) == 0 || ms[i].ID > held[0].ID {
				cab.MessageSet(&ms[i], false)
			}
		}
		if n := len(held); n > 0 && len(ms) > 0 && (!ev.Around || ms[0].ID >= held[n-1].ID) {
			for i := range ms {
				if ms[i].ID < held[n-1].ID {
					cab.MessageSet(&ms[i], false)
				}
			}
		}
		ms = newerThan(ms, minID)
		ev.Msgs = c.msgsOf(ms)
		// A short sync proves nothing about the older messages, and neither
		// does a page centred on a jump: Done stays false there, otherwise
		// scrolling up in the window would be blocked.
		ev.Done = !ev.Since && !ev.Around && len(ms) < limit
		c.Post(ev)
	}()
}

// newerThan keeps the messages with an id above minID. The page comes newest
// first, so the first one already known ends it — same walk as tgc. minID 0
// keeps everything.
func newerThan(ms []discord.Message, minID int) []discord.Message {
	for i, m := range ms {
		if int(m.ID) <= minID {
			return ms[:i]
		}
	}
	return ms
}

// msgsOf converts a history page, oldest first — the order EvHistory goes up
// in, and the one the window reads.
func (c *Client) msgsOf(ms []discord.Message) []model.Msg {
	out := make([]model.Msg, 0, len(ms))
	for i := len(ms) - 1; i >= 0; i-- {
		out = append(out, c.msgOf(&ms[i]))
	}
	return out
}

// page : limit of a fetch. Zero means "everything" for arikawa, which would
// page over the whole channel; the UI never asks for it.
func page(limit int) uint { return uint(max(limit, 1)) }

// LoadHistory loads limit messages before beforeID (0 = the newest ones).
func (c *Client) LoadHistory(ctx context.Context, chat *model.Chat, beforeID, limit int) {
	if beforeID == 0 && !c.pinFetched[chat.ID] {
		c.pinFetched[chat.ID] = true
		chID, guild := ids(chat)
		c.fetchPins(ctx, chat.ID, chID, guild)
	}
	c.history(ctx, "LoadHistory", chat, model.EvHistory{Started: time.Now(), ChatID: chat.ID, Older: beforeID > 0}, limit, 0,
		func(a *api.Client, ch discord.ChannelID) ([]discord.Message, error) {
			return a.MessagesBefore(ch, discord.MessageID(beforeID), page(limit))
		})
}

// LoadHistoryAround loads a page centred on id: a precise jump must not end
// on its target.
func (c *Client) LoadHistoryAround(ctx context.Context, chat *model.Chat, id, limit int) {
	c.history(ctx, "LoadHistoryAround", chat,
		model.EvHistory{Started: time.Now(), ChatID: chat.ID, Around: true, AroundID: id}, limit, 0,
		func(a *api.Client, ch discord.ChannelID) ([]discord.Message, error) {
			return a.MessagesAround(ch, discord.MessageID(id), page(limit))
		})
}

// LoadHistorySince loads up to limit messages with an id above minID (sync of
// a chat at start). minID zero: the recent history.
//
// MessagesAfter is not used: it pages forward, so a channel with more than
// limit new messages would give the OLDEST ones after minID and leave an
// unmarked hole in the middle of the window. The walk goes from the newest
// down to minID instead, like tgc. When more than limit messages came, the
// full page stops above minID: the UI marks the hole between the page and the
// messages it held, and loads it page by page (LoadHistory before the oldest
// message of the page).
func (c *Client) LoadHistorySince(ctx context.Context, chat *model.Chat, minID, limit int) {
	c.history(ctx, "LoadHistorySince", chat, model.EvHistory{Started: time.Now(), ChatID: chat.ID, Since: true}, limit, minID,
		func(a *api.Client, ch discord.ChannelID) ([]discord.Message, error) {
			return a.MessagesBefore(ch, 0, page(limit))
		})
}

// --- message information ---

// Info gives the information lines of a message (key "i"). readMax and
// readInboxMax are ignored: Discord has no read receipt, and the "read by"
// lines of tgc have nothing to show here.
func (c *Client) Info(ctx context.Context, chat *model.Chat, id, _, _ int) {
	go func() {
		ev := model.EvInfo{ChatID: chat.ID, ID: id}
		fail := func(err string) {
			ev.Lines = []string{i18n.T("info_error", err)}
			c.Post(ev)
		}
		defer c.Guard("Info", fail)
		chID, guild := ids(chat)
		mid := discord.MessageID(id)
		m, err := c.message(ctx, chID, mid)
		if err != nil {
			fail(err.Error())
			return
		}
		// The snowflake is the send date, to the millisecond.
		ev.Lines = append(ev.Lines, i18n.T("info_sent_at", i18n.LocalTime(mid.Time())))
		if m.EditedTimestamp.IsValid() {
			ev.Lines = append(ev.Lines, i18n.T("info_edited_at", i18n.LocalTime(m.EditedTimestamp.Time())))
		}
		if rs := reactionsOf(m.Reactions); len(rs) > 0 {
			ev.Lines = append(ev.Lines, i18n.T("info_reactions", c.reactors(ctx, chID, guild, m, rs)))
		}
		ev.Lines = append(ev.Lines, i18n.T("info_id", id))
		c.Post(ev)
	}()
}

// --- members ---

// partsLimit : members shown in the box.
// ponytail: the first 200 held by the cache, a count line above them; add
// paging only if somebody asks for the full list of a big guild.
const partsLimit = 200

// Participants fills the member box (F3). A DM has its recipients; a guild
// channel has the members the gateway has sent so far.
func (c *Client) Participants(_ context.Context, chat *model.Chat) {
	go func() {
		ev := model.EvParticipants{ChatID: chat.ID}
		defer c.Guard("Participants", func(err string) {
			ev.Err = err
			c.Post(ev)
		})
		chID, guild := ids(chat)
		if !guild.IsValid() { // DM or group DM
			ch, err := c.state().Cabinet.Channel(chID)
			if err != nil {
				ev.Err = err.Error()
				c.Post(ev)
				return
			}
			for _, u := range ch.DMRecipients {
				ev.Lines = append(ev.Lines, c.member(guild, u, ""))
			}
			c.Post(ev)
			return
		}
		// Only the gateway fills the member list of a guild. The request goes
		// out (asynchronous, it subscribes the guild on the way) and what the
		// cache already holds is shown at once: a first opening can be short,
		// the next one is complete.
		// ningen panics (makeslice) when the list is known and under 100
		// visible members. Only a subscription fills a list, so a known
		// list that fits its first chunk has nothing left to ask.
		// ponytail: the check and the request are not atomic; a list that
		// lands between them still panics once, and Guard catches it.
		// Remove when ningen caps the chunk count at 1.
		mst := c.state().MemberState
		if l, err := mst.GetMemberList(guild, chID); err != nil || l.TotalVisible() >= 100 {
			mst.RequestMemberList(guild, chID, 0)
		}
		ms, err := c.state().Cabinet.Members(guild)
		if err != nil {
			ev.Err = err.Error()
			c.Post(ev)
			return
		}
		if len(ms) > partsLimit {
			ev.Lines = append(ev.Lines,
				model.Participant{Text: i18n.T(i18n.Plural(len(ms), "members"), len(ms))})
			ms = ms[:partsLimit]
		}
		for _, m := range ms {
			ev.Lines = append(ev.Lines, c.member(guild, m.User, m.Nick))
		}
		c.Post(ev)
	}()
}

// member : one line of the box. Query is what a click sends — the @name when
// there is one, the id otherwise, same rule as tgc. Online is the accent
// colour, and only "online" earns it: idle, do-not-disturb and invisible all
// mean "not available", the same rule presenceOf reads.
//
// ponytail: a click routes the Query through Resolve, which Discord does not
// have — the line is readable, not clickable. Opening a DM from the box is a
// matter for the UI, not for this handle.
func (c *Client) member(guild discord.GuildID, u discord.User, nick string) model.Participant {
	name := cmp.Or(nick, u.DisplayOrUsername())
	p := model.Participant{Text: name, Name: name, Query: strconv.FormatUint(uint64(u.ID), 10)}
	if u.Username != "" {
		p.Query = "@" + u.Username
	}
	if int64(u.ID) == c.self.Load() {
		p.Text += i18n.T("member_me_suffix")
	}
	if pr, err := c.state().Cabinet.Presence(guild, u.ID); err == nil {
		p.Online = pr.Status == discord.OnlineStatus
	}
	return p
}

// --- typing, read marks ---

// Typing tells "typing" in chat. cancel is ignored: Discord has no cancel,
// the hint dies out on its own after ten seconds.
func (c *Client) Typing(ctx context.Context, chat *model.Chat, cancel bool) {
	if cancel {
		return
	}
	go func() {
		defer c.Guard("Typing", nil)
		chID, _ := ids(chat)
		c.rest(ctx).Typing(chID) // fire and forget: a missed hint is not an error path
	}()
}

// MarkRead acks the channel up to maxID — same fire and forget as tgc. ningen
// moves the read state, then acks only a message its store holds (it reads
// the author there: never an ack of my own message). A window marks its last
// cached message read before the REST page fills the store, so on a store miss
// the ack goes from here, with the other rules of ningen: an empty ack, and
// none when the read state is already there with no mention left. "There" is
// at maxID or past it (another device read further): an ack of an older
// message could only move the read mark back.
func (c *Client) MarkRead(ctx context.Context, chat *model.Chat, maxID int) {
	go func() {
		defer c.Guard("MarkRead", nil)
		chID, _ := ids(chat)
		mid := discord.MessageID(maxID)
		st := c.state()
		_, miss := st.Cabinet.Message(chID, mid)
		// ReadState gives the record of ningen itself, read with no lock, as
		// readOf and ningen (ChannelIsUnread) do.
		rs := st.ReadState.ReadState(chID)
		marked := rs != nil && rs.LastMessageID >= mid && rs.MentionCount == 0
		st.ReadState.MarkRead(chID, mid)
		if miss != nil && !marked {
			c.rest(ctx).Ack(chID, mid, &api.Ack{})
		}
	}()
}

// --- away ---

// Away : idle with the message as custom status; "" back online with none.
// Experimental: the presence goes through this session's gateway, the way the
// official client does it, and Discord shows the most active session.
func (c *Client) Away(ctx context.Context, msg string) {
	go func() {
		defer c.Guard("Away", nil)
		st := c.state()
		if st == nil || !st.GatewayIsAlive() {
			c.Post(model.EvLog{Level: "ERROR", Msg: i18n.T("discord_away_not_connected")})
			return
		}
		cmd := &gateway.UpdatePresenceCommand{Status: discord.OnlineStatus, Activities: []discord.Activity{}}
		if msg != "" {
			cmd.Status, cmd.AFK = discord.IdleStatus, true
			cmd.Since = discord.UnixMsTimestamp(time.Now().UnixMilli())
			cmd.Activities = []discord.Activity{{Name: "Custom Status", Type: discord.CustomActivity, State: msg}}
		}
		if err := st.Gateway().Send(ctx, cmd); err != nil {
			c.Post(model.EvLog{Level: "ERROR", Msg: i18n.T("discord_away_error", err)})
		}
	}()
}

// --- downloads ---

// dlClient : the CDN of Discord. No timeout on the whole exchange: fetch
// cuts a download that stops moving (dlIdle), never a long one that moves.
var dlClient = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 || !mediaRequestAllowed(req) {
		return errors.New("discord: media redirect refused")
	}
	return nil
}}

// Automatic media reads stay on the CDNs used by Discord and its GIF providers.
func mediaRequestAllowed(req *http.Request) bool {
	u := req.URL
	if u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	// Discord now serves GIF search results from KLIPY. Keep this scoped to
	// its media CDN; the page URL is only used when sending the selected GIF.
	if host == "static.klipy.com" {
		return true
	}
	for _, domain := range []string{"discordapp.com", "discordapp.net", "tenor.com", "giphy.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

// dlAgent : neutral User-Agent. A request with none at all gets refused by
// the CDN, and the token of the account has nothing to do in a media read.
const dlAgent = "ttyloom/1.0"

// maxFetch : cap of one download — the ceiling Discord itself puts on an
// upload (Nitro). The size the API declares gates the automatic downloads; a
// body bigger than announced must not fill the disk. unknownFetch : cap of a
// media whose size the API did not give (a gifv embed): those are clips of a
// GIF provider, and the automatic gate cannot read a size that is not there.
const (
	maxFetch     = 512 << 20
	unknownFetch = 16 << 20
)

// dlIdle : the longest a download waits for a byte — for the answer, then
// between two reads of the body. A stalled connection frees its slot of the
// semaphore; a transfer that moves has no limit of time (a video on a slow
// link takes minutes). A variable: the test shortens it.
var dlIdle = 60 * time.Second

var errStalled = errors.New("discord: download stalled")

// moving : a body read that sets the idle timer back at each read.
type moving struct {
	r    io.Reader
	idle *time.Timer
}

func (m moving) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	m.idle.Reset(dlIdle)
	return n, err
}

// counted : the file of a download, counting what it writes (p may be nil).
type counted struct {
	io.Writer
	p *model.Progress
}

func (w counted) Write(b []byte) (int, error) {
	n, err := w.Writer.Write(b)
	w.p.Add(n)
	return n, err
}

// Download downloads m.Loc to path (3 in parallel at most). A file already
// there = success at once.
func (c *Client) Download(ctx context.Context, m *model.Media, path string) {
	u, ok := m.Loc.(fileURL)
	size := m.Size
	go func() {
		defer c.Guard("Download", func(err string) { c.Post(model.EvDownloaded{Media: m, Err: err}) })
		select {
		case c.dlSem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		defer func() { <-c.dlSem }()
		if _, err := os.Stat(path); err == nil {
			c.Post(model.EvDownloaded{Media: m, Path: path})
			return
		}
		if !ok { // handle of another backend: nothing to download here
			c.Post(model.EvLog{Level: "ERROR", Msg: i18n.T("media_foreign")})
			c.Post(model.EvDownloaded{Media: m, Err: i18n.T("media_foreign")})
			return
		}
		limit := int64(maxFetch)
		if size == 0 {
			limit = unknownFetch
		}
		p := &model.Progress{Poster: c.Poster, Media: m, Total: size}
		if err := fetch(ctx, c.fresh(ctx, string(u)), path, limit, p); err != nil {
			c.Post(model.EvDownloaded{Media: m, Err: err.Error()})
			return
		}
		c.Post(model.EvDownloaded{Media: m, Path: path})
	}()
}

// fresh : u itself, or a new signature of it when its own has run out. An
// attachment URL carries its end (ex=, a hex unix time, about a day): a
// message of the disk cache read days later gets 404 from the CDN, and
// /attachments/refresh-urls signs it again.
func (c *Client) fresh(ctx context.Context, u string) string {
	p, err := url.Parse(u)
	if err != nil || !strings.Contains(p.Path, "/attachments/") {
		return u
	}
	if ex, err := strconv.ParseInt(p.Query().Get("ex"), 16, 64); err != nil || time.Now().Unix() < ex {
		return u
	}
	var res struct {
		URLs []struct {
			Refreshed string `json:"refreshed"`
		} `json:"refreshed_urls"`
	}
	err = c.rest(ctx).RequestJSON(&res, http.MethodPost, api.Endpoint+"attachments/refresh-urls",
		httputil.WithJSONBody(map[string][]string{"attachment_urls": {u}}))
	if err != nil || len(res.URLs) == 0 {
		return u // the old one fails as it would have
	}
	return cmp.Or(res.URLs[0].Refreshed, u)
}

// fetch writes url to path through media.Save, max bytes at most. p counts
// the bytes as they come (nil: no count).
func fetch(ctx context.Context, url, path string, max int64, p *model.Progress) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := time.AfterFunc(dlIdle, func() { cancel(errStalled) })
	defer idle.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if !mediaRequestAllowed(req) {
		return errors.New("discord: media URL refused")
	}
	req.Header.Set("User-Agent", dlAgent)
	resp, err := dlClient.Do(req)
	if err != nil {
		return cmp.Or(context.Cause(ctx), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	if p != nil && resp.ContentLength > 0 {
		p.Total = resp.ContentLength // what the CDN sends, better than the size of the message
	}
	return media.Save(path, func(f *os.File) error {
		n, err := io.Copy(counted{f, p}, io.LimitReader(moving{resp.Body, idle}, max+1))
		switch {
		case n > max:
			return fmt.Errorf(i18n.T("download_too_big"), rend.HumanSize(max))
		case err != nil:
			return cmp.Or(context.Cause(ctx), err) // "stalled" rather than "context canceled"
		}
		return nil
	})
}
