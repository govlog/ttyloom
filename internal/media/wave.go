package media

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"strconv"
	"time"

	"github.com/govlog/ttyloom/internal/i18n"
)

const (
	// wavePoints : the points of a waveform, as many as Telegram sends with
	// a voice message.
	wavePoints = 100
	// waveRate : samples a second of the sound ffmpeg gives for it, mono,
	// 16-bit.
	waveRate = 4000
	// maxWave : bytes of that sound read at most: 30 min.
	// ponytail: a longer file gets the waveform and the length of its first
	// 30 min, and its 14.4 MB stay in memory while the peaks are taken.
	// Peaks taken as the sound comes would lift both limits.
	maxWave = 30 * 60 * waveRate * 2
)

// Waveform gives the waveform of the sound of the file at path: wavePoints
// values from 0 to 31, the peak of each equal slice of the sound, the
// highest at 31. dur is the length of the sound in seconds. The file comes
// from a peer and nobody asked for the decode: ffmpeg runs in the sandbox.
func Waveform(ctx context.Context, path string) (wave []byte, dur float64, err error) {
	if !HaveFFmpeg {
		return nil, 0, errors.New(i18n.T("ffmpeg_absent"))
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute) // as in loadVideo: a decode that never ends stops there
	defer cancel()
	// file and pipe only, as for a video: a playlist sent as a sound fetches
	// no URL.
	cmd := ffCmd(ctx, path, "ffmpeg", "-v", "error", "-protocol_whitelist", "file,pipe", "-i", path,
		"-map", "0:a:0", "-ac", "1", "-ar", strconv.Itoa(waveRate), "-f", "s16le", "-")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, 0, err
	}
	if err := cmd.Start(); err != nil {
		return nil, 0, err
	}
	pcm, err := io.ReadAll(io.LimitReader(stdout, maxWave))
	cmd.Process.Kill() // at the limit ffmpeg still writes: it does not stay stuck on the pipe
	cmd.Wait()
	if ctx.Err() != nil {
		return nil, 0, ctx.Err() // cancelled or too long: no waveform of a part
	}
	if err != nil {
		return nil, 0, err
	}
	n := len(pcm) / 2
	if n == 0 {
		return nil, 0, errors.New(i18n.T("ffmpeg_no_frame"))
	}
	peaks := make([]int, wavePoints)
	for i := range peaks {
		lo := i * n / wavePoints
		hi := max((i+1)*n/wavePoints, lo+1) // one sample at least: a sound of fewer samples than points
		for k := lo; k < hi; k++ {
			s := int(int16(binary.LittleEndian.Uint16(pcm[2*k:])))
			peaks[i] = max(peaks[i], s, -s)
		}
	}
	top := max(slices.Max(peaks), 1) // silence: every point 0
	wave = make([]byte, wavePoints)
	for i, p := range peaks {
		wave[i] = byte(p * 31 / top)
	}
	return wave, float64(n) / waveRate, nil
}
