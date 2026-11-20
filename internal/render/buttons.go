package render

import (
	"strings"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/theme"
)

const (
	// MaxButtonRows : rows of bot buttons drawn; one "… N more" line stands
	// for the rest.
	MaxButtonRows = 12
	cellPad       = 2             // blank columns each side of a label
	minCell       = 2*cellPad + 2 // narrowest cell: 2 columns of label
)

// Hot : the mouse on a grid of bot buttons, or on the player of a media
// label — the message under it gets no hover background. Grid: on one of the
// lines of the grid, at any column. Btn, or More for the "… N more" line: the
// cell under it, drawn in ButtonHover; none on a gap, before the grid or past
// it. Play: on the ▶/⏸ of a voice, an audio file or a video, drawn in
// ButtonHover. Seek: on the wave of a voice or an audio file. The zero Hot:
// on none of them.
type Hot struct {
	Grid bool
	Btn  *model.Button
	More bool
	Play bool
	Seek bool
}

// ButtonRows draws rows of bot buttons, each cell its label cleaned and
// centred on the button background, one blank column between two cells. The
// grid is as wide as it needs: each cell holds the widest label of the grid
// and cellPad columns each side, the widest row gives the width, and every
// row shares that width equally — a row of one button spans the grid. A grid
// wider than width takes width: the labels are cut by "…", and a row whose
// cells would be narrower than minCell goes on several lines. A link shows
// ↗, a button ttyloom does not handle has a faint text, a pressed one is in
// inverse video (pressed nil: none), the cell of hot is in ButtonHover. Each
// cell is a KeyButton action on its button, columns from the start of the
// line. Past MaxButtonRows rows, one "… N more" line (KeyMoreButtons), a
// faint cell as wide as the grid, counts the buttons left out.
func ButtonRows(rows [][]model.Button, width int, th theme.Theme, pressed func(*model.Button) bool, hot Hot) []Line {
	shown := min(len(rows), MaxButtonRows)
	hidden := 0
	for _, row := range rows[shown:] {
		hidden += len(row)
	}
	more := ""
	if hidden > 0 {
		more = i18n.T(i18n.Plural(hidden, "buttons_more"), hidden)
	}
	// The width the grid needs: its widest label in each cell, then its
	// widest row, the "… N more" line counting as a row of one.
	cell := 0
	for _, row := range rows[:shown] {
		for k := range row {
			cell = max(cell, Width(CleanLine(row[k].Label))+Width(btnMark(&row[k])))
		}
	}
	cell += 2 * cellPad
	grid := 0
	if more != "" {
		grid = Width(more) + 2*cellPad
	}
	for _, row := range rows[:shown] {
		if n := len(row); n > 0 {
			grid = max(grid, n*cell+n-1)
		}
	}
	fit := 0 // cells a line holds when the grid is cut to width; 0: not cut
	if grid > width {
		grid, fit = width, max((width+1)/(minCell+1), 1)
	}
	var lines []Line
	for _, row := range rows[:shown] {
		if len(row) == 0 {
			continue
		}
		per := len(row)
		if fit > 0 {
			// The lines the row needs, then as many cells on each: 8 buttons
			// where 6 fit go 4 and 4, not 6 and 2.
			n := (len(row) + fit - 1) / fit
			per = (len(row) + n - 1) / n
		}
		for i := 0; i < len(row); i += per {
			lines = append(lines, buttonLine(row[i:min(i+per, len(row))], grid, th, pressed, hot))
		}
	}
	if more != "" {
		text := buttonCell(more, "", grid)
		lines = append(lines, Line{Spans: []Span{{text, btnStyle(th, true, hot.More)}},
			Actions: []Action{{Col0: 0, Col1: Width(text), Key: KeyMoreButtons}}})
	}
	return lines
}

// buttonLine : one line of cells on width columns, one blank column with no
// background between two, the rest shared equally; the first cells take the
// columns left over.
func buttonLine(bs []model.Button, width int, th theme.Theme, pressed func(*model.Button) bool, hot Hot) Line {
	var l Line
	free := width - (len(bs) - 1) // the columns of the cells, the gaps left out
	col := 0
	for k := range bs {
		b := &bs[k]
		if k > 0 {
			l.Spans = append(l.Spans, Span{" ", theme.Style{}})
			col++
		}
		w := free / len(bs)
		if k < free%len(bs) {
			w++
		}
		st := btnStyle(th, b.Kind == model.BtnOff, hot.Btn == b)
		if pressed != nil && pressed(b) {
			st.Reverse = true
		}
		text := buttonCell(CleanLine(b.Label), btnMark(b), w)
		cw := Width(text)
		l.Spans = append(l.Spans, Span{text, st})
		l.Actions = append(l.Actions, Action{Col0: col, Col1: col + cw, Key: KeyButton, Btn: b})
		col += cw
	}
	return l
}

// btnStyle : the colours of a cell — ButtonHover under the mouse (hot), else
// the button background, the text faint for a button ttyloom does not handle
// and for the "… N more" line (off). Not the Dim colour: it is the
// background itself.
func btnStyle(th theme.Theme, off, hot bool) theme.Style {
	if hot {
		return th.Style(theme.ButtonHover)
	}
	st := th.Style(theme.Button)
	st.Dim = off
	return st
}

// btnMark : what follows the label of b in its cell, the ↗ of a link.
func btnMark(b *model.Button) string {
	if b.Kind == model.BtnURL {
		return " ↗"
	}
	return ""
}

// buttonCell : label centred on w columns, cellPad blank columns each side at
// least, cut by "…" (a w too narrow for that gives a wider cell). mark (the
// ↗ of a link) stays after a cut label, unless it leaves "…" alone.
func buttonCell(label, mark string, w int) string {
	in := max(w-2*cellPad, 1) // between the paddings
	if t := Truncate(label, in-Width(mark), "…"); t != "…" {
		label = t + mark
	} else {
		label = Truncate(label, in, "…")
	}
	pad := in - Width(label) + 2*cellPad
	return strings.Repeat(" ", pad/2) + label + strings.Repeat(" ", pad-pad/2)
}
