package ui

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"weak"

	"github.com/govlog/ttyloom/internal/config"
	"github.com/govlog/ttyloom/internal/media"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
	"github.com/govlog/ttyloom/internal/term"
)

// TestLoadDeferredUntilCell : in kitty mode, as long as the cell size is
// unknown (first startup in a fresh window: neither the CSI 16 t answer nor
// the TIOCGWINSZ pixels), decoding is deferred. A decode into a 0x0 box
// would give a zero-line image block, never placed, that redecode — which
// runs on placement — would never catch up on; and the media must also not
// end up in permanent failure.
func TestLoadDeferredUntilCell(t *testing.T) {
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{Separator: true},
		events: make(chan model.Event, 4), images: "kitty", ctx: context.Background(),
		t: &term.Term{Cols: 80, Rows: 24, Kitty: true}}
	md := &model.Media{Kind: model.MediaPhoto, Path: "/nonexistent.png", Mime: "image/png",
		State: model.MediaLoading}

	u.loadFrames(md, 100, 100, 1, 0)
	select {
	case ev := <-u.events:
		t.Fatalf("unknown cell: decode launched (%+v)", ev)
	case <-time.After(50 * time.Millisecond):
	}
	if md.State != model.MediaLoading || md.Want != 0 || md.CellW != 0 {
		t.Fatalf("unknown cell: state %v, want %d, cell %dx%d", md.State, md.Want, md.CellW, md.CellH)
	}

	// The cell arrives (first resize): decoding starts.
	u.t.CellW, u.t.CellH = 9, 18
	u.loadFrames(md, 100, 100, 1, 0)
	if md.Want != 1 || md.CellW != 9 || md.CellH != 18 {
		t.Fatalf("known cell: want %d, cell %dx%d", md.Want, md.CellW, md.CellH)
	}
	select {
	case <-u.events:
	case <-time.After(2 * time.Second):
		t.Fatal("known cell: no evFrames")
	}
}

// TestResolveImagesWaitsForCell : the half-block fallback caused only by the
// unknown cell is flagged (cellWait); the main loop resumes the wanted mode
// on the first resize that carries the cell.
func TestResolveImagesWaitsForCell(t *testing.T) {
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{},
		t: &term.Term{Cols: 80, Rows: 24, Kitty: true}}
	if got := u.resolveImages("auto"); got != "halfblock" || !u.cellWait {
		t.Fatalf("unknown cell: mode %q, cellWait %v", got, u.cellWait)
	}
	u.t.CellW, u.t.CellH = 9, 18
	if got := u.resolveImages("auto"); got != "kitty" || u.cellWait {
		t.Fatalf("known cell: mode %q, cellWait %v", got, u.cellWait)
	}
	// Terminal without kitty graphics: nothing to wait for, the fallback is permanent.
	u.t.Kitty, u.t.CellW, u.t.CellH = false, 0, 0
	if got := u.resolveImages("auto"); got != "halfblock" || u.cellWait {
		t.Fatalf("without kitty: mode %q, cellWait %v", got, u.cellWait)
	}
}

// TestVideoFrameCount : a download decodes one frame — the thumbnail — for a
// still image as well as for a video, whatever the video mode; only a video
// being played takes video_inline_frames, and a GIF its whole length.
func TestVideoFrameCount(t *testing.T) {
	u := &UI{cfg: &config.Config{VideoFrames: 42}}
	vid := &model.Media{Kind: model.MediaVideo}
	gif := &model.Media{Kind: model.MediaGIF}
	pic := &model.Media{Kind: model.MediaPhoto}
	for _, mode := range []string{"show", "hidden", "autoplay", ""} {
		u.cfg.Video = mode
		if got := u.frameCount(vid); got != 1 {
			t.Errorf("video=%q: %d frames", mode, got)
		}
	}
	playing := &model.Media{Kind: model.MediaVideo, Want: 42}
	if got := u.frameCount(playing); got != 42 {
		t.Errorf("video being played: %d frames, want video_inline_frames", got)
	}
	if got := u.frameCount(gif); got != 100 {
		t.Errorf("GIF at %d frames", got)
	}
	if got := u.frameCount(pic); got != 1 {
		t.Errorf("photo at %d frames", got)
	}
}

// TestAutoplayGatedOnDisplay : video = autoplay used to decode EVERY video
// that came in — window hidden, or message far above the view included — and
// held the whole clip in memory for nothing. The download now decodes the
// first frame only; the whole length is asked when the message shows.
func TestAutoplayGatedOnDisplay(t *testing.T) {
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{Video: "autoplay", VideoFrames: 8},
		events: make(chan model.Event, 8), images: "halfblock", ctx: context.Background(),
		t: &term.Term{Cols: 80, Rows: 24}}
	md := &model.Media{Kind: model.MediaVideo, Mime: "video/mp4", Loc: "loc", State: model.MediaLoading}

	u.downloaded(model.EvDownloaded{Media: md, Path: "/nonexistent.mp4"})

	if md.Want != 1 {
		t.Fatalf("window not shown: %d frames asked, want the first one only", md.Want)
	}

	// The line reaches the screen: the whole clip is asked for.
	md.State, md.Frames, md.Want = model.MediaReady, [][]byte{{0}}, 0
	u.autoplay(&Item{Msg: &model.Msg{ID: 1, Media: md}})
	if md.Want != 8 {
		t.Fatalf("line shown: %d frames asked, want video_inline_frames", md.Want)
	}
}

// TestGifDecodedWhenShown : a GIF downloaded off the screen — the last 100
// messages of a window load when it opens — decodes when its line shows, not
// at once: up to 100 frames for nobody, the two decode slots busy meanwhile.
// A photo still decodes at once.
func TestGifDecodedWhenShown(t *testing.T) {
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{}, ctx: context.Background(),
		events: make(chan model.Event, 4), images: "halfblock", t: &term.Term{Cols: 80, Rows: 24}}
	gif := &model.Media{Kind: model.MediaGIF, Loc: 1, Mime: "image/gif", State: model.MediaLoading}
	pic := &model.Media{Kind: model.MediaPhoto, Loc: 2, Mime: "image/png", State: model.MediaLoading}
	u.downloaded(model.EvDownloaded{Media: gif, Path: "/nonexistent.gif"})
	u.downloaded(model.EvDownloaded{Media: pic, Path: "/nonexistent.png"})
	if gif.Want != 0 || pic.Want != 1 {
		t.Fatalf("off the screen: GIF %d frames asked, photo %d; want 0 and 1", gif.Want, pic.Want)
	}
	u.showItem(&Item{Msg: &model.Msg{ID: 1, Media: gif}})
	if gif.Want != 100 || gif.State != model.MediaLoading {
		t.Fatalf("line shown: %d frames asked, state %v; want 100, loading", gif.Want, gif.State)
	}
}

// TestDecodeCancelledOnStop : a decoding in flight ran to its end whatever
// happened — "s" pressed, window closed, media freed — and its ffmpeg kept
// going with it. Stopping now cancels it, and the result that comes back
// late lands on nothing.
func TestDecodeCancelledOnStop(t *testing.T) {
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{VideoFrames: 8},
		ctx: context.Background(), events: make(chan model.Event, 4), images: "halfblock",
		t: &term.Term{Cols: 80, Rows: 24}}
	md := &model.Media{Kind: model.MediaVideo, Path: "/nonexistent.mp4", Mime: "video/mp4",
		State: model.MediaLoading}

	u.loadFrames(md, 100, 100, 8, 0)
	u.stopVideo(md) // key "s": nobody waits for these frames any more

	if md.Want != 0 {
		t.Fatalf("stopped: %d frames still asked", md.Want)
	}
	select {
	case e := <-u.events: // the goroutine gave up and reported
		u.framesLoaded(e.(evFrames))
	case <-time.After(2 * time.Second):
		t.Fatal("the decoding goroutine did not end")
	}
	if md.State != model.MediaLoading || len(md.Frames) != 0 {
		t.Fatalf("a cancelled decoding landed: state %v, %d frames", md.State, len(md.Frames))
	}
}

// TestDecodedFramesLand : the plain path — a decoding that goes to its end
// hands its frames to the media. It guards the cancellation from cutting the
// branch it sits on: the context of a decoding must stay alive until the UI
// loop has taken the result.
func TestDecodedFramesLand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "img.png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{},
		events: make(chan model.Event, 4), images: "halfblock", ctx: context.Background(),
		t: &term.Term{Cols: 80, Rows: 24}}
	md := &model.Media{Kind: model.MediaPhoto, Path: path, Mime: "image/png", State: model.MediaLoading}

	u.loadFrames(md, 100, 100, 1, 0)
	select {
	case e := <-u.events:
		u.framesLoaded(e.(evFrames))
	case <-time.After(2 * time.Second):
		t.Fatal("no evFrames")
	}

	if md.State != model.MediaReady || len(md.Frames) != 1 {
		t.Fatalf("state %v, %d frames", md.State, len(md.Frames))
	}
	if len(u.decodes) != 0 {
		t.Fatalf("%d decoding(s) still tracked once over", len(u.decodes))
	}
}

// greyPNG writes a black greyscale PNG of w x h px and gives its path. The
// chunks are made here: png.Encode takes seconds under -race at that size.
func greyPNG(t *testing.T, w, h int) string {
	t.Helper()
	var idat bytes.Buffer
	z, _ := zlib.NewWriterLevel(&idat, zlib.BestSpeed)
	rows := make([]byte, (1+w)*max(1, (1<<20)/(1+w))) // rows of filter byte 0 and black pixels
	for y := 0; y < h; y += len(rows) / (1 + w) {
		z.Write(rows[:min(len(rows)/(1+w), h-y)*(1+w)])
	}
	z.Close()
	ihdr := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32([]byte("IHDR"), uint32(w)), uint32(h))
	b := []byte("\x89PNG\r\n\x1a\n")
	for _, c := range [][]byte{append(ihdr, 8, 0, 0, 0, 0), append([]byte("IDAT"), idat.Bytes()...), []byte("IEND")} {
		b = binary.BigEndian.AppendUint32(b, uint32(len(c)-4))
		b = binary.BigEndian.AppendUint32(append(b, c...), crc32.ChecksumIEEE(c))
	}
	p := filepath.Join(t.TempDir(), "flat.png")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPreviewShowsRefusedImage : a picture out of proportion with its file
// (36 Mpx in 36 KB) is not decoded by itself, and its label says why; the
// preview, which the user asks for, shows it.
func TestPreviewShowsRefusedImage(t *testing.T) {
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{}, ctx: context.Background(),
		events: make(chan model.Event, 4), images: "halfblock", t: &term.Term{Cols: 80, Rows: 24}}
	md := &model.Media{Kind: model.MediaPhoto, Loc: 1, Path: greyPNG(t, 6000, 6000), Mime: "image/png", State: model.MediaLoading}
	m := &model.Msg{Net: netTelegram, ChatID: 1, ID: 1, Media: md}
	u.ws.New(false).Upsert(m)
	next := func() {
		select {
		case e := <-u.events:
			u.framesLoaded(e.(evFrames))
		case <-time.After(10 * time.Second):
			t.Fatal("no decoding result")
		}
	}
	u.decodeFor(md) // its line
	next()
	if md.State != model.MediaFailed || !strings.Contains(md.Err, "6000x6000") {
		t.Fatalf("line: state %v, error %q; want failed, with the size", md.State, md.Err)
	}
	u.openViewer(m) // v, or a click
	next()
	if v := u.viewer.md; v.State != model.MediaReady || len(v.Frames) != 1 {
		t.Fatalf("preview: state %v, %d frames, error %q; want the picture", v.State, len(v.Frames), v.Err)
	}
}

// TestStopThenPlayRedecodes : "s" during a decoding cancels it and used to
// leave the last partial batch of frames in place. render.Playing stayed true
// (more than one frame), so "l" only flipped Paused and looped a truncated
// clip for ever, where the decoding used to run to its end. Stopping now keeps
// one frame at most, and "l" decodes again.
func TestStopThenPlayRedecodes(t *testing.T) {
	if !media.HaveFFmpeg {
		t.Skip("ffmpeg absent")
	}
	defer func(h bool) { media.HaveMPV = h }(media.HaveMPV)
	media.HaveMPV = false // the inline play is the one under test
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{VideoFrames: 8},
		ctx: context.Background(), events: make(chan model.Event, 8), images: "halfblock",
		t: &term.Term{Cols: 80, Rows: 24}}
	md := &model.Media{Kind: model.MediaVideo, Path: "/nonexistent.mp4", Mime: "video/mp4",
		State: model.MediaReady, Frames: [][]byte{{1}, {2}, {3}}} // partial batch already landed

	u.loadFrames(md, 100, 100, 8, 0) // decoding running
	u.stopVideo(md)                  // key "s"

	if len(md.Frames) != 1 {
		t.Fatalf("stopped: %d frames kept, want the first one only", len(md.Frames))
	}
	u.playPause(md, 100, 100, 0) // key "l"
	if md.Want != 8 {
		t.Fatalf("play again: %d frames asked, want video_inline_frames", md.Want)
	}
}

// TestMPVFailureFallsBackInline : "l" on a video hands the terminal to mpv;
// when mpv ends, the terminal comes back. Only a real failure (exit 2: a file
// it cannot read, exit 1: an old mpv) leaves the play to the ffmpeg frames —
// "q" (exit 0) and Ctrl+C (exit 4) are the user quitting.
func TestMPVFailureFallsBackInline(t *testing.T) {
	if !media.HaveFFmpeg {
		t.Skip("ffmpeg absent")
	}
	defer func(h bool, p func(context.Context, string, media.Screen) *exec.Cmd) { media.HaveMPV, player = h, p }(media.HaveMPV, player)
	media.HaveMPV = true
	for _, tc := range []struct {
		exit     int
		fallback bool
	}{{0, false}, {4, false}, {1, true}, {2, true}} {
		player = func(ctx context.Context, _ string, _ media.Screen) *exec.Cmd {
			return exec.CommandContext(ctx, "sh", "-c", fmt.Sprintf("exit %d", tc.exit))
		}
		var out bytes.Buffer
		u := &UI{ws: NewWindows(), agg: &Window{}, debug: &Window{}, cfg: &config.Config{VideoFrames: 8},
			ctx: context.Background(), events: make(chan model.Event, 8), images: "kitty",
			t: term.NewOffscreen(&out, 80, 24)}
		u.t.Kitty, u.t.CellW, u.t.CellH = true, 10, 20
		md := &model.Media{Kind: model.MediaVideo, Path: "/nonexistent.mp4", Mime: "video/mp4", State: model.MediaReady}

		u.playPause(md, 100, 100, 0) // key "l"
		if md.Want != 0 {
			t.Fatalf("exit %d: ffmpeg decoding started while mpv plays", tc.exit)
		}
		var ev model.Event
		select {
		case ev = <-u.events:
		case <-time.After(5 * time.Second):
			t.Fatalf("exit %d: mpv end never reported", tc.exit)
		}
		u.event(ev)
		if got := md.Want != 0; got != tc.fallback {
			t.Fatalf("exit %d: inline fallback = %v, want %v", tc.exit, got, tc.fallback)
		}
		if !strings.Contains(out.String(), "\x1b[2J") {
			t.Fatalf("exit %d: terminal not given back: %q", tc.exit, out.String())
		}
	}
}

// TestFailedDownloadForgetsOpen : "o" on a media not on disk yet opens it on
// arrival. When that download fails, a later one of the same media (F4, a
// reconnection) must not open the file unasked, minutes or hours later.
func TestFailedDownloadForgetsOpen(t *testing.T) {
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{}, ctx: context.Background(), images: "off",
		t: &term.Term{Cols: 80, Rows: 24}, nets: map[string]model.Backend{netTelegram: &fakeBackend{}},
		fileNext: map[*model.Media]func(*model.Media){}, fulls: map[*model.Media]bool{}}
	w := u.ws.New(false)
	md := &model.Media{Kind: model.MediaFile, Loc: 1, Label: "[file]"}
	it := &Item{Msg: &model.Msg{Net: netTelegram, ChatID: 1, ID: 1, Media: md}}
	w.Items = append(w.Items, it)
	u.openItemMedia(w, it)
	u.downloaded(model.EvDownloaded{Media: md, Err: "timeout"})
	n := len(w.Items)
	u.downloaded(model.EvDownloaded{Media: md, Path: "/nonexistent/x.bin"}) // .bin: refused with a line, never xdg-open
	if len(w.Items) != n {
		t.Fatalf("a later download opened the file: %q", w.Items[len(w.Items)-1].Sys)
	}
}

// TestStopReleasesPartialFrames : "s" during a play keeps the first frame
// only; the frames decoded past it stayed reachable through the array of the
// slice, out of sight of the budget, until the media was played again.
func TestStopReleasesPartialFrames(t *testing.T) {
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{VideoFrames: 8},
		ctx: context.Background(), events: make(chan model.Event, 4), images: "halfblock",
		t: &term.Term{Cols: 80, Rows: 24}}
	md := &model.Media{Kind: model.MediaVideo, Path: "/nonexistent.mp4", Mime: "video/mp4", State: model.MediaReady}
	u.loadFrames(md, 100, 100, 8, 0)                                                    // play running
	md.Frames = [][]byte{make([]byte, 1<<16), make([]byte, 1<<16), make([]byte, 1<<16)} // partial batch landed
	last := weak.Make(&md.Frames[2][0])
	u.stopVideo(md) // key "s"
	runtime.GC()
	runtime.GC()
	if len(md.Frames) != 1 || last.Value() != nil {
		t.Fatalf("stopped: %d frames kept, a frame past the first still reachable: %v", len(md.Frames), last.Value() != nil)
	}
}

// Each picture of a message downloads to a file of its own: the network gives
// the lead back at once on a file already there, so one name for the message
// would show its first picture three times. Each keeps the name its sender
// gave it.
func TestAttachmentsDownloadApart(t *testing.T) {
	u, b := gifUI()
	u.cfg.AutoMediaMaxKB = 1
	m := album(1)
	u.ws.List[1].Upsert(m)
	u.goTo(1)
	files := map[string]bool{}
	for _, p := range b.downloads {
		files[p] = true
	}
	if len(b.downloads) != 3 || len(files) != 3 {
		t.Fatalf("downloads %v, want one file per picture (3)", b.downloads)
	}
	for i, n := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		if filepath.Base(b.downloads[i]) != n {
			t.Fatalf("picture %d to %s, want its own name %s", i, b.downloads[i], n)
		}
	}
}

// A document sent to me keeps the name its sender gave it, whatever its
// suffix, in the folder of its conversation. A name another message holds —
// a download on its way, or a file whose time is not the date of this
// message — gets the id of the message; the file of the message itself is
// found again.
func TestReceivedFileKeepsItsName(t *testing.T) {
	u, b := gifUI()
	u.cfg.DownloadDir = t.TempDir()
	date := time.Date(2026, 11, 6, 9, 0, 0, 0, time.Local)
	doc := func(id int, name string) *model.Msg {
		return &model.Msg{Net: netTelegram, ChatID: 1, ID: id, Date: date.Add(time.Duration(id) * time.Minute),
			Media: &model.Media{Kind: model.MediaFile, Name: name, Ext: ".bin", Loc: id, Size: 3}}
	}
	folder := filepath.Join(u.cfg.DownloadDir, "telegram", "Alice")
	for _, m := range []*model.Msg{doc(1, "build.gradle.kts"), doc(2, "report.pdf"), doc(3, "report.pdf")} {
		u.fetch(b, m, m.Media, "")
	}
	want := []string{"build.gradle.kts", "report.pdf", "report (3).pdf"}
	for i, w := range want {
		if b.downloads[i] != filepath.Join(folder, w) {
			t.Fatalf("download %d to %s, want %s in %s", i, b.downloads[i], w, folder)
		}
	}

	// report.pdf of message 2 landed: message 4 does not take it, message 2 finds it.
	mine := filepath.Join(folder, "report.pdf")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("pdf"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(mine, date.Add(2*time.Minute), date.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	u.dls = nil
	b.downloads = nil
	for _, m := range []*model.Msg{doc(4, "report.pdf"), doc(2, "report.pdf")} {
		u.fetch(b, m, m.Media, "")
		u.dls = nil
	}
	if b.downloads[0] != filepath.Join(folder, "report (4).pdf") || b.downloads[1] != mine {
		t.Fatalf("on the disk: %v", b.downloads)
	}
}

// A document downloaded under the name of its message, before the names
// were kept, moves to its new place with the date of its message: it is
// not fetched again.
func TestOldNamedFileMoves(t *testing.T) {
	u, b := gifUI()
	u.cfg.DownloadDir = t.TempDir()
	m := &model.Msg{Net: netTelegram, ChatID: 1, ID: 9, Date: time.Date(2026, 8, 27, 16, 59, 0, 0, time.Local),
		Media: &model.Media{Kind: model.MediaFile, Name: "Points.pdf", Ext: ".pdf", Loc: 9, Size: 3}}
	old := filepath.Join(u.cfg.DownloadDir, media.FileName(m.Key(), "Alice", m.ID, m.Date, ".pdf"))
	if err := os.WriteFile(old, []byte("pdf"), 0o600); err != nil {
		t.Fatal(err)
	}
	u.fetch(b, m, m.Media, "")
	now := filepath.Join(u.cfg.DownloadDir, "telegram", "Alice", "Points.pdf")
	fi, err := os.Stat(now)
	if err != nil || b.downloads[0] != now || !fi.ModTime().Equal(m.Date) {
		t.Fatalf("moved: %v, downloads %v", err, b.downloads)
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("the old name is still there")
	}
}

// A picture downloaded before the files kept their names stays where it is:
// it is not fetched again under its new name.
func TestPictureDownloadedBeforeStaysPut(t *testing.T) {
	u, b := gifUI()
	u.cfg.DownloadDir = t.TempDir()
	m := album(1)
	m.More = nil
	old := filepath.Join(u.cfg.DownloadDir, media.FileName(m.Key(), "Alice", m.ID, m.Date, ".jpg"))
	if err := os.WriteFile(old, []byte("jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	u.fetch(b, m, m.Media, "")
	if len(b.downloads) != 1 || b.downloads[0] != old {
		t.Fatalf("downloads %v, want the file already there %s", b.downloads, old)
	}
}

// An edit that removes a picture from a message keeps the file of each other
// picture: shown again after its frames were freed, the next one loads its
// own file, not the file of the picture removed.
func TestAttachmentKeepsItsFileAfterEdit(t *testing.T) {
	u, b := gifUI()
	u.cfg.AutoMediaMaxKB = 1
	w := u.ws.List[1]
	m := album(1)
	w.Upsert(m)
	u.goTo(1)
	if len(b.downloads) != 3 {
		t.Fatalf("downloads %v, want one per picture (3)", b.downloads)
	}
	for i, md := range []*model.Media{m.Media, m.More[0], m.More[1]} {
		md.Path, md.State, md.Frames = b.downloads[i], model.MediaReady, [][]byte{{1}} // the fake Download records the path only
	}
	c, own, gone := m.More[1], b.downloads[2], b.downloads[1]
	edit := album(1)
	edit.More = edit.More[1:] // the sender removes picture b
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvEditMessage{Msg: *edit}})
	u.dropFrames(c) // framesBudget
	viewText(u, w)  // a frame: the part takes its message again
	last := w.Items[len(w.Items)-1]
	if last.Msg.Media != c {
		t.Fatalf("last line of the window: %+v, want picture c", last.Msg.Media)
	}
	u.showItem(last)
	if len(b.downloads) != 4 || b.downloads[3] != own {
		t.Fatalf("c shown again: downloads %v, want its own file %s, not %s of picture b", b.downloads[3:], filepath.Base(own), filepath.Base(gone))
	}
}

// The avatar file lives under its network: ids collide between networks, and
// "file already there" would otherwise hand one network the photo of another.
func TestAvatarPathPerNet(t *testing.T) {
	if got := avatarPath("/d", model.ChatKey{Net: "discord", ID: 7}); got != filepath.Join("/d", "avatars", "discord", "7.jpg") {
		t.Fatalf("avatar path: %q", got)
	}
}

// framesUI : a halfblock terminal, one window holding n messages whose media
// are decoding; the frames land through framesLoaded.
func framesUI(n int) (*UI, []*model.Media) {
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{}, ctx: context.Background(),
		images: "halfblock", t: &term.Term{Cols: 80, Rows: 24}}
	w := u.ws.New(false)
	mds := make([]*model.Media, n)
	for i := range mds {
		mds[i] = &model.Media{Kind: model.MediaPhoto, Path: "/x.png", Mime: "image/png", State: model.MediaLoading}
		w.Upsert(&model.Msg{ID: i + 1, Media: mds[i]})
	}
	return u, mds
}

func land(u *UI, md *model.Media) {
	u.framesLoaded(evFrames{Media: md, Frames: &media.Frames{PNG: [][]byte{{1, 2, 3}}, W: 1, H: 1}})
}

// TestFramesBudgetEvictsOldest : the decoded frames kept in memory stay under
// framesBudget — the media not shown for the longest time loses its frames
// (and goes back to MediaNone: shown again, it is decoded again from its
// file), the recent ones keep theirs.
func TestFramesBudgetEvictsOldest(t *testing.T) {
	defer func(n int) { framesBudget = n }(framesBudget)
	framesBudget = 7 // two media of 3 bytes fit, three do not
	u, mds := framesUI(3)
	for _, md := range mds {
		land(u, md)
	}
	if mds[0].Frames != nil || mds[0].State != model.MediaNone {
		t.Fatalf("oldest media kept over the budget: %d frames, state %v", len(mds[0].Frames), mds[0].State)
	}
	if len(mds[1].Frames) != 1 || len(mds[2].Frames) != 1 {
		t.Fatalf("recent media lost their frames under the budget: %d %d", len(mds[1].Frames), len(mds[2].Frames))
	}
}

// TestFramesBudgetCountsHeldBytes : the budget counts what a frame holds,
// spare capacity included — a PNG left in the buffer it was encoded into
// held up to twice its length, out of sight of the budget.
func TestFramesBudgetCountsHeldBytes(t *testing.T) {
	defer func(n int) { framesBudget = n }(framesBudget)
	framesBudget = 7
	u, mds := framesUI(2)
	u.framesLoaded(evFrames{Media: mds[0], Frames: &media.Frames{PNG: [][]byte{make([]byte, 3, 6)}, W: 1, H: 1}})
	land(u, mds[1]) // 6 + 3 bytes held: over the budget
	if mds[0].Frames != nil {
		t.Fatal("a frame holding 6 bytes was counted as 3: kept over the budget")
	}
}

// TestFramesBudgetKeepsScreen : what is on the screen is never evicted, nor
// the frames that just landed — otherwise a screen over the budget would
// decode and drop the same media in a loop.
func TestFramesBudgetKeepsScreen(t *testing.T) {
	defer func(n int) { framesBudget = n }(framesBudget)
	framesBudget = 7
	u, mds := framesUI(3)
	u.hits = []rowHit{{item: u.ws.Current().Items[0]}} // the oldest one shows
	for _, md := range mds {
		land(u, md)
	}
	if len(mds[0].Frames) != 1 || len(mds[2].Frames) != 1 {
		t.Fatalf("shown media or newcomer evicted: %d %d", len(mds[0].Frames), len(mds[2].Frames))
	}
	if mds[1].Frames != nil {
		t.Fatal("the media off the screen kept its frames over the budget")
	}
	// Everything on the screen and over the budget: nothing is dropped.
	u.hits = append(u.hits, rowHit{item: u.ws.Current().Items[2]})
	mds[1].State = model.MediaLoading // shown again: download() started it again
	land(u, mds[1])
	for i, md := range mds {
		if len(md.Frames) != 1 {
			t.Fatalf("media %d evicted while on the screen", i)
		}
	}
}

// TestShownItemLoadsAgain : a media with nothing in memory — frames gone with
// the budget, or a cached message never asked — loads again as soon as its
// line shows: one download asked (the file on disk answers at once), not one
// per repaint. A separator line (nil item) is no item.
func TestShownItemLoadsAgain(t *testing.T) {
	b := &fakeBackend{caps: model.AllCaps()}
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{AutoMediaMaxKB: 1}, ctx: context.Background(),
		images: "halfblock", t: &term.Term{Cols: 80, Rows: 24}, nets: map[string]model.Backend{netTelegram: b}}
	md := &model.Media{Kind: model.MediaPhoto, Loc: 1, Path: "/x.png", Mime: "image/png", Size: 100}
	it := &Item{Msg: &model.Msg{Net: netTelegram, ID: 1, Media: md}}
	u.showItem(nil)
	u.showItem(it)
	u.showItem(it) // repaint
	if len(b.downloads) != 1 || md.State != model.MediaLoading {
		t.Fatalf("shown line: %d downloads, state %v", len(b.downloads), md.State)
	}
}

// TestImageModeReloadsShownWindow : F4 (and /set video, /set maps) starts the
// media again from zero; it used to download or decode every media of every
// window — up to cache_messages per chat — where the opening of a window
// loads its last page and the rest loads as it shows.
func TestImageModeReloadsShownWindow(t *testing.T) {
	b := &fakeBackend{caps: model.AllCaps()}
	u := &UI{ws: NewWindows(), agg: &Window{}, debug: &Window{}, cfg: &config.Config{AutoMediaMaxKB: 1},
		ctx: context.Background(), images: "kitty", t: &term.Term{Cols: 80, Rows: 24},
		nets: map[string]model.Backend{netTelegram: b}}
	for c := range 3 {
		w := u.ws.New(false)
		for i := range 600 {
			w.Upsert(&model.Msg{Net: netTelegram, ChatID: int64(c + 1), ID: i + 1,
				Media: &model.Media{Kind: model.MediaPhoto, Loc: i, Size: 100, State: model.MediaReady}})
		}
	}
	u.applyImages("halfblock")
	if len(b.downloads) > autoMediaPage {
		t.Fatalf("F4: %d downloads, want the last page of the shown window at most (%d)", len(b.downloads), autoMediaPage)
	}
}

func TestMapIsNotPrefetchedOffscreen(t *testing.T) {
	u := &UI{cfg: &config.Config{Maps: true, AutoMediaMaxKB: 5120}, images: "kitty"}
	m := &model.Msg{Media: &model.Media{Kind: model.MediaMap}}
	u.autoMedia(m, false)
	if m.Media.State != model.MediaNone {
		t.Fatal("offscreen map started downloading")
	}
}

// TestGifPlay : gifplay = hover moves a GIF only under the pointer, off never.
func TestGifPlay(t *testing.T) {
	var out bytes.Buffer
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{GifPlay: "hover"}, images: "kitty",
		t: term.NewOffscreen(&out, 80, 24)}
	md := &model.Media{Kind: model.MediaGIF, State: model.MediaReady, Frames: [][]byte{{1}, {2}}, Delay: time.Millisecond}
	u.placed = []placed{{row: 2, pid: 3, img: &render.Img{Media: md, Cols: 4, Rows: 2}}}
	u.animate(time.Now().Add(time.Second))
	if md.Frame != 0 {
		t.Fatal("hover: moved with the pointer elsewhere")
	}
	u.hover = &Item{Msg: &model.Msg{Media: md}}
	u.animate(time.Now().Add(time.Second))
	if md.Frame != 1 {
		t.Fatal("hover: still under the pointer")
	}
	u.cfg.GifPlay = "off"
	u.animate(time.Now().Add(2 * time.Second))
	if md.Frame != 1 {
		t.Fatal("off: moved")
	}
	u.ws.List[0].Items = []*Item{u.hover}
	u.gifRewind()
	if md.Frame != 0 || len(md.Frames) != 2 {
		t.Fatalf("off: frame %d, %d frames kept", md.Frame, len(md.Frames))
	}
}

// TestAnimateOffscreenGifHolds : in half blocks, a GIF far above the view no
// longer moves at each tick — it was drawn again for nothing, and asked a
// repaint of a screen that did not change.
func TestAnimateOffscreenGifHolds(t *testing.T) {
	u := hoverUI()
	u.images = "halfblock"
	u.t = term.NewOffscreen(&bytes.Buffer{}, 80, 10)
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	md := &model.Media{Kind: model.MediaGIF, Loc: 1, State: model.MediaReady, Frames: [][]byte{buf.Bytes(), buf.Bytes()},
		FrameW: 4, FrameH: 4, Delay: time.Millisecond}
	w := u.ws.New(false)
	w.Upsert(&model.Msg{ID: 1, Media: md})
	for i := 2; i < 200; i++ {
		w.Upsert(&model.Msg{ID: i, Text: "text"})
	}
	u.draw()
	if u.animate(time.Now().Add(time.Second)) || md.Frame != 0 {
		t.Fatalf("GIF above the view: frame %d, repaint asked", md.Frame)
	}
}

// TestAnimateHidesCursor : the bytes of a kitty frame go out with the cursor
// untouched; the placement moves it onto the image and back, hidden meanwhile
// (the terminal cannot draw it there), and it comes back once the frame is out.
func TestAnimateHidesCursor(t *testing.T) {
	var out bytes.Buffer
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{}, images: "kitty",
		t: term.NewOffscreen(&out, 80, 24)}
	md := &model.Media{State: model.MediaReady, Frames: [][]byte{{1}, {2}}, Delay: time.Millisecond}
	u.placed = []placed{{row: 2, pid: 3, img: &render.Img{Media: md, Cols: 4, Rows: 2}}}
	u.animate(time.Now().Add(time.Second))
	s := out.String()
	hide, show := strings.Index(s, "\x1b[?25l"), strings.LastIndex(s, "\x1b[?25h")
	if hide < 0 || show < 0 || hide < strings.Index(s, "a=t") || hide > strings.Index(s, "a=p") || show < strings.LastIndex(s, "\x1b[u") {
		t.Fatalf("cursor not hidden around the placement alone: %q", s)
	}
	// The preview draws no input line: the cursor stays hidden after the frame.
	out.Reset()
	u.viewer = &viewer{src: md, md: md}
	u.animate(time.Now().Add(2 * time.Second))
	if s := out.String(); !strings.Contains(s, "a=p") || strings.Contains(s, "\x1b[?25h") {
		t.Fatalf("preview: frame %q shows the cursor", s)
	}
}

// animUI : a terminal that plays animations, with a message carrying md drawn.
func animUI(md *model.Media) (*UI, *bytes.Buffer) {
	u := hoverUI()
	u.images, u.cfg.KittyImages, u.cfg.GifPlay = "kitty", 48, "always"
	var out bytes.Buffer
	u.t = term.NewOffscreen(&out, 80, 24)
	u.t.Kitty, u.t.KittyAnim, u.t.CellW, u.t.CellH = true, true, 10, 20
	u.view().Upsert(&model.Msg{ID: 1, From: "alice", Date: time.Now(), Media: md})
	u.draw()
	return u, &out
}

// A terminal that plays animations (kitty, Ghostty 1.4) gets a GIF once: the
// root frame with its placement, the other frames after it, then the loop
// with the gap of the GIF — and nothing more at the next ticks. gifplay off
// stops it where it is.
func TestKittyPlaysGif(t *testing.T) {
	md := &model.Media{Kind: model.MediaGIF, Loc: 1, State: model.MediaReady, Frames: [][]byte{{1}, {2}, {3}},
		FrameW: 40, FrameH: 40, Delay: 50 * time.Millisecond}
	u, out := animUI(md)
	if s := out.String(); !strings.Contains(s, "a=T,f=100,i=1,") || !strings.Contains(s, ";AQ==") {
		t.Fatalf("root frame not placed: %q", s)
	}
	out.Reset()
	u.animate(time.Now().Add(time.Second))
	s := out.String()
	f2, f3, loop := strings.Index(s, "a=f,f=100,i=1,X=1,z=50,q=2,m=0;Ag=="), strings.Index(s, ";Aw=="), strings.Index(s, "a=a,i=1,r=1,z=50,s=3")
	if f2 < 0 || f3 < f2 || loop < f3 || strings.Contains(s, "a=t") {
		t.Fatalf("frames then loop: %q", s)
	}
	out.Reset()
	u.animate(time.Now().Add(2 * time.Second))
	if out.Len() != 0 {
		t.Fatalf("next tick writes %q", out.String())
	}
	u.cfg.GifPlay = "off"
	u.animate(time.Now().Add(3 * time.Second))
	if s := out.String(); !strings.Contains(s, "a=a,i=1,r=1,z=50,s=1") || strings.Contains(s, "a=f") {
		t.Fatalf("off: %q", s)
	}
}

// A GIF whose frames would take more than animBudget in the terminal is
// animated by ttyloom, one frame sent a tick: the terminal would evict other
// images to make room for it.
func TestKittyAnimBudget(t *testing.T) {
	md := &model.Media{Kind: model.MediaGIF, Loc: 1, State: model.MediaReady, Frames: [][]byte{{1}, {2}, {3}},
		FrameW: 4000, FrameH: 4000, Delay: 50 * time.Millisecond}
	u, out := animUI(md)
	out.Reset()
	u.animate(time.Now().Add(time.Second))
	if s := out.String(); !strings.Contains(s, "a=t,f=100,i=2,") || strings.Contains(s, "a=f") {
		t.Fatalf("over the budget: %q", s)
	}
}

// A long GIF goes out over several ticks (kittyStream a tick), never in one
// burst that would hold the screen; it plays what it has meanwhile (s=2,
// waiting on its last frame) and loops once whole. A frame is counted at its
// first chunk ("a=f,f=100,"): every chunk of a frame carries a=f.
func TestKittyStreamsLongGif(t *testing.T) {
	big := bytes.Repeat([]byte{7}, kittyStream*3/4)
	md := &model.Media{Kind: model.MediaGIF, Loc: 1, State: model.MediaReady, Frames: [][]byte{big, big, big, big},
		FrameW: 40, FrameH: 40, Delay: 50 * time.Millisecond}
	u, out := animUI(md)
	out.Reset()
	u.animate(time.Now().Add(time.Second))
	if s := out.String(); strings.Count(s, "a=f,f=100,") != 2 || !strings.Contains(s, "a=a,i=1,r=1,z=50,s=2") {
		t.Fatalf("1st tick: %d frames, %q", strings.Count(s, "a=f,f=100,"), s[strings.LastIndex(s, "\x1b_G"):])
	}
	out.Reset()
	u.animate(time.Now().Add(2 * time.Second))
	if s := out.String(); strings.Count(s, "a=f,f=100,") != 1 || !strings.Contains(s, "a=a,i=1,r=1,z=50,s=3") {
		t.Fatalf("2nd tick: %d frames, %q", strings.Count(s, "a=f,f=100,"), s[strings.LastIndex(s, "\x1b_G"):])
	}
}

// A Telegram reference kept on the disk dies after a while: the download
// that meets FILE_REFERENCE_EXPIRED asks the message again, once, and starts
// over with the fresh reference; the action waiting for the file then runs.
// A second failure is said in the window, never swallowed.
func TestExpiredReferenceAskedAgain(t *testing.T) {
	u, b := gifUI()
	u.fileNext = map[*model.Media]func(*model.Media){}
	md := &model.Media{Kind: model.MediaFile, Name: "plan.pdf", Label: "[file plan.pdf]", Size: 3, Loc: "old"}
	m := &model.Msg{Net: netTelegram, ChatID: 1, ID: 42, Date: time.Now(), Media: md}
	var got string
	u.withFile(u.view(), m, func(md *model.Media) { got = md.Path })
	expired := "rpc error code 400: FILE_REFERENCE_EXPIRED"
	u.downloaded(model.EvDownloaded{Media: md, Err: expired})
	if len(b.arounds) != 1 || b.arounds[0] != 42 || md.State != model.MediaLoading {
		t.Fatalf("expired: arounds %v, state %v", b.arounds, md.State)
	}
	fresh := *m
	fresh.Media = &model.Media{Kind: model.MediaFile, Name: "plan.pdf", Size: 3, Loc: "new"}
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvHistory{ChatID: 1, Around: true, AroundID: 42, Msgs: []model.Msg{fresh}}})
	if md.Loc != "new" || len(b.downloads) != 2 {
		t.Fatalf("fresh reference: loc %v, downloads %v", md.Loc, b.downloads)
	}
	u.downloaded(model.EvDownloaded{Media: md, Path: b.downloads[1]})
	if got != b.downloads[1] {
		t.Fatalf("the action waiting got %q", got)
	}

	other := &model.Media{Kind: model.MediaFile, Name: "late.pdf", Size: 3, Loc: "x"}
	m2 := &model.Msg{Net: netTelegram, ChatID: 1, ID: 43, Date: time.Now(), Media: other}
	u.withFile(u.view(), m2, func(*model.Media) { t.Fatal("ran after a failure") })
	u.downloaded(model.EvDownloaded{Media: other, Err: expired})
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvHistory{ChatID: 1, Around: true, AroundID: 43, Msgs: []model.Msg{*m2}}})
	u.downloaded(model.EvDownloaded{Media: other, Err: expired}) // the fresh one is dead too
	if len(b.arounds) != 2 || sysLines(u.view(), "late.pdf") != 1 {
		t.Fatalf("second failure: arounds %v, lines %d", b.arounds, sysLines(u.view(), "late.pdf"))
	}
}

// A GIF placed in parts around a box steps one frame at a time, and every
// part takes the new frame: none stays behind on the old image.
func TestGIFPartsStepTogether(t *testing.T) {
	var out bytes.Buffer
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{GifPlay: "always"}, images: "kitty",
		t: term.NewOffscreen(&out, 80, 24)}
	md := &model.Media{Kind: model.MediaGIF, State: model.MediaReady, Frames: [][]byte{{1}, {2}, {3}}, Delay: time.Millisecond}
	u.placed = []placed{
		{row: 2, pid: 3, img: &render.Img{Media: md, Cols: 2, Rows: 2}},
		{row: 2, pid: 3 | 1<<12, img: &render.Img{Media: md, Col: 6, Cols: 2, Rows: 2}},
	}
	u.animate(time.Now().Add(time.Second))
	u.t.Flush()
	if md.Frame != 1 {
		t.Fatalf("frame %d after one step, want 1", md.Frame)
	}
	for _, pid := range []uint32{3, 3 | 1<<12} {
		if !u.kplaced[kplace{id: md.KittyID, pid: pid}] || !strings.Contains(out.String(), fmt.Sprintf("p=%d,", pid)) {
			t.Fatalf("part %d not placed on the new frame", pid)
		}
	}
}

// "Open" on a file of a type off the allow list asks on the input line. The
// file browser, the media browser and the preview take every key: the one the
// file comes from closes first, and y then opens the file.
func TestOpenUnknownTypeClosesBox(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no xdg-open: each open leaves its error line
	path := filepath.Join(t.TempDir(), "notes.html")
	if err := os.WriteFile(path, []byte("<p>x</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, box := range []string{"files", "media", "preview"} {
		u, fb := gifUI()
		u.nets[netTelegram] = &mediaBackend{fakeBackend: fb}
		u.ws.Cur = 1
		m := model.Msg{Net: netTelegram, ChatID: 1, ID: 5, Date: time.Now(),
			Media: &model.Media{Kind: model.MediaFile, Name: "notes.html", Path: path, Loc: 5}}
		switch box {
		case "files":
			u.files = &filesBox{}
			u.fileDo(&ctxMenu{file: &Item{Msg: &m}, win: u.view()}, "open")
		case "media":
			u.openMediaBox("")
			u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvMedia{ChatID: 1, Filter: model.TabMedia, Items: []model.MediaItem{{Msg: m}}}})
			u.key(term.Key{Rune: 'o'})
		case "preview":
			u.viewer = &viewer{src: m.Media, md: m.Media}
			u.key(term.Key{Rune: 'o'})
		}
		if u.ask == nil || u.lead() != nil || u.viewer != nil {
			t.Fatalf("%s: question %v, box %v, preview %v; want the question and nothing over it",
				box, u.ask != nil, u.lead() != nil, u.viewer != nil)
		}
		u.ask.at = time.Now().Add(-time.Second)
		u.key(term.Key{Rune: 'y'})
		if sysLines(u.view(), "xdg-open") != 1 {
			t.Fatalf("%s: y after the question: %d opens, want 1", box, sysLines(u.view(), "xdg-open"))
		}
	}
}
