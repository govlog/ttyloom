// Package render turns Telegram messages into lines of styled spans.
package render

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/clipperhouse/uax29/v2/graphemes"
	"golang.org/x/text/unicode/norm"

	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/theme"
)

type Span struct {
	Text  string
	Style theme.Style
}

type Line struct {
	Spans []Span
	Img   *Img // kitty image block; Row = rank of the line in the block
	// Hover : media of the message in images_hover mode — no line is kept free,
	// Col holds the end of the label and Cols/Rows the size the image would have
	// had inline. draw() uses it to paint on top on hover.
	Hover *Img
	// Actions : clickable areas of the line (palette of the selected message,
	// reactions). Columns relative to the start of the line.
	Actions []Action
	// Avatar : peer whose avatar goes on 2 cells at AvatarCol (gutter kept free
	// by Message or by the sidebar). 0 = none.
	Avatar    int64
	AvatarCol int
	// Text : the line holds text a mouse drag selects, TextW cells from column
	// TextCol on (after the prefix or the indent of a message). Join : what the
	// copy puts between the line before and this one — "\n" at a break, " "
	// where Wrap cut at a space, "" inside a word cut in two.
	Text           bool
	TextCol, TextW int
	Join           string
}

// Cut splits the spans of l at the columns c0 and c1: what is drawn before
// c0, in [c0, c1) and after c1. A wide cluster across a bound goes with the
// middle.
// ponytail: one string concatenation per cluster; a line is at most as wide
// as the terminal, and only the lines of a mouse selection go through it.
func Cut(l Line, c0, c1 int) (before, mid, after []Span) {
	add := func(out *[]Span, s string, st theme.Style) {
		if n := len(*out); n > 0 && (*out)[n-1].Style == st {
			(*out)[n-1].Text += s
		} else {
			*out = append(*out, Span{s, st})
		}
	}
	col := 0
	for _, sp := range l.Spans {
		g := graphemes.FromString(sp.Text)
		for g.Next() {
			w := clusterWidth(g.Value())
			switch {
			case col < c0 && col+w <= c0:
				add(&before, g.Value(), sp.Style)
			case col >= c1:
				add(&after, g.Value(), sp.Style)
			default:
				add(&mid, g.Value(), sp.Style)
			}
			col += w
		}
	}
	return before, mid, after
}

// Action : clickable area [Col0, Col1). Key is the matching key of the
// palette; KeyReact also carries the emoji of the reaction clicked, KeyJump
// the id of the message aimed at, KeyButton the button clicked, KeyVote the
// option clicked.
type Action struct {
	Col0, Col1 int
	Key        rune
	Emoji      string
	ID         int
	Btn        *model.Button // KeyButton: the button itself, in the rows drawn
	Opt        int           // KeyVote: rank of the option in Poll.Options
}

const (
	KeyReact       = 'R' // click on a reaction: toggles Emoji
	KeyJump        = 'g' // quote of a reply, "g" of the palette: jump to message ID
	KeyTicks       = 'T' // hover zone of the ✓/✓✓ tick of my messages: never a click
	KeyView        = 'V' // click on the label of a map: the preview
	KeyFile        = 'F' // click on the label of a media with a file: the menu of the file
	KeyButton      = 'B' // click on a bot button: Btn
	KeyMoreButtons = 'b' // "… N more" line of the buttons: same as the palette key b
	KeyVote        = 'P' // click on a poll option: Action.Opt
	KeyVoteSend    = 'W' // "[ Vote ]" line of a multiple-choice poll
	KeyPlay        = '>' // click on ▶/⏸ of a voice, an audio file or a video: play or pause
	KeySeek        = '~' // click on the waveform: seek to (column-Col0)/(Col1-Col0) of the length
)

type Img struct {
	Media           *model.Media
	Col, Cols, Rows int
	Row             int // 0 = first line of the block, the only one that carries the placement
}

// CleanLine : Clean on a single line — the breaks become spaces. For
// everything that does not wrap (the status bar).
func CleanLine(s string) string { return strings.ReplaceAll(Clean(s), "\n", " ") }

// Clean neutralises the control characters (terminal sequence injection, OSC
// 8 included): every rune < 0x20 but '\n', 0x7f and U+0080–U+009F becomes a
// space, and so do the bidi overrides and isolates (U+202A–U+202E,
// U+2066–U+2069), which make "gpj.exe" read "exe.jpg". Rune for rune, so the
// span offsets stay valid.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && unsafeRune(r) {
			return ' '
		}
		return r
	}, s)
}

// unsafeRune : what Clean blanks and what SafeURL refuses.
func unsafeRune(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

// Fold gives lower case without diacritics, so an accented word and its plain
// form compare equal.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// maxURL : above that, the URL is no longer a URL — it goes neither into OSC
// 8 nor under xdg-open.
const maxURL = 2048

// SafeURL tells whether a URL can be trusted by the terminal (OSC 8 link) and
// by the desktop (xdg-open). It comes from the network: no control character
// (it would go out as it is in the sequence), valid UTF-8 only (a range over
// the string sees a raw byte as U+FFFD, and a raw 0x9b or 0x9c is a C1
// control for the terminal), and only http, https and mailto — never file:,
// javascript: nor an exotic handler. url.Parse puts the scheme in lower case.
// A mailto: carries an address only: its header fields (?attach=/home/…) made
// mail clients attach a local file.
func SafeURL(s string) bool {
	if s == "" || len(s) > maxURL || !utf8.ValidString(s) || hasControl(s) {
		return false
	}
	v, err := url.Parse(s)
	if err != nil {
		return false
	}
	switch v.Scheme {
	case "http", "https":
		return true
	case "mailto":
		return !strings.ContainsAny(s, "?#")
	}
	return false
}

// linkKey : the text of a link shows its target when both give the same key:
// the scheme and a last "/" aside ("example.com" is https://example.com/),
// case ignored.
func linkKey(s string) string {
	s = strings.TrimSuffix(strings.ToLower(s), "/")
	for _, p := range []string{"https://", "http://", "mailto:"} {
		if t, ok := strings.CutPrefix(s, p); ok {
			return t
		}
	}
	return s
}

func hasControl(s string) bool {
	for _, r := range s {
		if unsafeRune(r) {
			return true
		}
	}
	return false
}

// Runs applies the style spans (offsets in runes) to the text. Clean keeps
// the rune count, so the offsets stay valid.
func Runs(text string, ents []model.Span, base theme.Style, th theme.Theme) []Span {
	text = Clean(text)
	runes := []rune(text)
	styles := make([]theme.Style, len(runes))
	for i := range styles {
		styles[i] = base
	}
	quote := map[int]bool{}   // rank of the first rune of each line of a quote: "│ " to put in front
	preLead := map[int]bool{} // rank of the first rune of each line of a Pre block: "┃ " to put in front
	// link : rune drawn in the link style, clickable or not.
	link := make([]bool, len(runes))
	for _, e := range ents {
		ri, rj := max(0, e.Start), min(len(runes), e.End)
		if ri >= rj {
			continue
		}
		var url string
		switch e.Kind {
		case model.SpanURL:
			if SafeURL(e.URL) { // scheme and control characters: what goes out in OSC 8 and under xdg-open
				url = e.URL
			}
		case model.SpanQuote, model.SpanPre:
			marks := quote
			if e.Kind == model.SpanPre {
				marks = preLead
			}
			marks[ri] = true
			for i := ri; i < rj; i++ {
				if runes[i] == '\n' && i+1 < rj {
					marks[i+1] = true
				}
			}
		}
		for i := ri; i < rj; i++ {
			s := &styles[i]
			switch e.Kind {
			case model.SpanBold:
				s.Bold = true
			case model.SpanItalic:
				s.Italic = true
			case model.SpanUnderline:
				s.Underline = true
			case model.SpanStrike:
				s.Strike = true
			case model.SpanCode, model.SpanPre:
				s.FG, s.BG = th.Color(theme.Code), th.Color(theme.CodeBG)
			case model.SpanSpoiler:
				s.Dim, s.Reverse = true, true
			case model.SpanQuote:
				s.Dim, s.Italic = true, true
			case model.SpanURL:
				s.FG, s.Underline, s.Curly = th.Color(theme.Link), true, theme.Curly
				link[i] = true
				if url != "" {
					s.URL = url
				}
			case model.SpanMention:
				s.FG = th.Color(theme.Mention)
			}
		}
	}
	// The reader takes a run of adjacent link runes for one link, whatever
	// entities it comes from: each part whose target is not that whole text
	// is masked. Each run is read once, each target compared once per part.
	for i := range runes {
		if !link[i] || (i > 0 && link[i-1]) {
			continue // not the first rune of a run
		}
		j := i
		for j < len(runes) && link[j] {
			j++
		}
		shown, last, masked := linkKey(string(runes[i:j])), "", false
		for k := i; k < j; k++ {
			if u := styles[k].URL; u != "" {
				if u != last {
					masked = linkKey(u) != shown
				}
				last, styles[k].Masked = u, masked
			}
		}
	}
	// One span per run of equal style, its "│ " / "┃ " lead in front; the
	// text of a run is built once, not grown rune by rune (quadratic on a long
	// message with no entity).
	var spans []Span
	lead := "" // marks of the line the run starts
	start := 0 // first rune of the run being built
	flush := func(end int) {
		if end > start {
			spans = append(spans, Span{lead + string(runes[start:end]), styles[start]})
		}
		lead, start = "", end
	}
	for i := range runes {
		if quote[i] || preLead[i] {
			flush(i)
			if quote[i] {
				lead += "│ "
			}
			if preLead[i] {
				lead += "┃ "
			}
		} else if styles[i] != styles[start] {
			flush(i)
		}
	}
	flush(len(runes))
	return spans
}
