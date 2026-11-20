package dsc

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/diamondburned/arikawa/v3/discord"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/media"
	"github.com/govlog/ttyloom/internal/model"
	// Aliased: render is already the name of the function that turns segments
	// back into Discord markdown (markdown.go).
	rend "github.com/govlog/ttyloom/internal/render"
)

// Snowflake → int64: a Discord id carries a millisecond date in its high bits
// and its sign bit stays clear until 2084, so int64 holds every id this client
// will ever see. Every int64(…) and int(…) below is that same cast.

// msgOf converts one Discord message. The names of the mentions come from the
// message itself — Discord ships every mentioned user with it — and the
// nickname of the author from the member cache: never a call per message.
func (c *Client) msgOf(m *discord.Message) model.Msg {
	// A forward is an empty message with the one it forwards in a snapshot:
	// its text and files are what shows, with no author of their own — the
	// channel they come from is all there is to name. Its flags say whether
	// the files are a voice message.
	body, fwd := m, ""
	if r := m.Reference; r != nil && r.Type == discord.MessageReferenceTypeForward && len(m.MessageSnapshots) > 0 {
		s := m.MessageSnapshots[0].Message
		body = &discord.Message{Content: s.Content, Mentions: s.Mentions, Attachments: s.Attachments, Embeds: s.Embeds, Flags: s.Flags}
		fwd = "#" + r.ChannelID.String()
		if ch, err := c.state().Cabinet.Channel(r.ChannelID); err == nil {
			fwd = chatOf(ch, c.guildName(ch.GuildID)).Title
		}
	}
	msg := model.Msg{
		ID:      int(m.ID),
		ChatID:  int64(m.ChannelID),
		Date:    m.ID.Time(), // the snowflake is the send date, to the millisecond
		From:    c.nameOf(m.GuildID, m.Author),
		FromID:  int64(m.Author.ID),
		Out:     int64(m.Author.ID) == c.self.Load(),
		Edited:  m.EditedTimestamp.IsValid(),
		Pinned:  m.Pinned,
		FwdFrom: fwd,
	}
	msg.Media, msg.More = mediaOf(body)
	if u := m.Author.AvatarURL(); u != "" {
		msg.FromPhoto = fileURL(u)
	}
	if s := serviceOf(m.Type, msg.From); s != "" {
		msg.Service = s
		return msg // no text, no reaction, no quote: the line is the whole message
	}
	msg.Text, msg.Entities = parse(body.Content, mentionNames(body.Mentions), c.chanName)
	msg.Reactions = reactionsOf(m.Reactions)
	if r := m.ReferencedMessage; r != nil {
		// The quote is one line: the markers only get in the way, and a line
		// break would show the quoted lines as the text of the reply.
		text, _ := parse(r.Content, nil, c.chanName)
		// The quoted message often carries no guild of its own; it lives in the
		// same channel, so the guild of the message that quotes it is the right
		// one to read the nickname with.
		msg.Reply = &model.Quote{ID: int(r.ID),
			From: c.nameOf(cmp.Or(r.GuildID, m.GuildID), r.Author), Text: rend.CleanLine(text)}
	}
	return msg
}

// serviceOf : Discord ships a member join, a pin, a boost and a dozen more as
// messages of a type of their own, with an empty content — shown as they are
// they would be an empty line from their author. The text of the line is what
// comes back, "" for an ordinary message. InlinedReply is one of those — a
// reply is a plain message that quotes another one — and so are the two
// answers to an interaction, ChatInputCommand (a slash command) and
// ContextMenuCommand: a bot posts them with a content and embeds of their own,
// and any guild running a bot would show them as an empty system line.
//
// ponytail: the three types worth a wording of their own, everything else on
// one generic line rather than thirty translations nobody would read. Name a
// type the day it shows up often enough to be worth it.
func serviceOf(t discord.MessageType, who string) string {
	switch t {
	case discord.DefaultMessage, discord.InlinedReplyMessage,
		discord.ChatInputCommandMessage, discord.ContextMenuCommand:
		return ""
	case discord.GuildMemberJoinMessage:
		return i18n.T("dsc_sys_join", who)
	case discord.ChannelPinnedMessage:
		return i18n.T("dsc_sys_pin", who)
	case discord.NitroBoostMessage, discord.NitroTier1Message,
		discord.NitroTier2Message, discord.NitroTier3Message:
		return i18n.T("dsc_sys_boost", who)
	}
	return i18n.T("dsc_sys_other", who)
}

// nameOf gives the name to show for a user: their nickname in the guild when
// the state knows it, their display name otherwise. On Discord the nickname is
// often the only recognisable one.
func (c *Client) nameOf(guild discord.GuildID, u discord.User) string {
	if c.state() != nil && guild.IsValid() {
		if m, err := c.state().Cabinet.Member(guild, u.ID); err == nil && m.Nick != "" {
			return m.Nick
		}
	}
	return u.DisplayOrUsername()
}

// chanName resolves <#id> for parse: the name of the channel when the state
// holds it ("You're in! Head to #welcome"), "" otherwise — parse then keeps
// the id, all there is to show.
func (c *Client) chanName(id uint64) string {
	if c.state() == nil {
		return ""
	}
	ch, err := c.state().Cabinet.Channel(discord.ChannelID(id))
	if err != nil {
		return ""
	}
	return ch.Name
}

// mentionNames resolves <@id> for parse. Every user a message mentions travels
// with it, so nothing is looked up; an id missing from the list stays "@<id>".
func mentionNames(us []discord.GuildUser) func(uint64) string {
	if len(us) == 0 {
		return nil
	}
	return func(id uint64) string {
		for _, u := range us {
			if uint64(u.ID) != id {
				continue
			}
			if u.Member != nil && u.Member.Nick != "" {
				return u.Member.Nick
			}
			return u.DisplayOrUsername()
		}
		return ""
	}
}

// reactionsOf : the reactions of a message, in the order Discord gives them.
func reactionsOf(rs []discord.Reaction) []model.Reaction {
	var out []model.Reaction
	for _, r := range rs {
		out = append(out, model.Reaction{Emoji: emojiOf(r.Emoji), Count: r.Count, Mine: r.Me})
	}
	return out
}

// emojiOf : a unicode reaction is its own glyph; a custom one has none here,
// and ":name:" is what a text client can show of it.
func emojiOf(e discord.Emoji) string {
	if e.ID.IsValid() {
		return ":" + e.Name + ":"
	}
	return e.Name
}

// mediaOf : every attachment, in the order sent (several photos sent at once
// from the phone are one message): the first as Media, the others as More.
// The voice flag is on the message, not on its file. With no attachment, the
// first embed that has a link.
//
// ponytail: one link preview per message — several embeds (a tweet with
// several pictures) show the first. Walk the embeds like the attachments if
// that ever matters.
func mediaOf(m *discord.Message) (*model.Media, []*model.Media) {
	if len(m.Attachments) > 0 {
		voice := m.Flags&discord.IsVoiceMessage != 0
		var more []*model.Media
		for _, a := range m.Attachments[1:] {
			more = append(more, attachMedia(a, voice))
		}
		return attachMedia(m.Attachments[0], voice), more
	}
	for _, e := range m.Embeds {
		if md := gifvMedia(e); md != nil {
			return md, nil
		}
		if e.URL != "" {
			return embedMedia(e), nil
		}
	}
	if len(m.Stickers) > 0 { // up to three
		var more []*model.Media
		for _, s := range m.Stickers[1:] {
			more = append(more, stickerMedia(s))
		}
		return stickerMedia(m.Stickers[0]), more
	}
	return nil, nil
}

// stickerFormatGIF : the GIF format of a sticker, which arikawa does not name.
const stickerFormatGIF = 4

// stickerMedia : a sticker of a message. PNG shows as a picture, APNG and GIF
// play like a GIF, Lottie (Discord's own stickers) has its name alone: nothing
// here draws it. PNG and APNG come from the CDN, the file as sent (the media
// proxy may flatten an APNG to its first picture); GIF ones are served by the
// media proxy only.
func stickerMedia(s discord.StickerItem) *model.Media {
	m := &model.Media{Kind: model.MediaSticker, Name: s.Name, Label: "[sticker " + s.Name + "]"}
	url := "https://media.discordapp.net/stickers/" + s.ID.String()
	switch s.FormatType {
	case discord.StickerFormatPNG, discord.StickerFormatAPNG:
		m.Mime, m.Ext, m.Loc = "image/png", ".png", fileURL("https://cdn.discordapp.com/stickers/"+s.ID.String()+".png")
		if s.FormatType == discord.StickerFormatAPNG {
			m.Kind = model.MediaGIF
		}
	case stickerFormatGIF:
		m.Kind, m.Mime, m.Ext, m.Loc = model.MediaGIF, "image/gif", ".gif", fileURL(url+".gif?size=160")
	default:
		m.Animated = true // label alone
		return m
	}
	m.W, m.H = 160, 160
	return m
}

// gifvMedia : a Tenor or Giphy link unfurled by Discord (what SendGif posts)
// carries the clip as a "gifv" embed — an animated GIF of the message, the
// page kept as its URL, rather than a link label nobody can play. nil for any
// other embed, or one whose URLs are not http(s). The clip comes through the
// media proxy of Discord when the embed names it, like the official client:
// any provider then loads, and none sees who reads the message.
func gifvMedia(e discord.Embed) *model.Media {
	if e.Type != discord.GIFVEmbed || e.Video == nil {
		return nil
	}
	src := cmp.Or(string(e.Video.Proxy), string(e.Video.URL))
	if !rend.SafeURL(src) || !rend.SafeURL(e.URL) {
		return nil
	}
	w, h := int(e.Video.Width), int(e.Video.Height)
	return &model.Media{Kind: model.MediaGIF, W: w, H: h, Mime: "video/mp4", Ext: ".mp4",
		Loc: fileURL(src), URL: e.URL, Label: fmt.Sprintf("[gif %dx%d]", w, h)}
}

// attachMedia : one attachment. voice : the message is a voice message, which
// wins over the media type of the file. Discord gives the length and the
// waveform of neither a voice nor an audio: they stay unknown here.
func attachMedia(a discord.Attachment, voice bool) *model.Media {
	// A media type can come with its parameters ("text/plain; charset=utf-8");
	// the type alone decides the kind and the extension.
	mime, _, _ := strings.Cut(a.ContentType, ";")
	ext := media.Extension(mime)
	m := &model.Media{Kind: model.MediaFile, W: int(a.Width), H: int(a.Height),
		Size: int64(a.Size), Name: a.Filename, Mime: mime,
		Ext: ext, Loc: fileURL(a.URL)}
	switch {
	case voice:
		m.Kind = model.MediaVoice
		m.Label = "[voice]"
	case mime == "image/gif": // it plays, like the clip of a GIF provider
		m.Kind = model.MediaGIF
		m.Label = fmt.Sprintf("[gif %dx%d · %s]", m.W, m.H, rend.HumanSize(m.Size))
	case strings.HasPrefix(mime, "image/"):
		m.Kind = model.MediaPhoto
		m.Label = fmt.Sprintf("[photo %dx%d · %s]", m.W, m.H, rend.HumanSize(m.Size))
	case strings.HasPrefix(mime, "video/"):
		m.Kind = model.MediaVideo
		m.Label = fmt.Sprintf("[video %dx%d · %s]", m.W, m.H, rend.HumanSize(m.Size))
	case strings.HasPrefix(mime, "audio/"):
		m.Kind = model.MediaAudio
		m.Label = fmt.Sprintf("[audio %s · %s]", a.Filename, rend.HumanSize(m.Size))
	default:
		m.Label = i18n.T("media_file", a.Filename, rend.HumanSize(m.Size))
	}
	return m
}

// embedMedia : link preview. Like tgc the URL wins — "o" opens the page, and
// no thumbnail is downloaded (no Loc: label only).
func embedMedia(e discord.Embed) *model.Media {
	parts := []string{i18n.T("media_link")}
	if t := rend.CleanLine(e.Title); t != "" {
		parts = append(parts, t)
	}
	return &model.Media{Kind: model.MediaWebPage, URL: e.URL,
		Label: "[" + strings.Join(parts, " · ") + "]",
		Name:  rend.Truncate(rend.CleanLine(e.Description), 200, "…")}
}

// chatOf turns a channel into an entry of the sidebar. guild is the name of
// the guild it belongs to, "" for a DM or a guild that is not known yet.
// Channel stays false: it means "Telegram channel", a peer whose ids never
// show up in a global delete — Discord has no such thing.
func chatOf(ch *discord.Channel, guild string) *model.Chat {
	c := &model.Chat{ID: int64(ch.ID), Kind: model.ChatGroup,
		Peer: peer{Channel: uint64(ch.ID), Guild: uint64(ch.GuildID)}}
	switch ch.Type {
	case discord.DirectMessage:
		c.Kind = model.ChatUser
		if len(ch.DMRecipients) > 0 {
			r := ch.DMRecipients[0]
			c.Title, c.Username = r.DisplayOrUsername(), r.Username
			if u := r.AvatarURL(); u != "" {
				c.PhotoLoc = fileURL(u)
			}
		}
	case discord.GroupDM:
		c.Title = cmp.Or(ch.Name, recipients(ch.DMRecipients))
	default:
		c.Title, c.Undeletable = "#"+ch.Name, true // see DeleteChat
		if guild != "" {
			c.Title, c.Group = guild+" / "+c.Title, guild
		}
	}
	// A DM whose recipients the state does not carry would land in the sidebar
	// with no title at all; its id is at least something to click on.
	c.Title = cmp.Or(c.Title, ch.ID.String())
	if ch.LastMessageID.IsValid() {
		c.LastDate = ch.LastMessageID.Time()
	}
	return c
}

// recipients : fallback title of a group DM with no name of its own.
func recipients(us []discord.User) string {
	names := make([]string, 0, len(us))
	for _, u := range us {
		names = append(names, u.DisplayOrUsername())
	}
	return strings.Join(names, ", ")
}

// readOf fills the read marks of a chat from the read state of the account.
// Discord gives no unread count, only a mention count and "there is something
// after what I read": 1 then stands for "unread", which is all the sidebar
// needs to mark the line.
func (c *Client) readOf(chat *model.Chat, ch *discord.Channel) {
	rs := c.state().ReadState.ReadState(ch.ID)
	if rs == nil {
		// ponytail: a channel never opened carries no read state and stays
		// unmarked, rather than showing everything it holds as unread — much
		// quieter on an account with many guilds. Count it if the missing
		// badge ever shows in use.
		return
	}
	chat.ReadInboxMaxID = int(rs.LastMessageID)
	switch {
	case rs.MentionCount > 0:
		chat.Unread = rs.MentionCount
	case ch.LastMessageID > rs.LastMessageID:
		chat.Unread = 1
	}
}

// presenceOf : Discord status → the presence line of the UI. "online" is the
// exact text u.online() compares against, so it must stay that key — and idle
// and do-not-disturb, which have a line of their own, thus do not light the
// online marker of the new-chat overlay: neither one is available. Offline and
// invisible give no line at all, like an account that hides its presence on
// Telegram.
func presenceOf(s discord.Status) string {
	switch s {
	case discord.OnlineStatus:
		return i18n.T("presence_online")
	case discord.IdleStatus:
		return i18n.T("presence_idle")
	case discord.DoNotDisturbStatus:
		return i18n.T("presence_dnd")
	}
	return ""
}
