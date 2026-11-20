package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
)

// Polls: a click on an option, the "[ Vote ]" line of a multiple choice,
// the palette x, the new state a network sends (EvPoll), and /poll.

// maxPollOptions : the most options /poll takes, Telegram's cap.
const maxPollOptions = 10

// msgKey : a message, by its chat and its id.
type msgKey struct {
	chat model.ChatKey
	id   int
}

// checked : the boxes I checked in the poll of m and did not send yet, by
// rank of option (render.Opts.Checked).
func (u *UI) checked(m *model.Msg) []bool { return u.checks[msgKey{m.Key(), m.ID}] }

// voter gives the vote in the poll of m: it sends the ids of the options
// chosen, none to take my vote back. The counts move when the network
// answers (EvPoll), never before. nil, with a status line that says why,
// when nobody can take the vote: a bot account, a network with no vote, a
// message gone or not sent yet, a closed poll.
func (u *UI) voter(m *model.Msg) func(ids []string) {
	if u.selfOf(m.Net).Bot { // drawn, but a bot account votes in nothing
		u.flash(i18n.T("bot_mode_no_press"))
		return nil
	}
	c := u.chatOf(m)
	b := u.net(c)
	v, ok := b.(model.Voter)
	if !ok || !u.caps(c).Polls || !render.Actionable(m) || m.Poll == nil || m.Poll.Closed || localPoll(m.Poll) {
		u.flash(i18n.T("press_unsupported"))
		return nil
	}
	return func(ids []string) { v.Vote(u.backendContext(b), c, m.ID, ids) }
}

// localPoll : p is the copy /poll drew of my poll on its way, its options
// with no id. The receipt may number its message before the network sends
// the poll back: it is not sent yet all the same.
func localPoll(p *model.Poll) bool {
	return slices.ContainsFunc(p.Options, func(o model.PollOption) bool { return o.ID == "" })
}

// voteOpt : a click on option i of the poll of it, or Enter on its entry of
// the palette x. A single choice votes at once; a multiple choice checks or
// unchecks the box, which "[ Vote ]" sends. A poll that shows me its
// results takes no other vote: mine counts already. true when a box changed.
func (u *UI) voteOpt(it *Item, i int) bool {
	m := it.Msg
	vote := u.voter(m)
	if vote == nil || m.Poll.Results || i < 0 || i >= len(m.Poll.Options) {
		return false
	}
	if !m.Poll.Multi {
		vote([]string{m.Poll.Options[i].ID})
		return false
	}
	k := msgKey{m.Key(), m.ID}
	ch := make([]bool, len(m.Poll.Options))
	copy(ch, u.checks[k])
	ch[i] = !ch[i]
	if slices.Contains(ch, true) {
		if u.checks == nil {
			u.checks = map[msgKey][]bool{}
		}
		u.checks[k] = ch
	} else {
		delete(u.checks, k)
	}
	u.touchMsg(k.chat, k.id)
	return true
}

// voteSend : "[ Vote ]" under a multiple choice, or its entry of the palette
// x. The boxes checked go, in the order of the options, and are emptied.
func (u *UI) voteSend(it *Item) {
	m := it.Msg
	vote := u.voter(m)
	if vote == nil {
		return
	}
	k := msgKey{m.Key(), m.ID}
	var ids []string
	for i, on := range u.checks[k] {
		if on && i < len(m.Poll.Options) {
			ids = append(ids, m.Poll.Options[i].ID)
		}
	}
	if len(ids) == 0 {
		return // nothing checked: an empty vote would take mine back
	}
	vote(ids)
	delete(u.checks, k)
	u.touchMsg(k.chat, k.id)
}

// openPoll : palette x — the poll of the message of it in a menu, for the
// keyboard (pollEntries), at its first option in the last frame.
func (u *UI) openPoll(w *Window, it *Item) {
	es := pollEntries(it.Msg.Poll, u.checked(it.Msg))
	if len(es) == 0 {
		return
	}
	x, y := u.actAnchor(it, render.KeyVote)
	u.menu = &ctxMenu{item: it, win: w, entries: es, x: x, y: y}
}

// pollEntries : the entries of the palette x on the poll p, checked the
// boxes I checked there. While p shows me no results: its options, boxed as
// they are drawn, and on a multiple choice with a box checked a last entry
// that sends them. Once my vote counts: the entry that takes it back.
func pollEntries(p *model.Poll, checked []bool) []menuEntry {
	var es []menuEntry
	if !p.Results && !p.Closed {
		some := false
		for i, o := range p.Options {
			on := i < len(checked) && checked[i]
			some = some || on
			box := "( ) "
			switch {
			case p.Multi && on:
				box = "[x] "
			case p.Multi:
				box = "[ ] "
			}
			es = append(es, menuEntry{label: box + render.CleanLine(o.Text), key: fmt.Sprintf("poll:%d", i)})
		}
		if p.Multi && some {
			es = append(es, menuEntry{label: i18n.T("poll_vote"), key: "poll:send"})
		}
	}
	if render.Retractable(p) {
		es = append(es, menuEntry{label: i18n.T("poll_retract"), key: "poll:retract"})
	}
	return es
}

// menuPoll runs the entry key of the palette x on the poll of the message
// of m: "poll:<rank>" of an option, "poll:send" or "poll:retract". A box
// checked or unchecked keeps the list open, for the next one.
func (u *UI) menuPoll(m *ctxMenu, key string) {
	it := m.item
	switch key {
	case "poll:send":
		u.voteSend(it)
	case "poll:retract":
		if vote := u.voter(it.Msg); vote != nil {
			vote(nil)
		}
	default:
		var i int
		if _, err := fmt.Sscanf(key, "poll:%d", &i); err == nil && u.voteOpt(it, i) {
			// The box changed, the options stay first: entry i is still its own,
			// current again even when the click hit it with the pointer.
			m.entries, m.cur = pollEntries(it.Msg.Poll, u.checked(it.Msg)), i
			u.menu = m
		}
	}
}

// pollUpdate : EvPoll, the new state of the poll of a message, in every copy
// of it. An update that left my part out (Min) keeps the part each copy had
// (keepMine). Once the poll shows me its results — my vote counts, or it is
// closed — the boxes I checked there go.
func (u *UI) pollUpdate(e model.EvPoll) {
	if e.Poll == nil {
		return
	}
	k := u.evKey(e.ChatID)
	found := false
	for _, it := range u.eachMsg(k) {
		if it.Msg.ID != e.ID {
			continue
		}
		p := e.Poll
		if e.Min {
			p = keepMine(p, it.Msg.Poll)
		}
		it.Msg.Poll, it.lines = p, nil
		it.Msg.LiveAt = time.Now()
		found = true
		if p.Results || p.Closed {
			delete(u.checks, msgKey{k, e.ID})
		}
	}
	if found {
		u.markDirty(k)
	}
}

// keepMine : p, from an update that left my part out (EvPoll.Min, one for
// every user), with that part taken from old, the poll the message had: my
// votes and the right answer of a quiz, by option, the solution of a quiz,
// and whether the results show to me — the votes of others never show
// them. A copy: p goes to every copy of the message.
func keepMine(p, old *model.Poll) *model.Poll {
	if old == nil {
		return p
	}
	q := *p
	q.Options = slices.Clone(p.Options)
	q.Results, q.Solution = old.Results, cmp.Or(p.Solution, old.Solution)
	for i := range q.Options {
		o := &q.Options[i]
		for _, was := range old.Options {
			if was.ID == o.ID {
				o.Mine, o.Correct = was.Mine, o.Correct || was.Correct
			}
		}
	}
	return &q
}

// parsePoll reads the text of /poll: "[-m] question | option | option…".
// -m first makes a multiple choice; a duration (-d) is refused, a poll here
// stays open. The parts are cut at each | no \ comes before, \| being a bar
// of the text, and trimmed. A question and 2 to maxPollOptions options,
// none empty, or the usage.
func parsePoll(text string) (model.PollSpec, error) {
	var spec model.PollSpec
	text = strings.TrimSpace(text)
	if flag, rest, _ := strings.Cut(text, " "); flag == "-m" {
		spec.Multi, text = true, strings.TrimSpace(rest)
	}
	if flag, _, _ := strings.Cut(text, " "); flag == "-d" {
		return model.PollSpec{}, i18n.Error("poll_no_duration")
	}
	var parts []string
	var part strings.Builder
	for i := 0; i < len(text); i++ { // bytes: | and \ are ASCII, never inside a rune
		switch {
		case text[i] == '\\' && i+1 < len(text) && text[i+1] == '|':
			part.WriteByte('|')
			i++
		case text[i] == '|':
			parts = append(parts, strings.TrimSpace(part.String()))
			part.Reset()
		default:
			part.WriteByte(text[i])
		}
	}
	parts = append(parts, strings.TrimSpace(part.String()))
	spec.Question, spec.Options = parts[0], parts[1:]
	if spec.Question == "" || len(spec.Options) < 2 || len(spec.Options) > maxPollOptions || slices.Contains(spec.Options, "") {
		return model.PollSpec{}, i18n.Error("usage_poll")
	}
	return spec, nil
}

// pollCmd : /poll typed in w. The poll goes to the chat the input of w goes
// to, and shows at once as my pending message that carries it: the pending,
// echo and receipt path of a text send (insertPending, EvSent). A network
// that cannot create polls refuses it before its text is read.
func (u *UI) pollCmd(w *Window, text string) {
	to := u.sendWin()
	switch {
	case to == nil: // a lookup still running: sendWin said so
		return
	case to.Chat == nil:
		w.AddSys(i18n.T("window_not_bound"))
		return
	case u.net(to.Chat) == nil: // same guard as sendSegs: nothing pending with no sender
		return
	case !u.canPoll(to.Chat):
		w.AddSys(i18n.T("poll_unsupported", to.Chat.Net))
		return
	}
	spec, err := parsePoll(text)
	if err != nil {
		w.AddSys(err.Error())
		return
	}
	m := u.pendingMsg(to.Chat, "")
	m.Poll = &model.Poll{Question: spec.Question, Multi: spec.Multi}
	for _, o := range spec.Options {
		m.Poll.Options = append(m.Poll.Options, model.PollOption{Text: o})
	}
	u.insertPending(to, m)
	b := u.net(to.Chat)
	b.(model.PollSender).SendPoll(u.backendContext(b), to.Chat, spec, m.TmpID)
}

// canPoll : a poll can be created in c — its network is a PollSender and
// says so (Caps.PollCreate). The gate of /poll, and of its name in the
// completion.
func (u *UI) canPoll(c *model.Chat) bool {
	_, ok := u.net(c).(model.PollSender)
	return ok && u.caps(c).PollCreate
}
