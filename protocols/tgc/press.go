package tgc

import (
	"context"
	"slices"
	"strings"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
)

// Press sends the data of a callback button back to the bot, for message id.
// EvAnswer back, Text and URL raw: the UI cleans them. Any other kind does
// nothing: the UI handles it. A FLOOD_WAIT opens the breaker for the lookups,
// as Pin does; a press itself is never held: one request per click.
func (c *Client) Press(ctx context.Context, chat *model.Chat, id int, b model.Button) {
	if b.Kind != model.BtnCallback {
		return
	}
	go func() {
		defer c.Guard("Press", func(err string) { c.Post(model.EvAnswer{ChatID: chat.ID, ID: id, Err: err}) })
		res, err := c.api.MessagesGetBotCallbackAnswer(ctx, &tg.MessagesGetBotCallbackAnswerRequest{
			Peer: c.peer(chat), MsgID: id, Data: b.Data})
		ev := model.EvAnswer{ChatID: chat.ID, ID: id}
		switch {
		case err == nil:
			ev.Text, ev.Alert, ev.URL = res.Message, res.Alert, res.URL
		case tgerr.Is(err, "BOT_RESPONSE_TIMEOUT"):
			// Not an error to show: the bot has often edited its message
			// already. The empty answer frees the button.
		default:
			c.floodTrip(err)
			ev.Err = err.Error()
		}
		c.Post(ev)
	}()
}

// LoadBotMenu reads the menu of the bot of a private chat
// (users.getFullUser): its commands, the "/" off, and whether its menu button
// opens a web app. EvBotMenu back, Cmd and Desc raw: the UI cleans them. The
// UI calls it when the window opens, so the read waits behind the FLOOD_WAIT
// breaker, unlike a press. The menu is kept for the session, by bot: the next
// call posts it again with no request. A failed read posts no menu, only a
// WARN line, and is not kept: the next call asks again. Any other chat does
// nothing.
func (c *Client) LoadBotMenu(ctx context.Context, chat *model.Chat) {
	p, ok := c.peer(chat).(*tg.InputPeerUser)
	if !chat.Bot || !ok {
		return
	}
	title := chat.Title // read here: the goroutine never touches the state of the UI
	go func() {
		defer c.Guard("LoadBotMenu", nil)
		c.mu.Lock()
		ev, done := c.botMenus[p.UserID]
		c.mu.Unlock()
		if !done {
			var full *tg.UsersUserFull
			if err := c.rpc(func() (err error) {
				full, err = c.api.UsersGetFullUser(ctx, &tg.InputUser{UserID: p.UserID, AccessHash: p.AccessHash})
				return err
			}); err != nil {
				c.Post(model.EvLog{Level: "WARN", Msg: i18n.T("bot_menu_error", title, err)})
				return
			}
			info := full.FullUser.BotInfo
			ev = model.EvBotMenu{ChatID: chat.ID}
			for _, cmd := range info.Commands {
				if name := strings.TrimPrefix(cmd.Command, "/"); name != "" {
					ev.Commands = append(ev.Commands, model.BotCmd{Cmd: name, Desc: cmd.Description})
				}
			}
			_, ev.Web = info.MenuButton.(*tg.BotMenuButton)
			c.mu.Lock()
			c.botMenus[p.UserID] = ev
			c.mu.Unlock()
		}
		ev.Commands = slices.Clone(ev.Commands) // the UI gets its own copy: it may change it in place
		c.Post(ev)
	}()
}
