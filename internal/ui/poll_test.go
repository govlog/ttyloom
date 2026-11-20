package ui

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
	"github.com/govlog/ttyloom/internal/term"
)

// pizza : an open poll of three options I did not vote in yet, a multiple
// choice when multi. The ids are the bytes of the options in base64, as
// Telegram's.
func pizza(multi bool) *model.Poll {
	return &model.Poll{Question: "Pizza ce soir ?", Multi: multi, Total: 2, Options: []model.PollOption{
		{ID: "MA==", Text: "Oui"}, {ID: "MQ==", Text: "Non"}, {ID: "Mg==", Text: "Peut-être"}}}
}

// pollMsg : message 7 of chat 1, from Alice, carrying p.
func pollMsg(p *model.Poll) model.Msg {
	return model.Msg{Net: netTelegram, ChatID: 1, ID: 7, From: "Alice", FromID: 1, Date: botAt, Poll: p}
}

// pollUI : gifUI with window 1 shown, m in it, and a first frame drawn.
func pollUI(t *testing.T, m model.Msg) (*UI, *fakeBackend) {
	t.Helper()
	u, b := gifUI()
	u.t = term.NewOffscreen(&bytes.Buffer{}, 100, 30)
	u.goTo(1)
	u.view().Upsert(&m)
	u.draw()
	return u, b
}

// pollItem : the item of message 7 in the shown window.
func pollItem(u *UI) *Item {
	for _, it := range u.view().Items {
		if it.Msg != nil && it.Msg.ID == 7 {
			return it
		}
	}
	return nil
}

// selectPoll selects the message of the poll of pollUI.
func selectPoll(u *UI) { u.setSel(u.view(), pollItem(u)) }

// clickVote draws a frame, as the loop does after each event, then clicks
// a poll action: KeyVote on option opt, or KeyVoteSend.
func clickVote(t *testing.T, u *UI, key rune, opt int) {
	t.Helper()
	u.draw()
	x0, _ := u.layout()
	for y, r := range u.hits {
		for _, a := range r.acts {
			if a.Key == key && (key != render.KeyVote || a.Opt == opt) {
				click(u, x0+a.Col0, y)
				return
			}
		}
	}
	t.Fatalf("poll action %q (option %d) not drawn", key, opt)
}

// boxes : the option lines of the poll as the shown window draws them now,
// its line cache included, from the box on.
func boxes(u *UI) []string {
	var out []string
	for _, l := range u.view().Lines(u.opts()) {
		if slices.ContainsFunc(l.Actions, func(a render.Action) bool { return a.Key == render.KeyVote }) {
			out = append(out, strings.TrimSpace(render.LineText(l)))
		}
	}
	return out
}

// drawn : a line of the shown window, as the next frame takes it, holds s.
func drawn(u *UI, s string) bool {
	return slices.ContainsFunc(u.view().Lines(u.opts()), func(l render.Line) bool {
		return strings.Contains(render.LineText(l), s)
	})
}

// /poll [-m] question | option | option…: -m makes a multiple choice, \| is
// a bar in a text, the spaces around each part go. A question and 2 to 10
// options, else the usage; a duration (-d) has a line of its own.
func TestParsePoll(t *testing.T) {
	ten := "Q" + strings.Repeat(" | o", 10)
	for _, c := range []struct {
		in   string
		want model.PollSpec
		err  string // i18n key of the error, "" for none
	}{
		{in: "Pizza ? | Oui | Non", want: model.PollSpec{Question: "Pizza ?", Options: []string{"Oui", "Non"}}},
		{in: "-m Q | a | b | c", want: model.PollSpec{Question: "Q", Options: []string{"a", "b", "c"}, Multi: true}},
		{in: `Q | a \| b | c`, want: model.PollSpec{Question: "Q", Options: []string{"a | b", "c"}}},
		{in: ten, want: model.PollSpec{Question: "Q", Options: slices.Repeat([]string{"o"}, 10)}},
		{in: "", err: "usage_poll"},
		{in: "Q | a", err: "usage_poll"},
		{in: "| a | b", err: "usage_poll"},
		{in: "Q | a |  | b", err: "usage_poll"},
		{in: ten + " | o", err: "usage_poll"},
		{in: "-d 3h Q | a | b", err: "poll_no_duration"},
		{in: "-m -d 3h Q | a | b", err: "poll_no_duration"},
	} {
		got, err := parsePoll(c.in)
		switch {
		case c.err != "" && (err == nil || err.Error() != i18n.T(c.err)):
			t.Errorf("parsePoll(%q): error %v, want %q", c.in, err, i18n.T(c.err))
		case c.err == "" && (err != nil || !reflect.DeepEqual(got, c.want)):
			t.Errorf("parsePoll(%q) = %+v, %v; want %+v", c.in, got, err, c.want)
		}
	}
}

// A click on an option of a single choice votes for it at once, on its
// message. Nothing moves before the network answers.
func TestVoteSingleClick(t *testing.T) {
	u, b := pollUI(t, pollMsg(pizza(false)))
	clickVote(t, u, render.KeyVote, 1)
	if len(b.votes) != 1 || !slices.Equal(b.votes[0], []string{"MQ=="}) || !slices.Equal(b.voteOn, []string{"Alice:7"}) {
		t.Fatalf("click on Non: votes %q on %q, want [[MQ==]] on Alice:7", b.votes, b.voteOn)
	}
	if got := boxes(u); !slices.Equal(got, []string{"( ) Oui", "( ) Non", "( ) Peut-être"}) {
		t.Fatalf("before the answer of the network: options %q, want them as they were", got)
	}
}

// On a multiple choice a click checks a box and sends nothing; "[ Vote ]"
// sends the boxes checked, in the order of the options, and empties them.
func TestVoteMultiThenSend(t *testing.T) {
	u, b := pollUI(t, pollMsg(pizza(true)))
	clickVote(t, u, render.KeyVote, 0)
	clickVote(t, u, render.KeyVote, 2)
	if got := boxes(u); len(b.votes) != 0 || !slices.Equal(got, []string{"[x] Oui", "[ ] Non", "[x] Peut-être"}) {
		t.Fatalf("two clicks: votes %q, options %q; want no vote, Oui and Peut-être checked", b.votes, got)
	}
	clickVote(t, u, render.KeyVoteSend, 0)
	if len(b.votes) != 1 || !slices.Equal(b.votes[0], []string{"MA==", "Mg=="}) {
		t.Fatalf("[ Vote ]: votes %q, want [[MA== Mg==]]", b.votes)
	}
	if got := boxes(u); !slices.Equal(got, []string{"[ ] Oui", "[ ] Non", "[ ] Peut-être"}) {
		t.Fatalf("after the vote: options %q, want none checked", got)
	}
}

// A vote nobody can take is neither sent nor checked, and the status bar
// says why: a bot account votes in nothing, a network with no vote takes
// none, and neither does a poll of mine not sent yet, nor its local copy
// the receipt numbered before the network sent the poll back.
func TestVoteRefused(t *testing.T) {
	pending := pollMsg(pizza(true))
	pending.ID, pending.TmpID, pending.Pending, pending.Out = 0, 3, true, true
	local := pollMsg(pizza(true))
	local.Out = true
	for i := range local.Poll.Options {
		local.Poll.Options[i].ID = ""
	}
	for _, c := range []struct {
		name string
		m    model.Msg
		set  func(*UI, *fakeBackend)
		want string // i18n key of the status line
	}{
		{"bot account", pollMsg(pizza(true)),
			func(u *UI, _ *fakeBackend) { u.self[netTelegram] = selfInfo{ID: 9, Name: "me", Bot: true} }, "bot_mode_no_press"},
		{"network with no vote", pollMsg(pizza(true)), func(_ *UI, b *fakeBackend) { b.caps.Polls = false }, "press_unsupported"},
		{"poll not sent yet", pending, func(*UI, *fakeBackend) {}, "press_unsupported"},
		{"local copy numbered", local, func(*UI, *fakeBackend) {}, "press_unsupported"},
	} {
		u, b := pollUI(t, c.m)
		c.set(u, b)
		clickVote(t, u, render.KeyVote, 0)
		if got := boxes(u); len(b.votes) != 0 || u.flashMsg != i18n.T(c.want) || !slices.Equal(got, []string{"[ ] Oui", "[ ] Non", "[ ] Peut-être"}) {
			t.Errorf("%s: votes %q, status %q, options %q; want no vote, %q, no box checked",
				c.name, b.votes, u.flashMsg, got, i18n.T(c.want))
		}
	}
}

// Review Focus 5: an update that leaves my part out (Min: one for every
// user) brings the new counts and keeps my vote and the results it shows
// me. In a poll I did not vote in, the votes of the others show me no
// results: the boxes stay. A full update says the truth: no vote of mine.
func TestPollUpdateKeepsMineOnMin(t *testing.T) {
	// counts : the poll as an update brings it, n votes on Non, none mine.
	counts := func(n int) *model.Poll {
		return &model.Poll{Question: "Pizza ?", Total: n + 1, Results: true, Options: []model.PollOption{
			{ID: "MA==", Text: "Oui", Votes: 1}, {ID: "MQ==", Text: "Non", Votes: n}}}
	}
	update := func(u *UI, p *model.Poll, min bool) {
		u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvPoll{ChatID: 1, ID: 7, Poll: p, Min: min}})
	}
	voted := counts(0)
	voted.Options[0].Mine = true
	u, _ := pollUI(t, pollMsg(voted))
	m := pollItem(u).Msg
	update(u, counts(2), true)
	if p := m.Poll; p.Total != 3 || p.Options[1].Votes != 2 || !p.Results || !p.Options[0].Mine || p.Options[1].Mine {
		t.Fatalf("min update: %+v, want 3 votes, 2 on Non, my vote on Oui", p)
	}
	if !drawn(u, i18n.T("poll_votes_many", 3)) {
		t.Fatal("min update: the new total is not drawn")
	}
	update(u, counts(2), false)
	if m.Poll.Options[0].Mine {
		t.Fatalf("full update with no vote of mine: %+v, want Mine dropped", m.Poll)
	}

	open := counts(0)
	open.Results = false
	u, _ = pollUI(t, pollMsg(open))
	update(u, counts(2), true)
	if got := boxes(u); !slices.Equal(got, []string{"( ) Oui", "( ) Non"}) || !drawn(u, i18n.T("poll_votes_many", 3)) {
		t.Fatalf("min update of a poll I did not vote in: options %q, want the boxes and the new total", got)
	}
}

// The boxes I checked stay while the poll shows me no results, whatever the
// others do, and go once my vote counts: a vote from another device, taken
// back later, leaves no box checked.
func TestPollResultsDropChecks(t *testing.T) {
	u, _ := pollUI(t, pollMsg(pizza(true)))
	update := func(p *model.Poll) {
		u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvPoll{ChatID: 1, ID: 7, Poll: p}})
	}
	clickVote(t, u, render.KeyVote, 0)
	other := pizza(true)
	other.Total = 3
	update(other)
	if got := boxes(u); !slices.Equal(got, []string{"[x] Oui", "[ ] Non", "[ ] Peut-être"}) {
		t.Fatalf("another voter: options %q, want Oui still checked", got)
	}
	mine := pizza(true)
	mine.Total, mine.Results = 4, true
	mine.Options[1].Votes, mine.Options[1].Mine = 1, true
	update(mine)
	update(pizza(true)) // and taken back
	if got := boxes(u); !slices.Equal(got, []string{"[ ] Oui", "[ ] Non", "[ ] Peut-être"}) {
		t.Fatalf("after my vote counted: options %q, want none checked", got)
	}
}

// x on a poll lists its options for the keyboard. On a multiple choice,
// Enter checks or unchecks one and keeps the list open; a last entry, there
// once a box is checked, sends the boxes checked.
func TestVotePalette(t *testing.T) {
	u, b := pollUI(t, pollMsg(pizza(true)))
	selectPoll(u)
	u.key(term.Key{Rune: 'x'})
	if u.menu == nil || menuKeys(u) != "poll:0|poll:1|poll:2" {
		t.Fatalf("palette x: menu %+v", u.menu)
	}
	u.key(term.Key{Code: term.Enter}) // Oui
	if u.menu == nil || menuKeys(u) != "poll:0|poll:1|poll:2|poll:send" || u.menu.entries[0].label != "[x] Oui" || len(b.votes) != 0 {
		t.Fatalf("Enter on Oui: menu %+v, votes %q; want the list open, Oui checked, no vote", u.menu, b.votes)
	}
	u.key(term.Key{Code: term.Down})
	u.key(term.Key{Code: term.Down})
	u.key(term.Key{Code: term.Enter}) // Peut-être
	u.key(term.Key{Code: term.Down})
	u.key(term.Key{Code: term.Enter}) // the vote
	if u.menu != nil || len(b.votes) != 1 || !slices.Equal(b.votes[0], []string{"MA==", "Mg=="}) {
		t.Fatalf("vote entry: menu %+v, votes %q; want the list closed and [[MA== Mg==]]", u.menu, b.votes)
	}
}

// x on a poll I voted in offers to take my vote back; Enter sends an empty
// vote.
func TestRetractVote(t *testing.T) {
	p := pizza(false)
	p.Results, p.Total = true, 1
	p.Options[0].Votes, p.Options[0].Mine = 1, true
	u, b := pollUI(t, pollMsg(p))
	selectPoll(u)
	u.key(term.Key{Rune: 'x'})
	if u.menu == nil || menuKeys(u) != "poll:retract" || u.menu.entries[0].label != i18n.T("poll_retract") {
		t.Fatalf("palette x on my vote: menu %+v", u.menu)
	}
	u.key(term.Key{Code: term.Enter})
	if u.menu != nil || len(b.votes) != 1 || len(b.votes[0]) != 0 {
		t.Fatalf("Enter on the retract entry: menu %+v, votes %q; want one empty vote", u.menu, b.votes)
	}
}

// /poll sends the poll to the chat of the window and shows it at once, the
// pending line of a text send carrying it. With no argument it says how to
// write it. A network that cannot create polls refuses it, and Tab does not
// offer it there.
func TestPollCommand(t *testing.T) {
	u, b := gifUI()
	u.goTo(1)
	w := u.view()
	enter := func(line string) {
		u.ed.Set(line)
		u.submit()
	}
	tab := func() string {
		u.ed.Set("/pol")
		u.completeTab()
		return u.ed.String()
	}
	enter("/poll -m Pizza ? | Oui | Non")
	want := model.PollSpec{Question: "Pizza ?", Options: []string{"Oui", "Non"}, Multi: true}
	if len(b.polls) != 1 || !reflect.DeepEqual(b.polls[0], want) {
		t.Fatalf("/poll: sent %+v, want %+v", b.polls, want)
	}
	m := w.Items[len(w.Items)-1].Msg
	if m == nil || !m.Pending || m.TmpID == 0 || m.Poll == nil || m.Poll.Question != "Pizza ?" || !m.Poll.Multi ||
		len(m.Poll.Options) != 2 || m.Poll.Options[0].Text != "Oui" || m.Poll.Options[1].Text != "Non" {
		t.Fatalf("/poll: last line %+v, want my poll on its way", m)
	}
	enter("/poll")
	if len(b.polls) != 1 || lastSys(w) != i18n.T("usage_poll") {
		t.Fatalf("/poll alone: %d polls sent, line %q", len(b.polls), lastSys(w))
	}
	if got := tab(); !strings.HasPrefix(got, "/poll") {
		t.Fatalf("Tab on /pol: %q, want /poll", got)
	}
	b.caps.PollCreate = false
	enter("/poll Pizza ? | Oui | Non")
	if len(b.polls) != 1 || lastSys(w) != i18n.T("poll_unsupported", netTelegram) {
		t.Fatalf("/poll on a network with no poll: %d polls sent, line %q", len(b.polls), lastSys(w))
	}
	if got := tab(); got != "/pol" {
		t.Fatalf("Tab on /pol on a network with no poll: %q, want nothing added", got)
	}
}
