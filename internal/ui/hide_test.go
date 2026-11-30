package ui

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/govlog/ttyloom/internal/config"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
	"github.com/govlog/ttyloom/internal/term"
)

// hideUI : a UI with /hide ^\.\.\.$ on, and say, which brings a message of
// alice (or of mine) in her private chat and gives what the terminal got.
func hideUI(t *testing.T) (*UI, func(id int, text string, mine bool) string) {
	t.Cleanup(func() { setHidePats(nil) })
	var out bytes.Buffer
	u := &UI{ws: NewWindows(), agg: &Window{}, debug: &Window{}, cfg: &config.Config{Bell: true},
		t: term.NewOffscreen(&out, 80, 24), nets: map[string]model.Backend{netTelegram: &fakeBackend{}}, conn: map[string]bool{},
		focused: true, chats: map[model.ChatKey]*model.Chat{}, dirty: map[model.ChatKey]bool{}, self: map[string]selfInfo{}}
	dm := &model.Chat{Net: netTelegram, ID: 1, Kind: model.ChatUser, Title: "alice"}
	u.hideCmd(u.ws.List[0], `^\.\.\.$`, true)
	return u, func(id int, text string, mine bool) string {
		u.t.Flush()
		out.Reset()
		u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvNewMessage{Chat: dm,
			Msg: model.Msg{ID: id, ChatID: 1, Text: text, From: "alice", Out: mine, Date: time.Now()}}})
		u.flushAlert(time.Now().Add(alertGap))
		u.t.Flush()
		return out.String()
	}
}

// drawnTexts : the texts of the messages w draws, in order.
func drawnTexts(w *Window) []string {
	_, items, _ := w.LineItems(render.Opts{Width: 80})
	var texts []string
	for _, it := range items {
		if it != nil && it.Msg != nil {
			texts = append(texts, it.Msg.Text)
		}
	}
	return texts
}

// TestHide : a message of someone else that a /hide pattern matches is not
// drawn and rings nothing; the others, and your own, still show. /unhide
// shows it again, and the patterns are kept in hidden.toml.
func TestHide(t *testing.T) {
	u, say := hideUI(t)
	say(1, "hello", false)
	w := u.ws.List[u.ws.ForChat(model.ChatKey{Net: netTelegram, ID: 1})]
	w.Act, w.Hot = 0, false
	if got := say(2, "...", false); strings.Contains(got, "\a") || w.Act != 0 || w.Hot {
		t.Errorf("hidden message: bell %v, act %d, hot %v; want none", strings.Contains(got, "\a"), w.Act, w.Hot)
	}
	say(3, "...", true)
	say(4, "... ok", false)
	for _, x := range []*Window{w, u.agg} {
		if got, want := drawnTexts(x), []string{"hello", "...", "... ok"}; !slices.Equal(got, want) {
			t.Errorf("drawn %q, want %q (only the other's \"...\" hidden)", got, want)
		}
	}

	if pats, err := loadHidden(hiddenPath()); err != nil || len(pats) != 1 || pats[0].String() != `^\.\.\.$` {
		t.Errorf("hidden.toml gives %v, %v; want the pattern", pats, err)
	}
	u.hideCmd(u.ws.List[0], `^\.\.\.$`, false)
	if got, want := drawnTexts(w), []string{"hello", "...", "...", "... ok"}; !slices.Equal(got, want) {
		t.Errorf("after /unhide drawn %q, want %q", got, want)
	}
	if pats, _ := loadHidden(hiddenPath()); len(pats) != 0 {
		t.Errorf("hidden.toml still holds %v after /unhide", pats)
	}
}

// A message already drawn hides once its author edits it into "...".
func TestHideFollowsEdit(t *testing.T) {
	u, say := hideUI(t)
	say(1, "hello", false)
	w := u.ws.List[u.ws.ForChat(model.ChatKey{Net: netTelegram, ID: 1})]
	drawnTexts(w)
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvEditMessage{
		Msg: model.Msg{ID: 1, ChatID: 1, Text: "...", From: "alice", Date: time.Now()}}})
	if got := drawnTexts(w); len(got) != 0 {
		t.Errorf("drawn %q after the edit into \"...\", want nothing", got)
	}
}
