package ui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
	"github.com/govlog/ttyloom/internal/term"
	"github.com/govlog/ttyloom/internal/theme"
)

// botAt : the date of the message of the bot in botUI.
var botAt = time.Date(2026, 11, 20, 9, 30, 0, 0, time.Local)

// botMsg : message 5 of chat 1 (Alice, a bot here), carrying rows.
func botMsg(rows [][]model.Button) model.Msg {
	return model.Msg{Net: netTelegram, ChatID: 1, ID: 5, From: "Alice", FromID: 1, Date: botAt, Text: "menu", Buttons: rows}
}

// botUI : gifUI with window 1 shown, the message of the bot in it, and a
// first frame drawn. out holds what the terminal got.
func botUI(t *testing.T, rows [][]model.Button) (*UI, *fakeBackend, *bytes.Buffer) {
	t.Helper()
	u, b := gifUI()
	out := &bytes.Buffer{}
	u.t = term.NewOffscreen(out, 100, 30)
	u.goTo(1)
	m := botMsg(rows)
	u.view().Upsert(&m)
	u.draw()
	return u, b, out
}

// buttonAt : the screen cell of the button labelled label in the last frame.
func buttonAt(u *UI, label string) (x, y int, ok bool) {
	x0, _ := u.layout()
	for y, r := range u.hits {
		for _, a := range r.acts {
			if a.Key == render.KeyButton && a.Btn.Label == label {
				return x0 + a.Col0, y, true
			}
		}
	}
	return 0, 0, false
}

// click : a left press at (x, y), as the terminal sends it.
func click(u *UI, x, y int) {
	u.key(term.Key{Code: term.Mouse, Mouse: term.MouseEvent{X: x, Y: y, Press: true}})
}

// clickButton draws a frame, as the loop does after each event, then clicks
// the button labelled label.
func clickButton(t *testing.T, u *UI, label string) {
	t.Helper()
	u.draw()
	x, y, ok := buttonAt(u, label)
	if !ok {
		t.Fatalf("button %q not drawn", label)
	}
	click(u, x, y)
}

// pressedNow : the labels of the cells the shown window draws in inverse
// video — its lines as the next frame takes them, cache included.
func pressedNow(u *UI) []string {
	var out []string
	for _, l := range u.view().Lines(u.opts()) {
		for _, sp := range l.Spans {
			if sp.Style.Reverse {
				out = append(out, strings.Trim(sp.Text, "[ ]"))
			}
		}
	}
	return out
}

func callback(label, data string) model.Button {
	return model.Button{Label: label, Kind: model.BtnCallback, Data: []byte(data)}
}

// A click on a callback button sends that button to the bot, on its message,
// and draws it in inverse video until the answer; a second click meanwhile
// is not sent again. The answer frees it, and its text shows.
func TestPressCallbackClick(t *testing.T) {
	u, b, _ := botUI(t, [][]model.Button{{callback("Oui", "yes"), callback("Non", "no")}})
	clickButton(t, u, "Oui")
	if len(b.presses) != 1 || b.presses[0].Label != "Oui" || string(b.presses[0].Data) != "yes" ||
		!slices.Equal(b.pressOn, []string{"Alice:5"}) {
		t.Fatalf("click on Oui: presses %+v on %v", b.presses, b.pressOn)
	}
	if got := pressedNow(u); !slices.Equal(got, []string{"Oui"}) {
		t.Fatalf("waiting for the bot: inverse cells %q, want [Oui]", got)
	}
	clickButton(t, u, "Oui")
	if len(b.presses) != 1 {
		t.Fatalf("second click while waiting: %d presses, want 1", len(b.presses))
	}
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvAnswer{ChatID: 1, ID: 5, Text: "ok"}})
	if got := pressedNow(u); len(got) != 0 || u.flashMsg != "ok" {
		t.Fatalf("answered: inverse cells %q, status %q; want none and \"ok\"", got, u.flashMsg)
	}
}

// Review Focus 1: the bot edits its message while a press waits. Nothing
// stays pressed, even the button that kept its data under a new label, and
// a click at the same place sends the button drawn there now.
func TestPressEditedMessage(t *testing.T) {
	u, b, _ := botUI(t, [][]model.Button{{callback("A", "a"), callback("B", "b")}})
	x, y, ok := buttonAt(u, "A")
	if !ok {
		t.Fatal("button A not drawn")
	}
	click(u, x, y)
	edit := botMsg([][]model.Button{{callback("C", "a"), callback("D", "d")}}) // C: A relabelled, same data
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvEditMessage{Msg: edit}})
	u.draw()
	if got := pressedNow(u); len(got) != 0 {
		t.Fatalf("after the edit: inverse cells %q, want none", got)
	}
	click(u, x, y)
	if len(b.presses) != 2 || b.presses[1].Label != "C" {
		t.Fatalf("click at the same place after the edit: presses %+v, want A then C", b.presses)
	}
}

// With no answer, a press stops waiting after pressTimeout: the tick draws
// the button plain again, and it can be pressed again.
func TestPressExpires(t *testing.T) {
	u, b, _ := botUI(t, [][]model.Button{{callback("Oui", "yes")}})
	clickButton(t, u, "Oui")
	later := time.Now().Add(pressTimeout)
	u.clock = later.Format("15:04") // the clock alone would ask for a frame
	if !u.tickAt(later) {
		t.Fatal("expired press: no frame asked")
	}
	if got := pressedNow(u); len(got) != 0 {
		t.Fatalf("expired press: inverse cells %q, want none", got)
	}
	clickButton(t, u, "Oui")
	if len(b.presses) != 2 {
		t.Fatalf("press after the expiry: %d presses, want 2", len(b.presses))
	}
}

// A link button hides its address: a click asks first and names it, it
// never opens at once. A link that is no web or mail address is refused.
func TestPressURLAsks(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no xdg-open: an open would leave its error line
	u, b, _ := botUI(t, [][]model.Button{{
		{Label: "Site", Kind: model.BtnURL, URL: "https://example.org/t/42"},
		{Label: "Local", Kind: model.BtnURL, URL: "file:///etc/passwd"},
	}})
	clickButton(t, u, "Site")
	if u.ask == nil || !strings.Contains(u.ask.q, "https://example.org/t/42") || sysLines(u.view(), "xdg-open") != 0 {
		t.Fatalf("link button: question %+v, %d opens; want a question naming the address and no open",
			u.ask, sysLines(u.view(), "xdg-open"))
	}
	u.key(term.Key{Rune: 'n'}) // no
	clickButton(t, u, "Local")
	if u.ask != nil || u.flashMsg != i18n.T("press_unsupported") || sysLines(u.view(), "xdg-open") != 0 || len(b.presses) != 0 {
		t.Fatalf("file: link: question %+v, status %q, %d opens", u.ask, u.flashMsg, sysLines(u.view(), "xdg-open"))
	}
}

// A link in the answer of a bot is never opened by ttyloom: it shows in the
// status bar, as a link the terminal opens on a click (OSC 8) when it is a
// web address — the address alone, never a text of the bot that could name
// another site — and as plain text otherwise.
func TestAnswerURLNeverOpens(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	u, _, out := botUI(t, [][]model.Button{{callback("Jouer", "play")}})
	u.focused, u.conn = true, map[string]bool{netTelegram: true} // a short status bar: the whole flash fits
	const link = "https://example.org/game"
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvAnswer{ChatID: 1, ID: 5, Text: "https://bank.example", URL: link}})
	out.Reset()
	u.draw()
	u.t.Flush()
	if u.ask != nil || sysLines(u.view(), "xdg-open") != 0 {
		t.Fatalf("answer with a link: question %+v, %d opens; want neither", u.ask, sysLines(u.view(), "xdg-open"))
	}
	if want := "\x1b]8;;" + link + "\x1b\\" + link + "\x1b]8;;\x1b\\"; !strings.Contains(u.flashMsg, link) || !strings.Contains(out.String(), want) {
		t.Fatalf("answer with a link: status %q, terminal link %q; want the address alone as the link",
			u.flashMsg, out.String()[max(0, strings.Index(out.String(), "\x1b]8;;")):])
	}
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvAnswer{ChatID: 1, ID: 5, URL: "javascript:alert(1)"}})
	out.Reset()
	u.draw()
	u.t.Flush()
	if !strings.Contains(u.flashMsg, "javascript:alert(1)") || strings.Contains(out.String(), "\x1b]8;;javascript") {
		t.Fatalf("answer with a script link: status %q, terminal link %v; want the text alone",
			u.flashMsg, strings.Contains(out.String(), "\x1b]8;;javascript"))
	}
}

// An alert of the bot stays as a line in the window of its message, and
// shows in the status bar too; a failed press says so, in the error colour.
func TestAnswerAlertAndError(t *testing.T) {
	u, _, _ := botUI(t, [][]model.Button{{callback("Oui", "yes")}})
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvAnswer{ChatID: 1, ID: 5, Text: "Non autorisé", Alert: true}})
	if got := lastSys(u.view()); got != "⚠ Non autorisé" || u.flashMsg != "Non autorisé" {
		t.Fatalf("alert: line %q, status %q", got, u.flashMsg)
	}
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvAnswer{ChatID: 1, ID: 5, Err: "MESSAGE_ID_INVALID"}})
	if want := i18n.T("press_error", "MESSAGE_ID_INVALID"); u.flashMsg != want || !u.flashErr {
		t.Fatalf("failed press: status %q (error colour %v), want %q in the error colour", u.flashMsg, u.flashErr, want)
	}
}

// A keyboard button sends its label as a message; a copy button copies its
// text through OSC 52; a button ttyloom does not handle says so and asks no
// network.
func TestPressTextAndCopyAndOff(t *testing.T) {
	u, b, out := botUI(t, [][]model.Button{{
		{Label: "📅 Agenda", Kind: model.BtnText},
		{Label: "Copy", Kind: model.BtnCopy, Data: []byte("#1234")},
		{Label: "Game", Kind: model.BtnOff},
	}})
	clickButton(t, u, "📅 Agenda")
	if !slices.Equal(b.sends, []string{"Alice: 📅 Agenda"}) {
		t.Fatalf("keyboard button: sends %q", b.sends)
	}
	clickButton(t, u, "Copy")
	u.t.Flush()
	if !strings.Contains(out.String(), "\x1b]52;c;"+base64.StdEncoding.EncodeToString([]byte("#1234"))) {
		t.Fatal("copy button: no OSC 52 copy of its text")
	}
	clickButton(t, u, "Game")
	if u.flashMsg != i18n.T("press_unsupported") || len(b.presses) != 0 || len(b.sends) != 1 {
		t.Fatalf("unsupported button: status %q, presses %d, sends %d", u.flashMsg, len(b.presses), len(b.sends))
	}
}

// A profile button opens the private chat of the user when it is known,
// the id of a user being the one of that chat; unknown, it says so.
func TestPressProfile(t *testing.T) {
	u, _, _ := botUI(t, [][]model.Button{{
		{Label: "Bob", Kind: model.BtnProfile, Data: []byte("42")},
		{Label: "Inconnu", Kind: model.BtnProfile, Data: []byte("43")},
	}})
	bob := &model.Chat{Net: netTelegram, ID: 42, Kind: model.ChatUser, Title: "Bob"}
	u.chats[bob.Key()] = bob
	clickButton(t, u, "Inconnu")
	if u.view().Chat.ID != 1 || u.flashMsg != i18n.T("press_unsupported") {
		t.Fatalf("unknown user: window of %q, status %q", u.view().Chat.Title, u.flashMsg)
	}
	clickButton(t, u, "Bob")
	if u.view().Chat != bob {
		t.Fatalf("profile of Bob: window of %q", u.view().Chat.Title)
	}
}

// A bot account presses nothing: the buttons show, a click only says why.
func TestPressBotMode(t *testing.T) {
	u, b, _ := botUI(t, [][]model.Button{{callback("Oui", "yes")}})
	u.self[netTelegram] = selfInfo{ID: 9, Name: "me", Bot: true}
	clickButton(t, u, "Oui")
	if len(b.presses) != 0 || u.flashMsg != i18n.T("bot_mode_no_press") {
		t.Fatalf("bot mode: presses %+v, status %q", b.presses, u.flashMsg)
	}
}

// A bot account sees the buttons and the polls but uses none: the menu of
// the message offers neither b nor x, and the keys open no list.
func TestBotModeOffersNoPressNorVote(t *testing.T) {
	m := pollMsg(pizza(false))
	m.Buttons = [][]model.Button{{callback("Yes", "yes")}}
	u, _ := pollUI(t, m)
	menuOf := func() []string {
		u.openMsgMenu(pollItem(u), 10, 0)
		defer u.closeMenu()
		return strings.Split(menuKeys(u), "|")
	}
	if got := menuOf(); !slices.Contains(got, "b") || !slices.Contains(got, "x") {
		t.Fatalf("user account: menu %q, want b and x", got)
	}
	u.self[netTelegram] = selfInfo{ID: 9, Name: "me", Bot: true}
	if got := menuOf(); slices.Contains(got, "b") || slices.Contains(got, "x") {
		t.Fatalf("bot account: menu %q, want neither b nor x", got)
	}
	for _, k := range "bx" {
		selectPoll(u)
		u.key(term.Key{Rune: k})
		if u.menu != nil {
			t.Fatalf("bot account, key %c: list %q, want none", k, menuLabels(u))
		}
	}
}

// The pointer on a button shows where a link goes, or the whole label a
// narrow cell cuts, at once and with no request.
func TestButtonHoverShowsURL(t *testing.T) {
	const long = "Une très longue étiquette de bouton que sa cellule coupe forcément"
	u, b, _ := botUI(t, [][]model.Button{{
		{Label: "Site", Kind: model.BtnURL, URL: "https://example.org/t/42"},
		callback(long, "x"), callback("Non", "no"), callback("Peut-être", "maybe"),
	}})
	for _, l := range u.view().Lines(u.opts()) {
		if strings.Contains(render.LineText(l), long) {
			t.Fatal("the long label is drawn whole: nothing to show on hover")
		}
	}
	hover := func(label string) string {
		t.Helper()
		x, y, ok := buttonAt(u, label)
		if !ok {
			t.Fatalf("button %q not drawn", label)
		}
		u.whoAt(x+1, y)
		if u.who == nil {
			t.Fatalf("pointer on %q: no popup", label)
		}
		return u.who.text
	}
	if got := hover("Site"); got != "https://example.org/t/42" {
		t.Errorf("link button: popup %q", got)
	}
	if got := hover(long); got != long {
		t.Errorf("cut label: popup %q", got)
	}
	if b.whoRead != 0 || len(b.presses) != 0 {
		t.Fatalf("hover asked the network: %d WhoRead, %d presses", b.whoRead, len(b.presses))
	}
}

// The pointer on a button lights that button alone, in the hover colours:
// the message under it keeps its own background. On the text of the message,
// the message is lit as usual and the button is plain again.
func TestButtonHoverLightsButton(t *testing.T) {
	u, _, out := botUI(t, [][]model.Button{{callback("Oui", "yes"), callback("Non", "no")}})
	bx, by, ok := buttonAt(u, "Non")
	if !ok {
		t.Fatal("button Non not drawn")
	}
	bx += 2 // on its label
	tx, ty, ok := screenAt(u, out, "menu")
	if !ok {
		t.Fatal("text of the message not drawn")
	}
	lit := u.th.Color(theme.CodeBG) // the background of a hovered message
	// point : the pointer moves to (x, y); the button and the text as the
	// next frame draws them.
	point := func(x, y int) (btn, text theme.Style) {
		u.hoverAt(x, y)
		s := screen(u, out)
		return s.At(bx, by).Style, s.At(tx, ty).Style
	}
	if btn, text := point(bx, by); btn != u.th.Style(theme.ButtonHover) || text.BG == lit {
		t.Fatalf("pointer on Non: button in %+v, text on %+v; want the hover colours, the message not lit", btn, text.BG)
	}
	if btn, text := point(tx, ty); btn != u.th.Style(theme.Button) || text.BG != lit {
		t.Fatalf("pointer on the text: button in %+v, text on %+v; want the button plain, the message lit", btn, text.BG)
	}
}

// The pointer on a line of buttons off their cells — the gap between two
// cells, the indent before them, past the grid — lights nothing: no button,
// and no background on the message either.
func TestButtonLineHoverLightsNothing(t *testing.T) {
	u, _, out := botUI(t, [][]model.Button{{callback("Oui", "yes"), callback("Non", "no")}})
	ox, y, ok := buttonAt(u, "Oui")
	nx, _, ok2 := buttonAt(u, "Non")
	tx, ty, ok3 := screenAt(u, out, "menu")
	if !ok || !ok2 || !ok3 {
		t.Fatalf("buttons drawn %v %v, text drawn %v", ok, ok2, ok3)
	}
	x0, _ := u.layout()
	acts := u.hits[y].acts
	lit, hot := u.th.Color(theme.CodeBG), u.th.Style(theme.ButtonHover)
	u.hoverAt(tx, ty) // the message lit first: the line of buttons must put it out
	for _, p := range []struct {
		name string
		x    int
	}{{"the gap", x0 + acts[0].Col1}, {"the indent", x0}, {"past the grid", x0 + acts[len(acts)-1].Col1 + 2}} {
		u.hoverAt(p.x, y)
		s := screen(u, out)
		if s.At(ox+2, y).Style == hot || s.At(nx+2, y).Style == hot || s.At(tx, ty).Style.BG == lit {
			t.Errorf("pointer on %s: Oui in %+v, Non in %+v, text on %+v; want nothing lit",
				p.name, s.At(ox+2, y).Style, s.At(nx+2, y).Style, s.At(tx, ty).Style.BG)
		}
	}
}

// Palette b on the selected message lists its buttons, one entry each;
// Enter on the second presses the second.
func TestButtonsPaletteKey(t *testing.T) {
	u, b, _ := botUI(t, [][]model.Button{
		{callback("Oui", "yes"), callback("Non", "no")},
		{{Label: "Site", Kind: model.BtnURL, URL: "https://example.org/"}},
	})
	selectBot(u)
	u.key(term.Key{Rune: 'b'})
	if u.menu == nil || menuKeys(u) != "btn:0:0|btn:0:1|btn:1:0" {
		t.Fatalf("palette b: menu %+v", u.menu)
	}
	var labels []string
	for _, e := range u.menu.entries {
		labels = append(labels, e.label)
	}
	if !slices.Equal(labels, []string{"Oui", "Non", "Site ↗"}) {
		t.Fatalf("palette b: entries %q", labels)
	}
	u.key(term.Key{Code: term.Down})
	u.key(term.Key{Code: term.Enter})
	if u.menu != nil || len(b.presses) != 1 || b.presses[0].Label != "Non" {
		t.Fatalf("Enter on the second entry: menu %+v, presses %+v", u.menu, b.presses)
	}
}

// The bot edits its message while the list of its buttons is open: an entry
// presses the button it showed, never the one now at its place.
func TestButtonsListAfterEdit(t *testing.T) {
	u, b, _ := botUI(t, [][]model.Button{{callback("Oui", "yes"), callback("Non", "no")}})
	selectBot(u)
	u.key(term.Key{Rune: 'b'})
	edit := botMsg([][]model.Button{{callback("C", "c"), callback("D", "d")}})
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvEditMessage{Msg: edit}})
	u.key(term.Key{Code: term.Enter})
	if len(b.presses) != 1 || b.presses[0].Label != "Oui" {
		t.Fatalf("first entry after the edit: presses %+v, want Oui", b.presses)
	}
}

// A list of buttons taller than the screen scrolls: the last entry, reached
// with the keyboard, is drawn and current. Going back up one entry moves the
// highlight, not the list; the pointer on the last entry makes it current
// again, and a click on it presses it.
func TestButtonsListScrolls(t *testing.T) {
	var rows [][]model.Button
	for i := range 30 {
		rows = append(rows, []model.Button{callback(fmt.Sprintf("Ticket %d", i+1), fmt.Sprint(i+1))})
	}
	u, b, _ := botUI(t, rows)
	if len(rows) <= u.viewRows() {
		t.Fatalf("%d buttons for %d rows: the list must be taller than the screen", len(rows), u.viewRows())
	}
	selectBot(u)
	u.key(term.Key{Rune: 'b'})
	// drawn : the screen row of the entry labelled label in the lines the
	// frame draws (-1: not drawn), and whether it is the current one.
	drawn := func(label string) (y int, current bool) {
		r := u.menuBox()
		for i, l := range u.menu.Lines(u.th, r.w, r.h) {
			if len(l.Spans) == 3 && strings.TrimSpace(l.Spans[1].Text) == label {
				return r.row + i, l.Spans[1].Style.Reverse
			}
		}
		return -1, false
	}
	for range len(rows) - 1 {
		u.key(term.Key{Code: term.Down})
	}
	y, current := drawn("Ticket 30")
	if y < 0 || !current {
		t.Fatalf("last entry: row %d, current %v; want drawn and current (cur %d of %d, box %+v)",
			y, current, u.menu.cur, len(u.menu.entries), u.menuBox())
	}
	u.key(term.Key{Code: term.Up})
	if y2, current := drawn("Ticket 30"); y2 != y || current {
		t.Fatalf("one entry back up: Ticket 30 at row %d (current %v), want still at row %d", y2, current, y)
	}
	x := u.menuBox().col + 1
	moved := u.menuHover(x, y)
	if y2, current := drawn("Ticket 30"); !moved || y2 != y || !current {
		t.Fatalf("pointer on Ticket 30: moved %v, row %d, current %v (cur %d)", moved, y2, current, u.menu.cur)
	}
	click(u, x, y)
	if len(b.presses) != 1 || b.presses[0].Label != "Ticket 30" {
		t.Fatalf("click on the last entry: presses %+v, want Ticket 30", b.presses)
	}
}

// The list scrolled to its end, then the terminal grows tall enough for
// every entry: the whole list shows again, from the first entry.
func TestButtonsListGrowsBack(t *testing.T) {
	var rows [][]model.Button
	for i := range 30 {
		rows = append(rows, []model.Button{callback(fmt.Sprintf("Ticket %d", i+1), fmt.Sprint(i+1))})
	}
	u, _, _ := botUI(t, rows)
	selectBot(u)
	u.key(term.Key{Rune: 'b'})
	for range len(rows) - 1 {
		u.key(term.Key{Code: term.Down})
	}
	u.t.Rows = 60
	r := u.menuBox()
	lines := u.menu.Lines(u.th, r.w, r.h)
	if len(lines) != len(rows)+2 || !strings.Contains(render.LineText(lines[1]), "Ticket 1 ") {
		t.Fatalf("taller terminal: %d lines, first entry %q; want all %d entries from Ticket 1",
			len(lines), render.LineText(lines[min(1, len(lines)-1)]), len(rows))
	}
}

// selectBot selects the message of the bot of botUI.
func selectBot(u *UI) {
	w := u.view()
	for _, it := range w.Items {
		if it.Msg != nil && it.Msg.ID == 5 {
			u.setSel(w, it)
		}
	}
}

// The "… N more" line under a grid cut at MaxButtonRows opens the list of
// every button of the message.
func TestMoreButtonsOpensList(t *testing.T) {
	var rows [][]model.Button
	for i := range render.MaxButtonRows + 2 {
		rows = append(rows, []model.Button{callback(string(rune('a'+i)), string(rune('a'+i)))})
	}
	u, _, _ := botUI(t, rows)
	x0, _ := u.layout()
	for y, r := range u.hits {
		for _, a := range r.acts {
			if a.Key == render.KeyMoreButtons {
				click(u, x0+a.Col0, y)
				if u.menu == nil || len(u.menu.entries) != len(rows) {
					t.Fatalf("click on the more line: menu %+v, want %d entries", u.menu, len(rows))
				}
				return
			}
		}
	}
	t.Fatal("no more line drawn")
}
