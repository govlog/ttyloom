package media

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

// testSound writes the lavfi audio source src as a 16-bit WAV and gives its
// path.
func testSound(t *testing.T, src string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.wav")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", src, "-c:a", "pcm_s16le", p).CombinedOutput(); err != nil {
		t.Skipf("generation: %v %s", err, out)
	}
	return p
}

// 1 s of silence then 1 s of a tone: 100 points, 0 in the silence, near 31
// in the tone, and the length of the sound.
func TestWaveform(t *testing.T) {
	if !HaveFFmpeg {
		t.Skip("ffmpeg not available")
	}
	wave, dur, err := Waveform(context.Background(), testSound(t, "aevalsrc=if(lt(t\\,1)\\,0\\,sin(2*PI*440*t)):s=8000:d=2"))
	if err != nil || len(wave) != 100 {
		t.Fatalf("%d points, err %v; want 100", len(wave), err)
	}
	if dur < 1.9 || dur > 2.1 {
		t.Errorf("length %g s, want 2", dur)
	}
	if slices.Max(wave[:45]) != 0 || slices.Min(wave[55:]) < 25 || slices.Max(wave) != 31 {
		t.Errorf("%v: want 0 in the silence, 25 and more in the tone, 31 at the top", wave)
	}
}

// A file with no sound in it gives an error and no waveform.
func TestWaveformNotAudio(t *testing.T) {
	if !HaveFFmpeg {
		t.Skip("ffmpeg not available")
	}
	if wave, _, err := Waveform(context.Background(), writeFile(t, "a.txt", []byte("not a sound\n"))); err == nil || wave != nil {
		t.Fatalf("text file: %v, err %v; want an error and no waveform", wave, err)
	}
}

// The highest peak is 31 whatever the level: a quiet voice fills the
// waveform. A silent sound has no peak: every point is 0.
func TestWaveformNormalized(t *testing.T) {
	if !HaveFFmpeg {
		t.Skip("ffmpeg not available")
	}
	for _, c := range []struct {
		what, src string
		top       byte
	}{
		{"quiet tone", "aevalsrc=0.05*sin(2*PI*440*t):s=8000:d=1", 31},
		{"silence", "aevalsrc=0:s=8000:d=1", 0},
	} {
		wave, _, err := Waveform(context.Background(), testSound(t, c.src))
		if err != nil || len(wave) != 100 || slices.Max(wave) != c.top {
			t.Errorf("%s: %v, err %v; want 100 points, %d at the top", c.what, wave, err, c.top)
		}
	}
}

// A sound over 30 min gives the waveform and the length of its first 30 min:
// ffmpeg is stopped there, and no process is left behind.
func TestWaveformStopsAt30Min(t *testing.T) {
	if !HaveFFmpeg {
		t.Skip("ffmpeg not available")
	}
	wave, dur, err := Waveform(context.Background(), testSound(t, "aevalsrc=0:s=4000:d=1860"))
	if err != nil || len(wave) != 100 || dur != 1800 {
		t.Fatalf("31 min of sound: %d points of %g s, err %v; want 100 points of 1800 s", len(wave), dur, err)
	}
	// ECHILD: no child at all, neither an ffmpeg that still runs nor one
	// that ended and was not reaped (a zombie). The tests of this package
	// run one at a time: no other test has a child now.
	if pid, err := unix.Wait4(-1, nil, unix.WNOHANG, nil); !errors.Is(err, unix.ECHILD) {
		t.Fatalf("a process is left: pid %d, err %v", pid, err)
	}
}
