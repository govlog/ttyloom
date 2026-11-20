package media

import (
	"context"
	"errors"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// tone : the lavfi source of the sound the players get, 2 s long.
const tone = "sine=frequency=440:duration=2"

// heard is what a player reported.
type heard struct {
	mu    sync.Mutex
	n     int           // position reports
	pos   float64       // the position of the last report, the done one too
	when  time.Time     // when the last position report came
	tight bool          // two position reports came under 250 ms apart
	extra int           // reports after the done report
	err   error         // the error of the done report
	done  chan struct{} // closed at the done report
}

// listen gives the place where a player reports. At the end of the test its
// reports are checked: 250 ms at least between two positions, none after done.
func listen(t *testing.T) *heard {
	t.Helper()
	h := &heard{done: make(chan struct{})}
	t.Cleanup(func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.tight {
			t.Error("two position reports came under 250 ms apart")
		}
		if h.extra != 0 {
			t.Errorf("%d reports came after the done report", h.extra)
		}
	})
	return h
}

func (h *heard) report(pos float64, done bool, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.done:
		h.extra++
		return
	default:
	}
	if h.pos = pos; done {
		h.err = err
		close(h.done)
		return
	}
	now := time.Now()
	h.tight = h.tight || h.n > 0 && now.Sub(h.when) < 250*time.Millisecond
	h.n, h.when = h.n+1, now
}

// last gives the position of the last report.
func (h *heard) last() float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pos
}

// position waits for a position report over min, d at most.
func (h *heard) position(t *testing.T, min float64, d time.Duration) {
	t.Helper()
	for end := time.Now().Add(d); ; time.Sleep(10 * time.Millisecond) {
		h.mu.Lock()
		n, pos, err := h.n, h.pos, h.err
		h.mu.Unlock()
		select {
		case <-h.done:
			t.Fatalf("the play ended (err %v) before a position over %g: %d position reports", err, min, n)
		default:
		}
		if n > 0 && pos > min {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("no position over %g in %v: %d position reports, the last %g", min, d, n, pos)
		}
	}
}

// end waits for the done report, d at most, and gives its error. The play
// leaves nothing then: no process, and nothing in the runtime directory.
func (h *heard) end(t *testing.T, d time.Duration) error {
	t.Helper()
	select {
	case <-h.done:
	case <-time.After(d):
		t.Fatalf("no done report in %v", d)
	}
	// ECHILD: no child at all, as in TestWaveformStopsAt30Min (the tests of
	// this package run one at a time).
	if pid, err := unix.Wait4(-1, nil, unix.WNOHANG, nil); !errors.Is(err, unix.ECHILD) {
		t.Errorf("a process is left at the done report: pid %d, err %v", pid, err)
	}
	if left, _ := os.ReadDir(os.Getenv("XDG_RUNTIME_DIR")); len(left) != 0 {
		t.Errorf("the runtime directory is not empty at the done report: %v", left)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.err
}

// only leaves StartAudio the players given, made silent: mpv with no sound
// output and without the configuration of the user, ffplay with the dummy
// driver of SDL. The test is skipped when this machine lacks one of them. The
// socket of mpv goes in a runtime directory of the test.
func only(t *testing.T, mpv, ffplay bool) {
	t.Helper()
	if mpv && !HaveMPV {
		t.Skip("mpv not available")
	}
	if ffplay && !HaveFFplay {
		t.Skip("ffplay not available")
	}
	// Not t.TempDir: it carries the name of the test, and a socket path
	// stops at 108 bytes.
	dir, err := os.MkdirTemp("", "tl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if mpv && len(dir) > 60 {
		t.Skipf("the temporary directory is too long for the socket of mpv: %s", dir)
	}
	t.Setenv("XDG_RUNTIME_DIR", dir)
	wasMPV, wasFFplay, wasArgs, wasEnv := HaveMPV, HaveFFplay, mpvAudioArgs, ffplayEnv
	t.Cleanup(func() { HaveMPV, HaveFFplay, mpvAudioArgs, ffplayEnv = wasMPV, wasFFplay, wasArgs, wasEnv })
	HaveMPV, HaveFFplay = mpv, ffplay
	mpvAudioArgs, ffplayEnv = []string{"--ao=null", "--no-config"}, []string{"SDL_AUDIODRIVER=dummy"}
}

// engines runs f with mpv alone, then with ffplay alone.
func engines(t *testing.T, f func(t *testing.T)) {
	for _, name := range []string{"mpv", "ffplay"} {
		t.Run(name, func(t *testing.T) {
			only(t, name == "mpv", name == "ffplay")
			f(t)
		})
	}
}

// start plays the sound at path with the one player there is. The sound is
// stopped at the end of the test: a test that fails leaves no player. The
// end of its context is not sufficient: the test binary can exit before the
// kill.
func start(ctx context.Context, t *testing.T, path string, from, dur float64) (Audio, *heard) {
	t.Helper()
	h := listen(t)
	a, fell, err := StartAudio(ctx, path, from, dur, h.report)
	if err != nil || fell != nil {
		t.Fatalf("StartAudio: err %v, fell %v", err, fell)
	}
	t.Cleanup(a.Stop)
	return a, h
}

// A sound plays: the position comes. Paused, it does not move. A seek near
// the end is followed: the sound ends there by itself, with no error. After
// the done report the controls do nothing.
func TestAudioPlays(t *testing.T) {
	sound := testSound(t, tone)
	engines(t, func(t *testing.T) {
		a, h := start(t.Context(), t, sound, 0, 2)
		h.position(t, 0, 2*time.Second)

		a.Pause(true)
		for try := 0; ; try++ {
			before := h.last()
			time.Sleep(500 * time.Millisecond)
			after := h.last()
			if after-before < 0.1 {
				break
			}
			if try == 1 { // the first time, the report of the place of the pause could still come
				t.Fatalf("paused: the position went from %g to %g in 500 ms", before, after)
			}
		}

		a.Pause(false)
		a.Seek(0.9)
		// 0.2 s of sound are left after the seek, 1.8 s with no seek. The
		// position is not looked at: mpv ends the file at once there, often
		// before it tells the new position (TestAudioSeekPaused sees it).
		if err := h.end(t, 1500*time.Millisecond); err != nil {
			t.Fatalf("done at the end of the sound: err %v, want nil", err)
		}

		// The sound is over: no panic, and ffplay does not start again.
		a.Pause(true)
		a.Pause(false)
		a.Seek(0.5)
		a.Stop()
		if pid, err := unix.Wait4(-1, nil, unix.WNOHANG, nil); !errors.Is(err, unix.ECHILD) {
			t.Fatalf("a control after the done report started a process: pid %d, err %v", pid, err)
		}
	})
}

// A seek during a pause: the position follows and the pause stays. The
// sound plays again from there, to its end.
func TestAudioSeekPaused(t *testing.T) {
	sound := testSound(t, tone)
	engines(t, func(t *testing.T) {
		a, h := start(t.Context(), t, sound, 0, 2)
		h.position(t, 0, 2*time.Second)
		a.Pause(true)
		a.Seek(0.9)
		// mpv gives 1.6 s there while paused: the place less its sound buffer.
		h.position(t, 1.5, 2*time.Second)
		// 0.7 s: a sound that played from 1.8 s would have ended.
		time.Sleep(700 * time.Millisecond)
		select {
		case <-h.done:
			t.Fatal("paused, the play ended after a seek")
		default:
		}
		if at := h.last(); at >= 1.9 {
			t.Fatalf("paused, the position went on to %g after a seek to 0.9 of 2 s", at)
		}
		a.Pause(false)
		if err := h.end(t, 3*time.Second); err != nil {
			t.Fatalf("done at the end of the sound: err %v, want nil", err)
		}
	})
}

// Stop ends the play: the done report comes with no error. From Stop on, a
// seek does not start the sound again.
func TestAudioStop(t *testing.T) {
	sound := testSound(t, tone)
	engines(t, func(t *testing.T) {
		a, h := start(t.Context(), t, sound, 0, 2)
		a.Stop()
		a.Seek(0.25)
		// 1 s: a sound that the seek started again would play 1.5 s more.
		if err := h.end(t, time.Second); err != nil {
			t.Fatalf("done after Stop: err %v, want nil", err)
		}
	})
}

// The end of ctx (ttyloom quits) kills the player, a paused one too: the
// done report comes with no error.
func TestAudioCtxEnd(t *testing.T) {
	sound := testSound(t, tone)
	engines(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		a, h := start(ctx, t, sound, 0, 2)
		h.position(t, 0, 2*time.Second)
		a.Pause(true) // ffplay is a stopped process then
		cancel()
		if err := h.end(t, 2*time.Second); err != nil {
			t.Fatalf("done after the end of ctx: err %v, want nil", err)
		}
	})
}

// A file name as a peer can give it, with "-" first, a space and an accent,
// in the current directory: each player takes it for the file, not for an
// option.
func TestAudioHostileName(t *testing.T) {
	b, err := os.ReadFile(testSound(t, tone))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(writeFile(t, "-x é.wav", b)))
	engines(t, func(t *testing.T) {
		a, h := start(t.Context(), t, "-x é.wav", 0, 2)
		h.position(t, 0, 2*time.Second)
		a.Stop()
		h.end(t, 2*time.Second)
	})
}

// fake puts a shell script in the place of a player (mpvBin or ffplayBin)
// and gives its path.
func fake(t *testing.T, bin *string, script string) string {
	t.Helper()
	p := writeFile(t, "player", []byte("#!/bin/sh\n"+script+"\n"))
	if err := os.Chmod(p, 0o700); err != nil {
		t.Fatal(err)
	}
	was := *bin
	*bin = p
	t.Cleanup(func() { *bin = was })
	return p
}

// The current directory is gone, so a relative name cannot be made absolute:
// StartAudio fails, and no player gets the name as it came. One that starts
// with "-" would be an option for ffplay.
func TestAudioNoCurrentDirectory(t *testing.T) {
	only(t, false, false)
	HaveMPV, HaveFFplay = true, true
	ran := map[string]string{"mpv": fake(t, &mpvBin, `: > "$0.ran"`), "ffplay": fake(t, &ffplayBin, `: > "$0.ran"`)}
	gone := t.TempDir()
	t.Chdir(gone)
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	a, fell, err := StartAudio(t.Context(), "-x.wav", 0, 2, listen(t).report)
	if a != nil {
		a.Stop()
	}
	if a != nil || fell != nil || err == nil {
		t.Fatalf("no current directory: %v, fell %v, err %v; want an error alone", a, fell, err)
	}
	for name, p := range ran {
		if _, err := os.Stat(p + ".ran"); err == nil {
			t.Errorf("no current directory: %s was started", name)
		}
	}
}

// A seek of ffplay whose new process does not start ends the sound there,
// with that error. When a next seek starts one before the sound has ended,
// the sound plays on, and its end has no error.
func TestAudioSeekStartsAgain(t *testing.T) {
	only(t, false, false)
	HaveFFplay = true
	// The first ffplay plays 5 s; the one a seek starts (-ss) ends at once.
	ffplay := fake(t, &ffplayBin, `case "$*" in *-ss*) exit 0 ;; esac; exec sleep 5`)
	h := listen(t)
	// The player waits in its first report: it cannot see its process end
	// before the two seeks are done.
	held, resume := make(chan struct{}), make(chan struct{})
	var first, free sync.Once
	t.Cleanup(func() { free.Do(func() { close(resume) }) })
	a, fell, err := StartAudio(t.Context(), "s.wav", 0, 2, func(pos float64, done bool, err error) {
		first.Do(func() {
			close(held)
			<-resume
		})
		h.report(pos, done, err)
	})
	if err != nil || fell != nil {
		t.Fatalf("StartAudio: err %v, fell %v", err, fell)
	}
	t.Cleanup(a.Stop)
	select {
	case <-held:
	case <-time.After(2 * time.Second):
		t.Fatal("no report in 2 s")
	}
	ffplayBin = filepath.Join(t.TempDir(), "gone")
	a.Seek(0.5) // ffplay is killed, and no other one starts
	ffplayBin = ffplay
	a.Seek(0.5) // this one starts
	free.Do(func() { close(resume) })
	if err := h.end(t, 2*time.Second); err != nil {
		t.Fatalf("done after a seek that started ffplay again: err %v, want nil", err)
	}
}

// A length that is not a number, without end or negative counts as no
// length: ffplay starts at the start of the sound, the position counts from
// there, and a seek starts no other ffplay.
func TestAudioBadLength(t *testing.T) {
	for _, c := range []struct {
		name string
		dur  float64
	}{{"not a number", math.NaN()}, {"without end", math.Inf(1)}, {"negative", -1}} {
		t.Run(c.name, func(t *testing.T) {
			only(t, false, false)
			HaveFFplay = true
			// Each ffplay notes its arguments, then plays for 1 s.
			ffplay := fake(t, &ffplayBin, `echo "$*" >> "$0.log"; exec sleep 1`)
			a, h := start(t.Context(), t, "s.wav", 0.5, c.dur)
			h.position(t, 0, 2*time.Second)
			a.Seek(0.9)
			if err := h.end(t, 3*time.Second); err != nil {
				t.Fatalf("done at the end of the sound: err %v, want nil", err)
			}
			if at := h.last(); !(at >= 0.9) { // counted from half of a length of -1 s, it would be 0.5
				t.Fatalf("the position at the end of 1 s of sound: %g, want 1 s", at)
			}
			log, _ := os.ReadFile(ffplay + ".log")
			if runs := strings.Split(strings.TrimSpace(string(log)), "\n"); len(runs) != 1 || strings.Contains(runs[0], "-ss") {
				t.Fatalf("ffplay ran with %q; want one run, and no -ss", runs)
			}
		})
	}
}

// mpv does not start: ffplay plays the sound, and fell says why. An mpv that
// would get a socket path too long for a socket is not started at all.
func TestAudioMPVFallsBack(t *testing.T) {
	sound := testSound(t, tone)
	for _, c := range []struct {
		name, script string
		long         bool // the runtime directory makes the socket path too long
	}{
		{"mpv exits with an error", "exit 1", false},
		{"mpv never opens its socket", "exec sleep 60", false},
		{"socket path too long", ": > \"$0.ran\"", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			only(t, false, true)
			HaveMPV = true
			mpv := fake(t, &mpvBin, c.script)
			if c.long {
				dir := filepath.Join(t.TempDir(), strings.Repeat("x", 100))
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("XDG_RUNTIME_DIR", dir)
			}
			h := listen(t)
			a, fell, err := StartAudio(t.Context(), sound, 0, 2, h.report)
			if err != nil || fell == nil {
				t.Fatalf("StartAudio: err %v, fell %v; want ffplay and the failure of mpv", err, fell)
			}
			h.position(t, 0, 2*time.Second)
			a.Stop()
			h.end(t, 2*time.Second)
			if _, err := os.Stat(mpv + ".ran"); c.long && err == nil {
				t.Fatalf("mpv was started with a socket path too long (%v)", fell)
			}
		})
	}
}

// The configuration of the user is read, and it does not change a play: a
// sound starts at the place asked, plays once, and ends. Each line of this
// mpv.conf would break that, and so would a position that the mpv of the
// user kept for the file.
func TestAudioMPVUserConfig(t *testing.T) {
	sound := testSound(t, tone)
	only(t, true, false)
	conf := filepath.Dir(writeFile(t, "mpv.conf", []byte(
		"pause=yes\nloop-file=inf\nloop-playlist=inf\nkeep-open=yes\nidle=yes\nsave-position-on-quit=yes\n")))
	mpvAudioArgs = []string{"--ao=null", "--config-dir=" + conf}
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state) // where mpv keeps the positions

	// pause would hold the sound at its start. loop-file would play it again,
	// keep-open would pause mpv at its end, idle would keep mpv there.
	a, h := start(t.Context(), t, sound, 0, 2)
	h.position(t, 0, 2*time.Second)
	a.Seek(0.9)
	if err := h.end(t, 3*time.Second); err != nil {
		t.Fatalf("done at the end of the sound: err %v, want nil", err)
	}

	// save-position-on-quit: a Stop that made mpv quit would keep the position.
	a, h = start(t.Context(), t, sound, 0, 2)
	h.position(t, 0, 2*time.Second)
	a.Stop()
	h.end(t, 2*time.Second)
	if kept, _ := os.ReadDir(state); len(kept) != 0 {
		t.Fatalf("after a play to the end and a play stopped, mpv kept a position: %v", kept)
	}

	// The mpv of the user plays the sound, quits in its middle and keeps the
	// position (the script that makes it quit needs Lua). A play does not
	// start there.
	quit := writeFile(t, "quit.lua", []byte(`mp.register_event("playback-restart", function() mp.command("quit") end)`))
	err := exec.Command(mpvBin, "--no-video", "--no-terminal", "--ao=null", "--config-dir="+t.TempDir(),
		"--save-position-on-quit", "--start=50%", "--script="+quit, sound).Run()
	if kept, _ := os.ReadDir(state); len(kept) == 0 {
		t.Skipf("this mpv kept no position (no Lua? err %v): nothing to resume from", err)
	}
	began := time.Now()
	a, h = start(t.Context(), t, sound, 0, 2)
	h.position(t, 0, 2*time.Second)
	if at, played := h.last(), time.Since(began).Seconds(); at > played+0.3 {
		t.Fatalf("played from the start, the position is %g after %g s: the sound started where mpv kept it", at, played)
	}
	a.Stop()
	h.end(t, 2*time.Second)
}

// The scripts of the user are not part of a play: mpv loads neither the one
// of its scripts directory nor the ones an mpv.conf names (scripts=, script=).
// Such a script can queue another file, or quit. Each one here writes a file
// when mpv loads it, which needs Lua.
func TestAudioMPVUserScripts(t *testing.T) {
	sound := testSound(t, tone)
	only(t, true, false)
	conf, marks := t.TempDir(), t.TempDir()
	script := func(dir, name string) string { // a script that says mpv loaded it
		p := filepath.Join(dir, name+".lua")
		if err := os.WriteFile(p, []byte(`io.open("`+filepath.Join(marks, name)+`", "w"):close()`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if err := os.Mkdir(filepath.Join(conf, "scripts"), 0o700); err != nil {
		t.Fatal(err)
	}
	script(filepath.Join(conf, "scripts"), "directory")
	lines := "scripts=" + script(t.TempDir(), "scripts") + "\nscript=" + script(t.TempDir(), "script") + "\n"
	if err := os.WriteFile(filepath.Join(conf, "mpv.conf"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir()) // nothing of mpv goes to the one of the user
	loaded := func() []string {
		var names []string
		ran, _ := os.ReadDir(marks)
		for _, f := range ran {
			names = append(names, f.Name())
			os.Remove(filepath.Join(marks, f.Name()))
		}
		return names
	}

	// The mpv of the user loads the three of them.
	err := exec.Command(mpvBin, "--no-video", "--no-terminal", "--ao=null", "--config-dir="+conf, "--length=0.1", sound).Run()
	if got := loaded(); len(got) != 3 {
		t.Skipf("this mpv loaded %v of the 3 scripts (no Lua? err %v): nothing to keep out", got, err)
	}

	mpvAudioArgs = []string{"--ao=null", "--config-dir=" + conf}
	a, h := start(t.Context(), t, sound, 0, 2)
	h.position(t, 0, 2*time.Second)
	a.Stop()
	h.end(t, 2*time.Second)
	if got := loaded(); len(got) != 0 {
		t.Fatalf("a play loaded the scripts of the user: %v", got)
	}
}

// The reading of the events of mpv stops at a line over 64 KB (here another
// program on the socket of mpv has it send one). mpv is told to quit then:
// the play ends, also with an mpv that stays when its file is over (idle).
func TestAudioMPVLongLine(t *testing.T) {
	sound := testSound(t, tone)
	only(t, true, false)
	mpvAudioArgs = append(mpvAudioArgs, "--idle=yes")
	_, h := start(t.Context(), t, sound, 0, 2)
	socks, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "*", "*"))
	if len(socks) != 1 {
		t.Fatalf("the socket of mpv: %v, want one file in the runtime directory", socks)
	}
	c, err := net.Dial("unix", socks[0])
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// mpv sends the message on to each program on its socket.
	if _, err := c.Write([]byte(`{"command":["script-message","` + strings.Repeat("x", 70_000) + `"]}` + "\n")); err != nil {
		t.Fatal(err)
	}
	if err := h.end(t, 3*time.Second); err != nil {
		t.Fatalf("done after a line of 70 KB: err %v, want nil", err)
	}
}

// A player that fails says so: its error comes with the done report (from
// StartAudio when mpv ends before its socket opens, with no ffplay).
func TestAudioPlayerFails(t *testing.T) {
	t.Run("mpv", func(t *testing.T) {
		only(t, true, false)
		h := listen(t)
		_, _, err := StartAudio(t.Context(), writeFile(t, "voice.ogg", []byte("not a sound\n")), 0, 2, h.report)
		if err == nil {
			err = h.end(t, 5*time.Second)
		}
		if err == nil {
			t.Fatal("mpv got a text file and gave no error")
		}
	})
	// ffplay exits with 0 for a file it cannot play: a script fails in its
	// place.
	t.Run("ffplay", func(t *testing.T) {
		only(t, false, true)
		fake(t, &ffplayBin, "exit 3")
		_, h := start(t.Context(), t, testSound(t, tone), 0, 2)
		if err := h.end(t, 2*time.Second); err == nil {
			t.Fatal("ffplay ended with the status 3 and the done report has no error")
		}
	})
}

// Neither mpv nor ffplay: ErrNoPlayer, and no sound.
func TestAudioNoPlayer(t *testing.T) {
	only(t, false, false)
	a, fell, err := StartAudio(t.Context(), "s.wav", 0, 2, func(float64, bool, error) {})
	if a != nil || fell != nil || !errors.Is(err, ErrNoPlayer) {
		t.Fatalf("no player: %v, fell %v, err %v; want ErrNoPlayer alone", a, fell, err)
	}
}

// A playlist sent as a sound, in the format of mpv (EDL) or of ffmpeg (HLS):
// neither player fetches the URL it lists.
func TestAudioDoesNotFollowNetworkPlaylist(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	url := srv.URL + "/segment.ts\n"
	lists := []string{
		writeFile(t, "voice.edl", []byte("# mpv EDL v0\n"+url)),
		writeFile(t, "voice.m3u8", []byte("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\n"+url+"#EXT-X-ENDLIST\n")),
	}
	engines(t, func(t *testing.T) {
		requests.Store(0)
		for _, list := range lists {
			h := listen(t)
			// mpv fails at once or reports the file it cannot play; ffplay ends.
			if _, _, err := StartAudio(t.Context(), list, 0, 1, h.report); err == nil {
				h.end(t, 5*time.Second)
			}
			if n := requests.Load(); n != 0 {
				t.Fatalf("%s: the player made %d network requests", filepath.Base(list), n)
			}
		}
	})
}
