package ui

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/intro"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
	"github.com/govlog/ttyloom/internal/term"
	"github.com/govlog/ttyloom/internal/theme"
)

// keys : a bot keyboard, one row per slice, a text key per label.
func keys(rows ...[]string) *model.Keyboard {
	kb := &model.Keyboard{}
	for _, r := range rows {
		var row []model.Button
		for _, l := range r {
			row = append(row, model.Button{Label: l, Kind: model.BtnText})
		}
		kb.Rows = append(kb.Rows, row)
	}
	return kb
}

// fromBot : message id of chat 1, from Alice, carrying kb.
func fromBot(id int, kb *model.Keyboard) model.Msg {
	return model.Msg{Net: netTelegram, ChatID: 1, ID: id, From: "Alice", FromID: 1,
		Date: botAt.Add(time.Duration(id) * time.Minute), Text: fmt.Sprintf("message %d", id), Keyboard: kb}
}

// kbUI : gifUI on a terminal of 100×30, window 1 shown; Alice is a bot when
// bot. out holds what the terminal got.
func kbUI(t *testing.T, bot bool) (*UI, *fakeBackend, *bytes.Buffer) {
	t.Helper()
	u, b := gifUI()
	out := &bytes.Buffer{}
	u.t = term.NewOffscreen(out, 100, 30)
	u.chats[model.ChatKey{Net: netTelegram, ID: 1}].Bot = bot
	u.goTo(1)
	return u, b, out
}

// live : m comes in as the network sends it.
func live(u *UI, m model.Msg) {
	c := &model.Chat{ID: m.ChatID, Kind: model.ChatUser, Title: m.From}
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvNewMessage{Msg: m, Chat: c}})
}

// find gives the cell of s where sub starts, on the first row that holds
// it; ok false when no row does.
func find(s *intro.Screen, sub string) (x, y int, ok bool) {
	for y := range s.Rows {
		var row strings.Builder
		var col []int // screen column of each byte of the row
		for x, c := range s.Cells[y*s.Cols : (y+1)*s.Cols] {
			row.WriteString(c.Text)
			for range len(c.Text) {
				col = append(col, x)
			}
		}
		if i := strings.Index(row.String(), sub); i >= 0 {
			return col[i], y, true
		}
	}
	return 0, 0, false
}

// screenAt draws the whole screen and finds sub on it.
func screenAt(u *UI, out *bytes.Buffer, sub string) (x, y int, ok bool) {
	return find(screen(u, out), sub)
}

// menuLabels : the entries of the open list, nil when none is open.
func menuLabels(u *UI) []string {
	if u.menu == nil {
		return nil
	}
	var out []string
	for _, e := range u.menu.entries {
		out = append(out, e.label)
	}
	return out
}

// rowsOf : n rows of one key each, "Rangée 1" to "Rangée n".
func rowsOf(n int) [][]string {
	var rows [][]string
	for i := range n {
		rows = append(rows, []string{fmt.Sprintf("Rangée %d", i+1)})
	}
	return rows
}

// The panel shows the newest keyboard a bot sent, never one of mine; a bot
// that takes its keyboard back leaves no panel and no [⌨].
func TestBotKeyboardFollowsLatest(t *testing.T) {
	u, _, out := kbUI(t, true)
	live(u, fromBot(5, keys([]string{"Clavier A"})))
	live(u, fromBot(6, keys([]string{"Clavier B"})))
	live(u, model.Msg{Net: netTelegram, ChatID: 1, ID: 7, From: "me", FromID: 9, Out: true,
		Date: botAt.Add(time.Hour), Text: "salut", Keyboard: keys([]string{"Le mien"})})
	s := screen(u, out)
	_, _, a := find(s, "Clavier A")
	_, _, b := find(s, "Clavier B")
	_, _, mine := find(s, "Le mien")
	if a || !b || mine {
		t.Fatalf("keyboards A, B, then mine: A drawn %v, B drawn %v, mine drawn %v; want B alone", a, b, mine)
	}
	live(u, fromBot(8, &model.Keyboard{Hide: true}))
	s = screen(u, out)
	_, _, b = find(s, "Clavier B")
	_, _, mark := find(s, "[⌨]")
	if b || mark {
		t.Fatalf("keyboard taken back: B drawn %v, [⌨] drawn %v; want neither", b, mark)
	}
}

// The keyboard of a deleted message goes with it: no panel, no [⌨].
func TestBotKeyboardDeleted(t *testing.T) {
	u, _, out := kbUI(t, true)
	live(u, fromBot(5, keys([]string{"Yes", "No"})))
	if u.kbRows() == 0 {
		t.Fatal("keyboard of the bot: no panel")
	}
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvDeleted{ChatID: 1, IDs: []int{5}}})
	s := screen(u, out)
	_, _, key := find(s, "Yes")
	_, _, mark := find(s, "[⌨]")
	if key || mark || u.kbRows() != 0 {
		t.Fatalf("message of the keyboard deleted: key drawn %v, [⌨] drawn %v, panel of %d rows; want none", key, mark, u.kbRows())
	}
}

// The panel is as narrow as its keys need: it sits in the middle of the
// message area, and a click there still presses the key.
func TestBotKeyboardCentred(t *testing.T) {
	u, b, out := kbUI(t, true)
	live(u, fromBot(5, keys([]string{"OK"})))
	x0, w := u.layout()
	x, y, ok := screenAt(u, out, "OK")
	if want := x0 + (w-(render.Width("OK")+4))/2 + 2; !ok || x != want {
		t.Fatalf("key OK at column %d (found %v), want %d: the panel is not centred", x, ok, want)
	}
	click(u, x, y)
	if !slices.Equal(b.sends, []string{"Alice: OK"}) {
		t.Fatalf("click on the centred key: sends %q", b.sends)
	}
}

// A click on a key of the panel presses it: a text key sends its label, a
// key ttyloom does not handle (the phone number) only says so. The panel
// takes its rows from the message area.
func TestBotKeyboardPanelSends(t *testing.T) {
	u, b, out := kbUI(t, true)
	before := u.viewRows()
	kb := keys([]string{"📋 Tasks", "📅 Agenda"}, []string{"⏰ Reminders", "🏖 Holidays"})
	kb.Rows = append(kb.Rows, []model.Button{{Label: "📱 My number", Kind: model.BtnOff}})
	live(u, fromBot(5, kb))
	if got := before - u.viewRows(); got != 3 {
		t.Fatalf("panel of 3 rows: the message area lost %d rows", got)
	}
	x, y, ok := screenAt(u, out, "Agenda")
	if !ok {
		t.Fatal("key Agenda not drawn")
	}
	click(u, x, y)
	if !slices.Equal(b.sends, []string{"Alice: 📅 Agenda"}) {
		t.Fatalf("click on Agenda: sends %q", b.sends)
	}
	x, y, ok = screenAt(u, out, "My number")
	if !ok {
		t.Fatal("key My number not drawn")
	}
	click(u, x, y)
	if len(b.sends) != 1 || u.flashMsg != i18n.T("press_unsupported") {
		t.Fatalf("click on the phone key: sends %q, status %q", b.sends, u.flashMsg)
	}
}

// A keyboard for one use hides once a key is pressed; the next keyboard of
// the bot shows.
func TestBotKeyboardSingleUse(t *testing.T) {
	u, b, out := kbUI(t, true)
	kb := keys([]string{"Oui", "Non"})
	kb.SingleUse = true
	live(u, fromBot(5, kb))
	x, y, ok := screenAt(u, out, "Oui")
	if !ok {
		t.Fatal("key Oui not drawn")
	}
	click(u, x, y)
	if len(b.sends) != 1 || u.kbRows() != 0 {
		t.Fatalf("single use, key pressed: sends %q, panel of %d rows; want one send, no panel", b.sends, u.kbRows())
	}
	live(u, fromBot(6, keys([]string{"Encore"})))
	if u.kbRows() == 0 {
		t.Fatal("new keyboard after a single use: no panel")
	}
}

// /keyboard toggle hides the panel and shows it again, as a click on [⌨]
// before the prompt does.
func TestBotKeyboardToggle(t *testing.T) {
	u, _, out := kbUI(t, true)
	live(u, fromBot(5, keys([]string{"Oui", "Non"})))
	for _, want := range []bool{false, true} {
		input(u, "/keyboard toggle")
		if got := u.kbRows() > 0; got != want {
			t.Fatalf("/keyboard toggle: panel shown %v, want %v", got, want)
		}
	}
	for _, want := range []bool{false, true} {
		x, y, ok := screenAt(u, out, "[⌨]")
		if !ok {
			t.Fatal("no [⌨] before the prompt")
		}
		click(u, x, y)
		if got := u.kbRows() > 0; got != want {
			t.Fatalf("click on [⌨]: panel shown %v, want %v", got, want)
		}
	}
}

// A tall keyboard takes a third of the message area at most.
func TestBotKeyboardHeightCapped(t *testing.T) {
	u, _, _ := kbUI(t, true)
	before := u.viewRows()
	live(u, fromBot(5, keys(rowsOf(20)...)))
	if n := u.kbRows(); n == 0 || n > before/3 {
		t.Fatalf("20 rows of keys: panel of %d rows, want 1 to %d", n, before/3)
	}
}

// A terminal of almost no rows has no room for the panel: none, and the frame
// draws. With the separator line, the message area of a terminal of no rows
// counts -3 rows.
func TestBotKeyboardTinyTerminal(t *testing.T) {
	u, _, _ := kbUI(t, true)
	u.cfg.Separator = true
	live(u, fromBot(5, keys([]string{"Yes", "No"})))
	for rows := range 4 {
		u.t.Rows = rows
		u.draw()
		if n := u.kbRows(); n != 0 {
			t.Fatalf("terminal of %d rows: panel of %d rows, want none", rows, n)
		}
	}
}

// The wheel over the panel scrolls its keys, never the messages above it.
func TestBotKeyboardWheel(t *testing.T) {
	u, _, out := kbUI(t, true)
	w := u.view()
	for i := range 40 { // more lines than the message area: a wheel there would scroll it
		m := model.Msg{Net: netTelegram, ChatID: 1, ID: i + 1, From: "Alice", FromID: 1, Date: botAt, Text: fmt.Sprintf("ligne %d", i+1)}
		w.Upsert(&m)
	}
	live(u, fromBot(100, keys(rowsOf(10)...))) // 10 rows in a panel of 9
	wheel := func(button int) {
		t.Helper()
		x, y, ok := screenAt(u, out, "Rangée 5")
		if !ok {
			t.Fatal("key Rangée 5 not drawn")
		}
		u.key(term.Key{Code: term.Mouse, Mouse: term.MouseEvent{X: x, Y: y, Button: button, Press: true}})
	}
	drawn := func(label string) bool {
		_, _, ok := screenAt(u, out, label)
		return ok
	}
	if drawn("Rangée 10") {
		t.Fatal("10 rows of keys in a panel of 9: the last one drawn at once")
	}
	wheel(65)
	if drawn("Rangée 1 ") || !drawn("Rangée 10") {
		t.Fatalf("wheel down: Rangée 1 drawn %v, Rangée 10 drawn %v; want the panel one row further", drawn("Rangée 1 "), drawn("Rangée 10"))
	}
	wheel(64)
	if !drawn("Rangée 1 ") || w.Scroll != 0 {
		t.Fatalf("wheel up: Rangée 1 drawn %v, messages scrolled by %d; want the panel back, the messages still", drawn("Rangée 1 "), w.Scroll)
	}
}

// A keyboard of more rows than a grid draws ends its panel with the
// "… N more" line: a click on it lists every key, as /keyboard does.
func TestBotKeyboardMoreLine(t *testing.T) {
	u, _, out := kbUI(t, true)
	u.t.Rows = 60 // a panel tall enough for the whole grid
	rows := rowsOf(render.MaxButtonRows + 2)
	live(u, fromBot(5, keys(rows...)))
	more := i18n.T(i18n.Plural(2, "buttons_more"), 2)
	x, y, ok := screenAt(u, out, more)
	if !ok {
		t.Fatalf("no %q line in the panel", more)
	}
	click(u, x, y)
	if got := menuLabels(u); len(got) != len(rows) {
		t.Fatalf("click on the more line: entries %q, want the %d keys", got, len(rows))
	}
}

// The pointer on the "… N more" line of the panel lights it in the hover
// colours, and only while it is there. /set hover off puts it out at once,
// and nothing lights after.
func TestBotKeyboardHover(t *testing.T) {
	u, _, out := kbUI(t, true)
	u.t.Rows = 60 // a panel tall enough for the whole grid
	live(u, fromBot(5, keys(rowsOf(render.MaxButtonRows+2)...)))
	x, y, ok := screenAt(u, out, i18n.T(i18n.Plural(2, "buttons_more"), 2))
	if !ok {
		t.Fatal("no more line in the panel")
	}
	hot := u.th.Style(theme.ButtonHover)
	// point : the pointer moves to (px, py); the more line as the next frame
	// draws it is lit.
	point := func(px, py int) bool {
		u.hoverAt(px, py)
		return screen(u, out).At(x, y).Style == hot
	}
	if !point(x, y) {
		t.Fatal("pointer on the more line: not lit")
	}
	if point(x, 0) {
		t.Fatal("pointer up in the messages: the more line still lit")
	}
	point(x, y)
	u.setCmd([]string{"hover", "off"})
	if screen(u, out).At(x, y).Style == hot {
		t.Fatal("hover off, the pointer still on the more line: still lit")
	}
	if point(x, y) {
		t.Fatal("hover off, the pointer back on the more line: lit")
	}
}

// /keyboard lists the keys of the bot, one entry each: Enter presses the
// key chosen, as a click on the panel does.
func TestKeyboardList(t *testing.T) {
	u, b, _ := kbUI(t, true)
	live(u, fromBot(5, keys([]string{"Oui", "Non"}, []string{"Plus tard"})))
	input(u, "/keyboard")
	if got := menuLabels(u); !slices.Equal(got, []string{"Oui", "Non", "Plus tard"}) {
		t.Fatalf("/keyboard: entries %q", got)
	}
	u.key(term.Key{Code: term.Down})
	u.key(term.Key{Code: term.Enter})
	if u.menu != nil || !slices.Equal(b.sends, []string{"Alice: Non"}) {
		t.Fatalf("Enter on Non: menu %+v, sends %q", u.menu, b.sends)
	}
}

// /keyboard and /menu with nothing to show say so in the window; /keyboard
// takes toggle or nothing.
func TestBotNothingToShow(t *testing.T) {
	u, _, _ := kbUI(t, true)
	w := u.view()
	for _, c := range []struct{ line, want string }{
		{"/keyboard", i18n.T("keyboard_none")},
		{"/keyboard toggle", i18n.T("keyboard_none")},
		{"/menu", i18n.T("menu_none")},
		{"/keyboard x", i18n.T("usage_keyboard")},
	} {
		input(u, c.line)
		if got := lastSys(w); got != c.want || u.menu != nil {
			t.Errorf("%s: line %q, menu %+v; want %q and no list", c.line, got, u.menu, c.want)
		}
	}
}

// Tab offers /keyboard and /menu only where they show something; elsewhere
// they take no prefix.
func TestBotCommandsComplete(t *testing.T) {
	u, _, _ := kbUI(t, true)
	tab := func(s string) string {
		u.ed.Set(s)
		u.completeTab()
		return u.ed.String()
	}
	if got, got2 := tab("/keyb"), tab("/men"); got != "/keyb" || got2 != "/men" {
		t.Fatalf("nothing to show: Tab gives %q and %q, want nothing added", got, got2)
	}
	live(u, fromBot(5, keys([]string{"Oui"})))
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvBotMenu{ChatID: 1, Commands: []model.BotCmd{{Cmd: "start"}}}})
	if got, got2 := tab("/keyb"), tab("/men"); !strings.HasPrefix(got, "/keyboard") || !strings.HasPrefix(got2, "/menu") {
		t.Fatalf("keyboard and menu: Tab gives %q and %q, want /keyboard and /menu", got, got2)
	}
}

// A bot that asks for a reply, live in the window shown while nothing is
// typed, starts a reply to its message, as p does. A draft, or another
// window, keeps the input as it is.
func TestForceReplyStartsReply(t *testing.T) {
	u, _, out := kbUI(t, true)
	ask := fromBot(5, nil)
	ask.ForceReply = true
	live(u, ask)
	if _, _, ok := screenAt(u, out, "↩ #5 ›"); !ok {
		t.Fatalf("request for a reply: no reply prompt (reply %+v)", u.reply)
	}
	u.key(term.Key{Code: term.Esc})
	u.ed.Set("brouillon")
	again := fromBot(6, nil)
	again.ForceReply = true
	live(u, again)
	if _, _, ok := screenAt(u, out, "↩ #"); ok || u.ed.String() != "brouillon" {
		t.Fatalf("request for a reply over a draft: reply prompt %v, input %q; want the draft alone", ok, u.ed.String())
	}
	u.ed.Set("")
	live(u, model.Msg{Net: netTelegram, ChatID: 2, ID: 7, From: "Bob", FromID: 2, Date: botAt, Text: "?", ForceReply: true})
	if _, _, ok := screenAt(u, out, "↩ #"); ok {
		t.Fatal("request for a reply in a window not shown: reply prompt drawn")
	}
}

// The window of a bot asks its menu when it shows; a chat with a person, or
// a bot account, asks nothing.
func TestBotMenuLoad(t *testing.T) {
	u, b, _ := kbUI(t, true)
	if b.menus != 1 {
		t.Fatalf("window of a bot shown: %d menu reads, want 1", b.menus)
	}
	bob := &model.Chat{Net: netTelegram, ID: 2, Kind: model.ChatUser, Title: "Bob"}
	u.chats[bob.Key()] = bob
	u.openChat(bob)
	if b.menus != 1 {
		t.Fatalf("window of a person shown: %d menu reads, want 1", b.menus)
	}
	u.self[netTelegram] = selfInfo{ID: 9, Name: "me", Bot: true}
	u.goTo(1)
	if b.menus != 1 {
		t.Fatalf("bot account: %d menu reads, want 1", b.menus)
	}
}

// [≡ Menu] shows before the prompt once the bot sent its menu. A click lists
// its commands with their description, cleaned; Enter sends the command
// chosen to the bot. /menu opens the same list.
func TestBotMenuSends(t *testing.T) {
	u, b, out := kbUI(t, true)
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvBotMenu{ChatID: 1, Commands: []model.BotCmd{
		{Cmd: "start", Desc: "Start"}, {Cmd: "agenda", Desc: "📅 My\nagenda"}}}})
	x, y, ok := screenAt(u, out, i18n.T("menu_mark"))
	if !ok || y != u.t.Rows-1 {
		t.Fatalf("menu of the bot: mark drawn %v at row %d, want on the input line %d", ok, y, u.t.Rows-1)
	}
	click(u, x, y)
	if got := menuLabels(u); !slices.Equal(got, []string{"/start — Start", "/agenda — 📅 My agenda"}) {
		t.Fatalf("click on the menu mark: entries %q", got)
	}
	u.key(term.Key{Code: term.Down})
	u.key(term.Key{Code: term.Enter})
	if u.menu != nil || !slices.Equal(b.sends, []string{"Alice: /agenda"}) {
		t.Fatalf("Enter on /agenda: menu %+v, sends %q", u.menu, b.sends)
	}
	input(u, "/menu")
	if got := menuLabels(u); len(got) != 2 {
		t.Fatalf("/menu: entries %q, want the 2 commands", got)
	}
}

// A bot whose menu button opens a web app shows its mark dimmed: a click
// only says it is not supported. Its commands, when it has some, win: the
// mark is plain and lists them. No menu, no mark.
func TestBotMenuWeb(t *testing.T) {
	u, _, out := kbUI(t, true)
	mark := i18n.T("menu_mark")
	menu := func(e model.EvBotMenu) (st theme.Style, x, y int, ok bool) {
		e.ChatID = 1
		u.dispatch(model.Envelope{Net: netTelegram, Ev: e})
		s := screen(u, out)
		if x, y, ok = find(s, mark); ok {
			st = s.Cells[y*s.Cols+x].Style
		}
		return st, x, y, ok
	}
	dim := u.th.Color(theme.Dim)
	st, x, y, ok := menu(model.EvBotMenu{Web: true})
	if !ok || st.FG != dim {
		t.Fatalf("web app only: mark drawn %v in %+v, want dimmed", ok, st.FG)
	}
	click(u, x, y)
	if u.menu != nil || u.flashMsg != i18n.T("press_unsupported") {
		t.Fatalf("click on a web app menu: list %q, status %q", menuLabels(u), u.flashMsg)
	}
	st, x, y, ok = menu(model.EvBotMenu{Web: true, Commands: []model.BotCmd{{Cmd: "start"}}})
	if !ok || st.FG == dim {
		t.Fatalf("web app and commands: mark drawn %v in %+v, want plain", ok, st.FG)
	}
	click(u, x, y)
	if got := menuLabels(u); !slices.Equal(got, []string{"/start"}) {
		t.Fatalf("click on a menu of commands and web app: entries %q", got)
	}
	u.key(term.Key{Code: term.Esc})
	if _, _, _, ok := menu(model.EvBotMenu{}); ok {
		t.Fatal("empty menu: mark drawn")
	}
}

// Another account on the same network does not get the menu a bot gave the
// first one (a bot can give its commands to some users only), nor the boxes
// the first one checked in a poll and did not send: the private chat with the
// bot has the same key, and a message there can have the same id.
func TestAccountChangeForgetsBotMenu(t *testing.T) {
	u, b, _, peer := queryUI()
	u.self, u.cacheSelf, u.conn = map[string]selfInfo{}, map[string]int64{}, map[string]bool{}
	u.typing = map[model.ChatKey]typing{}
	poll := func() model.Envelope { // message 1 of the bot, an open multiple choice
		return model.Envelope{Net: peer.Net, Ev: model.EvNewMessage{Chat: &model.Chat{ID: peer.ID, Title: "Blop", Kind: model.ChatUser},
			Msg: model.Msg{ChatID: peer.ID, ID: 1, From: "Blop", Date: time.Now(), Poll: pizza(true)}}}
	}
	u.dispatch(model.Envelope{Net: peer.Net, Ev: model.EvReady{SelfID: 111, SelfName: "first account"}})
	u.dispatch(model.Envelope{Net: peer.Net, Ev: model.EvBotMenu{ChatID: peer.ID, Commands: []model.BotCmd{{Cmd: "admin"}}}})
	u.dispatch(poll())
	if !u.voteOpt(itemByID(u.winFor(u.chats[peer.Key()]), 1), 0) {
		t.Fatal("first account: no box checked in the poll")
	}
	u.dispatch(model.Envelope{Net: peer.Net, Ev: model.EvStopped{}})
	u.nets[peer.Net] = b
	u.dispatch(model.Envelope{Net: peer.Net, Ev: model.EvReady{SelfID: 222, SelfName: "second account"}})
	u.dispatch(poll())
	w := u.winFor(u.chats[peer.Key()])
	if u.openBotMenu(w) {
		t.Fatalf("second account lists the menu %q the bot gave the first one", menuLabels(u))
	}
	for _, l := range w.Lines(u.opts()) {
		if s := render.LineText(l); strings.Contains(s, "[x]") {
			t.Fatalf("second account: %q, want the box the first one checked empty", s)
		}
	}
}
