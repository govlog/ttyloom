package tgc

import (
	"strconv"

	"github.com/gotd/td/tg"

	"github.com/govlog/ttyloom/internal/model"
)

// markupOf turns the reply markup of a message into the rows of buttons under
// it (inline keyboard), the keyboard of the bot (Hide: the bot takes it back)
// and its request for a reply. Labels stay raw: the UI cleans them. An empty
// row is dropped: a row always has a button.
func markupOf(rm tg.ReplyMarkupClass) (btns [][]model.Button, kb *model.Keyboard, force bool) {
	switch v := rm.(type) {
	case *tg.ReplyInlineMarkup:
		for _, r := range v.Rows {
			if len(r.Buttons) == 0 {
				continue
			}
			row := make([]model.Button, len(r.Buttons))
			for i, b := range r.Buttons {
				row[i] = inlineButton(b)
			}
			btns = append(btns, row)
		}
		force = v.ForceReply
	case *tg.ReplyKeyboardMarkup:
		kb = &model.Keyboard{SingleUse: v.SingleUse}
		for _, r := range v.Rows {
			if len(r.Buttons) == 0 {
				continue
			}
			row := make([]model.Button, len(r.Buttons))
			for i, b := range r.Buttons {
				row[i] = model.Button{Label: b.Text} // a request (phone, place, peer, poll) or a web app: BtnOff
				if _, ok := b.Type.(*tg.ButtonTypeDefault); ok {
					row[i].Kind = model.BtnText
				}
			}
			kb.Rows = append(kb.Rows, row)
		}
		force = v.ForceReply
	case *tg.ReplyKeyboardHide:
		kb = &model.Keyboard{Hide: true}
	case *tg.ReplyKeyboardForceReply:
		force = true
	}
	return btns, kb, force
}

// inlineButton : one button under a message. A web app, a game, a payment, an
// inline query, a callback behind a password and a disabled button are
// BtnOff.
func inlineButton(b tg.KeyboardInlineButton) model.Button {
	out := model.Button{Label: b.Text}
	switch t := b.Type.(type) {
	case *tg.InlineButtonTypeCallback:
		if !t.RequiresPassword {
			out.Kind, out.Data = model.BtnCallback, t.Data
		}
	case *tg.InlineButtonTypeURL:
		out.Kind, out.URL = model.BtnURL, t.URL
	case *tg.InlineButtonTypeURLAuth: // the bare URL, without the login flow of the bot
		out.Kind, out.URL = model.BtnURL, t.URL
	case *tg.InlineButtonTypeCopy:
		out.Kind, out.Data = model.BtnCopy, []byte(t.CopyText)
	case *tg.InlineButtonTypeUserProfile:
		out.Kind, out.Data = model.BtnProfile, strconv.AppendInt(nil, t.UserID, 10)
	}
	return out
}
