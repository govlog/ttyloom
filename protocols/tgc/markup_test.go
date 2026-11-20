package tgc

import (
	"context"
	"reflect"
	"testing"

	"github.com/gotd/td/telegram/message/peer"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"

	"github.com/govlog/ttyloom/internal/model"
)

// inline : one button of an inline keyboard.
func inline(text string, typ tg.InlineButtonTypeClass) tg.KeyboardInlineButton {
	return tg.KeyboardInlineButton{Text: text, Type: typ}
}

func TestMarkupInline(t *testing.T) {
	rm := &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{
		{Buttons: []tg.KeyboardInlineButton{
			inline("🔗 Open", &tg.InlineButtonTypeURL{URL: "https://x.y"}),
			inline("⏰ In 30 min", &tg.InlineButtonTypeCallback{Data: []byte("snooze:1234")}),
		}},
		{}, // a sloppy bot: an empty row is dropped, a row always has a button
		{Buttons: []tg.KeyboardInlineButton{
			inline("📋 Copy", &tg.InlineButtonTypeCopy{CopyText: "#1234"}),
			inline("👤 Profile", &tg.InlineButtonTypeUserProfile{UserID: 42}),
			inline("🔒 Secret", &tg.InlineButtonTypeCallback{RequiresPassword: true, Data: []byte("pw")}),
			inline("🌐 App", &tg.InlineButtonTypeWebView{URL: "https://app.x.y"}),
			inline("⛔ Closed", &tg.InlineButtonTypeDisabled{}),
		}},
	}}
	btns, kb, force := markupOf(rm)
	want := [][]model.Button{
		{
			{Label: "🔗 Open", Kind: model.BtnURL, URL: "https://x.y"},
			{Label: "⏰ In 30 min", Kind: model.BtnCallback, Data: []byte("snooze:1234")},
		},
		{
			{Label: "📋 Copy", Kind: model.BtnCopy, Data: []byte("#1234")},
			{Label: "👤 Profile", Kind: model.BtnProfile, Data: []byte("42")},
			{Label: "🔒 Secret", Kind: model.BtnOff},
			{Label: "🌐 App", Kind: model.BtnOff},
			{Label: "⛔ Closed", Kind: model.BtnOff},
		},
	}
	if !reflect.DeepEqual(btns, want) || kb != nil || force {
		t.Fatalf("got %+v (kb %+v, force %v)\nwant %+v", btns, kb, force, want)
	}

	// URLAuth: the bare URL, without the login flow of the bot.
	auth := &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{
		inline("Connexion", &tg.InlineButtonTypeURLAuth{URL: "https://login.x.y", ButtonID: 3}),
	}}}}
	btns, _, _ = markupOf(auth)
	if len(btns) != 1 || len(btns[0]) != 1 || btns[0][0].Kind != model.BtnURL || btns[0][0].URL != "https://login.x.y" {
		t.Fatalf("url auth: %+v", btns)
	}
}

func TestMarkupKeyboard(t *testing.T) {
	rm := &tg.ReplyKeyboardMarkup{SingleUse: true, Rows: []tg.KeyboardButtonRow{
		{Buttons: []tg.KeyboardButton{
			{Text: "📋 Tasks", Type: &tg.ButtonTypeDefault{}},
			{Text: "tel", Type: &tg.ButtonTypeRequestPhone{}},
		}},
		{}, // dropped, like an empty row of an inline keyboard
	}}
	btns, kb, force := markupOf(rm)
	want := &model.Keyboard{SingleUse: true, Rows: [][]model.Button{{
		{Label: "📋 Tasks", Kind: model.BtnText},
		{Label: "tel", Kind: model.BtnOff},
	}}}
	if btns != nil || force || !reflect.DeepEqual(kb, want) {
		t.Fatalf("got btns %+v, kb %+v, force %v\nwant kb %+v", btns, kb, force, want)
	}
}

func TestMarkupHideAndForce(t *testing.T) {
	if btns, kb, force := markupOf(&tg.ReplyKeyboardHide{}); btns != nil || force || kb == nil || !kb.Hide || len(kb.Rows) != 0 {
		t.Fatalf("hide: btns %+v, kb %+v, force %v", btns, kb, force)
	}
	if btns, kb, force := markupOf(&tg.ReplyKeyboardForceReply{}); btns != nil || kb != nil || !force {
		t.Fatalf("force reply: btns %+v, kb %+v, force %v", btns, kb, force)
	}
	if btns, kb, force := markupOf(nil); btns != nil || kb != nil || force {
		t.Fatalf("nil: btns %+v, kb %+v, force %v", btns, kb, force)
	}
	// The flag of the two keyboards asks for a reply too, the keyboard kept.
	row := []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{inline("ok", &tg.InlineButtonTypeCallback{Data: []byte("ok")})}}}
	if btns, _, force := markupOf(&tg.ReplyInlineMarkup{ForceReply: true, Rows: row}); len(btns) != 1 || !force {
		t.Fatalf("inline + force reply: btns %+v, force %v", btns, force)
	}
	if _, kb, force := markupOf(&tg.ReplyKeyboardMarkup{ForceReply: true}); kb == nil || !force {
		t.Fatalf("keyboard + force reply: kb %+v, force %v", kb, force)
	}
}

// The chat of a bot says so; its buttons come with its message. A person
// stays a person.
func TestConvertBotChat(t *testing.T) {
	c := &Client{peers: peers.Options{}.Build(nil), seen: map[int64]peers.Peer{}}
	ent := peer.NewEntities(map[int64]*tg.User{
		42: {ID: 42, Bot: true, FirstName: "Gophers", Username: "gophers_bot"},
		43: {ID: 43, FirstName: "Alice"},
	}, nil, nil)
	msg := &tg.Message{ID: 7, PeerID: &tg.PeerUser{UserID: 42}, Date: 1, Message: "Your open items:"}
	msg.SetReplyMarkup(&tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{
		inline("⏰ In 30 min", &tg.InlineButtonTypeCallback{Data: []byte("snooze:1234")}),
	}}}})
	m, chat, ok := c.convert(context.Background(), msg, ent, nil)
	if !ok || !chat.Bot || len(m.Buttons) != 1 || len(m.Buttons[0]) != 1 || string(m.Buttons[0][0].Data) != "snooze:1234" {
		t.Fatalf("bot: %v chat %+v buttons %+v", ok, chat, m.Buttons)
	}

	_, chat, ok = c.convert(context.Background(), &tg.Message{ID: 8, PeerID: &tg.PeerUser{UserID: 43}, Date: 1, Message: "salut"}, ent, nil)
	if !ok || chat.Bot {
		t.Fatalf("person: %v chat %+v", ok, chat)
	}
}
