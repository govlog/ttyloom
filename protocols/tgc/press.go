package tgc

import (
	"context"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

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
