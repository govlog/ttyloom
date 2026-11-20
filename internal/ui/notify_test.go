package ui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/govlog/ttyloom/internal/config"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/term"
)

func TestNotifyArgs(t *testing.T) {
	title, body := notifyArgs("hi\x01there;now\nend", strings.Repeat("a", 50)+";"+strings.Repeat("b", 300))
	if title != "hi there,now end" {
		t.Fatalf("title = %q", title)
	}
	want := strings.Repeat("a", 50) + "," + strings.Repeat("b", 149)
	if body != want {
		t.Fatalf("body : longueur %d, attendu %d", len(body), len(want))
	}
}

// A notification with no text to show gives the one-line summary of the
// message: the question of a poll.
func TestNotifyPollBody(t *testing.T) {
	var out bytes.Buffer
	u := &UI{cfg: &config.Config{Notify: "terminal"}, t: term.NewOffscreen(&out, 80, 24)}
	u.notify(&model.Chat{Kind: model.ChatUser, Title: "HelpBot"}, &model.Msg{From: "HelpBot", Poll: &model.Poll{Question: "Lunch?"}})
	u.t.Flush()
	if want := "\x1b]777;notify;HelpBot;📊 Lunch?\x1b\\"; !strings.Contains(out.String(), want) {
		t.Fatalf("notification %q, want %q", out.String(), want)
	}
}

// Where the name is the identity (IRC), my nick as a word in a room
// ("chris: are you there?") is a highlight: it rings and marks the window hot,
// as the hooks see it. A muted room stays quiet all the same.
func TestRegressionIRCHighlightAlerts(t *testing.T) {
	const net = "irc:libera"
	var out bytes.Buffer
	u := &UI{ws: NewWindows(), agg: &Window{}, debug: &Window{}, cfg: &config.Config{Bell: true},
		t: term.NewOffscreen(&out, 80, 24), nets: map[string]model.Backend{net: &fakeBackend{caps: model.Caps{NameIsID: true}}},
		conn: map[string]bool{}, chats: map[model.ChatKey]*model.Chat{}, dirty: map[model.ChatKey]bool{},
		self: map[string]selfInfo{net: {ID: 9, Name: "chris"}}}
	room := &model.Chat{Net: net, ID: 3, Kind: model.ChatGroup, Title: "#go"}
	say := func(id int) (hot, rang bool) {
		out.Reset()
		u.dispatch(model.Envelope{Net: net, Ev: model.EvNewMessage{Chat: room,
			Msg: model.Msg{ID: id, ChatID: room.ID, From: "bob", FromID: 7, Text: "chris: are you there?"}}})
		u.t.Flush()
		w := u.ws.List[u.ws.ForChat(room.Key())]
		hot, w.Hot = w.Hot, false
		return hot, strings.Contains(out.String(), "\a")
	}
	if hot, rang := say(1); !hot || !rang {
		t.Fatalf("highlight: hot %v, bell %v; want both", hot, rang)
	}
	u.muted = map[model.ChatKey]bool{room.Key(): true}
	u.alertAt = time.Time{} // past the gap between two alerts
	if hot, rang := say(2); hot || rang {
		t.Fatalf("highlight in a muted room: hot %v, bell %v; want neither", hot, rang)
	}
}

// A private message drawn in the aggregate view the user reads is seen: it
// is marked read there, and rings no bell.
func TestRegressionNoBellForAggregateShown(t *testing.T) {
	var out bytes.Buffer
	u := &UI{ws: NewWindows(), agg: &Window{}, debug: &Window{}, cfg: &config.Config{Bell: true},
		t: term.NewOffscreen(&out, 80, 24), nets: map[string]model.Backend{netTelegram: &fakeBackend{}}, conn: map[string]bool{},
		focused: true, aggregate: true, chats: map[model.ChatKey]*model.Chat{}, dirty: map[model.ChatKey]bool{}, self: map[string]selfInfo{}}
	dm := &model.Chat{Net: netTelegram, ID: 1, Kind: model.ChatUser, Title: "alice"}
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvNewMessage{Chat: dm, Msg: model.Msg{ID: 1, ChatID: 1, Text: "psst", From: "alice"}}})
	u.t.Flush()
	if strings.Contains(out.String(), "\a") {
		t.Fatal("bell for a message shown in the aggregate")
	}
}

// A notice to us (NickServ's answers) goes to the window of the private chat
// with its sender when one is open, as its other lines do; with none, it
// stays a line of window 0 and opens neither a window nor a sidebar entry.
func TestPrivateNoticeRouting(t *testing.T) {
	net := ircNet("libera")
	u := &UI{ws: NewWindows(), agg: &Window{}, debug: &Window{}, cfg: &config.Config{},
		t: term.NewOffscreen(&bytes.Buffer{}, 80, 24), nets: map[string]model.Backend{net: &fakeBackend{}}, conn: map[string]bool{},
		chats: map[model.ChatKey]*model.Chat{}, dirty: map[model.ChatKey]bool{}, self: map[string]selfInfo{}}
	notice := func(id int) {
		dm := &model.Chat{ID: 9, Kind: model.ChatUser, Title: "NickServ"}
		u.dispatch(model.Envelope{Net: net, Ev: model.EvNewMessage{Chat: dm,
			Msg: model.Msg{ID: id, ChatID: 9, From: "NickServ", Text: "-NickServ- help text", Notice: true}}})
	}
	notice(1)
	if got := lastSys(u.ws.List[0]); got != net+": -NickServ- help text" || len(u.ws.List) != 1 || len(u.chatList) != 0 {
		t.Fatalf("no window: window 0 %q, %d windows, %d listed", got, len(u.ws.List), len(u.chatList))
	}
	w := u.winFor(&model.Chat{Net: net, ID: 9, Kind: model.ChatUser, Title: "nickserv"})
	notice(2)
	if n := len(w.Items); n == 0 || w.Items[n-1].Msg == nil || w.Items[n-1].Msg.Text != "-NickServ- help text" {
		t.Fatalf("open chat: the notice is not in its window (%d items)", n)
	}
}
