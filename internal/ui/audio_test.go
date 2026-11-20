package ui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/govlog/ttyloom/internal/cache"
	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/media"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
	"github.com/govlog/ttyloom/internal/term"
	"github.com/govlog/ttyloom/internal/theme"
)

// fakeSound : a sound of fakePlayer. It notes what the UI asks of it. Like a
// real one it ends once: its done report comes from another goroutine after
// a Stop or the end of the context, or from end when the test ends it first.
// One that hangs ends by the test alone.
type fakeSound struct {
	path      string
	from, dur float64
	report    media.Report
	pauses    []bool
	seeks     []float64
	stops     int
	hangs     bool
	once      sync.Once
	gone      atomic.Bool // set before its done report goes
}

func (s *fakeSound) Pause(on bool)     { s.pauses = append(s.pauses, on) }
func (s *fakeSound) Seek(frac float64) { s.seeks = append(s.seeks, frac) }

func (s *fakeSound) Stop() {
	if s.stops++; !s.hangs {
		go s.end(0, nil)
	}
}

// end : the player is gone. Its one done report is made when end returns,
// whoever asked for it first.
func (s *fakeSound) end(pos float64, err error) {
	s.once.Do(func() {
		s.gone.Store(true)
		s.report(pos, true, err)
	})
}

// fakePlayer stands for mpv and ffplay behind startAudio: no program runs
// and nothing sounds.
type fakePlayer struct {
	mu     sync.Mutex
	sounds []*fakeSound             // one per start that gave a player, as they came
	err    error                    // the starts fail with it
	fell   error                    // the starts play, and say mpv failed with it
	early  bool                     // a sound ends before its start returns
	hangs  bool                     // a sound never reports its end by itself
	gate   map[string]chan struct{} // by file: its start waits until the channel is closed
}

func (p *fakePlayer) start(ctx context.Context, path string, from, dur float64, report media.Report) (media.Audio, error, error) {
	if g := p.gate[path]; g != nil {
		<-g
	}
	if p.err != nil {
		return nil, nil, p.err
	}
	s := &fakeSound{path: path, from: from, dur: dur, report: report, hangs: p.hangs}
	p.mu.Lock()
	p.sounds = append(p.sounds, s)
	p.mu.Unlock()
	if !s.hangs {
		context.AfterFunc(ctx, func() { s.end(0, nil) })
	}
	if p.early {
		s.end(0, nil)
	}
	return s, p.fell, nil
}

// sound gives the sound of start i, and fails the test when no such start
// gave a player.
func (p *fakePlayer) sound(t *testing.T, i int) *fakeSound {
	t.Helper()
	if i >= len(p.sounds) {
		t.Fatalf("%d sounds started, want %d", len(p.sounds), i+1)
	}
	return p.sounds[i]
}

// audioUI : gifUI on a terminal of 100×30 with window 1 shown, where pl
// stands for mpv and ffplay and no ffmpeg decodes a wave. out holds what the
// terminal got.
func audioUI(t *testing.T) (*UI, *fakeBackend, *fakePlayer, *bytes.Buffer) {
	t.Helper()
	u, b := gifUI()
	out := &bytes.Buffer{}
	u.t = term.NewOffscreen(out, 100, 30)
	u.events = make(chan model.Event, 64)
	u.fileNext, u.fulls = map[*model.Media]func(*model.Media){}, map[*model.Media]bool{}
	u.cfg.DownloadDir = t.TempDir()
	pl := &fakePlayer{}
	oldStart, oldWave := startAudio, waveform
	startAudio = pl.start
	waveform = func(context.Context, string) ([]byte, float64, error) { return nil, 0, errors.New("no decode here") }
	t.Cleanup(func() { startAudio, waveform = oldStart, oldWave })
	u.goTo(1)
	return u, b, pl, out
}

// soundFile : a file that stands for a downloaded sound. Nothing reads it.
func soundFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "voice.ogg")
	if err := os.WriteFile(p, []byte("OggS"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// voice puts message id of chat 1, from Alice, in the window shown: a voice
// of 6 s (13 cells of wave) with its wave, its file at path ("": not
// downloaded yet).
func voice(u *UI, id int, path string) *model.Media {
	md := &model.Media{Kind: model.MediaVoice, Label: "[voice 0:06]", Duration: 6, Loc: id, Ext: ".ogg", Mime: "audio/ogg",
		Wave: []byte{2, 9, 20, 31, 24, 12, 5, 9, 17, 28, 22, 10, 3}, Path: path}
	u.view().Upsert(&model.Msg{Net: netTelegram, ChatID: 1, ID: id, From: "Alice", FromID: 1, Date: botAt, Media: md})
	return md
}

// lengthless puts message id of chat 1, from Alice, in the window shown: a
// voice with its file, whose wave and length nobody gave (12 flat cells and
// -:--).
func lengthless(t *testing.T, u *UI, id int) *model.Media {
	t.Helper()
	md := &model.Media{Kind: model.MediaVoice, Label: "[voice]", Loc: id, Ext: ".ogg", Mime: "audio/ogg", Path: soundFile(t)}
	u.view().Upsert(&model.Msg{Net: netTelegram, ChatID: 1, ID: id, From: "Alice", FromID: 1, Date: botAt, Media: md})
	return md
}

// settleAudio waits for the starts of a player and the decodes of a wave in
// flight, hands their ends and the reports posted to the UI, then draws a
// frame, as the loop does after its events.
func settleAudio(u *UI) {
	u.audioRuns.Wait()
	u.drain()
	u.draw()
}

// Cells of the label of a voice, counted from its "[": the ▶ (or ⏸), and
// cell i of its wave.
const playCell = 1

func waveCell(i int) int { return 3 + i }

// playerRow draws a frame and gives the row of the label of md as the
// terminal shows it, trailing blanks cut, with the cell of its "[".
func playerRow(t *testing.T, u *UI, out *bytes.Buffer, md *model.Media) (row string, x, y int) {
	t.Helper()
	s := screen(u, out)
	for y, r := range u.hits {
		if r.item == nil || r.item.Msg == nil || r.item.Msg.Media != md {
			continue
		}
		var b strings.Builder
		for _, c := range s.Cells[y*s.Cols : (y+1)*s.Cols] {
			b.WriteString(c.Text)
		}
		row = strings.TrimRight(b.String(), " ")
		if i := strings.Index(row, "["); i >= 0 {
			return row, render.Width(row[:i]), y
		}
	}
	t.Fatalf("the label of the media is not on the screen")
	return "", 0, 0
}

// clickAt clicks the cell dx of the label of md (playCell, waveCell), where
// a frame shows it, then draws a frame, as the loop does after each event.
func clickAt(t *testing.T, u *UI, out *bytes.Buffer, md *model.Media, dx int) {
	t.Helper()
	_, x, y := playerRow(t, u, out, md)
	click(u, x+dx, y)
	u.draw()
}

// mustReturn runs f, a step of the loop of the UI, on its own goroutine and
// fails the test with why when f still runs after 5 s: a wait that would
// hold the loop, or the end of Run.
func mustReturn(t *testing.T, why string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		f()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal(why)
	}
}

// litCells : the cells of the wave of a voice of 6 s (13 cells) drawn in the
// accent colour, the part already played.
func litCells(t *testing.T, u *UI, out *bytes.Buffer, md *model.Media) int {
	t.Helper()
	_, x, y := playerRow(t, u, out, md)
	s, lit := screen(u, out), 0
	for i := range 13 {
		if s.At(x+waveCell(i), y).Style == u.th.Style(theme.Accent) {
			lit++
		}
	}
	return lit
}

// A click on ▶ starts the player on the file, from its start, and the label
// shows ⏸ at once. A second click pauses, a third one plays again. The click
// selects nothing: the line does not move.
func TestPlayClickStarts(t *testing.T) {
	u, _, pl, out := audioUI(t)
	path := soundFile(t)
	md := voice(u, 5, path)
	md.Paused = true // a pause the cache brought back: it does not count
	rest, x, y := playerRow(t, u, out, md)
	click(u, x+playCell, y)
	playing, x2, _ := playerRow(t, u, out, md) // before the player has started
	if !strings.Contains(playing, "[⏸ ") {
		t.Fatalf("after the click: %q, want ⏸ at once", playing)
	}
	if u.view().Sel != nil || x2 != x || render.Width(playing) != render.Width(rest) {
		t.Errorf("the click moved the line: selection %v, label at column %d then %d, row %q then %q",
			u.view().Sel != nil, x, x2, rest, playing)
	}
	settleAudio(u)
	if len(pl.sounds) != 1 || pl.sounds[0].path != path || pl.sounds[0].from != 0 || pl.sounds[0].dur != 6 {
		t.Fatalf("click on ▶: started %+v, want one sound, the file %s from 0, 6 s", pl.sounds, path)
	}
	snd := pl.sounds[0]
	clickAt(t, u, out, md, playCell)
	if row, _, _ := playerRow(t, u, out, md); !slices.Equal(snd.pauses, []bool{true}) || !strings.Contains(row, "[▶ ") {
		t.Fatalf("second click: pauses %v, row %q; want a pause and ▶", snd.pauses, row)
	}
	clickAt(t, u, out, md, playCell)
	if row, _, _ := playerRow(t, u, out, md); !slices.Equal(snd.pauses, []bool{true, false}) || !strings.Contains(row, "[⏸ ") {
		t.Fatalf("third click: pauses %v, row %q; want the play again and ⏸", snd.pauses, row)
	}
	if len(pl.sounds) != 1 {
		t.Fatalf("%d sounds started, want the same one all along", len(pl.sounds))
	}
}

// A click on a cell of the wave starts the sound from there: cell 3 of 13
// is 3/13 of its length. On the sound that plays, the player seeks. Neither
// click selects the message.
func TestSeekClick(t *testing.T) {
	u, _, pl, out := audioUI(t)
	md := voice(u, 5, soundFile(t))
	clickAt(t, u, out, md, waveCell(3))
	settleAudio(u)
	if len(pl.sounds) != 1 || pl.sounds[0].from != float64(3)/13 {
		t.Fatalf("click on cell 3 of 13: started %+v, want one sound from 3/13", pl.sounds)
	}
	if row, _, _ := playerRow(t, u, out, md); !strings.Contains(row, "[⏸ ") || !strings.Contains(row, " 0:01]") {
		t.Fatalf("started at 3/13 of 6 s: row %q, want ⏸ and 0:01", row)
	}
	clickAt(t, u, out, md, waveCell(9))
	if got := pl.sounds[0].seeks; len(pl.sounds) != 1 || !slices.Equal(got, []float64{float64(9) / 13}) {
		t.Fatalf("click on cell 9 while it plays: seeks %v on %d sounds, want 9/13 on the same one", got, len(pl.sounds))
	}
	if row, _, _ := playerRow(t, u, out, md); !strings.Contains(row, " 0:04]") {
		t.Fatalf("after the seek to 9/13 of 6 s: row %q, want 0:04", row)
	}
	if u.view().Sel != nil {
		t.Error("a click on the wave selected the message")
	}
}

// A click on the wave of a sound with no length that plays: the seek goes to
// the player, and the time of the status line stays where the last report
// put it. No length says where the click is, and ffplay cannot seek there:
// the next report gives the place.
func TestSeekUnknownLengthWaitsReport(t *testing.T) {
	u, _, pl, out := audioUI(t)
	md := lengthless(t, u, 5)
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	snd := pl.sound(t, 0)
	snd.report(7, false, nil)
	settleAudio(u)
	clickAt(t, u, out, md, waveCell(6))
	row, _, _ := playerRow(t, u, out, md)
	if status := statusRow(u, out); !slices.Equal(snd.seeks, []float64{0.5}) || !strings.Contains(status, " 0:07/-:--]") ||
		!strings.Contains(row, "[⏸ ▁▁▁▁▁▁▁▁▁▁▁▁ -:--]") {
		t.Fatalf("click on cell 6 of 12, no length: seeks %v, status line %q, row %q; want the seek to 1/2, the time left at 0:07", snd.seeks, status, row)
	}
}

// The reports of the player move the label: at 3 s of 6 the first half of
// the wave is lit and the time reads 0:03. At the end the label is at rest:
// ▶, the length, nothing lit.
func TestAudioReports(t *testing.T) {
	u, _, pl, out := audioUI(t)
	md := voice(u, 5, soundFile(t))
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	snd := pl.sound(t, 0)
	snd.report(3, false, nil)
	settleAudio(u)
	if row, _, _ := playerRow(t, u, out, md); litCells(t, u, out, md) != 6 || !strings.Contains(row, " 0:03]") {
		t.Fatalf("at 3 s of 6: %d cells lit of 13, row %q; want 6 and 0:03", litCells(t, u, out, md), row)
	}
	snd.end(6, nil)
	settleAudio(u)
	if row, _, _ := playerRow(t, u, out, md); litCells(t, u, out, md) != 0 || !strings.Contains(row, "[▶ ") || !strings.Contains(row, " 0:06]") || md.AudioOn {
		t.Fatalf("at the end: %d cells lit, row %q, AudioOn %v; want the label at rest", litCells(t, u, out, md), row, md.AudioOn)
	}
}

// Review Focus 3: the player dies while it plays (its file was removed).
// The label goes back to rest and a system line says why.
func TestAudioDiesShowsError(t *testing.T) {
	u, _, pl, out := audioUI(t)
	md := voice(u, 5, soundFile(t))
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	died := errors.New("mpv: exit status 2")
	pl.sound(t, 0).end(2, died)
	settleAudio(u)
	if row, _, _ := playerRow(t, u, out, md); !strings.Contains(row, "[▶ ") || !strings.Contains(row, " 0:06]") || md.AudioOn {
		t.Fatalf("player dead: row %q, AudioOn %v; want the label at rest", row, md.AudioOn)
	}
	if n := sysLines(u.view(), i18n.T("audio_failed", died)); n != 1 {
		t.Fatalf("player dead: %d lines %q, want 1", n, i18n.T("audio_failed", died))
	}
}

// One sound at a time: ▶ on a second voice stops the first, whose label
// goes back to rest. The late reports of the first one do not touch the
// second.
func TestSecondSoundStopsFirst(t *testing.T) {
	u, _, pl, out := audioUI(t)
	one, two := voice(u, 5, soundFile(t)), voice(u, 6, soundFile(t))
	clickAt(t, u, out, one, playCell)
	settleAudio(u)
	clickAt(t, u, out, two, playCell)
	settleAudio(u)
	a, b := pl.sound(t, 0), pl.sound(t, 1)
	if len(pl.sounds) != 2 || a.stops != 1 || b.stops != 0 || b.path != two.Path {
		t.Fatalf("▶ on a second voice: %d sounds, stops %d and %d; want the first stopped, the second playing on %s",
			len(pl.sounds), a.stops, b.stops, two.Path)
	}
	a.report(5, false, nil) // a last position, then its done report: the one of its Stop
	a.end(5, nil)
	settleAudio(u)
	first, _, _ := playerRow(t, u, out, one)
	second, _, _ := playerRow(t, u, out, two)
	if !strings.Contains(first, "[▶ ") || !strings.Contains(second, "[⏸ ") || !strings.Contains(second, " 0:00]") {
		t.Fatalf("after the last reports of the first: rows %q and %q; want the first at rest, the second playing at 0:00", first, second)
	}
}

// ▶ on a second voice while the player of the first still starts: the first
// player is stopped when it comes, and the second voice holds its own — the
// pause goes to it.
func TestSecondSoundWhileFirstStarts(t *testing.T) {
	u, _, pl, out := audioUI(t)
	one, two := voice(u, 5, soundFile(t)), voice(u, 6, soundFile(t))
	slow := make(chan struct{})
	pl.gate = map[string]chan struct{}{one.Path: slow}
	_, x, y := playerRow(t, u, out, one)
	mustReturn(t, "the click waits for the player that starts", func() { click(u, x+playCell, y) })
	clickAt(t, u, out, two, playCell)
	close(slow)
	settleAudio(u)
	clickAt(t, u, out, two, playCell) // a pause
	if len(pl.sounds) != 2 {
		t.Fatalf("%d players started, want 2", len(pl.sounds))
	}
	a, b := pl.sounds[0], pl.sounds[1]
	if a.path != one.Path {
		a, b = b, a
	}
	first, _, _ := playerRow(t, u, out, one)
	if a.stops != 1 || len(a.pauses) != 0 || b.stops != 0 || !slices.Equal(b.pauses, []bool{true}) || !strings.Contains(first, "[▶ ") {
		t.Fatalf("first player: stops %d, pauses %v; second: stops %d, pauses %v; row of the first %q; want the first stopped at rest, the second paused",
			a.stops, a.pauses, b.stops, b.pauses, first)
	}
}

// A message can carry several sounds (attachments), each on a line of its
// own: the ▶ of the second one plays the file of the second, and the first
// stays at rest.
func TestSoundOfSecondAttachment(t *testing.T) {
	u, _, pl, out := audioUI(t)
	sound := func(name string) *model.Media {
		return &model.Media{Kind: model.MediaAudio, Label: "[audio " + name + "]", Name: name, Duration: 6, Loc: name,
			Ext: ".ogg", Mime: "audio/ogg", Wave: []byte{1, 31}, Path: soundFile(t)}
	}
	one, two := sound("a.ogg"), sound("b.ogg")
	u.view().Upsert(&model.Msg{Net: netTelegram, ChatID: 1, ID: 5, From: "Alice", FromID: 1, Date: botAt,
		Media: one, More: []*model.Media{two}})
	clickAt(t, u, out, two, playCell)
	settleAudio(u)
	first, _, _ := playerRow(t, u, out, one)
	second, _, _ := playerRow(t, u, out, two)
	if len(pl.sounds) != 1 || pl.sounds[0].path != two.Path || !strings.Contains(first, "[▶ a.ogg ") || !strings.Contains(second, "[⏸ b.ogg ") {
		t.Fatalf("▶ of the second sound: started %+v, rows %q and %q; want the file %s, the first at rest", pl.sounds, first, second, two.Path)
	}
}

// With neither mpv nor ffplay, ▶ hands the file to the desktop, as the key o
// does, and the label stays at rest.
func TestNoPlayerOpens(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "opened")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nprintf '%s' \"$1\" > \"$TTYLOOM_AUDIO_OPENED\"\n"
	if err := os.WriteFile(filepath.Join(dir, "xdg-open"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("TTYLOOM_AUDIO_OPENED", fifo)
	opened, err := os.OpenFile(fifo, os.O_RDWR, 0) // both ends: neither the script nor the test waits on the open
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	u, _, pl, out := audioUI(t)
	pl.err = media.ErrNoPlayer
	path := soundFile(t)
	md := voice(u, 5, path)
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	opened.SetReadDeadline(time.Now().Add(5 * time.Second))
	got := make([]byte, len(path)+1)
	n, err := opened.Read(got)
	if err != nil || string(got[:n]) != path {
		t.Fatalf("no player: the desktop got %q (%v), want the file %s", got[:n], err, path)
	}
	if row, _, _ := playerRow(t, u, out, md); !strings.Contains(row, "[▶ ") || md.AudioOn {
		t.Fatalf("no player: row %q, AudioOn %v; want the label at rest", row, md.AudioOn)
	}
}

// mpv did not start and ffplay plays: a system line says why, and the sound
// plays on.
func TestMPVFailNotice(t *testing.T) {
	u, _, pl, out := audioUI(t)
	pl.fell = errors.New("no socket after 3s")
	md := voice(u, 5, soundFile(t))
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	if n := sysLines(u.view(), i18n.T("audio_mpv_failed", pl.fell)); n != 1 {
		t.Fatalf("mpv failed: %d lines %q, want 1", n, i18n.T("audio_mpv_failed", pl.fell))
	}
	clickAt(t, u, out, md, playCell) // the player is held: the pause reaches it
	if row, _, _ := playerRow(t, u, out, md); len(pl.sounds) != 1 || !slices.Equal(pl.sounds[0].pauses, []bool{true}) || !strings.Contains(row, "[▶ ") {
		t.Fatalf("mpv failed: %d sounds, row %q; want the sound of ffplay held, paused by the click", len(pl.sounds), row)
	}
}

// The player does not start (mpv and ffplay both fail): the label goes back
// to rest and a system line says why.
func TestAudioStartFails(t *testing.T) {
	u, _, pl, out := audioUI(t)
	pl.err = errors.New("ffplay: exec format error")
	md := voice(u, 5, soundFile(t))
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	if row, _, _ := playerRow(t, u, out, md); !strings.Contains(row, "[▶ ") || md.AudioOn {
		t.Fatalf("start failed: row %q, AudioOn %v; want the label at rest", row, md.AudioOn)
	}
	if n := sysLines(u.view(), i18n.T("audio_failed", pl.err)); n != 1 {
		t.Fatalf("start failed: %d lines %q, want 1", n, i18n.T("audio_failed", pl.err))
	}
}

// Review Focus 4: ▶ on a voice not downloaded yet asks for its file and
// starts nothing: no ⏸. When that download fails, nothing plays and the
// label still shows ▶. Another ▶ whose download lands plays at the arrival.
func TestPlayWaitsDownload(t *testing.T) {
	u, b, pl, out := audioUI(t)
	md := voice(u, 5, "")
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	if row, _, _ := playerRow(t, u, out, md); len(b.downloads) != 1 || len(pl.sounds) != 0 || !strings.Contains(row, "[▶ ") {
		t.Fatalf("▶ with no file: %d downloads, %d sounds, row %q; want the download asked, no sound, ▶", len(b.downloads), len(pl.sounds), row)
	}
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvDownloaded{Media: md, Err: "timeout"}})
	settleAudio(u)
	if row, _, _ := playerRow(t, u, out, md); len(pl.sounds) != 0 || !strings.Contains(row, "[▶ ") {
		t.Fatalf("download failed: %d sounds, row %q; want no sound and ▶", len(pl.sounds), row)
	}
	clickAt(t, u, out, md, playCell)
	path := soundFile(t)
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvDownloaded{Media: md, Path: path}})
	settleAudio(u)
	if row, _, _ := playerRow(t, u, out, md); len(b.downloads) != 2 || len(pl.sounds) != 1 || pl.sounds[0].path != path ||
		pl.sounds[0].from != 0 || !strings.Contains(row, "[⏸ ") {
		t.Fatalf("second try, file landed: %d downloads, sounds %+v, row %q; want the sound started on %s, ⏸", len(b.downloads), pl.sounds, row, path)
	}
}

// The sound stops when its message is deleted, and only then: not for the
// same id on another network or in another chat, nor for a delete that
// names no chat while its chat is a channel (such a delete never holds the
// ids of a channel).
func TestDeleteStopsSound(t *testing.T) {
	u, _, pl, out := audioUI(t)
	one, two := voice(u, 5, soundFile(t)), voice(u, 6, soundFile(t))
	chat := u.chats[model.ChatKey{Net: netTelegram, ID: 1}]
	del := func(net string, chatID int64, id int) {
		u.dispatch(model.Envelope{Net: net, Ev: model.EvDeleted{ChatID: chatID, IDs: []int{id}}})
	}
	clickAt(t, u, out, one, playCell)
	settleAudio(u)
	snd := pl.sound(t, 0)
	del(netDiscord, 1, 5)
	del(netTelegram, 2, 5)
	chat.Channel = true
	del(netTelegram, 0, 5)
	chat.Channel = false
	if snd.stops != 0 || !one.AudioOn {
		t.Fatalf("deletes of other messages: stops %d, AudioOn %v; want the sound playing", snd.stops, one.AudioOn)
	}
	del(netTelegram, 1, 5)
	if row := statusRow(u, out); snd.stops != 1 || one.AudioOn || strings.Contains(row, "■") {
		t.Fatalf("its message deleted: stops %d, AudioOn %v, status line %q; want the sound stopped, at rest, nothing held", snd.stops, one.AudioOn, row)
	}
	clickAt(t, u, out, two, playCell)
	settleAudio(u)
	snd = pl.sound(t, 1)
	del(netTelegram, 0, 6) // a delete that names no chat
	if snd.stops != 1 || two.AudioOn {
		t.Fatalf("its message deleted, no chat named: stops %d, AudioOn %v; want the sound stopped, at rest", snd.stops, two.AudioOn)
	}
}

// On the selected message, l plays, l pauses, and s stops: the label is at
// rest. None of the keys is typed.
func TestKeysPlayStop(t *testing.T) {
	u, _, pl, out := audioUI(t)
	md := voice(u, 5, soundFile(t))
	selectBot(u) // message 5
	u.key(term.Key{Rune: 'l'})
	settleAudio(u)
	if row, _, _ := playerRow(t, u, out, md); len(pl.sounds) != 1 || !strings.Contains(row, "[⏸ ") {
		t.Fatalf("l: %d sounds, row %q; want one sound and ⏸", len(pl.sounds), row)
	}
	snd := pl.sounds[0]
	u.key(term.Key{Rune: 'l'})
	if row, _, _ := playerRow(t, u, out, md); !slices.Equal(snd.pauses, []bool{true}) || !strings.Contains(row, "[▶ ") {
		t.Fatalf("second l: pauses %v, row %q; want a pause and ▶", snd.pauses, row)
	}
	u.key(term.Key{Rune: 's'})
	if row, _, _ := playerRow(t, u, out, md); snd.stops != 1 || md.AudioOn || !strings.Contains(row, " 0:06]") {
		t.Fatalf("s: stops %d, AudioOn %v, row %q; want the sound stopped, the label at rest", snd.stops, md.AudioOn, row)
	}
	if u.ed.String() != "" {
		t.Fatalf("the keys were typed: input %q", u.ed.String())
	}
}

// mpv has the sound of a video: a click on the ▶ of a video, which plays it
// in mpv as l does, stops the voice that plays.
func TestVideoMPVStopsSound(t *testing.T) {
	defer func(h bool, p func(context.Context, string, media.Screen) *exec.Cmd) { media.HaveMPV, player = h, p }(media.HaveMPV, player)
	media.HaveMPV = true
	var films []string
	player = func(ctx context.Context, path string, _ media.Screen) *exec.Cmd {
		films = append(films, path)
		return exec.CommandContext(ctx, "sh", "-c", "exit 0")
	}
	u, _, pl, out := audioUI(t)
	u.images = "off" // nothing decodes the fake video
	md := voice(u, 5, soundFile(t))
	film := &model.Media{Kind: model.MediaVideo, Label: "[video 0:12 · 3 Mo]", Loc: 6, Ext: ".mp4", Mime: "video/mp4",
		Path: soundFile(t), State: model.MediaReady}
	u.view().Upsert(&model.Msg{Net: netTelegram, ChatID: 1, ID: 6, From: "Alice", FromID: 1, Date: botAt, Media: film})
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	snd := pl.sound(t, 0)
	clickAt(t, u, out, film, playCell)
	if !slices.Equal(films, []string{film.Path}) || snd.stops != 1 || md.AudioOn {
		t.Fatalf("▶ of a video: mpv on %v, stops of the sound %d, AudioOn %v; want mpv on the video, the sound stopped", films, snd.stops, md.AudioOn)
	}
	for back := false; !back; { // the fake mpv ends: the terminal comes back
		select {
		case ev := <-u.events:
			_, back = ev.(evPlayed)
			u.event(ev)
		case <-time.After(5 * time.Second):
			t.Fatal("the end of the video player never came")
		}
	}
	if row, _, _ := playerRow(t, u, out, md); !strings.Contains(row, "[▶ ") {
		t.Fatalf("after mpv: row %q, want the voice at rest", row)
	}
}

// The pointer on the ▶ lights it alone, and on the wave nothing: the message
// under them gets no hover background. On the rest of the line the message
// is lit as usual.
func TestHoverPlayNoBackground(t *testing.T) {
	u, _, _, out := audioUI(t)
	md := voice(u, 5, soundFile(t))
	_, x, y := playerRow(t, u, out, md)
	lit, hot := u.th.Color(theme.CodeBG), u.th.Style(theme.ButtonHover) // lit: the background of a hovered message
	for _, c := range []struct {
		name  string
		x     int
		want  render.Hot
		glyph bool // the ▶ is in the hover colours
		msg   bool // the message is lit
	}{
		{"the ▶", x + playCell, render.Hot{Play: true}, true, false},
		{"the wave", x + waveCell(4), render.Hot{Seek: true}, false, false},
		{"the nick", x - 3, render.Hot{}, false, true},
	} {
		u.hoverAt(c.x, y)
		s := screen(u, out)
		if got := s.At(x+playCell, y).Style == hot; u.hoverBtn != c.want || got != c.glyph || (s.At(x-3, y).Style.BG == lit) != c.msg {
			t.Errorf("pointer on %s: hot %+v, ▶ lit %v, message lit %v; want %+v, %v, %v",
				c.name, u.hoverBtn, got, s.At(x-3, y).Style.BG == lit, c.want, c.glyph, c.msg)
		}
	}
}

// A voice shown with its file and no wave gets its wave decoded, once: the
// wave and the length land on the label and go to the cache. Nothing is
// decoded before the file is there, nor for a wave the network gave. A
// length the network gave stays. A decode that fails, or that panics, is
// not asked again, and the process lives.
func TestWaveComputedOnShow(t *testing.T) {
	u, _, _, out := audioUI(t)
	defer func(h bool) { media.HaveFFmpeg = h }(media.HaveFFmpeg)
	media.HaveFFmpeg = true // the decode is the fake below
	u.caches, u.dirty = map[string]*cache.Cache{netTelegram: cache.New(t.TempDir(), 100)}, map[model.ChatKey]bool{}
	wave := []byte{0, 4, 9, 13, 18, 22, 27, 31, 27, 22, 18, 13, 9}
	var asked []string
	waveform = func(_ context.Context, path string) ([]byte, float64, error) {
		asked = append(asked, path)
		switch filepath.Base(path) {
		case "bad.ogg":
			return nil, 0, errors.New("not a sound")
		case "crash.ogg":
			panic("a sound the decode chokes on")
		}
		return wave, 6, nil
	}
	add := func(id int, md *model.Media) *model.Media {
		md.Kind, md.Label, md.Loc, md.Ext, md.Mime = model.MediaVoice, "[voice]", id, ".ogg", "audio/ogg"
		u.view().Upsert(&model.Msg{Net: netTelegram, ChatID: 1, ID: id, From: "Alice", FromID: 1, Date: botAt, Media: md})
		return md
	}
	// shown draws frames as the loop does, and gives the decodes asked so far.
	shown := func() int {
		for range 2 {
			u.draw()
			settleAudio(u)
		}
		return len(asked)
	}
	md := add(5, &model.Media{})
	n := shown()
	if row, _, _ := playerRow(t, u, out, md); n != 0 || !strings.Contains(row, "[▶ ▁▁▁▁▁▁▁▁▁▁▁▁ -:--]") {
		t.Fatalf("no file yet: decodes %v, row %q; want none, 12 flat cells and no length", asked, row)
	}
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvDownloaded{Media: md, Path: soundFile(t)}})
	n = shown()
	if row, _, _ := playerRow(t, u, out, md); n != 1 || asked[0] != md.Path || !slices.Equal(md.Wave, wave) || md.Duration != 6 ||
		!strings.Contains(row, "█") || !strings.Contains(row, " 0:06]") {
		t.Fatalf("file landed: decodes %v, wave %v, length %v, row %q; want one decode, the wave and 6 s on the label", asked, md.Wave, md.Duration, row)
	}
	if !u.dirty[model.ChatKey{Net: netTelegram, ID: 1}] {
		t.Error("the decoded wave does not go to the cache: its chat is not marked")
	}
	timed := add(6, &model.Media{Duration: 4, Path: soundFile(t)}) // the network gave its length
	if shown() != 2 || timed.Duration != 4 || !slices.Equal(timed.Wave, wave) {
		t.Fatalf("length known: %d decodes, length %v, wave %v; want its wave, its length kept", len(asked), timed.Duration, timed.Wave)
	}
	given := add(7, &model.Media{Duration: 6, Wave: []byte{31, 1}, Path: soundFile(t)}) // the network gave its wave
	if shown() != 2 || !slices.Equal(given.Wave, []byte{31, 1}) {
		t.Fatalf("wave known: %d decodes, wave %v; want no decode, its wave kept", len(asked), given.Wave)
	}
	bad := add(8, &model.Media{Path: filepath.Join(t.TempDir(), "bad.ogg")})
	if shown() != 3 || bad.Wave != nil {
		t.Fatalf("decode failed, drawn twice: %d decodes, wave %v; want one try and no wave", len(asked), bad.Wave)
	}
	crash := add(9, &model.Media{Path: filepath.Join(t.TempDir(), "crash.ogg")})
	if shown() != 4 || crash.Wave != nil {
		t.Fatalf("decode panicked, drawn twice: %d decodes, wave %v; want one try and no wave", len(asked), crash.Wave)
	}
}

// The wave of a sound with no length lands while the sound plays (its ▶ was
// faster than the decode): the wave shows at once, on the cells the label
// has, and the label keeps its width: the length waits. At the end of the
// play the label takes the length, and the cache gets it.
func TestWaveDuringPlayKeepsWidth(t *testing.T) {
	u, _, pl, out := audioUI(t)
	defer func(h bool) { media.HaveFFmpeg = h }(media.HaveFFmpeg)
	media.HaveFFmpeg = true // the decode is the fake below
	cc := cache.New(t.TempDir(), 100)
	u.caches, u.dirty = map[string]*cache.Cache{netTelegram: cc}, map[model.ChatKey]bool{}
	wave := []byte{0, 4, 9, 13, 18, 22, 27, 31, 27, 22, 18, 13, 9}
	waveform = func(context.Context, string) ([]byte, float64, error) { return wave, 60, nil } // 60 s: 30 cells, not 12
	md := lengthless(t, u, 5)
	// The frame that shows the label asks for the decode. The click comes
	// before the loop takes the wave: the sound is held when it lands.
	clickAt(t, u, out, md, playCell)
	before, _, _ := playerRow(t, u, out, md)
	settleAudio(u)
	during, _, _ := playerRow(t, u, out, md)
	if !strings.Contains(before, "[⏸ ▁▁▁▁▁▁▁▁▁▁▁▁ -:--]") || !strings.Contains(during, "[⏸ ") || !strings.Contains(during, "█") ||
		!strings.Contains(during, " -:--]") || render.Width(during) != render.Width(before) {
		t.Fatalf("the wave landed while the sound plays: row %q, then %q; want the wave on the same 12 cells, -:--, the same width", before, during)
	}
	u.flushCache(true) // the cache has the wave alone so far
	pl.sound(t, 0).end(60, nil)
	settleAudio(u)
	if row, _, _ := playerRow(t, u, out, md); !strings.Contains(row, "[▶ ") || !strings.Contains(row, " 1:00]") ||
		render.Width(row) != render.Width(during)+18 || md.Duration != 60 {
		t.Fatalf("at the end: row %q, length %v; want the label at rest with its 30 cells and 1:00", row, md.Duration)
	}
	u.flushCache(true)
	kept, err := cc.LoadHistory(1)
	if err != nil || len(kept) != 1 || kept[0].Media == nil || kept[0].Media.Duration != 60 || !slices.Equal(kept[0].Media.Wave, wave) {
		t.Fatalf("the cache after the end: %+v (%v); want the message with its wave and 60 s", kept, err)
	}
}

// While a sound plays, the wave of another sound lands: that one is at rest,
// and takes its length at once.
func TestWaveOfAnotherSoundDuringPlay(t *testing.T) {
	u, _, _, out := audioUI(t)
	defer func(h bool) { media.HaveFFmpeg = h }(media.HaveFFmpeg)
	media.HaveFFmpeg = true // the decode is the fake below
	waveform = func(context.Context, string) ([]byte, float64, error) { return []byte{1, 31}, 60, nil }
	held, other := voice(u, 5, soundFile(t)), lengthless(t, u, 6)
	clickAt(t, u, out, held, playCell) // its frame asks for the decode of the other one
	settleAudio(u)
	if row, _, _ := playerRow(t, u, out, other); !held.AudioOn || other.Duration != 60 || !strings.Contains(row, " 1:00]") {
		t.Fatalf("wave of a sound at rest, another one plays (%v): length %v, row %q; want 60 s and 1:00 at once", held.AudioOn, other.Duration, row)
	}
}

// A screen of sounds with their file and no wave (the ones kept before the
// waves) decodes two at a time: the others wait for a lane, and each one
// gets its wave.
func TestWaveDecodesTwoAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u, _, _, out := audioUI(t)
		defer func(h bool) { media.HaveFFmpeg = h }(media.HaveFFmpeg)
		media.HaveFFmpeg = true // the decode is the fake below
		var running atomic.Int32
		next := make(chan struct{}) // each value lets one decode end
		defer close(next)           // a test that ends early leaves no decode
		waveform = func(context.Context, string) ([]byte, float64, error) {
			running.Add(1)
			defer running.Add(-1)
			<-next
			return []byte{1, 31}, 6, nil
		}
		var sounds []*model.Media
		for id := 5; id < 10; id++ {
			sounds = append(sounds, lengthless(t, u, id))
		}
		u.draw() // the frame shows the 5 labels
		for left := len(sounds); left > 0; left-- {
			synctest.Wait() // each decode asked runs, or waits for a lane
			if got, want := int(running.Load()), min(left, 2); got != want {
				t.Fatalf("%d sounds left to decode: %d decodes run at the same time, want %d", left, got, want)
			}
			next <- struct{}{}
		}
		settleAudio(u)
		for _, md := range sounds {
			if row, _, _ := playerRow(t, u, out, md); md.Wave == nil || !strings.Contains(row, " 0:06]") {
				t.Errorf("after the 5 decodes: wave %v, row %q; want each sound with its wave and 0:06", md.Wave, row)
			}
		}
	})
}

// A sound that has its wave and no length is decoded again when it shows,
// and takes its length. The cache can hold such a sound: the one whose
// window closed while its first play went on.
func TestWaveWithoutLengthDecodes(t *testing.T) {
	u, _, _, out := audioUI(t)
	defer func(h bool) { media.HaveFFmpeg = h }(media.HaveFFmpeg)
	media.HaveFFmpeg = true // the decode is the fake below
	wave := []byte{0, 4, 9, 13, 18, 22, 27, 31, 27, 22, 18, 13, 9}
	decodes := 0
	waveform = func(context.Context, string) ([]byte, float64, error) {
		decodes++
		return wave, 6, nil
	}
	md := lengthless(t, u, 5)
	md.Wave = []byte{31, 1}
	for range 2 { // a frame asks for the decode; its end, then a frame
		u.draw()
		settleAudio(u)
	}
	if row, _, _ := playerRow(t, u, out, md); decodes != 1 || md.Duration != 6 || !strings.Contains(row, " 0:06]") {
		t.Fatalf("wave with no length, shown: %d decodes, length %v, row %q; want one decode and 0:06", decodes, md.Duration, row)
	}
}

// A sound can end before its start returns (a file the player refuses): the
// done report comes first. The label goes back to rest, nothing stays held,
// and the next ▶ plays.
func TestAudioEndsBeforeStart(t *testing.T) {
	u, _, pl, out := audioUI(t)
	pl.early = true
	md := voice(u, 5, soundFile(t))
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	row, _, _ := playerRow(t, u, out, md)
	if status := statusRow(u, out); len(pl.sounds) != 1 || !strings.Contains(row, "[▶ ") || md.AudioOn || strings.Contains(status, "■") {
		t.Fatalf("ended before its start: %d sounds, row %q, AudioOn %v, status line %q; want the label at rest, nothing held",
			len(pl.sounds), row, md.AudioOn, status)
	}
	pl.early = false
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	clickAt(t, u, out, md, playCell)
	if row, _, _ := playerRow(t, u, out, md); len(pl.sounds) != 2 || !slices.Equal(pl.sounds[1].pauses, []bool{true}) || !strings.Contains(row, "[▶ ") {
		t.Fatalf("next ▶ then a pause: %d sounds, row %q; want a second sound, held and paused", len(pl.sounds), row)
	}
}

// While the player starts (mpv can take 3 s), the label shows ⏸ and the
// pause and the seek wait: nothing is sent, no second player starts. s still
// stops: the label is at rest at once, and the player is stopped when it
// comes.
func TestAudioStopWhileStarting(t *testing.T) {
	u, _, pl, out := audioUI(t)
	md := voice(u, 5, soundFile(t))
	slow := make(chan struct{})
	pl.gate = map[string]chan struct{}{md.Path: slow}
	// The first click starts the player, which waits at its gate. Then a
	// pause and a seek.
	_, x, y := playerRow(t, u, out, md)
	mustReturn(t, "the click waits for the player that starts", func() { click(u, x+playCell, y) })
	clickAt(t, u, out, md, playCell)
	clickAt(t, u, out, md, waveCell(5))
	if row, _, _ := playerRow(t, u, out, md); !strings.Contains(row, "[⏸ ") || !strings.Contains(row, " 0:00]") {
		t.Fatalf("clicks while it starts: row %q, want ⏸ at 0:00", row)
	}
	selectBot(u) // message 5
	u.key(term.Key{Rune: 's'})
	if row, _, _ := playerRow(t, u, out, md); !strings.Contains(row, "[▶ ") || md.AudioOn {
		t.Fatalf("s while it starts: row %q, AudioOn %v; want the label at rest", row, md.AudioOn)
	}
	close(slow)
	settleAudio(u)
	if len(pl.sounds) != 1 {
		t.Fatalf("%d players started, want 1", len(pl.sounds))
	}
	snd := pl.sounds[0]
	if row, _, _ := playerRow(t, u, out, md); snd.stops != 1 || len(snd.pauses) != 0 || len(snd.seeks) != 0 || !strings.Contains(row, "[▶ ") {
		t.Fatalf("the late player: stops %d, pauses %v, seeks %v, row %q; want it stopped, nothing else sent, the label at rest",
			snd.stops, snd.pauses, snd.seeks, row)
	}
}

// At the end of Run the sound stops and its player is gone before the
// terminal is given back: the end of the context alone lets a player live
// when the process exits at once. A start that failed holds nothing back.
func TestQuitStopsSound(t *testing.T) {
	u, _, pl, out := audioUI(t)
	u.ctx, u.cancel = context.WithCancel(context.Background())
	one, two := voice(u, 5, soundFile(t)), voice(u, 6, soundFile(t))
	pl.err = errors.New("mpv: no socket after 3s")
	clickAt(t, u, out, one, playCell)
	settleAudio(u)
	pl.err = nil
	clickAt(t, u, out, two, playCell)
	settleAudio(u)
	snd := pl.sound(t, 0)
	mustReturn(t, "the end of Run still waits: a player that is gone, or a start that failed, stays counted", u.audioQuit) // what Run defers
	if snd.stops != 1 || !snd.gone.Load() || u.ctx.Err() == nil {
		t.Fatalf("end of Run: stops %d, player gone %v, context ended %v; want the sound stopped and its player gone",
			snd.stops, snd.gone.Load(), u.ctx.Err() != nil)
	}
}

// A player that hangs never reports its end. The end of Run gives it 2 s,
// then goes on: nothing holds the terminal for ever.
func TestQuitGivesSoundTwoSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u, _, pl, out := audioUI(t)
		u.ctx, u.cancel = context.WithCancel(context.Background())
		pl.hangs = true
		md := voice(u, 5, soundFile(t))
		clickAt(t, u, out, md, playCell)
		settleAudio(u)
		snd := pl.sound(t, 0)
		defer snd.end(0, nil) // the test ends it: nothing waits for it after the test
		began := time.Now()   // the clock of the test: it moves when every goroutine waits
		mustReturn(t, "the end of Run waits for a player that hangs", u.audioQuit)
		if waited := time.Since(began); snd.stops != 1 || waited != 2*time.Second {
			t.Fatalf("end of Run, the player hangs: stops %d, a wait of %v; want the sound stopped and a wait of 2 s", snd.stops, waited)
		}
	})
}

// A start that gives neither a player nor an error counts as one that
// failed: the label goes back to rest, a system line says so, and the end of
// Run has no player to wait for.
func TestAudioStartGivesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u, _, _, out := audioUI(t)
		u.ctx, u.cancel = context.WithCancel(context.Background())
		startAudio = func(context.Context, string, float64, float64, media.Report) (media.Audio, error, error) {
			return nil, nil, nil
		}
		md := voice(u, 5, soundFile(t))
		clickAt(t, u, out, md, playCell)
		settleAudio(u)
		if row, _, _ := playerRow(t, u, out, md); !strings.Contains(row, "[▶ ") || md.AudioOn || sysLines(u.view(), i18n.T("audio_failed", "")) != 1 {
			t.Fatalf("start with no player and no error: row %q, AudioOn %v, %d lines %q; want the label at rest and one line",
				row, md.AudioOn, sysLines(u.view(), i18n.T("audio_failed", "")), i18n.T("audio_failed", "…"))
		}
		began := time.Now() // the clock of the test: it moves when every goroutine waits
		mustReturn(t, "the end of Run waits for a player that never came", u.audioQuit)
		if waited := time.Since(began); waited != 0 {
			t.Fatalf("end of Run after that start: a wait of %v, want none", waited)
		}
	})
}

// A message that comes again keeps its media: the wave and the length a
// decode gave it stay, and a media that has none takes the ones the network
// brings. The file of the cache takes them from the window the same way.
func TestRefreshKeepsWave(t *testing.T) {
	wave := []byte{3, 31, 7}
	sound := func(wave []byte, dur float64) *model.Media {
		return &model.Media{Kind: model.MediaVoice, Loc: "ref", Size: 9, Wave: wave, Duration: dur}
	}
	old := sound(nil, 0) // kept on the disk before the waves
	w := &Window{Items: []*Item{{Msg: &model.Msg{ID: 1, Media: old}}}}
	w.Merge([]*model.Msg{{ID: 1, Media: sound(wave, 6)}})
	if md := w.Items[0].Msg.Media; md != old || !slices.Equal(md.Wave, wave) || md.Duration != 6 {
		t.Fatalf("the network brings the wave: same media %v, wave %v, length %v; want the media kept, with the wave and 6 s", md == old, md.Wave, md.Duration)
	}
	w.Merge([]*model.Msg{{ID: 1, Media: sound(nil, 0)}}) // a network that gives neither: the ones a decode gave stay
	if md := w.Items[0].Msg.Media; md != old || !slices.Equal(md.Wave, wave) || md.Duration != 6 {
		t.Fatalf("the network brings no wave: same media %v, wave %v, length %v; want the ones it had", md == old, md.Wave, md.Duration)
	}
	file := mergeHistory([]model.Msg{{ID: 1, Media: sound(nil, 0)}}, []model.Msg{{ID: 1, Media: sound(wave, 6)}})
	if md := file[0].Media; !slices.Equal(md.Wave, wave) || md.Duration != 6 {
		t.Fatalf("file of the cache: wave %v, length %v; want the ones of the window", md.Wave, md.Duration)
	}
}

// A message that comes again while its sound plays brings a length the media
// did not have (TestRefreshKeepsWave: at rest the media takes it). The media
// does not take it then: its label would move.
func TestRefreshWhilePlayingKeepsWidth(t *testing.T) {
	u, _, _, out := audioUI(t)
	md := lengthless(t, u, 5)
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	before, _, _ := playerRow(t, u, out, md)
	fresh := &model.Media{Kind: md.Kind, Label: md.Label, Loc: md.Loc, Ext: md.Ext, Mime: md.Mime, Duration: 60} // 60 s: 30 cells, not 12
	u.view().Upsert(&model.Msg{Net: netTelegram, ChatID: 1, ID: 5, From: "Alice", FromID: 1, Date: botAt, Media: fresh})
	if row, _, _ := playerRow(t, u, out, md); row != before || !strings.Contains(row, "[⏸ ▁▁▁▁▁▁▁▁▁▁▁▁ -:--]") {
		t.Fatalf("the message came again while its sound plays: row %q, then %q; want the same row", before, row)
	}
}

// The status line names the author of the sound as its line does, on one
// line: in a private chat, the peer has the local name of the chat
// (/rename).
func TestAudioWho(t *testing.T) {
	u, _, _, out := audioUI(t)
	u.aliases = map[model.ChatKey]string{{Net: netTelegram, ID: 1}: "Lapin"}
	peer := voice(u, 5, soundFile(t)) // from Alice, the peer of chat 1
	other := &model.Media{Kind: model.MediaVoice, Label: "[voice 0:06]", Duration: 6, Loc: 6, Wave: []byte{1}, Path: soundFile(t)}
	u.view().Upsert(&model.Msg{Net: netTelegram, ChatID: 1, ID: 6, From: "Bo\x1bb", FromID: 7, Date: botAt, Media: other})
	for _, c := range []struct {
		md   *model.Media
		want string
	}{{peer, "Lapin"}, {other, "Bo b"}} {
		row, x, y := playerRow(t, u, out, c.md)
		click(u, x+playCell, y)
		settleAudio(u)
		if status := statusRow(u, out); !strings.Contains(status, "■ "+c.want+" ") || !strings.Contains(row, "<"+c.want+">") {
			t.Fatalf("author of the sound: status line %q, row %q; want %q, as on its line", status, row, c.want)
		}
	}
}

// A sound whose wave and length the network gave neither of (a Discord
// voice) gets its file by itself when it shows, also with the images off:
// its wave and its length land before any play, and the status bar stays
// quiet, as for a picture. Over the size limit it waits for a play, and its
// download is then named in the status bar as before. A sound whose length
// is known waits for a play too. Nothing downloads by itself with the limit
// at 0, nor with no ffmpeg to decode the wave.
func TestSoundDownloadsForItsWave(t *testing.T) {
	u, b, pl, out := audioUI(t)
	defer func(h bool) { media.HaveFFmpeg = h }(media.HaveFFmpeg)
	u.images = "off"
	wave := []byte{0, 4, 9, 13, 18, 22, 27, 31, 27, 22, 18, 13, 9}
	waveform = func(context.Context, string) ([]byte, float64, error) { return wave, 6, nil }
	add := func(id int, size int64, dur float64) *model.Media {
		md := &model.Media{Kind: model.MediaVoice, Label: "[voice]", Loc: id, Ext: ".ogg", Mime: "audio/ogg", Size: size, Duration: dur}
		u.view().Upsert(&model.Msg{Net: netTelegram, ChatID: 1, ID: id, From: "Alice", FromID: 1, Date: botAt, Media: md})
		return md
	}
	small, big, timed := add(5, 4<<10, 0), add(6, 65<<10, 0), add(7, 4<<10, 6)
	// Each settleAudio draws a frame: the three lines show.
	u.cfg.AutoMediaMaxKB, media.HaveFFmpeg = 0, true
	settleAudio(u)
	u.cfg.AutoMediaMaxKB, media.HaveFFmpeg = 64, false
	settleAudio(u)
	if len(b.downloads) != 0 {
		t.Fatalf("limit at 0, then no ffmpeg: %d downloads, want none", len(b.downloads))
	}
	media.HaveFFmpeg = true // the decode is the fake above
	settleAudio(u)
	if len(b.downloads) != 1 || small.State != model.MediaLoading || big.State != model.MediaNone || timed.State != model.MediaNone {
		t.Fatalf("shown: %d downloads, states %v (4 KB), %v (65 KB, over the limit of 64), %v (length known); want the first one alone on its way",
			len(b.downloads), small.State, big.State, timed.State)
	}
	progress := func(md *model.Media) string { // half of its file is there: what the status bar says
		u.flashMsg = ""
		u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvDownloadProgress{Media: md, Done: md.Size / 2, Total: md.Size}})
		return u.flashMsg
	}
	if got := progress(small); got != "" {
		t.Fatalf("download nobody asked for: status bar %q, want nothing", got)
	}
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvDownloaded{Media: small, Path: soundFile(t)}})
	for range 2 { // a frame asks for the decode; its end, then a frame
		settleAudio(u)
	}
	if row, _, _ := playerRow(t, u, out, small); !slices.Equal(small.Wave, wave) || small.Duration != 6 || !strings.Contains(row, " 0:06]") || len(pl.sounds) != 0 {
		t.Fatalf("file landed: wave %v, length %v, row %q, %d sounds started; want the wave and 6 s on the label, and no play", small.Wave, small.Duration, row, len(pl.sounds))
	}
	clickAt(t, u, out, big, playCell) // over the limit: the user asks for it
	if got, want := progress(big), i18n.T("downloading_pct", "[voice]", 50); len(b.downloads) != 2 || got != want {
		t.Fatalf("▶ on the sound over the limit: %d downloads, status bar %q; want its download asked, and %q", len(b.downloads), got, want)
	}
}

// Another account logs in on the network of the sound: its messages go, and
// the sound stops with them. An account change on another network does not
// touch it.
func TestAccountChangeStopsSound(t *testing.T) {
	u, _, pl, out := audioUI(t)
	u.nets[netDiscord] = &fakeBackend{caps: model.AllCaps()}
	login := func(net string, account int64) {
		u.dispatch(model.Envelope{Net: net, Ev: model.EvReady{SelfID: account, SelfName: "me"}})
	}
	login(netTelegram, 111)
	login(netDiscord, 111)
	md := voice(u, 5, soundFile(t))
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	snd := pl.sound(t, 0)
	login(netDiscord, 222)
	if snd.stops != 0 || !md.AudioOn {
		t.Fatalf("another account on another network: stops %d, AudioOn %v; want the sound playing", snd.stops, md.AudioOn)
	}
	login(netTelegram, 222)
	if row := statusRow(u, out); snd.stops != 1 || md.AudioOn || strings.Contains(row, "■") {
		t.Fatalf("another account on its network: stops %d, AudioOn %v, status line %q; want the sound stopped, nothing held", snd.stops, md.AudioOn, row)
	}
}

// statusRow draws a frame and gives the status line as the terminal shows
// it, trailing blanks cut.
func statusRow(u *UI, out *bytes.Buffer) string {
	s := screen(u, out)
	y := u.tabRow()
	var b strings.Builder
	for _, c := range s.Cells[y*s.Cols : (y+1)*s.Cols] {
		b.WriteString(c.Text)
	}
	return strings.TrimRight(b.String(), " ")
}

// Cells of the sound in the status line, counted from its "[": its ⏸ (or
// ▶), its ■.
const statusPlay, statusStop = 1, 3

// clickStatus clicks the cell dx of the sound in the status line
// (statusPlay, statusStop), where a frame shows it, then draws a frame, as
// the loop does after each event.
func clickStatus(t *testing.T, u *UI, out *bytes.Buffer, dx int) {
	t.Helper()
	row := statusRow(u, out)
	i := strings.Index(row, "■")
	if i < 0 {
		t.Fatalf("status line %q: no sound in it", row)
	}
	click(u, render.Width(row[:i])-statusStop+dx, u.tabRow())
	u.draw()
}

// While a sound is held, the status line shows it: ⏸ (▶ in pause), ■, its
// author and its time. A click on the ⏸ pauses it; a click on the ■ stops
// it, and the segment goes.
func TestStatusPlayer(t *testing.T) {
	u, _, pl, out := audioUI(t)
	md := voice(u, 5, soundFile(t))
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	snd := pl.sound(t, 0)
	snd.report(2, false, nil)
	settleAudio(u)
	if row := statusRow(u, out); !strings.Contains(row, " [⏸ ■ Alice 0:02/0:06]") {
		t.Fatalf("sound at 2 s of 6: status line %q, want [⏸ ■ Alice 0:02/0:06]", row)
	}
	clickStatus(t, u, out, statusPlay)
	if row := statusRow(u, out); !slices.Equal(snd.pauses, []bool{true}) || !strings.Contains(row, " [▶ ■ Alice 0:02/0:06]") {
		t.Fatalf("click on ⏸: pauses %v, status line %q; want a pause and [▶ ■ Alice 0:02/0:06]", snd.pauses, row)
	}
	clickStatus(t, u, out, statusStop)
	if row := statusRow(u, out); snd.stops != 1 || strings.Contains(row, "■") {
		t.Fatalf("click on ■: stops %d, status line %q; want the sound stopped and no segment", snd.stops, row)
	}
}

// Review Focus 5: the sound plays on in another window. The status line of
// that window shows it, and its ⏸ pauses it.
func TestStatusPlayerOtherWindow(t *testing.T) {
	u, _, pl, out := audioUI(t)
	md := voice(u, 5, soundFile(t)) // in window 1
	clickAt(t, u, out, md, playCell)
	settleAudio(u)
	snd := pl.sound(t, 0)
	u.goTo(0)
	if row := statusRow(u, out); u.ws.Cur != 0 || !strings.Contains(row, " [⏸ ■ Alice 0:00/0:06]") {
		t.Fatalf("window %d shown: status line %q, want window 0 and [⏸ ■ Alice 0:00/0:06]", u.ws.Cur, row)
	}
	clickStatus(t, u, out, statusPlay)
	if !slices.Equal(snd.pauses, []bool{true}) || snd.stops != 0 {
		t.Fatalf("click on ⏸ in window 0: pauses %v, stops %d; want one pause and no stop", snd.pauses, snd.stops)
	}
}
