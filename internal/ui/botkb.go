package ui

import (
	"fmt"
	"strings"

	"github.com/govlog/ttyloom/internal/config"
	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
	"github.com/govlog/ttyloom/internal/term"
	"github.com/govlog/ttyloom/internal/theme"
)

// The keyboard of a bot: a panel of its keys between the messages and the
// status bar, [⌨] before the prompt that hides or shows it, /keyboard. The
// menu of commands of the bot of a private chat: [≡ Menu] before the prompt,
// /menu.

// Marks before the prompt, for the click (inputMap.marks).
const (
	markMenu     = 'M' // [≡ Menu]: the menu of commands of the bot
	markKeyboard = 'K' // [⌨]: hides or shows the keyboard panel
)

// panelChat : the chat whose keyboard and menu w shows — its own; none for
// window 0, the aggregate, the log and search results.
func panelChat(w *Window) *model.Chat {
	if w == nil || w.Search != "" {
		return nil
	}
	return w.Chat
}

// kbItem : the message whose keyboard the panel of w shows — the newest one
// not mine that carries a keyboard. nil with none, or when that one takes
// the keyboard back (Hide) or is deleted: its keyboard goes with it. Every
// message keeps the keyboard it came with, history included: the newest
// alone counts.
// ponytail: a walk from the end at each viewRows, a few per event — about
// 10 µs on 2000 messages with no keyboard; keep the item per window if a
// profile ever shows it.
func kbItem(w *Window) *Item {
	if panelChat(w) == nil {
		return nil
	}
	for i := len(w.Items) - 1; i >= 0; i-- {
		it := w.Items[i]
		if m := it.Msg; m != nil && m.Keyboard != nil && !m.Out && !it.part {
			if m.Keyboard.Hide || m.Deleted {
				return nil
			}
			return it
		}
	}
	return nil
}

// kbLines : the keyboard panel of the shown window — the message whose
// keyboard it shows, every line of its keys, and the rows it takes: a third
// of the message area at most, 0 with no keyboard or a hidden one. The area
// of a terminal of almost no rows counts less than 0 rows: no panel then.
func (u *UI) kbLines() (*Item, []render.Line, int) {
	w := u.view()
	it := kbItem(w)
	if it == nil || u.kbHidden[w.Chat.Key()] {
		return nil, nil, 0
	}
	lines := render.ButtonRows(it.Msg.Keyboard.Rows, u.width(), u.th, nil, u.kbHot)
	centre(lines, u.width())
	return it, lines, max(0, min(len(lines), u.areaRows()/3))
}

// centre moves the lines of a grid narrower than width to the middle of it,
// their click zones with them.
func centre(lines []render.Line, width int) {
	grid := 0
	for _, l := range lines {
		grid = max(grid, render.Width(render.LineText(l)))
	}
	off := (width - grid) / 2
	if off <= 0 {
		return
	}
	pad := render.Span{Text: strings.Repeat(" ", off)}
	for i := range lines {
		lines[i].Spans = append([]render.Span{pad}, lines[i].Spans...)
		for k := range lines[i].Actions {
			lines[i].Actions[k].Col0 += off
			lines[i].Actions[k].Col1 += off
		}
	}
}

// kbRows : the rows the keyboard panel takes from the message area.
func (u *UI) kbRows() int {
	_, _, n := u.kbLines()
	return n
}

// drawKeyboard draws the keyboard panel, its rows right above the status
// bar, from kbTop on, and keeps them for the mouse (kbDrawn).
func (u *UI) drawKeyboard(b *strings.Builder, x0, cols int) {
	u.kbDrawn = u.kbDrawn[:0]
	it, lines, n := u.kbLines()
	if n == 0 {
		return
	}
	u.kbTop = max(0, min(u.kbTop, len(lines)-n))
	top := u.tabRow() - n
	bg := theme.Style{FG: u.th.FG, BG: u.th.BG}.SGR()
	for i, l := range lines[u.kbTop : u.kbTop+n] {
		fmt.Fprintf(b, "\x1b[%d;%dH%s\x1b[K", top+i+1, x0+1, bg)
		u.writeLine(b, l, cols, nil)
		u.kbDrawn = append(u.kbDrawn, rowHit{item: it, acts: l.Actions})
	}
}

// kbMouse : the mouse on the keyboard panel of the last frame. The wheel
// scrolls it; a click presses the key under the pointer, and the "… N more"
// line lists them all. false when (x, y) is off the panel.
func (u *UI) kbMouse(m term.MouseEvent) bool {
	x0, _ := u.layout()
	top := u.tabRow() - len(u.kbDrawn)
	if len(u.kbDrawn) == 0 || m.X < x0 || m.Y < top || m.Y >= u.tabRow() {
		return false
	}
	switch h := hitAt(u.kbDrawn, m.X-x0, m.Y-top); {
	case m.Button == 64: // wheel up: drawKeyboard keeps kbTop in range
		u.kbTop--
	case m.Button == 65:
		u.kbTop++
	case m.Button != 0 || h.act == nil:
	case h.act.Key == render.KeyButton:
		u.pressButton(h.item, h.act.Btn)
	case h.act.Key == render.KeyMoreButtons:
		u.openKeyboard(u.view())
	}
	return true
}

// kbHotAt : the pointer at (x, y) on the keyboard panel of the last frame,
// the key under it lit. None with hover off, under an overlay with the lead,
// off the columns of the messages (sidebar, scrollbar), or under the @… or
// :… box, which sits over the panel.
func (u *UI) kbHotAt(x, y int) render.Hot {
	x0, cols := u.layout()
	if u.cfg.Hover == config.HoverOff || u.overlayLead() || x < x0 || x >= x0+cols ||
		(u.pop != nil && u.popRect().hits(y, x, 1, 1)) {
		return render.Hot{}
	}
	return btnHot(u.kbDrawn, x-x0, y-u.tabRow()+len(u.kbDrawn))
}

// hideKb hides (on) or shows the keyboard panel of chat k.
func (u *UI) hideKb(k model.ChatKey, on bool) {
	if u.kbHidden == nil {
		u.kbHidden = map[model.ChatKey]bool{}
	}
	u.kbHidden[k] = on
}

// toggleKeyboard : [⌨] or /keyboard toggle — the keyboard panel of w hides,
// or shows again. false when w has no keyboard.
func (u *UI) toggleKeyboard(w *Window) bool {
	if kbItem(w) == nil {
		return false
	}
	k := w.Chat.Key()
	u.hideKb(k, !u.kbHidden[k])
	return true
}

// openKeyboard : /keyboard, and the "… N more" line of the panel — every key
// of the keyboard of w in a list above the input, as b lists the buttons of
// a message. false when w has no keyboard.
func (u *UI) openKeyboard(w *Window) bool {
	it := kbItem(w)
	if it == nil {
		return false
	}
	x0, _ := u.layout()
	u.menu = btnMenu(w, it, it.Msg.Keyboard.Rows, x0, u.viewRows())
	return true
}

// keyboardCmd : /keyboard lists the keys of the keyboard of w, /keyboard
// toggle hides or shows its panel, as [⌨] does.
func (u *UI) keyboardCmd(w *Window, arg string) {
	var ok bool
	switch arg {
	case "":
		ok = u.openKeyboard(w)
	case "toggle":
		ok = u.toggleKeyboard(w)
	default:
		w.AddSys(i18n.T("usage_keyboard"))
		return
	}
	if !ok {
		w.AddSys(i18n.T("keyboard_none"))
	}
}

// openBotMenu : [≡ Menu] or /menu — the commands of the bot of w in a list
// above the input, "/cmd — description", both cleaned; an entry sends its
// command (menuDo). false when the bot has no command.
func (u *UI) openBotMenu(w *Window) bool {
	c := panelChat(w)
	if c == nil {
		return false
	}
	var es []menuEntry
	for _, cmd := range u.botMenus[c.Key()].Commands {
		label := "/" + render.CleanLine(cmd.Cmd)
		if d := strings.TrimSpace(render.CleanLine(cmd.Desc)); d != "" {
			label += " — " + d
		}
		es = append(es, menuEntry{label: label, key: "cmd:" + cmd.Cmd})
	}
	if len(es) == 0 {
		return false
	}
	x0, _ := u.layout()
	u.menu = &ctxMenu{win: w, entries: es, x: x0, y: u.viewRows()}
	return true
}

// botMenu : EvBotMenu, the menu of the bot of a private chat, in place of
// the one kept. Cmd and Desc stay raw: openBotMenu cleans them.
func (u *UI) botMenu(e model.EvBotMenu) {
	if u.botMenus == nil {
		u.botMenus = map[model.ChatKey]model.EvBotMenu{}
	}
	u.botMenus[u.evKey(e.ChatID)] = e
}

// botShow : w is the shown window now. Its keyboard panel starts at its
// first row, and the bot of its private chat sends its menu (EvBotMenu) —
// at each visit: the backend keeps the menu once read, and a read that
// failed is tried again. A bot account has no menu to use.
func (u *UI) botShow(w *Window) {
	u.kbTop = 0
	c := panelChat(w)
	if c == nil || !c.Bot || u.selfOf(c.Net).Bot {
		return
	}
	b := u.net(c)
	if bm, ok := b.(model.BotMenu); ok {
		bm.LoadBotMenu(u.backendContext(b), c)
	}
}

// kbLive : m came live in w, from the other side. The keyboard it carries
// shows, even after a hidden one. A request for a reply starts a reply to
// m, as p does, when w is the window shown and nothing is typed nor asked.
func (u *UI) kbLive(w *Window, m *model.Msg) {
	if m.Keyboard != nil {
		delete(u.kbHidden, m.Key())
		if w == u.view() {
			u.kbTop = 0
		}
	}
	if m.ForceReply && w == u.view() && u.ed.String() == "" && u.edit == nil && u.reply == nil && !u.inputAsks() {
		u.reply = itemByID(w, m.ID)
	}
}

// marks : what goes before the prompt of the shown window, in st — [≡ Menu]
// when its bot has a menu, dimmed when that menu is a web app alone, then
// [⌨] when its chat has a keyboard — and their actions, columns from the
// start of the line. None while the input line asks a question.
func (u *UI) marks(st theme.Style) ([]render.Span, []render.Action) {
	w := u.view()
	c := panelChat(w)
	if c == nil || u.inputAsks() {
		return nil, nil
	}
	var spans []render.Span
	var acts []render.Action
	add := func(text string, s theme.Style, key rune) {
		col := spansWidth(spans)
		spans = append(spans, render.Span{Text: text, Style: s}, render.Span{Text: " "})
		acts = append(acts, render.Action{Col0: col, Col1: col + render.Width(text), Key: key})
	}
	if bm := u.botMenus[c.Key()]; len(bm.Commands) > 0 || bm.Web {
		ms := st
		if len(bm.Commands) == 0 {
			ms = u.th.Style(theme.Dim)
		}
		add(i18n.T("menu_mark"), ms, markMenu)
	}
	if kbItem(w) != nil {
		add("[⌨]", st, markKeyboard)
	}
	return spans, acts
}

// markClick : a left click at column x of the line of the prompt — on a
// mark before it, its action. false off the marks.
func (u *UI) markClick(x int) bool {
	x0, _ := u.layout()
	for _, a := range u.inMap.marks {
		if x-x0 < a.Col0 || x-x0 >= a.Col1 {
			continue
		}
		w := u.view()
		switch a.Key {
		case markMenu:
			if !u.openBotMenu(w) { // a web app alone: drawn dimmed, nothing to list
				u.flash(i18n.T("press_unsupported"))
			}
		case markKeyboard:
			u.toggleKeyboard(w)
		}
		return true
	}
	return false
}
