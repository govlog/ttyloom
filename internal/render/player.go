package render

import (
	"fmt"
	"slices"
	"strings"

	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/theme"
)

// waveLevels : the 8 heights of a cell of the wave, lowest first.
var waveLevels = []rune("▁▂▃▄▅▆▇█")

// Sound tells whether md plays as a sound from its label: a voice or an
// audio file.
func Sound(md *model.Media) bool {
	return md != nil && (md.Kind == model.MediaVoice || md.Kind == model.MediaAudio)
}

// WaveCells gives the cells of the wave of a sound of dur seconds: 12 up to
// 2 s, 30 from 60 s on, linear in between, so a short voice stays short. 12
// when the length is not known (0, or not a number).
func WaveCells(dur float64) int {
	if !(dur > 0) {
		return 12
	}
	return 12 + int(18*(min(max(dur, 2), 60)-2)/58)
}

// Clock gives s seconds as m:ss, rounded to the second, as in the labels of
// the networks. A negative value, or not a number, reads 0:00; 99 hours and
// more, or a value without end, read 5940:00. The bounds come before the
// conversion: an int holds no such value.
func Clock(s float64) string {
	t := 0
	if s > 0 {
		t = int(min(s, 99*3600) + 0.5)
	}
	return fmt.Sprintf("%d:%02d", t/60, t%60)
}

// mediaLabel : the label of md as drawn, with no suffix (download, error),
// and its click zones, columns from its start. A voice or an audio file shows
// its player, a video a ▶ in front of its label (⏸ while it plays inline),
// any other media its label. st is the style of the label; the ▶ under the
// pointer (hot.Play) is in ButtonHover.
func mediaLabel(md *model.Media, th theme.Theme, st theme.Style, bw int, hot Hot) ([]Span, []Action) {
	gs := st
	if hot.Play {
		gs = th.Style(theme.ButtonHover)
	}
	label := Clean(md.Label)
	switch {
	case Sound(md):
		return player(md, th, st, gs, bw)
	case md.Kind == model.MediaVideo && strings.HasPrefix(label, "["):
		glyph := "▶"
		if Playing(md) && !md.Paused {
			glyph = "⏸"
		}
		spans := []Span{{"[", st}, {glyph, gs}, {" " + label[1:], st}}
		return spans, []Action{{Col0: 1, Col1: 2, Key: KeyPlay}}
	}
	return []Span{{label, st}}, nil
}

// player : the label of a voice or an audio file,
// "[" glyph " " [name " "] wave " " time "]", as wide at rest as playing,
// paused or at the end. The glyph is ⏸ while the sound plays, ▶ else (gs:
// its style); the name is the one of an audio file. The wave takes
// WaveCells cells, the ones played in Accent. The time is the length at
// rest; while the sound holds the player (AudioOn), the time played, padded
// to the width of the length; -:-- with no length. Too wide for bw, the name
// is cut by "…" down to 6 cells, then the wave shrinks down to 4 cells, then
// goes; past that, Wrap cuts the line. Zones: KeyPlay on the glyph, KeySeek
// on the wave.
func player(md *model.Media, th theme.Theme, st, gs theme.Style, bw int) ([]Span, []Action) {
	dur := md.Duration
	glyph := "▶"
	if md.AudioOn && !md.Paused {
		glyph = "⏸"
	}
	clock := "-:--"
	if dur > 0 {
		clock = Clock(dur)
		if md.AudioOn {
			clock = fmt.Sprintf("%*s", len(clock), Clock(min(md.AudioPos, dur)))
		}
	}
	name := ""
	if md.Kind == model.MediaAudio {
		name = CleanLine(md.Name)
	}
	n := WaveCells(dur)
	// Widths: "[▶ " and "time]", the name and its space, the wave and its space.
	fixed, nw := 3+len(clock)+1, 0
	if name != "" {
		nw = Width(name) + 1
	}
	if fixed+nw+n+1 > bw && name != "" {
		name = Truncate(name, max(bw-fixed-n-2, 6), "…")
		nw = Width(name) + 1
	}
	if fixed+nw+n+1 > bw {
		if n = bw - fixed - nw - 1; n < 4 {
			n = 0
		}
	}
	spans := []Span{{"[", st}, {glyph, gs}, {" ", st}}
	zones := []Action{{Col0: 1, Col1: 2, Key: KeyPlay}}
	if name != "" {
		spans = append(spans, Span{name + " ", st})
	}
	if n > 0 {
		cells := waveCells(md.Wave, n)
		// The part played, bounded before the conversion to a count of cells:
		// no cell before the start or for a position that is not a number,
		// each cell past the end.
		lit := 0
		if played := md.AudioPos / dur; md.AudioOn && dur > 0 && played > 0 {
			lit = int(min(played, 1) * float64(n))
		}
		if lit > 0 {
			spans = append(spans, Span{string(cells[:lit]), th.Style(theme.Accent)})
		}
		spans = append(spans, Span{string(cells[lit:]) + " ", st})
		zones = append(zones, Action{Col0: 3 + nw, Col1: 3 + nw + n, Key: KeySeek})
	}
	return append(spans, Span{clock + "]", st}), zones
}

// waveCells : n cells of the wave, each the peak of the points of wave that
// fall in it, on 8 heights scaled to the highest point. A wave with fewer
// points than cells stretches over them; no point, or all of them 0, is flat.
func waveCells(wave []byte, n int) []rune {
	top := 0
	if len(wave) > 0 {
		top = int(slices.Max(wave))
	}
	p := len(wave)
	cells := make([]rune, n)
	for i := range cells {
		cells[i] = waveLevels[0]
		if top > 0 {
			a := i * p / n
			peak := slices.Max(wave[a:max((i+1)*p/n, a+1)])
			cells[i] = waveLevels[int(peak)*7/top]
		}
	}
	return cells
}
