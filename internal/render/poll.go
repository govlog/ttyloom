package render

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/theme"
)

// pollBar : cells of the bar of an option, once the results show.
const pollBar = 10

// PollLines draws the poll p on width columns: "📊 question", wrapped, one
// line per option, then the total of the voters. Open and before my vote,
// an option is a box, "( )" or "[ ]" for a multiple choice, "(•)" or "[x]"
// when checked (checked nil or shorter: not checked), and its line is a
// KeyVote action on its rank; a multiple choice with a box checked adds a
// "[ Vote ]" line (KeyVoteSend). With the results, or closed, an option
// shows its bar, its count and its share, ✓ on my choices; a quiz draws its
// right answer in Accent, my wrong choice in Error, and its solution under
// the total. An option never wraps: "…" cuts it to fit its line. The
// question and the solution are text to copy, the other lines are not.
// Actions are columns from the start of the line.
func PollLines(p *model.Poll, width int, th theme.Theme, checked []bool) []Line {
	dim := th.Style(theme.Dim)
	head := []Span{{"📊 " + Clean(p.Question), theme.Style{}}}
	if p.Multi {
		head = append(head, Span{i18n.T("poll_multi"), dim})
	}
	if p.Quiz {
		head = append(head, Span{i18n.T("poll_quiz"), dim})
	}
	lines := Wrap(head, width)
	// ponytail: one line per option, with no cap: a Telegram poll has a
	// dozen options at most. Cap them like MaxButtonRows if a network sends more.
	results := p.Results || p.Closed
	if results {
		lines = append(lines, pollResults(p, width, th)...)
	} else {
		lines = append(lines, pollBoxes(p, width, checked)...)
	}
	total := i18n.T(i18n.Plural(p.Total, "poll_votes"), p.Total)
	if p.Closed {
		total += i18n.T("poll_closed")
	}
	lines = append(lines, Line{Spans: []Span{{total, dim}}})
	if results && p.Solution != "" { // a quiz explains its answer, once the results show
		lines = append(lines, Wrap([]Span{{Clean(p.Solution), dim}}, width)...)
	}
	return lines
}

// pollBoxes : the options of an open poll before my vote, each a box and a
// KeyVote action over its line; a multiple choice with a box checked ends
// with its "[ Vote ]" line.
func pollBoxes(p *model.Poll, width int, checked []bool) []Line {
	var lines []Line
	some := false // a box is checked
	for i, o := range p.Options {
		on := i < len(checked) && checked[i]
		some = some || on
		box := "( ) "
		switch {
		case p.Multi && on:
			box = "[x] "
		case p.Multi:
			box = "[ ] "
		case on:
			box = "(•) "
		}
		text := box + truncate(CleanLine(o.Text), width-Width(box))
		lines = append(lines, Line{Spans: []Span{{text, theme.Style{}}},
			Actions: []Action{{Col1: Width(text), Key: KeyVote, Opt: i}}})
	}
	if p.Multi && some {
		text := "[ " + i18n.T("poll_vote") + " ]"
		lines = append(lines, Line{Spans: []Span{{text, theme.Style{}}},
			Actions: []Action{{Col1: Width(text), Key: KeyVoteSend}}})
	}
	return lines
}

// pollResults : the options of a poll whose results show, or closed: a bar
// of pollBar cells, the text, the count and the share, ✓ on my choices. The
// texts take the width of the widest that fits, the counts and the shares
// line up on the right.
func pollResults(p *model.Poll, width int, th theme.Theme) []Line {
	n := len(p.Options)
	texts, counts, pcts := make([]string, n), make([]string, n), make([]string, n)
	tw, cw, pw, mark := 0, 0, 0, 0
	for i, o := range p.Options {
		texts[i] = CleanLine(o.Text)
		counts[i] = strconv.Itoa(o.Votes)
		pcts[i] = fmt.Sprintf("%d %%", share(o.Votes, p.Total, 100))
		tw, cw, pw = max(tw, Width(texts[i])), max(cw, len(counts[i])), max(pw, len(pcts[i]))
		if o.Mine {
			mark = 2 // " ✓"
		}
	}
	fixed := pollBar + 1 + 2 + cw + 2 + pw + mark // bar, the gaps, count, share and ✓
	tw = min(tw, max(width-fixed, 1))
	lines := make([]Line, 0, n)
	for i, o := range p.Options {
		fill := share(o.Votes, p.Total, pollBar)
		text := truncate(texts[i], tw)
		s := strings.Repeat("▓", fill) + strings.Repeat("░", pollBar-fill) + " " + text +
			strings.Repeat(" ", max(tw-Width(text), 0)+2+cw-len(counts[i])) + counts[i] +
			strings.Repeat(" ", 2+pw-len(pcts[i])) + pcts[i]
		if o.Mine {
			s += " ✓"
		}
		st := theme.Style{}
		switch {
		case p.Quiz && o.Correct:
			st = th.Style(theme.Accent)
		case p.Quiz && o.Mine: // my choice, and not the right one
			st = th.Style(theme.Error)
		}
		lines = append(lines, Line{Spans: []Span{{s, st}}})
	}
	return lines
}

// Votable tells whether the palette x has something to do on the poll p: a
// vote, while it is open and shows me no results, or my vote to take back
// (Retractable).
func Votable(p *model.Poll) bool {
	return p != nil && !p.Closed && (!p.Results || Retractable(p))
}

// Retractable tells whether my vote in the poll p can be taken back: the
// poll open, an option mine, and no quiz — the answer of a quiz is final.
func Retractable(p *model.Poll) bool {
	return p != nil && !p.Closed && !p.Quiz && slices.ContainsFunc(p.Options, func(o model.PollOption) bool { return o.Mine })
}

// share : round(votes*n/total), half up, held within 0..n — the network may
// send a count above its total, or no total at all.
func share(votes, total, n int) int {
	if total <= 0 {
		return 0
	}
	return min(max((2*votes*n+total)/(2*total), 0), n)
}

// msgPoll : the poll of m in its message, with the boxes I checked in it. An
// echo transcript is a local copy: nothing is checked there, nothing votes.
func msgPoll(m *model.Msg, o Opts, bw int) []Line {
	var checked []bool
	if o.Checked != nil && !o.echo {
		checked = o.Checked(m)
	}
	lines := PollLines(m.Poll, bw, o.Theme, checked)
	if o.echo {
		for i := range lines {
			lines[i].Actions = nil
		}
	}
	return lines
}
