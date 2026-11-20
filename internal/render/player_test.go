package render

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/theme"
)

// voice : a voice message of dur seconds from alice, with a file to get.
func voice(dur float64) *model.Msg {
	return &model.Msg{ID: 1, From: "alice", FromID: 9, Media: &model.Media{
		Kind: model.MediaVoice, Label: "[voice]", Duration: dur, Loc: 1}}
}

// playerOpts : 80 columns, no image.
func playerOpts() Opts { return Opts{Width: 80, Theme: theme.Terminal(), Images: "off"} }

// labelOf : the media label of m as drawn, its "<alice> " left out.
func labelOf(m *model.Msg, o Opts) string {
	return strings.TrimPrefix(LineText(Message(m, o)[0]), "<alice> ")
}

// The wave of a sound takes 12 cells up to 2 s, 30 from 60 s on, linear in
// between; 12 when the length is not known.
func TestWaveCells(t *testing.T) {
	for _, c := range []struct {
		dur  float64
		want int
	}{{0, 12}, {2, 12}, {6, 13}, {31, 21}, {60, 30}, {600, 30}} {
		if got := WaveCells(c.dur); got != c.want {
			t.Errorf("WaveCells(%v) = %d, want %d", c.dur, got, c.want)
		}
	}
}

// A time that is no time reads as a bound: 0:00 when it is negative or not a
// number, 99 hours when it is over them or without end.
func TestClockBounds(t *testing.T) {
	for _, c := range []struct {
		s    float64
		want string
	}{{-3, "0:00"}, {math.NaN(), "0:00"}, {math.Inf(-1), "0:00"}, {99 * 3600, "5940:00"}, {99*3600 + 61, "5940:00"},
		{1e19, "5940:00"}, {math.Inf(1), "5940:00"}} {
		if got := Clock(c.s); got != c.want {
			t.Errorf("Clock(%v) = %q, want %q", c.s, got, c.want)
		}
	}
}

// The label of a sound keeps its width at rest, playing, paused and at the
// end: the line never moves. At 9:59 and 10:00 too, where the clock gains a
// digit, and on a body too narrow for the whole wave. The same for an audio
// file whose name is too long (cut from 9:59 on at 80 columns, with the
// whole wave): the cut does not move with the time played, so the name and
// the wave stay as they are.
func TestPlayerSameWidth(t *testing.T) {
	long := "Artiste très long – Titre très long" // 35 cells
	for _, width := range []int{80, 28} {
		o := playerOpts()
		o.Width = width
		for _, c := range []struct {
			name     string // of an audio file; "": a voice
			dur, pos float64
		}{{"", 6, 3}, {"", 599, 5}, {"", 600, 5}, {long, 6, 3}, {long, 599, 5}, {long, 600, 5}} {
			m := voice(c.dur)
			md := m.Media
			if c.name != "" {
				md.Kind, md.Name = model.MediaAudio, c.name
			}
			// drawn : the width of the line, and the line without its time
			// and with the ▶ of the rest: what a play keeps.
			drawn := func() (int, string) {
				text := LineText(Message(m, o)[0])
				return Width(text), strings.Replace(strings.TrimRight(text, "0123456789: ]"), "⏸", "▶", 1)
			}
			rest, kept := drawn()
			for _, s := range []struct {
				name       string
				on, paused bool
				pos        float64
			}{{"playing", true, false, c.pos}, {"paused", true, true, c.pos}, {"end", false, false, c.dur}} {
				md.AudioOn, md.Paused, md.AudioPos = s.on, s.paused, s.pos
				if got, text := drawn(); got != rest || text != kept {
					t.Errorf("%d columns, name %q, %v s, %s: %d cells, %q; want the %d cells and %q of the rest",
						width, c.name, c.dur, s.name, got, text, rest, kept)
				}
			}
		}
	}
}

// What the label of a sound reads: ▶ at rest and ⏸ while it plays, the wave
// drawn from Wave (flat with none, a short Wave stretched over the cells), the
// length at rest and the time played while it plays, -:-- when the length is
// not known. An audio file shows its name, cleaned.
func TestPlayerText(t *testing.T) {
	ramp := make([]byte, 100) // 0 up to 31
	for i := range ramp {
		ramp[i] = byte(i * 31 / 99)
	}
	flat12, flat13 := strings.Repeat("▁", 12), strings.Repeat("▁", 13)
	for _, c := range []struct {
		name string
		md   model.Media
		want string
	}{
		{"at rest", model.Media{Kind: model.MediaVoice, Duration: 6, Wave: ramp}, "[▶ ▁▁▂▃▃▄▄▅▅▆▆▇█ 0:06]"},
		{"no wave", model.Media{Kind: model.MediaVoice, Duration: 6}, "[▶ " + flat13 + " 0:06]"},
		{"5 points on 13 cells", model.Media{Kind: model.MediaVoice, Duration: 6, Wave: []byte{0, 31, 0, 31, 0}},
			"[▶ ▁▁▁███▁▁███▁▁ 0:06]"},
		{"playing", model.Media{Kind: model.MediaVoice, Duration: 6, Wave: ramp, AudioOn: true, AudioPos: 2},
			"[⏸ ▁▁▂▃▃▄▄▅▅▆▆▇█ 0:02]"},
		{"no length", model.Media{Kind: model.MediaVoice}, "[▶ " + flat12 + " -:--]"},
		{"no length, playing", model.Media{Kind: model.MediaVoice, AudioOn: true, AudioPos: 2}, "[⏸ " + flat12 + " -:--]"},
		{"audio", model.Media{Kind: model.MediaAudio, Duration: 6, Name: "A\x1bB – C\nD"}, "[▶ A B – C D " + flat13 + " 0:06]"},
	} {
		m := &model.Msg{ID: 1, From: "alice", FromID: 9, Media: &c.md}
		if got := labelOf(m, playerOpts()); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// While a sound plays, the cells of the wave up to the time played are in the
// accent colour, the others not.
func TestPlayerLit(t *testing.T) {
	m := voice(10)
	m.Media.AudioOn, m.Media.AudioPos = true, 5
	accent := theme.Terminal().Color(theme.Accent)
	lit, dark := 0, 0
	for _, sp := range Message(m, playerOpts())[0].Spans {
		for _, r := range sp.Text {
			switch {
			case !strings.ContainsRune("▁▂▃▄▅▆▇█", r):
			case sp.Style.FG == accent:
				lit++
			default:
				dark++
			}
		}
	}
	if n := WaveCells(10); lit != n/2 || dark != n-n/2 {
		t.Errorf("%d cells lit and %d not, want %d and %d", lit, dark, n/2, n-n/2)
	}
}

// A position out of the sound lights a bound of the wave: no cell before
// its start or when it is not a number, each cell past its end. With no
// length, no cell is lit.
func TestPlayerLitBounds(t *testing.T) {
	accent := theme.Terminal().Color(theme.Accent)
	n := WaveCells(10)
	for _, c := range []struct {
		dur, pos float64
		want     int
	}{{10, -5, 0}, {10, math.Inf(-1), 0}, {10, math.NaN(), 0}, {10, 25, n}, {10, 1e300, n}, {10, math.Inf(1), n}, {0, 2, 0}} {
		m := voice(c.dur)
		m.Media.AudioOn, m.Media.AudioPos = true, c.pos
		lit := 0
		for _, sp := range Message(m, playerOpts())[0].Spans {
			if sp.Style.FG == accent {
				lit += Width(sp.Text)
			}
		}
		if lit != c.want {
			t.Errorf("position %v of %v s: %d cells lit, want %d", c.pos, c.dur, lit, c.want)
		}
	}
}

// The ▶ of a sound plays or pauses it, a cell of its wave seeks there, the
// rest of its label opens the menu of its file: KeyPlay, KeySeek then KeyFile
// (the first zone that holds the click wins), moved with the selection
// marker. A media part has the same zones. None with no file to get, nor on
// an echo transcript (a local copy).
func TestPlayerActions(t *testing.T) {
	m := voice(6)
	o := playerOpts()
	o.Selected = m
	l := Message(m, o)[0]
	text := LineText(l)
	wave := strings.Repeat("▁", 13)
	want := []struct {
		key  rune
		text string
	}{{KeyPlay, "▶"}, {KeySeek, wave}, {KeyFile, "[▶ " + wave + " 0:06]"}}
	if len(l.Actions) != len(want) {
		t.Fatalf("%q: actions %+v, want %d", text, l.Actions, len(want))
	}
	for i, a := range l.Actions {
		if got := colText(text, a.Col0, a.Col1); a.Key != want[i].key || got != want[i].text {
			t.Errorf("action %d: %q on %q, want %q on %q", i, a.Key, got, want[i].key, want[i].text)
		}
	}

	keys := func(l Line) string {
		s := ""
		for _, a := range l.Actions {
			s += string(a.Key)
		}
		return s
	}
	part := playerOpts()
	part.Part = true
	noFile := voice(6)
	noFile.Media.Loc = nil
	for _, c := range []struct {
		name string
		l    Line
		want string
	}{
		{"media part", Message(voice(6), part)[0], string([]rune{KeyPlay, KeySeek, KeyFile})},
		{"no file", Message(noFile, playerOpts())[0], ""},
		{"echo", Echo(voice(6), playerOpts())[0], string(KeyFile)},
	} {
		if got := keys(c.l); got != c.want {
			t.Errorf("%s: keys %q, want %q", c.name, got, c.want)
		}
	}
}

// An audio file too wide for its line gives way in this order: its name is
// cut by "…" down to 6 cells, then its wave shrinks down to 4 cells, then
// goes; past that, the line wraps. The seek zone covers the cells drawn, and
// the ▶ keeps its zone, the label wrapped too.
func TestPlayerAudioNarrow(t *testing.T) {
	name := "Artiste très long – Titre très long" // 35 cells
	in := Width("<alice> ")
	wave := func(n int) string { return strings.Repeat("▁", n) }
	for _, c := range []struct {
		bw    int      // columns of the body
		want  []string // the lines drawn, prefix and indent left out
		cells int      // cells of the wave drawn
	}{
		{75, []string{"[▶ " + name + " " + wave(30) + " 3:20]"}, 30},
		{60, []string{"[▶ Artiste très long –… " + wave(30) + " 3:20]"}, 30},
		{32, []string{"[▶ Artis… " + wave(16) + " 3:20]"}, 16},
		{20, []string{"[▶ Artis… " + wave(4) + " 3:20]"}, 4},
		{19, []string{"[▶ Artis… 3:20]"}, 0},
		{12, []string{"[▶ Artis…", "3:20]"}, 0},
	} {
		m := &model.Msg{ID: 1, From: "alice", FromID: 9, Media: &model.Media{
			Kind: model.MediaAudio, Label: "[audio]", Name: name, Duration: 200, Loc: 1}}
		lines := Message(m, Opts{Width: in + c.bw, Theme: theme.Terminal(), Images: "off"})
		var got []string
		for _, l := range lines {
			got = append(got, LineText(l)[in:])
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%d columns: %q, want %q", c.bw, got, c.want)
			continue
		}
		zone := map[rune]string{}
		for _, a := range lines[0].Actions {
			zone[a.Key] = colText(LineText(lines[0]), a.Col0, a.Col1)
		}
		if zone[KeyPlay] != "▶" || zone[KeySeek] != wave(c.cells) {
			t.Errorf("%d columns: play zone on %q, seek zone on %q; want ▶ and %q", c.bw, zone[KeyPlay], zone[KeySeek], wave(c.cells))
		}
	}
}

// The pointer on the ▶ lights it alone, in the colours of a button under the
// pointer; on the wave, nothing lights. Either way the message gets no hover
// background.
func TestPlayerHover(t *testing.T) {
	th := theme.Terminal()
	for _, c := range []struct {
		name string
		hot  Hot
		lit  int // spans of ▶ in ButtonHover
	}{{"on ▶", Hot{Play: true}, 1}, {"on the wave", Hot{Seek: true}, 0}} {
		m := voice(6)
		o := playerOpts()
		o.Hover, o.HoverBtn = m, c.hot
		lit := 0
		for _, sp := range Message(m, o)[0].Spans {
			switch {
			case sp.Text == "▶" && sp.Style.BG == th.Color(theme.ButtonHover):
				lit++
			case sp.Style.BG.Kind != 0:
				t.Errorf("%s: %q on a background", c.name, sp.Text)
			}
		}
		if lit != c.lit {
			t.Errorf("%s: ▶ lit %d times, want %d", c.name, lit, c.lit)
		}
	}
}

// The label of a video starts with a ▶ (⏸ while it plays inline), the same
// width either way. Once the video is downloaded, the ▶ plays it like "l";
// the rest of the label keeps the menu of its file.
func TestVideoLabelPlay(t *testing.T) {
	md := &model.Media{Kind: model.MediaVideo, Label: "[video 0:12 · 3 Mo]", Loc: 1, Path: "/tmp/v.mp4"}
	m := &model.Msg{ID: 1, From: "alice", FromID: 9, Media: md}
	l := Message(m, playerOpts())[0]
	text := LineText(l)
	if want := "<alice> [▶ video 0:12 · 3 Mo]"; text != want {
		t.Fatalf("label: %q, want %q", text, want)
	}
	want := []struct {
		key  rune
		text string
	}{{KeyPlay, "▶"}, {KeyFile, "[▶ video 0:12 · 3 Mo]"}}
	if len(l.Actions) != len(want) {
		t.Fatalf("actions %+v, want %d", l.Actions, len(want))
	}
	for i, a := range l.Actions {
		if got := colText(text, a.Col0, a.Col1); a.Key != want[i].key || got != want[i].text {
			t.Errorf("action %d: %q on %q, want %q on %q", i, a.Key, got, want[i].key, want[i].text)
		}
	}

	md.Frames = [][]byte{{1}, {2}} // played inline
	if got, want := labelOf(m, playerOpts()), "[⏸ video 0:12 · 3 Mo]"; got != want {
		t.Errorf("playing: %q, want %q", got, want)
	}
	md.Paused = true
	if got, want := labelOf(m, playerOpts()), "[▶ video 0:12 · 3 Mo]"; got != want {
		t.Errorf("paused: %q, want %q", got, want)
	}

	md.Frames, md.Paused, md.Path = nil, false, "" // not downloaded: nothing to play yet
	l = Message(m, playerOpts())[0]
	if got := labelOf(m, playerOpts()); got != "[▶ video 0:12 · 3 Mo]" {
		t.Errorf("not downloaded: %q", got)
	}
	for _, a := range l.Actions {
		if a.Key == KeyPlay {
			t.Errorf("not downloaded: KeyPlay on columns %d-%d", a.Col0, a.Col1)
		}
	}
}

// The palette of a voice: "l play" at rest (a pause left by the cache too),
// "l pause" and "s stop" while it plays, "l resume" and "s stop" while it is
// paused.
func TestPaletteSound(t *testing.T) {
	m := voice(6)
	md := m.Media
	for _, c := range []struct {
		name       string
		on, paused bool
		want       []string
	}{
		{"at rest", false, false, []string{i18n.T("act_play")}},
		{"at rest, paused before", false, true, []string{i18n.T("act_play")}},
		{"playing", true, false, []string{i18n.T("act_pause"), i18n.T("act_stop")}},
		{"paused", true, true, []string{i18n.T("act_resume"), i18n.T("act_stop")}},
	} {
		md.AudioOn, md.Paused = c.on, c.paused
		var got []string
		for _, a := range SelActs(m, false, false, model.AllCaps()) {
			if a.Key == 'l' || a.Key == 's' {
				got = append(got, a.Label)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
