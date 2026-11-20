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
	minCell       = 6 // narrowest cell: "[ ", 2 cells of label, " ]"
)

// ButtonRows draws rows of bot buttons on width columns. Each row shares the
// width equally between its cells "[ label ]", the label cleaned, centred
// and cut by "…"; a row whose cells would be narrower than minCell goes on
// several lines. A link shows ↗, a button ttyloom does not handle is dim, a
// pressed one is in inverse video (pressed nil: none). Each cell is a
// KeyButton action on its button, columns from the start of the line. Past
// MaxButtonRows rows, one "… N more" line (KeyMoreButtons) counts the
// buttons left out.
func ButtonRows(rows [][]model.Button, width int, th theme.Theme, pressed func(*model.Button) bool) []Line {
	shown := min(len(rows), MaxButtonRows)
	fit := max(width/minCell, 1) // cells that fit on a line
	var lines []Line
	for _, row := range rows[:shown] {
		if len(row) == 0 {
			continue
		}
		// The lines the row needs, then as many cells on each: 8 buttons
		// where 6 fit go 4 and 4, not 6 and 2.
		n := (len(row) + fit - 1) / fit
		per := (len(row) + n - 1) / n
		for i := 0; i < len(row); i += per {
			lines = append(lines, buttonLine(row[i:min(i+per, len(row))], width, th, pressed))
		}
	}
	hidden := 0
	for _, row := range rows[shown:] {
		hidden += len(row)
	}
	if hidden > 0 {
		text := buttonCell(i18n.T(i18n.Plural(hidden, "buttons_more"), hidden), "", width)
		lines = append(lines, Line{Spans: []Span{{text, th.Style(theme.Dim)}},
			Actions: []Action{{Col0: 0, Col1: Width(text), Key: KeyMoreButtons}}})
	}
	return lines
}

// buttonLine : one line of cells, the width shared equally; the first cells
// take the columns left over.
func buttonLine(bs []model.Button, width int, th theme.Theme, pressed func(*model.Button) bool) Line {
	var l Line
	col := 0
	for k := range bs {
		b := &bs[k]
		w := width / len(bs)
		if k < width%len(bs) {
			w++
		}
		st, mark := theme.Style{}, ""
		switch b.Kind {
		case model.BtnOff:
			st = th.Style(theme.Dim)
		case model.BtnURL:
			mark = " ↗"
		}
		if pressed != nil && pressed(b) {
			st.Reverse = true
		}
		text := buttonCell(CleanLine(b.Label), mark, w)
		cw := Width(text)
		l.Spans = append(l.Spans, Span{text, st})
		l.Actions = append(l.Actions, Action{Col0: col, Col1: col + cw, Key: KeyButton, Btn: b})
		col += cw
	}
	return l
}

// buttonCell : "[ label ]" on w columns, label centred and cut by "…". mark
// (the ↗ of a link) stays after a cut label, unless it leaves "…" alone.
func buttonCell(label, mark string, w int) string {
	in := max(w-4, 1) // between "[ " and " ]"
	if t := Truncate(label, in-Width(mark), "…"); t != "…" {
		label = t + mark
	} else {
		label = Truncate(label, in, "…")
	}
	pad := in - Width(label)
	return "[ " + strings.Repeat(" ", pad/2) + label + strings.Repeat(" ", pad-pad/2) + " ]"
}
