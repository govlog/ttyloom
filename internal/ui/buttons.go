package ui

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
)

// Bot buttons under a message: the click (or palette b), the inverse video
// while the bot answers, and its answer.

// pressTimeout : a press with no answer stops waiting after that long, its
// button drawn plain again (pressTick).
const pressTimeout = 10 * time.Second

// pressKey : a button waiting for its bot — message id of chat, and its data
// (the bot knows a button by its data, not by its place in the rows).
type pressKey struct {
	chat model.ChatKey
	id   int
	data string
}

// pressButton runs btn, a button of the message of it as it was drawn —
// never a place in the rows: the bot may have changed them since. A
// callback goes to the bot; a link asks first and names where it goes; a
// copy goes to the clipboard; a profile opens the private chat of its user
// when it is known (the id of a user is the one of that chat); a keyboard
// button sends its label, and a keyboard for one use hides then. Anything
// else says it does nothing here.
func (u *UI) pressButton(it *Item, btn *model.Button) {
	m := it.Msg
	if u.selfOf(m.Net).Bot { // drawn, but a bot account presses nothing
		u.flash(i18n.T("bot_mode_no_press"))
		return
	}
	switch btn.Kind {
	case model.BtnCallback:
		u.pressCallback(m, btn)
	case model.BtnURL:
		if !render.SafeURL(btn.URL) {
			u.flash(i18n.T("press_unsupported"))
			return
		}
		u.openHidden(btn.URL)
	case model.BtnCopy:
		u.copyText(string(btn.Data))
	case model.BtnProfile:
		id, err := strconv.ParseInt(string(btn.Data), 10, 64)
		c := u.chats[model.ChatKey{Net: m.Net, ID: id}]
		if err != nil || c == nil {
			u.flash(i18n.T("press_unsupported"))
			return
		}
		u.openChat(c)
	case model.BtnText:
		c := u.chatOf(m)
		if c == nil {
			u.flash(i18n.T("press_unsupported"))
			return
		}
		u.send(u.winFor(c), btn.Label) // raw: the bot knows its button by that very text
		if kb := m.Keyboard; kb != nil && kb.SingleUse {
			// ponytail: hidden in memory only — after a restart the panel shows
			// again while the history still carries the keyboard; keep kbHidden
			// in the cache if that ever matters.
			u.hideKb(c.Key(), true)
		}
	default: // BtnOff
		u.flash(i18n.T("press_unsupported"))
	}
}

// pressCallback sends btn to the bot of m, and draws it in inverse video
// until the answer, an edit of m or pressTimeout. A second press while it
// waits is dropped: the bot would get it twice.
func (u *UI) pressCallback(m *model.Msg, btn *model.Button) {
	c := u.chatOf(m)
	b := u.net(c)
	p, ok := b.(model.Presser)
	if !ok || !u.caps(c).Buttons || !render.Actionable(m) {
		u.flash(i18n.T("press_unsupported"))
		return
	}
	if u.pressedBtn(m, btn) {
		return
	}
	p.Press(u.backendContext(b), c, m.ID, *btn)
	if u.pressing == nil {
		u.pressing = map[pressKey]time.Time{}
	}
	u.pressing[pressKey{m.Key(), m.ID, string(btn.Data)}] = time.Now()
	u.touchMsg(m.Key(), m.ID)
}

// pressedBtn : btn of m waits for its bot (render.Opts.Pressed). Past
// pressTimeout it is drawn plain, answer or not.
func (u *UI) pressedBtn(m *model.Msg, btn *model.Button) bool {
	if btn.Kind != model.BtnCallback || len(u.pressing) == 0 {
		return false
	}
	at, ok := u.pressing[pressKey{m.Key(), m.ID, string(btn.Data)}]
	return ok && time.Since(at) < pressTimeout
}

// unpress frees every button of message id of chat k that waits: the bot
// answered, or changed its message.
func (u *UI) unpress(k model.ChatKey, id int) {
	n := len(u.pressing)
	maps.DeleteFunc(u.pressing, func(p pressKey, _ time.Time) bool { return p.chat == k && p.id == id })
	if len(u.pressing) != n {
		u.touchMsg(k, id)
	}
}

// pressTick drops the presses older than pressTimeout (tick), their buttons
// drawn plain again. true when one went: a frame shows it.
func (u *UI) pressTick(now time.Time) bool {
	gone := false
	for p, at := range u.pressing {
		if now.Sub(at) >= pressTimeout {
			delete(u.pressing, p)
			u.touchMsg(p.chat, p.id)
			gone = true
		}
	}
	return gone
}

// touchMsg has every copy of message id of chat k drawn again: the pressed
// state is no part of the key of the line cache.
func (u *UI) touchMsg(k model.ChatKey, id int) {
	for _, it := range u.eachMsg(k) {
		if it.Msg.ID == id {
			it.Invalidate()
		}
	}
}

// answer : the bot answered a press, or the network gave up on it or on a
// vote (Voter): the error line names neither. Every button of the message
// is free again. The text of the bot shows in the status bar; an alert also
// stays as a line in the window of the chat. A link of the bot is shown and
// never opened: the terminal opens it on a click (OSC 8). Text and Err come
// cleaned (stamp), the URL raw.
func (u *UI) answer(e model.EvAnswer) {
	k := u.evKey(e.ChatID)
	u.unpress(k, e.ID)
	if e.Err != "" {
		u.flash(i18n.T("press_error", e.Err))
		u.flashErr = true
		return
	}
	text := e.Text
	if e.Alert && text != "" {
		w := u.view()
		if i := u.ws.ForChat(k); i >= 0 {
			w = u.ws.List[i]
		}
		w.AddSys("⚠ " + text)
	}
	if e.URL != "" {
		if text != "" {
			text += " "
		}
		text += render.CleanLine(e.URL)
	}
	if text == "" {
		return // timeout, or a bot that only took the press
	}
	u.flash(text)
	if render.SafeURL(e.URL) {
		u.flashURL = e.URL
	}
}

// openButtons : palette b, and the "… N more" line under a long grid — every
// button of the message of it in a menu (btnMenu).
func (u *UI) openButtons(w *Window, it *Item) {
	x, y := u.actAnchor(it, render.KeyButton, render.KeyMoreButtons)
	u.menu = btnMenu(w, it, it.Msg.Buttons, x, y)
}

// btnMenu : rows, buttons of the message of it (under it, or its keyboard),
// in a menu at (x, y), one entry each, its label cleaned. The rows are kept
// with the menu: an entry presses the button it showed, even when the bot
// changes them meanwhile. A list taller than the screen scrolls, like any
// menu.
func btnMenu(w *Window, it *Item, rows [][]model.Button, x, y int) *ctxMenu {
	var es []menuEntry
	for r, row := range rows {
		for c, b := range row {
			label := render.CleanLine(b.Label)
			if b.Kind == model.BtnURL {
				label += " ↗" // as in the grid
			}
			es = append(es, menuEntry{label: label, key: fmt.Sprintf("btn:%d:%d", r, c)})
		}
	}
	return &ctxMenu{item: it, win: w, btns: rows, entries: es, x: x, y: y}
}

// menuButton runs the entry "btn:<row>:<col>" of the list of buttons.
func (u *UI) menuButton(m *ctxMenu, key string) {
	var r, c int
	if _, err := fmt.Sscanf(key, "btn:%d:%d", &r, &c); err != nil || r < 0 || c < 0 || r >= len(m.btns) || c >= len(m.btns[r]) {
		return
	}
	u.pressButton(m.item, &m.btns[r][c])
}

// actAnchor : where a list of the message of it opens (buttons, poll) — the
// first action of one of keys it has in the last frame, else its first
// line there, else the top left of the messages.
func (u *UI) actAnchor(it *Item, keys ...rune) (x, y int) {
	x0, _ := u.layout()
	first := -1
	for row, r := range u.hits {
		if r.item != it {
			continue
		}
		if first < 0 {
			first = row
		}
		for _, a := range r.acts {
			if slices.Contains(keys, a.Key) {
				return x0 + a.Col0, row
			}
		}
	}
	return x0, max(first, 0)
}

// btnHot : the pointer at column x of row y of rows on a grid of bot
// buttons — on a line of it, at any column, and on the cell of a button or
// of the "… N more" line — or on the ▶ or the wave of a media label, in that
// zone alone; the zero Hot off them.
func btnHot(rows []rowHit, x, y int) render.Hot {
	var hot render.Hot
	if y < 0 || y >= len(rows) {
		return hot
	}
	for _, a := range rows[y].acts {
		in := x >= a.Col0 && x < a.Col1
		switch a.Key {
		case render.KeyPlay:
			hot.Play = hot.Play || in
		case render.KeySeek:
			hot.Seek = hot.Seek || in
		case render.KeyButton, render.KeyMoreButtons:
			hot.Grid = true
			if in {
				hot.Btn, hot.More = a.Btn, a.Key == render.KeyMoreButtons
			}
		}
	}
	return hot
}

// btnTip : the hover popup of a button, known with no request — where a link
// goes, else the whole label, which its cell may cut.
func btnTip(b *model.Button) string {
	if b.Kind == model.BtnURL {
		return render.CleanLine(b.URL)
	}
	return render.CleanLine(b.Label)
}
