package media

// The sound of a voice message or of an audio file. mpv plays it, driven
// through its JSON IPC socket; ffplay does when there is no mpv or when mpv
// does not start. Both run outside the sandbox of ffmpeg, as mpv does for a
// video: the user asked for the sound (sandbox.go). Neither gets the
// terminal: their stdin, stdout and stderr stay unset, so /dev/null.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Audio is a sound that plays. One goroutine calls its methods, the one that
// started it. After the done report they do nothing.
type Audio interface {
	Pause(on bool)
	Seek(frac float64) // 0..1 of the length
	Stop()             // the report then sees done with a nil error
}

// Report is called from a goroutine of the player: the position in seconds,
// at most 4 times a second, then once with done (err nil after an end, a
// Stop or the end of ctx; the error of the player otherwise). pos is then
// the last position known. The player is gone at the done report: its
// process was waited.
type Report func(pos float64, done bool, err error)

// ErrNoPlayer : neither mpv nor ffplay is installed.
var ErrNoPlayer = errors.New("no audio player: mpv or ffplay")

// Seams of the tests: the two programs, and what makes them silent there.
var (
	mpvBin       = "mpv"
	ffplayBin    = "ffplay"
	mpvAudioArgs []string // more arguments for mpv
	ffplayEnv    []string // more environment for ffplay
)

const (
	// reportEvery : the least time between two position reports.
	reportEvery = 250 * time.Millisecond
	// mpvStart : the time mpv has to open its socket.
	mpvStart = 3 * time.Second
	// maxSock : bytes a socket path stays under. sun_path holds 108, and mpv
	// plays on with no socket when its path does not fit.
	maxSock = 100
)

// StartAudio plays path from the fraction from (0..1) of its length. dur
// (seconds, 0 = unknown) serves ffplay, which seeks in seconds. mpv first;
// when mpv fails to start, ffplay, and fell says why mpv failed. ErrNoPlayer
// with neither. It returns when mpv has opened its socket (40 ms as measured,
// mpvStart at most): the caller waits that long.
func StartAudio(ctx context.Context, path string, from, dur float64, report Report) (a Audio, fell error, err error) {
	// The name comes from a peer. A relative one that starts with "-" is an
	// option for ffplay, even after -i: no player gets a name that cannot be
	// made absolute (the current directory is gone).
	if path, err = filepath.Abs(path); err != nil {
		return nil, nil, err
	}
	from = frac01(from)
	if HaveMPV {
		m, err := startMPV(ctx, path, from, report)
		if err == nil {
			return m, nil, nil
		}
		if !HaveFFplay {
			return nil, nil, fmt.Errorf("mpv: %w", err)
		}
		fell = err
	}
	if !HaveFFplay {
		return nil, nil, ErrNoPlayer
	}
	f, err := startFFplay(ctx, path, from, dur, report)
	if err != nil {
		return nil, fell, err
	}
	return f, fell, nil
}

// frac01 bounds a fraction of the length to 0..1. Not a number: 0.
func frac01(f float64) float64 {
	if math.IsNaN(f) || f < 0 {
		return 0
	}
	return min(f, 1)
}

// proc is a process that runs. exited closes once it has ended and was
// waited; err is then what Wait gave.
type proc struct {
	cmd    *exec.Cmd
	exited chan struct{}
	err    error
}

// play is what mpv and ffplay share: the process that plays, the reports and
// the end.
type play struct {
	ctx    context.Context
	name   string // of the program, for the error of the done report
	report Report
	all    sync.WaitGroup // the processes started: all are waited before done

	mu      sync.Mutex
	proc    *proc // the one that plays; ffplay gets a new one at each seek
	over    bool  // its last process has ended
	stopped bool  // Stop was called
	fail    error // the error of the done report, before the exit status
}

// run starts cmd. Its stdin, stdout and stderr are not set: /dev/null, never
// the terminal.
func (p *play) run(cmd *exec.Cmd) (*proc, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pr := &proc{cmd: cmd, exited: make(chan struct{})}
	p.all.Go(func() {
		pr.err = cmd.Wait()
		close(pr.exited)
	})
	return pr, nil
}

// dead : Stop was called or the sound has ended: the controls do nothing. mu
// is held.
func (p *play) dead() bool { return p.stopped || p.over }

// Stop kills the player: the done report follows, with no error. A kill and
// not the quit command of mpv: it needs no answer from a player that hangs,
// and an mpv told to keep the position at each quit (save-position-on-quit)
// writes nothing.
func (p *play) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.dead() {
		p.stopped = true
		p.proc.cmd.Process.Kill()
	}
}

// watch reports the position pos gives, each time it changed and reportEvery
// apart at least, until the process that plays has ended. Every process
// started was waited then.
func (p *play) watch(pos func() float64) {
	last := pos()
	for {
		p.mu.Lock()
		cur := p.proc
		p.mu.Unlock()
		select {
		case <-cur.exited:
			p.mu.Lock()
			p.over = p.proc == cur // not the same: a seek of ffplay, its next process plays
			over := p.over
			p.mu.Unlock()
			if over {
				p.all.Wait()
				return
			}
		case <-time.After(reportEvery):
			if at := pos(); at != last {
				last = at
				p.report(at, false, nil)
			}
		}
	}
}

// finish sends the done report, after watch. An error is one of the player
// only: not the end of the sound, and not our kills (Stop, the end of ctx).
func (p *play) finish(pos float64) {
	p.mu.Lock()
	err := p.fail
	if err == nil {
		err = p.proc.err
	}
	if p.stopped || p.ctx.Err() != nil {
		err = nil
	}
	p.mu.Unlock()
	if err != nil {
		err = fmt.Errorf("%s: %w", p.name, err)
	}
	p.report(pos, true, err)
}

// mpvAudio is a sound that mpv plays.
type mpvAudio struct {
	play
	conn net.Conn      // its IPC socket
	read chan struct{} // closed when readEvents has ended
	pos  float64       // its last time-pos, under mu
}

// startMPV plays path with mpv from the fraction from of its length. An
// error: mpv did not start, and nothing of it is left.
func startMPV(ctx context.Context, path string, from float64, report Report) (*mpvAudio, error) {
	dir, err := sockDir()
	if err != nil {
		return nil, err
	}
	m := &mpvAudio{play: play{ctx: ctx, name: "mpv", report: report}, read: make(chan struct{})}
	if err := m.start(filepath.Join(dir, "sock"), path, from); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	m.send("observe_property", 1, "time-pos")
	go m.readEvents()
	go func() {
		m.watch(m.position)
		// mpv is gone: its last lines are in the socket, then its end. The
		// deadline is for a socket that another process would still hold.
		m.conn.SetDeadline(time.Now().Add(time.Second))
		<-m.read
		m.conn.Close()
		os.RemoveAll(dir)
		m.finish(m.position())
	}()
	return m, nil
}

// sockDir makes the directory of the socket of mpv, for the user alone
// (0700): in the runtime directory when there is one that takes it, in the
// temporary directory otherwise.
func sockDir() (string, error) {
	if base := os.Getenv("XDG_RUNTIME_DIR"); base != "" {
		if dir, err := os.MkdirTemp(base, "ttyloom-audio-"); err == nil {
			return dir, nil
		}
	}
	return os.MkdirTemp("", "ttyloom-audio-")
}

// start runs mpv and connects to its socket, which mpv opens before the
// file. The file comes from the network: lavf and no nested open, as for a
// video (MPV). The configuration of the user stays read, the sound output is
// chosen there; the command line says what a play needs whatever is in it:
// no window, a start at the place asked (not paused, and not where mpv kept
// a position for the file), one play (no loop), and an exit at the end of
// the file (keep-open pauses there for ever). The scripts of the user are
// not loaded, as one of them could queue the other sounds of the directory:
// not the ones of the scripts directory of mpv (load-scripts), nor the ones
// mpv.conf names (scripts-clr empties that list, after mpv.conf is read).
func (m *mpvAudio) start(sock, path string, from float64) error {
	if len(sock) >= maxSock {
		return fmt.Errorf("socket path of %d bytes, %d at most: %s", len(sock), maxSock-1, sock)
	}
	args := []string{"--no-video", "--force-window=no", "--no-terminal", "--really-quiet", "--demuxer=lavf",
		"--access-references=no", "--keep-open=no", "--pause=no", "--loop-file=no", "--loop-playlist=no",
		"--resume-playback=no", "--load-scripts=no", "--scripts-clr", "--input-ipc-server=" + sock}
	if from > 0 {
		args = append(args, "--start="+strconv.FormatFloat(from*100, 'f', -1, 64)+"%")
	}
	args = append(append(args, mpvAudioArgs...), "--", path)
	pr, err := m.run(exec.CommandContext(m.ctx, mpvBin, args...))
	if err != nil {
		return err
	}
	for end := time.Now().Add(mpvStart); ; {
		if m.conn, err = net.Dial("unix", sock); err == nil {
			m.proc = pr
			return nil
		}
		select {
		case <-pr.exited:
			return fmt.Errorf("ended before its socket opened: %v", pr.err)
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(end) {
			pr.cmd.Process.Kill()
			<-pr.exited
			return fmt.Errorf("no socket after %v", mpvStart)
		}
	}
}

// send gives mpv one command. An error is the end of mpv: its process tells.
func (m *mpvAudio) send(command ...any) {
	b, _ := json.Marshal(map[string]any{"command": command})
	m.conn.Write(append(b, '\n'))
}

// readEvents takes from the events of mpv the position, then the end of the
// file: an error there is the one of the done report. The sound is this one
// file: mpv is told to quit at its end, for an mpv that would stay (idle) or
// that a script gave a next file. mpv plays the end of its sound buffer
// before it goes. mpv is told to quit also when the reading stops before
// that end: nothing would see the end of the file then, and an mpv that
// stays would hold the play for ever. To an mpv that is gone, the command
// goes nowhere.
// ponytail: a line over 64 KB ends the reading (bufio.Scanner): the sound
// stops there, with no error. mpv has no such line for a sound; read with a
// bufio.Reader and drop the long lines if one ever comes.
func (m *mpvAudio) readEvents() {
	defer close(m.read)
	defer m.send("quit")
	for sc := bufio.NewScanner(m.conn); sc.Scan(); {
		var ev struct {
			Event, Name, Reason string
			Data                *float64
			FileError           string `json:"file_error"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue // an answer or an event with other data: not ours
		}
		switch {
		case ev.Event == "property-change" && ev.Name == "time-pos" && ev.Data != nil:
			m.mu.Lock()
			m.pos = *ev.Data
			m.mu.Unlock()
		case ev.Event == "end-file":
			if ev.Reason == "error" && ev.FileError != "" {
				m.mu.Lock()
				m.fail = errors.New(ev.FileError)
				m.mu.Unlock()
			}
			return
		}
	}
}

func (m *mpvAudio) position() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pos
}

func (m *mpvAudio) Pause(on bool) { m.send("set_property", "pause", on) }

// Seek goes by percent: the length the network gave may differ from the one
// of the file.
func (m *mpvAudio) Seek(frac float64) { m.send("seek", frac01(frac)*100, "absolute-percent") }

// ffplayAudio is a sound that ffplay plays. ffplay has no control channel:
// a pause stops its process, a seek starts another one, and the position is
// the one of a clock.
type ffplayAudio struct {
	play
	path   string
	dur    float64   // length of the sound in seconds; 0: not known, no seek
	base   float64   // position at the last start, seek or pause; under mu, as the next two
	since  time.Time // ... when it played from there
	paused bool
}

// startFFplay plays path with ffplay from the fraction from of dur. A dur
// that is no length (negative, not a number, without end) is 0: not known.
func startFFplay(ctx context.Context, path string, from, dur float64, report Report) (*ffplayAudio, error) {
	if !(dur > 0) || math.IsInf(dur, 1) {
		dur = 0
	}
	f := &ffplayAudio{play: play{ctx: ctx, name: "ffplay", report: report}, path: path, dur: dur}
	if err := f.start(from * f.dur); err != nil {
		return nil, err
	}
	go func() {
		f.watch(f.position)
		f.finish(f.position())
	}()
	return f, nil
}

// start runs ffplay from at seconds; it is the process that plays then. mu
// is held, but for the first one.
// ponytail: ffplay exits with 0 for a file it cannot play: the done report
// comes at once, with no error.
func (f *ffplayAudio) start(at float64) error {
	args := []string{"-nodisp", "-autoexit", "-loglevel", "quiet"}
	if at > 0 {
		args = append(args, "-ss", strconv.FormatFloat(at, 'f', 3, 64))
	}
	cmd := exec.CommandContext(f.ctx, ffplayBin, append(args, "-i", f.path)...)
	cmd.Env = append(os.Environ(), ffplayEnv...)
	pr, err := f.run(cmd)
	if err != nil {
		return err
	}
	f.proc, f.base, f.since = pr, at, time.Now()
	if f.paused {
		pr.cmd.Process.Signal(syscall.SIGSTOP)
	}
	return nil
}

// at gives the position: where the last start, seek or pause was, and the
// time played since. mu is held.
func (f *ffplayAudio) at() float64 {
	if f.paused {
		return f.base
	}
	return f.base + time.Since(f.since).Seconds()
}

func (f *ffplayAudio) position() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at()
}

func (f *ffplayAudio) Pause(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dead() || on == f.paused {
		return
	}
	sig := syscall.SIGCONT
	if on {
		f.base, sig = f.at(), syscall.SIGSTOP
	}
	f.paused, f.since = on, time.Now()
	f.proc.cmd.Process.Signal(sig)
}

// Seek kills ffplay and starts it again at the place asked. The killed
// process is not the one that plays any more: its end is not the end of the
// sound. No seek without the length.
func (f *ffplayAudio) Seek(frac float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dead() || f.dur <= 0 {
		return
	}
	f.proc.cmd.Process.Kill()
	// An error: the killed process stays the one that plays, and the sound
	// ends there with that error. None: the error of a seek before, whose
	// end the sound did not reach, counts no more.
	f.fail = f.start(frac01(frac) * f.dur)
}
