package tgc

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
)

var _ model.Presser = (*Client)(nil) // Caps.Buttons is on: the UI finds the method by assertion
var _ model.BotMenu = (*Client)(nil) // the UI finds the method by assertion

// snooze : the button of these tests, a callback under message 42 of the
// private chat with a bot.
var snooze = model.Button{Label: "⏰ In 30 min", Kind: model.BtnCallback, Data: []byte("snooze:1234")}

// botChat : the private chat with the bot of these tests.
func botChat() *model.Chat {
	return &model.Chat{ID: 7, Kind: model.ChatUser, Bot: true, Peer: &tg.InputPeerUser{UserID: 7, AccessHash: 99}}
}

// TestPressAnswer : a callback button sends its data back to the bot, for the
// message it sits under; the toast of the bot comes back for that message.
func TestPressAnswer(t *testing.T) {
	ev := make(chan model.Event, 1)
	inv := &fakeInvoker{answer: func(bin.Encoder) (any, error) {
		return &tg.MessagesBotCallbackAnswer{Message: "Snoozed for 30 min"}, nil
	}}
	chat := botChat()
	fakeClient(inv, ev).Press(context.Background(), chat, 42, snooze)
	if e := next(t, ev); e != (model.EvAnswer{ChatID: 7, ID: 42, Text: "Snoozed for 30 min"}) {
		t.Fatalf("answer: %+v, want the toast of the bot on message 42", e)
	}
	if len(inv.calls) != 1 {
		t.Fatalf("%d requests, want one", len(inv.calls))
	}
	req, ok := inv.calls[0].(*tg.MessagesGetBotCallbackAnswerRequest)
	if !ok || !reflect.DeepEqual(req.Peer, chat.Peer) || req.MsgID != 42 || string(req.Data) != "snooze:1234" {
		t.Fatalf("request: %+v, want the data of the button, for message 42 of the chat", inv.calls[0])
	}
}

// TestPressAlertAndURL : an alert the bot wants acknowledged and the link it
// gives come back as they are.
func TestPressAlertAndURL(t *testing.T) {
	ev := make(chan model.Event, 1)
	inv := &fakeInvoker{answer: func(bin.Encoder) (any, error) {
		return &tg.MessagesBotCallbackAnswer{Alert: true, HasURL: true, Message: "Non autorisé", URL: "https://t.me/x"}, nil
	}}
	fakeClient(inv, ev).Press(context.Background(), botChat(), 42, snooze)
	if e := next(t, ev); e != (model.EvAnswer{ChatID: 7, ID: 42, Text: "Non autorisé", Alert: true, URL: "https://t.me/x"}) {
		t.Fatalf("answer: %+v, want the alert and the link of the bot", e)
	}
}

// TestPressTimeoutSilent : a bot that does not answer in time is no error to
// show (it has often edited its message already). The empty answer frees the
// button.
func TestPressTimeoutSilent(t *testing.T) {
	ev := make(chan model.Event, 1)
	inv := &fakeInvoker{answer: func(bin.Encoder) (any, error) { return nil, tgerr.New(400, "BOT_RESPONSE_TIMEOUT") }}
	fakeClient(inv, ev).Press(context.Background(), botChat(), 42, snooze)
	if e := next(t, ev); e != (model.EvAnswer{ChatID: 7, ID: 42}) {
		t.Fatalf("timeout: %+v, want an empty answer: the button free, nothing shown", e)
	}
}

// TestPressError : any other refusal of the server comes back with its reason.
func TestPressError(t *testing.T) {
	ev := make(chan model.Event, 1)
	inv := &fakeInvoker{answer: func(bin.Encoder) (any, error) { return nil, tgerr.New(400, "MESSAGE_ID_INVALID") }}
	fakeClient(inv, ev).Press(context.Background(), botChat(), 42, snooze)
	if e, ok := next(t, ev).(model.EvAnswer); !ok || e.ChatID != 7 || e.ID != 42 || !strings.Contains(e.Err, "MESSAGE_ID_INVALID") {
		t.Fatalf("error: %+v, want the reason of the server in Err, for message 42", e)
	}
}

// TestPressOtherKinds : only a callback goes to the bot. The UI handles the
// other kinds itself: no request, no answer.
func TestPressOtherKinds(t *testing.T) {
	ev := make(chan model.Event, 8)
	c := fakeClient(&fakeInvoker{}, ev) // no answer set: a request would come back as an error
	for _, k := range []model.ButtonKind{model.BtnOff, model.BtnURL, model.BtnCopy, model.BtnProfile, model.BtnText} {
		c.Press(context.Background(), botChat(), 42, model.Button{Label: "x", Kind: k, URL: "https://x.y", Data: []byte("x")})
	}
	select {
	case e := <-ev:
		t.Fatalf("%+v: only a callback button goes to the bot", e)
	case <-time.After(100 * time.Millisecond):
	}
}

// TestPressPanic : a panic in the press still answers, with an error: the
// button never stays pressed.
func TestPressPanic(t *testing.T) {
	ev := make(chan model.Event, 4) // the two log lines of Guard come first
	inv := &fakeInvoker{answer: func(bin.Encoder) (any, error) { panic("boom") }}
	fakeClient(inv, ev).Press(context.Background(), botChat(), 42, snooze)
	if e := answerOf(t, ev); e.ChatID != 7 || e.ID != 42 || e.Err == "" {
		t.Fatalf("panic: %+v, want an error answer for message 42", e)
	}
}

// TestPressFloodWait : a FLOOD_WAIT on a press opens the breaker: the lookups
// after it wait, with no request.
func TestPressFloodWait(t *testing.T) {
	ev := make(chan model.Event, 4)
	inv := &fakeInvoker{answer: func(bin.Encoder) (any, error) { return nil, tgerr.New(420, "FLOOD_WAIT_30") }}
	c := fakeClient(inv, ev)
	chat := botChat()
	c.Press(context.Background(), chat, 42, snooze)
	answerOf(t, ev)
	c.Search(context.Background(), chat, "x", 10)
	e := next(t, ev)
	if s, ok := e.(model.EvSearch); !ok || s.Err != i18n.T("flood_wait_active") || len(inv.calls) != 1 {
		t.Fatalf("lookup after the FLOOD_WAIT of a press: %+v, %d requests; want it held, with no request", e, len(inv.calls))
	}
}

// answerOf : the EvAnswer of a press, past the log lines posted before it.
func answerOf(t *testing.T, ev <-chan model.Event) model.EvAnswer {
	t.Helper()
	for {
		if e, ok := next(t, ev).(model.EvAnswer); ok {
			return e
		}
	}
}

// botFull : the answer of users.getFullUser for the bot of botChat, info set
// the way a decoded answer has it (the flags too).
func botFull(info tg.BotInfo) *tg.UsersUserFull {
	info.SetUserID(7)
	full := tg.UserFull{ID: 7}
	full.SetBotInfo(info)
	return &tg.UsersUserFull{FullUser: full, Users: []tg.UserClass{&tg.User{ID: 7, AccessHash: 99, Bot: true, FirstName: "Gophers"}}}
}

// TestLoadBotMenu : the commands of the bot of a private chat come back for
// its menu, the slash off, an empty one dropped. The menu is kept: the next
// open of the window shows it again, as read, with no request.
func TestLoadBotMenu(t *testing.T) {
	ev := make(chan model.Event, 2)
	var info tg.BotInfo
	info.SetCommands([]tg.BotCommand{
		{Command: "agenda", Description: "📅 My agenda"},
		{Command: "/tasks", Description: "My tasks"},
		{Command: "", Description: "no command"},
	})
	info.SetMenuButton(&tg.BotMenuButtonCommands{})
	inv := &fakeInvoker{answer: func(bin.Encoder) (any, error) { return botFull(info), nil }}
	c := fakeClient(inv, ev)
	want := model.EvBotMenu{ChatID: 7, Commands: []model.BotCmd{
		{Cmd: "agenda", Desc: "📅 My agenda"}, {Cmd: "tasks", Desc: "My tasks"}}}
	for i := range 2 {
		c.LoadBotMenu(context.Background(), botChat())
		e := next(t, ev)
		if !reflect.DeepEqual(e, want) {
			t.Fatalf("open %d: %+v, want the two commands of the bot", i+1, e)
		}
		e.(model.EvBotMenu).Commands[0].Desc = "" // what the UI does with its copy never reaches the menu kept
	}
	if len(inv.calls) != 1 {
		t.Fatalf("%d requests, want one: the menu read first is kept", len(inv.calls))
	}
	req, ok := inv.calls[0].(*tg.UsersGetFullUserRequest)
	if !ok || !reflect.DeepEqual(req.ID, &tg.InputUser{UserID: 7, AccessHash: 99}) {
		t.Fatalf("request: %+v, want users.getFullUser on the bot of the chat", inv.calls[0])
	}
}

// TestLoadBotMenuWeb : a menu button that opens a web app comes back as Web:
// ttyloom shows no web app, the UI dims the button.
func TestLoadBotMenuWeb(t *testing.T) {
	ev := make(chan model.Event, 1)
	var info tg.BotInfo
	info.SetMenuButton(&tg.BotMenuButton{Text: "Ouvrir", URL: "https://gophers.example/app"})
	inv := &fakeInvoker{answer: func(bin.Encoder) (any, error) { return botFull(info), nil }}
	fakeClient(inv, ev).LoadBotMenu(context.Background(), botChat())
	if e := next(t, ev); !reflect.DeepEqual(e, model.EvBotMenu{ChatID: 7, Web: true}) {
		t.Fatalf("menu: %+v, want Web: the menu button opens a web app", e)
	}
}

// TestLoadBotMenuError : a failed read shows no menu, only a WARN line with
// the reason, and is not kept: the next open of the window asks again.
func TestLoadBotMenuError(t *testing.T) {
	ev := make(chan model.Event, 2)
	fail := fmt.Errorf("connection lost")
	var info tg.BotInfo
	info.SetCommands([]tg.BotCommand{{Command: "start", Description: "Démarrer"}})
	inv := &fakeInvoker{answer: func(bin.Encoder) (any, error) {
		if fail != nil {
			return nil, fail
		}
		return botFull(info), nil
	}}
	c := fakeClient(inv, ev)
	c.LoadBotMenu(context.Background(), botChat())
	if e, ok := next(t, ev).(model.EvLog); !ok || e.Level != "WARN" || !strings.Contains(e.Msg, "connection lost") {
		t.Fatalf("failed read: %+v, want a WARN line with the reason, no menu", e)
	}
	fail = nil
	c.LoadBotMenu(context.Background(), botChat())
	want := model.EvBotMenu{ChatID: 7, Commands: []model.BotCmd{{Cmd: "start", Desc: "Démarrer"}}}
	if e := next(t, ev); !reflect.DeepEqual(e, want) || len(inv.calls) != 2 {
		t.Fatalf("next open: %+v after %d requests, want the menu read again", e, len(inv.calls))
	}
}

// TestLoadBotMenuFloodWait : the read is automatic (the window opens), so it
// waits behind the FLOOD_WAIT breaker, unlike a press. Its FLOOD_WAIT opens
// the breaker; the next read is then held, with no request and no menu.
func TestLoadBotMenuFloodWait(t *testing.T) {
	ev := make(chan model.Event, 4)
	inv := &fakeInvoker{answer: func(bin.Encoder) (any, error) { return nil, tgerr.New(420, "FLOOD_WAIT_30") }}
	c := fakeClient(inv, ev)
	c.LoadBotMenu(context.Background(), botChat())
	next(t, ev) // the WARN line of the breaker that opens
	next(t, ev) // the WARN line of the failed read
	c.LoadBotMenu(context.Background(), botChat())
	e, ok := next(t, ev).(model.EvLog)
	if !ok || e.Level != "WARN" || !strings.Contains(e.Msg, i18n.T("flood_wait_active")) || len(inv.calls) != 1 {
		t.Fatalf("read during the FLOOD_WAIT: %+v, %d requests; want it held, with no request", e, len(inv.calls))
	}
}

// TestLoadBotMenuNotBot : the private chat of a person has no bot menu: no
// request, no event.
func TestLoadBotMenuNotBot(t *testing.T) {
	ev := make(chan model.Event, 1)
	chat := botChat()
	chat.Bot = false
	// No answer set: a request would come back as an error, with a WARN line.
	fakeClient(&fakeInvoker{}, ev).LoadBotMenu(context.Background(), chat)
	select {
	case e := <-ev:
		t.Fatalf("%+v: only the chat of a bot has a menu", e)
	case <-time.After(100 * time.Millisecond):
	}
}
