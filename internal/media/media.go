// Package media decodes files into PNG frames, names them, and talks kitty.
package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type Frames struct {
	PNG   [][]byte
	W, H  int
	Delay time.Duration
}

const (
	maxFrames = 100 // GIF
	// maxVideoFrames : hard limit on the number of frames whatever
	// video_inline_frames says. A PNG frame weighs 50 to 280 KB inline, up to
	// 2.8 MB full screen: the count alone does not bound the memory, hence
	// videoBudget.
	maxVideoFrames = 1000
	// ponytail: budget per decoding, not global; two videos played at the same
	// time thus hold twice that. A shared counter if it ever hurts.
	videoBudget  = 200 << 20 // bytes of decoded PNG at most
	progressStep = 30        // frames between two partial reports
	// maxCost : bytes one decoding may hold, whoever asks for it. The cost
	// is read from the header before the decoder allocates (a 4 MB PNG can
	// claim 65535x65535): the pixels times the bytes a pixel takes in the
	// decoder of its format (pixelCost), plus 1 for the first halving of fit.
	// 256 MB takes a 50 Mpx photo (8192x6144: 120 MB as a JPEG, 240 MB as an
	// RGB PNG) and an 8K screenshot (158 MB). It refuses a progressive JPEG
	// over 31 Mpx (8.5 bytes a pixel: Go keeps its coefficients). Measured
	// peak of Load: 253 MB for a 48 Mpx RGB PNG in the 4K preview.
	maxCost = 256 << 20
	// autoFloor, autoRatio : a decoding with no user action (a line that
	// shows, a download that lands) also refuses a bomb, a picture that costs
	// more than autoFloor and more than autoRatio bytes a byte of its file.
	// Measured cost per byte of file: photos 11 to 42 (JPEG q95 to q60, 12
	// to 50 Mpx), long screenshots of a chat 76 to 78, flat baseline JPEGs
	// 146 to 426, a 4K screenshot 149, an 8K screenshot of text 262, an 8K
	// terminal 882, flat PNGs 1285 and more, a flat lossless WebP 177000.
	// Under the floor a picture loads whatever its file: a 4K screenshot
	// (40 MB), a progressive Telegram photo of 2560 px (40 MB), a lossless
	// 4K WebP (55 MB). The preview (LoadAsked) skips this rule.
	autoFloor = 64 << 20
	autoRatio = 128
	// scaleBudget : bytes of the buffer of CatmullRom (dstW x srcH x 32).
	// Over it, fit halves the source first and takes ApproxBiLinear when the
	// last step would still need more: a 12 Mpx photo in the 4K preview took
	// 334 MB in Load, 264 of them for that buffer (47 MB now).
	scaleBudget = 64 << 20
	// maxSide : longest side of an image, in px. The scaler keeps 1 px of
	// output width at least, and it pays 32 bytes of temporary per source row
	// plus 64 bytes of weights per source row and column, whatever the pixel
	// count: a 1x8388608 PNG of 32 KB took 776 MB in Load. Up to this side
	// the extra stays near 3 MB (a 1x32768 PNG takes 4 MB in Load). A long
	// screenshot (1170x12000), an 8K screenshot or a panorama still loads.
	maxSide = 1 << 15
	// Limit the canvas and the input frame count before gif.DecodeAll.
	// Paletted frames use one byte per pixel: 160 MB for maxFrames frames.
	maxGIFPixels = (160 << 20) / maxFrames
)

// errNoAnim : a GIF too big to animate (maxGIFPixels), or out of proportion
// with its file (checkCost). Load then shows its first frame under the rule
// of a still image.
var errNoAnim = errors.New("gif: too big to animate")

// checkCost refuses a decoding from what a header announces, before the
// decoder allocates: a side over maxSide or a cost over maxCost bytes for a
// w x h picture, and, when nobody asked for it, a cost over autoFloor that
// is also over autoRatio bytes a byte of its file (size).
func checkCost(w, h int, cost float64, size int64, asked bool) error {
	switch {
	case w <= 0 || h <= 0 || w > maxSide || h > maxSide || cost > maxCost:
		return fmt.Errorf(i18n.T("image_too_big"), w, h)
	case !asked && cost > autoFloor && cost > autoRatio*float64(size):
		return fmt.Errorf(i18n.T("image_out_of_proportion"), w, h, max(size>>10, 1))
	}
	return nil
}

// gifFits : a canvas or a frame of w x h px may animate.
func gifFits(w, h int) bool {
	return w > 0 && h > 0 && w <= maxSide && h <= maxSide && w*h <= maxGIFPixels
}

// pixelCost : bytes a pixel of the still picture in r takes in Load (the
// decoder of its format, then 1 for the first halving of fit). PNG and GIF:
// the bytes of the colour model, 1 for grey or a palette, 2 for grey 16, 4
// for RGBA, 8 for RGBA 64; twice that for an interlaced PNG, whose passes are
// pictures of their own (8 measured for RGBA). JPEG: jpegCost. WebP: webpCost.
func pixelCost(r io.ReaderAt, size int64, format string, cm color.Model) float64 {
	n := 4.0
	switch {
	case format == "jpeg":
		return jpegCost(io.NewSectionReader(r, 0, size)) + 1
	case format == "webp":
		return webpCost(io.NewSectionReader(r, 0, size)) + 1
	case format == "gif" || cm == color.GrayModel:
		n = 1
	case cm == color.Gray16Model:
		n = 2
	case cm == color.RGBA64Model || cm == color.NRGBA64Model:
		n = 8
	}
	if _, ok := cm.(color.Palette); ok {
		n = 1
	}
	if format == "png" {
		var b [1]byte
		if _, err := r.ReadAt(b[:], 28); err == nil && b[0] == 1 { // interlace method of IHDR: Adam7
			n *= 2
		}
	}
	return n + 1
}

// jpegCost : bytes a pixel takes in image/jpeg, read from the frame header
// (SOF) of r: one byte a sample of each plane at its sampling (a plane of an
// unusual sampling is decoded whole), 4 bytes more a sample for the
// coefficients a progressive file keeps, and the 4 bytes of the picture a
// 4-plane file is turned into. Measured: baseline 4:2:0 1.5, CMYK 7.6,
// progressive 4:2:0 7.2, 4:4:4 14.3, CMYK 22.9. A header it cannot read
// counts as the worst case.
func jpegCost(r io.Reader) float64 {
	const worst = 24
	br := bufio.NewReader(r)
	if b, err := br.Peek(2); err != nil || b[0] != 0xff || b[1] != 0xd8 {
		return worst
	}
	br.Discard(2)
	for {
		c, err := br.ReadByte()
		if err != nil || c != 0xff {
			return worst
		}
		for c == 0xff && err == nil { // fill bytes, then the code of the marker
			c, err = br.ReadByte()
		}
		if err != nil {
			return worst
		}
		if c == 0x01 || c >= 0xd0 && c <= 0xd9 { // TEM, RSTn, SOI, EOI: no length
			continue
		}
		var l [2]byte
		if _, err := io.ReadFull(br, l[:]); err != nil {
			return worst
		}
		n := int(binary.BigEndian.Uint16(l[:])) - 2
		if c < 0xc0 || c > 0xc2 { // not a frame Go decodes (SOF0, SOF1, SOF2)
			if n < 0 || c == 0xda { // a scan before the frame
				return worst
			}
			if _, err := br.Discard(n); err != nil {
				return worst
			}
			continue
		}
		b := make([]byte, max(n, 0))
		if _, err := io.ReadFull(br, b); err != nil || n < 6 || n < 6+3*int(b[5]) || b[5] == 0 {
			return worst
		}
		nf, comp := int(b[5]), b[6:]
		maxH, maxV := 1, 1
		for i := range nf {
			maxH, maxV = max(maxH, int(comp[3*i+1]>>4)), max(maxV, int(comp[3*i+1]&15))
		}
		samples := 0.0
		for i := range nf {
			if nf == 1 { // one plane is read whole, whatever its sampling
				samples = 1
				break
			}
			samples += float64(int(comp[3*i+1]>>4)*int(comp[3*i+1]&15)) / float64(maxH*maxV)
		}
		cost := samples
		if nf == 3 && (comp[4] != comp[7] || int(comp[1]) != maxH<<4|maxV || maxV/max(int(comp[4]&15), 1) == 4) {
			cost = 3 // the "flex" mode of image/jpeg: three whole planes
		}
		if c == 0xc2 {
			cost += 4 * samples
		}
		if nf == 4 {
			cost += 4
		}
		return cost
	}
}

// webpCost : bytes a pixel takes in x/image/webp, read from the chunks of r
// (the header of an extended file, VP8X, does not tell). Lossy (VP8):
// YCbCr 4:2:0, 1.5. Lossless (VP8L): NRGBA, 4, plus up to 2 of packed
// pixels before its palette applies, 6. An alpha plane (ALPH) is a lossless
// picture of its own, kept as 1 byte a pixel: 7.
func webpCost(r io.ReadSeeker) float64 {
	const worst = 7
	if _, err := r.Seek(12, io.SeekStart); err != nil {
		return worst
	}
	for alpha := false; ; {
		var h [8]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return worst
		}
		switch string(h[:4]) {
		case "ALPH":
			alpha = true
		case "VP8L":
			return 6
		case "VP8 ":
			if alpha {
				return worst
			}
			return 1.5
		}
		n := int64(binary.LittleEndian.Uint32(h[4:]))
		if _, err := r.Seek(n+n&1, io.SeekCurrent); err != nil {
			return worst
		}
	}
}

// animatedCost : the rule of a still picture for an animated PNG or WebP
// that ffmpeg plays, from its header: 8 bytes a pixel, the frame and the one
// before it that the decoder of ffmpeg keeps (read from ffmpeg, not
// measured).
func animatedCost(path string, asked bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		return err
	}
	return checkCost(cfg.Width, cfg.Height, float64(cfg.Width)*float64(cfg.Height)*8, st.Size(), asked)
}

var HaveFFmpeg = func() bool {
	_, e1 := exec.LookPath("ffmpeg")
	_, e2 := exec.LookPath("ffprobe")
	return e1 == nil && e2 == nil
}()

// HaveMPV : mpv plays a video in the terminal itself, with its sound and its
// keys; the frames of ffmpeg stay the fallback.
var HaveMPV = func() bool {
	_, err := exec.LookPath("mpv")
	return err == nil
}()

// HaveFFplay : ffplay plays a sound when mpv is not there or does not start
// (StartAudio).
var HaveFFplay = func() bool {
	_, err := exec.LookPath("ffplay")
	return err == nil
}()

// Screen : what the terminal can show, as the probe of term found it.
type Screen struct {
	Kitty     bool // kitty graphics protocol
	Shm       bool // ... read from a shared memory object (local terminal)
	Anim      bool // ... play an animation on their side (Ghostty: 1.4 and later)
	Ghostty   bool
	Sixel     bool
	TrueColor bool // 24-bit colour (COLORTERM)
}

// MPV gives the command that plays the file at path full screen. Fixed
// arguments, never a shell. The file comes from the network: lavf is forced
// and its nested opens refused, otherwise a text file sent as a video (M3U,
// EDL, HLS) makes mpv fetch the URLs it lists.
func MPV(ctx context.Context, path string, s Screen) *exec.Cmd {
	args := append([]string{"--profile=sw-fast"}, mpvOut(s)...)
	args = append(args, "--really-quiet", "--demuxer=lavf", "--access-references=no", "--", path)
	return exec.CommandContext(ctx, "mpv", args...)
}

// mpvOut : the best video output of mpv for s — kitty graphics, then sixel,
// then half blocks of text (tct), which every colour terminal shows. No
// switch of screen: the alternate screen of the interface carries the video
// (tct has no such option; Term.Hand takes the screen back after it).
func mpvOut(s Screen) []string {
	switch {
	case s.Kitty:
		// Shared memory spares the base64 of every frame. Ghostty before 1.4
		// took each frame of mpv (a=T,t=s,m=1) for a chunk of the one before:
		// black screen. 1.4 brought the animations too, which the probe sees.
		// ponytail: a main build between 21/08 and 22/10/2026 has the
		// animations and not the fix; probe the chunks if one ever matters.
		shm := "no"
		if s.Shm && (!s.Ghostty || s.Anim) {
			shm = "yes"
		}
		return []string{"--vo=kitty", "--vo-kitty-use-shm=" + shm, "--vo-kitty-alt-screen=no"}
	case s.Sixel:
		// ",tct": an mpv built without libsixel falls back on the text output.
		return []string{"--vo=sixel,tct", "--vo-sixel-alt-screen=no"}
	case s.TrueColor:
		return []string{"--vo=tct"}
	}
	return []string{"--vo=tct", "--vo-tct-256=yes"}
}

// Load decodes a file into PNG frames fitted in maxW x maxH px (never made
// bigger). frames = 1 for a still image or the first frame of a video,
// maxFrames for a GIF (its first frame only when it is too big to animate),
// up to maxVideoFrames for a video being played.
// progress, when given, receives a video while it decodes every progressStep
// frames (inline play: the animation starts before the end).
//
// ctx ends the decoding: a video being played is cancelled between two frames
// and its ffmpeg goes with it. A still image is one call of the standard
// library, nothing to cut in two there.
//
// Load is the decoding nobody asked for (a line that shows, a download that
// lands): a picture out of proportion with its file is refused (checkCost).
func Load(ctx context.Context, path, mime string, maxW, maxH, frames int, progress ...func(*Frames)) (*Frames, error) {
	return load(ctx, false, path, mime, maxW, maxH, frames, progress...)
}

// LoadAsked is Load for a decoding the user asked for (the preview): only
// maxCost bounds it, so it shows what Load refused for its proportion.
func LoadAsked(ctx context.Context, path, mime string, maxW, maxH, frames int, progress ...func(*Frames)) (*Frames, error) {
	return load(ctx, true, path, mime, maxW, maxH, frames, progress...)
}

func load(ctx context.Context, asked bool, path, mime string, maxW, maxH, frames int, progress ...func(*Frames)) (*Frames, error) {
	if mt := Sniff(path); mt != "" { // the type a network announces is not always the one of the bytes
		mime = mt
	}
	var p func(*Frames)
	if len(progress) > 0 {
		p = progress[0]
	}
	switch {
	case strings.HasPrefix(mime, "video/"):
		return loadVideo(ctx, path, maxW, maxH, frames, p)
	case mime == "image/webp" && animatedWebP(head(path)),
		mime == "image/png" && HaveFFmpeg && animatedPNG(head(path)): // no ffmpeg: its first picture
		// The Go decoders read the first picture only; ffmpeg plays the others.
		if err := animatedCost(path, asked); err != nil {
			return nil, err
		}
		return loadVideo(ctx, path, maxW, maxH, frames, p)
	case mime == "image/gif" && frames > 1:
		fr, err := loadGIF(ctx, asked, path, maxW, maxH, min(frames, maxFrames))
		if !errors.Is(err, errNoAnim) {
			return fr, err
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	px := float64(cfg.Width) * float64(cfg.Height)
	if err := checkCost(cfg.Width, cfg.Height, px*pixelCost(f, st.Size(), format, cfg.ColorModel), st.Size(), asked); err != nil {
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	img = fit(img, maxW, maxH)
	b, err := encode(img)
	if err != nil {
		return nil, err
	}
	return &Frames{PNG: [][]byte{b}, W: img.Bounds().Dx(), H: img.Bounds().Dy()}, nil
}

// head gives the first 512 bytes of path, nil when it cannot be read.
func head(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var b [512]byte
	n, _ := f.Read(b[:])
	return b[:n]
}

// Sniff gives the media type of the first bytes of path, never of its name
// nor of what a network said; "" when nothing is recognised.
func Sniff(path string) string {
	mt := strings.SplitN(http.DetectContentType(head(path)), ";", 2)[0]
	if mt == "application/octet-stream" {
		return ""
	}
	return mt
}

// animatedWebP tells whether the bytes open an animated WebP: the extended
// header (VP8X) with its animation flag, the second bit of its flags byte.
func animatedWebP(b []byte) bool {
	return len(b) > 20 && string(b[:4]) == "RIFF" && string(b[8:16]) == "WEBPVP8X" && b[20]&0x02 != 0
}

// animatedPNG tells whether the bytes open an animated PNG (APNG): an acTL
// chunk before the first IDAT.
func animatedPNG(b []byte) bool {
	if len(b) < 8 || string(b[:8]) != "\x89PNG\r\n\x1a\n" {
		return false
	}
	for b = b[8:]; len(b) >= 8; {
		switch string(b[4:8]) {
		case "acTL":
			return true
		case "IDAT":
			return false
		}
		n := uint64(binary.BigEndian.Uint32(b)) + 12 // length, type, data, crc
		if n > uint64(len(b)) {
			return false
		}
		b = b[n:]
	}
	return false
}

// haveLibvpx : ffmpeg has the libvpx VP9 decoder, the one that keeps the alpha
// of a WebM (the native one drops it: Telegram video stickers on black).
var haveLibvpx = sync.OnceValue(func() bool {
	if !HaveFFmpeg {
		return false
	}
	out, err := ffCmd(context.Background(), "", "ffmpeg", "-hide_banner", "-decoders").Output()
	return err == nil && bytes.Contains(out, []byte(" libvpx-vp9 "))
})

// Fit gives the size reduced to fit in maxW x maxH (0 = no limit), aspect kept.
func Fit(w, h, maxW, maxH int) (int, int) {
	if w <= 0 || h <= 0 {
		return w, h
	}
	s := 1.0
	if maxW > 0 {
		if f := float64(maxW) / float64(w); f < s {
			s = f
		}
	}
	if maxH > 0 {
		if f := float64(maxH) / float64(h); f < s {
			s = f
		}
	}
	return max(int(float64(w)*s), 1), max(int(float64(h)*s), 1)
}

// fit scales img down into maxW x maxH. CatmullRom keeps dstW x srcH x 32
// bytes and reads srcH rows for each column of the box, so the source is
// halved first while it stays at least twice the box (ApproxBiLinear at 2:1
// is the mean of 2x2 pixels, with no buffer; the first halving takes 1 byte
// a source pixel). The last step takes ApproxBiLinear when CatmullRom would
// still need more than scaleBudget (the box of a large preview).
func fit(img image.Image, maxW, maxH int) image.Image {
	b := img.Bounds()
	w, h := Fit(b.Dx(), b.Dy(), maxW, maxH)
	if w == b.Dx() && h == b.Dy() {
		return img
	}
	for b.Dx() >= 2*w && b.Dy() >= 2*h {
		half := image.NewRGBA(image.Rect(0, 0, b.Dx()/2, b.Dy()/2))
		xdraw.ApproxBiLinear.Scale(half, half.Bounds(), img, b, xdraw.Src, nil)
		img, b = half, half.Bounds()
	}
	if w == b.Dx() && h == b.Dy() {
		return img
	}
	var sc xdraw.Scaler = xdraw.CatmullRom
	if w*b.Dy()*32 > scaleBudget {
		sc = xdraw.ApproxBiLinear
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	sc.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
	return dst
}

// pngEnc encodes every frame. Its pool hands the zlib state of one frame to
// the next instead of making it again; each decode slot gets its own.
var pngEnc = png.Encoder{CompressionLevel: png.BestSpeed, BufferPool: &pngPool{}}

type pngPool struct{ p sync.Pool }

func (q *pngPool) Get() *png.EncoderBuffer {
	b, _ := q.p.Get().(*png.EncoderBuffer)
	return b
}

func (q *pngPool) Put(b *png.EncoderBuffer) { q.p.Put(b) }

// encode gives img as a PNG, copied out of the buffer it was written into: a
// frame kept for the session must not hold the spare capacity of a buffer
// grown by doubling.
func encode(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := pngEnc.Encode(&buf, img)
	return bytes.Clone(buf.Bytes()), err
}

// gifSlot : the period of the animation tick (ui.animate), which moves one
// frame at a time. A GIF keeps one frame per slot of its timeline at most,
// as the fps filter of loadVideo does: faster frames would play in slow
// motion, and weigh for nothing.
const gifSlot = 100 * time.Millisecond

// loadGIF keeps n frames at most. errNoAnim: the canvas or a frame is over
// maxGIFPixels, or the frames and the canvas (1 and 4 bytes a pixel) fail
// checkCost.
// ponytail: no GIF "disposal" handling, each frame is drawn on top of the one before.
// ponytail: one delay for the clip, the median of its frames — a pause on one
// frame is lost; a delay per frame in Frames and Media, read by animate, would keep it.
func loadGIF(ctx context.Context, asked bool, path string, maxW, maxH, n int) (*Frames, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, err := gif.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if !gifFits(cfg.Width, cfg.Height) {
		return nil, errNoAnim
	}
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	px := 0
	r, err := gifPreview(ctx, f, &px)
	if err != nil {
		return nil, err
	}
	if checkCost(cfg.Width, cfg.Height, float64(px)+4*float64(cfg.Width*cfg.Height), st.Size(), asked) != nil {
		return nil, errNoAnim
	}
	g, err := gif.DecodeAll(r)
	if err != nil {
		return nil, err
	}
	if len(g.Image) == 0 {
		return nil, errors.New(i18n.T("gif_empty"))
	}
	w, h := g.Config.Width, g.Config.Height // gifFits refused a zero size
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	// One scaler and one destination for every frame: the package-level
	// Scale makes both again at each call.
	dst := canvas
	var sc xdraw.Scaler
	if dw, dh := Fit(w, h, maxW, maxH); dw != w || dh != h {
		dst, sc = image.NewRGBA(image.Rect(0, 0, dw, dh)), xdraw.CatmullRom.NewScaler(dw, dh, w, h)
	}
	out := &Frames{W: dst.Bounds().Dx(), H: dst.Bounds().Dy()}
	var delays []time.Duration
	var at, next time.Duration // start of the frame in the clip, start of the next slot
	for i, fr := range g.Image {
		if len(out.PNG) >= n || ctx.Err() != nil {
			break
		}
		draw.Draw(canvas, fr.Bounds(), fr, fr.Bounds().Min, draw.Over) // every frame builds the canvas
		d := 100 * time.Millisecond
		if i < len(g.Delay) && g.Delay[i] > 0 {
			d = max(time.Duration(g.Delay[i])*10*time.Millisecond, 20*time.Millisecond)
		}
		delays = append(delays, d)
		if at >= next {
			if sc != nil {
				sc.Scale(dst, dst.Bounds(), canvas, canvas.Bounds(), xdraw.Src, nil)
			}
			b, err := encode(dst)
			if err != nil {
				return nil, err
			}
			out.PNG = append(out.PNG, b)
			if next += gifSlot; next <= at {
				// After a frame longer than a slot, the grid starts again from
				// it: no burst of kept frames to catch up.
				next = at + gifSlot
			}
		}
		at += d
	}
	if err := ctx.Err(); err != nil {
		return nil, err // cancelled: same answer as a video, never half a GIF
	}
	slices.Sort(delays)
	out.Delay = max(delays[len(delays)/2], gifSlot)
	return out, nil
}

// gifPreview gives the decoder at most maxFrames complete image blocks.
// A trailer ends the preview before the decoder can allocate later frames.
// px gets the pixels of the frames given.
func gifPreview(ctx context.Context, f *os.File, px *int) (io.Reader, error) {
	var header [13]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return nil, err
	}
	skip := func(n int64) error {
		_, err := io.CopyN(io.Discard, f, n)
		return err
	}
	if header[10]&0x80 != 0 {
		if err := skip(3 << (1 + (header[10] & 7))); err != nil {
			return nil, err
		}
	}
	for frames := 0; frames < maxFrames; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var tag [1]byte
		if _, err := io.ReadFull(f, tag[:]); err != nil {
			return nil, err
		}
		switch tag[0] {
		case 0x3b:
			end, err := f.Seek(0, io.SeekCurrent)
			return io.NewSectionReader(f, 0, end), err
		case 0x21:
			if err := skip(1); err != nil { // Extension label.
				return nil, err
			}
		case 0x2c:
			var descriptor [9]byte
			if _, err := io.ReadFull(f, descriptor[:]); err != nil {
				return nil, err
			}
			w, h := int(binary.LittleEndian.Uint16(descriptor[4:6])), int(binary.LittleEndian.Uint16(descriptor[6:8]))
			if !gifFits(w, h) {
				return nil, errNoAnim
			}
			*px += w * h
			if descriptor[8]&0x80 != 0 {
				if err := skip(3 << (1 + (descriptor[8] & 7))); err != nil {
					return nil, err
				}
			}
			if err := skip(1); err != nil { // LZW code size.
				return nil, err
			}
			frames++
		default:
			return nil, errors.New("gif: invalid block")
		}
		for {
			if _, err := io.ReadFull(f, tag[:]); err != nil {
				return nil, err
			}
			if tag[0] == 0 {
				break
			}
			if err := skip(int64(tag[0])); err != nil {
				return nil, err
			}
		}
	}
	end, err := f.Seek(0, io.SeekCurrent)
	return io.MultiReader(io.NewSectionReader(f, 0, end), strings.NewReader(";")), err
}

// sideRotation : the ffprobe entry that reads the rotation of a stream. Only
// an ffprobe that knows it (FFmpeg 5.1 and later) gets it: an older one
// refuses an unknown section, and every video would fail. With an old
// ffprobe a rotated video keeps its stored size.
var sideRotation = sync.OnceValue(func() string {
	out, err := ffCmd(context.Background(), "", "ffprobe", "-hide_banner", "-sections").Output()
	if err != nil || !bytes.Contains(out, []byte("/stream_side_data\n")) {
		return ""
	}
	return ":stream_side_data=rotation"
})

// upright gives the size shown of a video stream stored at w x h. ffmpeg
// turns the frames by the rotation of the stream before the filters, so a
// quarter turn swaps the sides. line is the stream line of ffprobe: from its
// field n on, one field per side data of the stream (sideRotation), its
// rotation in degrees or empty. A field that is not an integer is not a
// rotation and changes nothing.
func upright(w, h int, line string, n int) (int, int) {
	fs := strings.Split(line, ",")
	for _, f := range fs[min(n, len(fs)):] {
		if r, err := strconv.Atoi(f); err == nil && (r%180 == 90 || r%180 == -90) {
			return h, w
		}
	}
	return w, h
}

// loadVideo : fixed arguments, never a shell. The raw output is read as it
// comes and encoded to PNG here (no PNG encoder on the ffmpeg side to parse).
func loadVideo(ctx context.Context, path string, maxW, maxH, frames int, progress func(*Frames)) (*Frames, error) {
	if !HaveFFmpeg {
		return nil, errors.New(i18n.T("ffmpeg_absent"))
	}
	frames = min(max(frames, 1), maxVideoFrames)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	out, err := ffCmd(ctx, path, "ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=codec_name,width,height,r_frame_rate"+sideRotation(), "-of", "csv=p=0", "-protocol_whitelist", "file,pipe", "-i", path).Output()
	if err != nil {
		return nil, fmt.Errorf(i18n.T("ffprobe_error"), err)
	}
	line := strings.TrimSpace(string(out))
	codec, dims, _ := strings.Cut(line, ",")
	var w, h, num, den int
	n, _ := fmt.Sscanf(dims, "%d,%d,%d/%d", &w, &h, &num, &den)
	if n < 2 || w <= 0 || h <= 0 {
		return nil, fmt.Errorf(i18n.T("ffprobe_output"), out)
	}
	w, h = upright(w, h, line, 4)
	// One RGBA frame at the size of the source, read by the scale filter; no
	// proportion: a clip of a few seconds can weigh little.
	if err := checkCost(w, h, float64(w)*float64(h)*4, 0, true); err != nil {
		return nil, err
	}
	// Down to 10 fps at most; a slower source keeps its rate, otherwise ffmpeg
	// would repeat frames. Delay = the real interval.
	fps := 10.0
	if n == 4 && num > 0 && den > 0 && float64(num)/float64(den) < fps {
		fps = float64(num) / float64(den)
	}
	w, h = Fit(w, h, maxW, maxH)
	w, h = max(w&^1, 2), max(h&^1, 2) // even size for ffmpeg
	args := []string{"-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe"}
	if codec == "vp9" && haveLibvpx() {
		args = append(args, "-c:v", "libvpx-vp9") // keeps the alpha
	}
	cmd := ffCmd(ctx, path, "ffmpeg", append(args, "-i", path,
		"-vf", fmt.Sprintf("fps=%g,scale=%d:%d", fps, w, h),
		"-frames:v", strconv.Itoa(frames),
		"-f", "rawvideo", "-pix_fmt", "rgba", "-")...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		cmd.Process.Kill() // early exit (budget): ffmpeg does not stay stuck on the pipe
		cmd.Wait()
	}()
	res := &Frames{W: w, H: h, Delay: max(time.Duration(float64(time.Second)/fps), 20*time.Millisecond)}
	buf := make([]byte, w*h*4)
	used := 0
	for len(res.PNG) < frames && used < videoBudget && ctx.Err() == nil {
		if _, err := io.ReadFull(stdout, buf); err != nil {
			break
		}
		// The PNG is made before buf is read again: the encoder keeps nothing of it.
		// rgba of ffmpeg is straight alpha: NRGBA, not the premultiplied RGBA.
		b, err := encode(&image.NRGBA{Pix: buf, Stride: w * 4, Rect: image.Rect(0, 0, w, h)})
		if err != nil {
			return nil, err
		}
		res.PNG = append(res.PNG, b)
		used += len(b)
		// Snapshot: the frames already decoded go to the screen while the rest
		// arrives (the slice grows, the PNGs never change).
		if progress != nil && len(res.PNG)%progressStep == 0 && len(res.PNG) < frames {
			progress(&Frames{PNG: slices.Clone(res.PNG), W: w, H: h, Delay: res.Delay})
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err // cancelled: what was decoded goes with the decoding
	}
	if len(res.PNG) == 0 {
		return nil, errors.New(i18n.T("ffmpeg_no_frame"))
	}
	return res, nil
}

// ProbeVideo reads the size of the first video stream and the length of a
// media file. It is the send side: a failure only means "no attribute to
// attach", the file then goes out as a plain document.
func ProbeVideo(ctx context.Context, path string) (w, h int, dur time.Duration, err error) {
	if !HaveFFmpeg {
		return 0, 0, 0, errors.New(i18n.T("ffmpeg_absent"))
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := ffCmd(ctx, path, "ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height"+sideRotation()+":format=duration", "-of", "csv=p=0", "-protocol_whitelist", "file,pipe", "-i", path).Output()
	if err != nil {
		return 0, 0, 0, fmt.Errorf(i18n.T("ffprobe_error"), err)
	}
	// Two lines at most: "w,h" and the rotation fields for the video stream —
	// missing for a sound file — then the length in seconds. The order is
	// fixed by ffprobe but each line is recognised on its own shape, not on
	// its rank.
	for _, ln := range strings.Split(string(out), "\n") {
		ln = strings.TrimSpace(ln)
		var a, b int
		if n, _ := fmt.Sscanf(ln, "%d,%d", &a, &b); n == 2 {
			w, h = upright(a, b, ln, 2)
		} else if s, e := strconv.ParseFloat(ln, 64); e == nil && s > 0 {
			dur = time.Duration(s * float64(time.Second))
		}
	}
	if dur <= 0 {
		return 0, 0, 0, fmt.Errorf(i18n.T("ffprobe_output"), out)
	}
	return w, h, dur, nil
}

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// maxSafeName : a name that comes back as a file name must stay one. A chat
// title has no bound on the network side: without the cut a name built from
// one gives an ENAMETOOLONG instead of a file. The output holds only
// [A-Za-z0-9_-], so cutting on a byte is safe.
const maxSafeName = 64

// SafeName replaces the unstable characters of a name (a chat title…) with
// _ : it can be used as a file name as it is.
func SafeName(s string) string {
	n := unsafeChars.ReplaceAllString(s, "_")
	if len(n) > maxSafeName {
		n = n[:maxSafeName]
	}
	return n
}

// FileName includes the network and chat ID so equal titles cannot collide.
func FileName(key model.ChatKey, chat string, msgID int, date time.Time, ext string) string {
	c := SafeName(chat)
	if len(c) > 30 {
		c = c[:30]
	}
	return fmt.Sprintf("%s_%s_%d_%s_%d%s", date.Format("20060102-150405"), SafeName(key.Net), key.ID, c, msgID, ext)
}

// Extension gives a known media suffix, or .bin for an unknown MIME type.
func Extension(mime string) string {
	mime, _, _ = strings.Cut(mime, ";")
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "video/quicktime":
		return ".mov"
	case "audio/mpeg":
		return ".mp3"
	case "audio/ogg":
		return ".ogg"
	case "audio/flac":
		return ".flac"
	case "application/pdf":
		return ".pdf"
	case "text/plain":
		return ".txt"
	}
	return ".bin"
}

// allowedExtensions contains the file types accepted by the desktop opener.
// Unknown suffixes become .bin. This policy does not inspect file contents.
var allowedExtensions = map[string]bool{
	// images
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true,
	".bmp": true, ".tif": true, ".tiff": true, ".heic": true, ".avif": true,
	// video
	".mp4": true, ".webm": true, ".mkv": true, ".mov": true, ".avi": true,
	".m4v": true, ".mpg": true, ".mpeg": true, ".3gp": true,
	// audio
	".mp3": true, ".ogg": true, ".oga": true, ".opus": true, ".m4a": true,
	".aac": true, ".flac": true, ".wav": true,
	// office documents
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true,
	".ppt": true, ".pptx": true, ".odt": true, ".ods": true, ".odp": true,
	// archives
	".zip": true, ".tar": true, ".gz": true, ".7z": true,
	// plain text
	".txt": true, ".md": true, ".log": true, ".csv": true, ".json": true,
}

// SafeExtension uses a known MIME type, then an allowed filename suffix.
func SafeExtension(name, mime string) string {
	if ext := Extension(mime); ext != ".bin" {
		return ext
	}
	if ext := strings.ToLower(filepath.Ext(name)); allowedExtensions[ext] {
		return ext
	}
	return ".bin"
}

// OpenableFile reports whether a local file has an allowed suffix.
func OpenableFile(path string) bool { return allowedExtensions[strings.ToLower(filepath.Ext(path))] }

// launchers contains the suffixes of files the desktop runs instead of
// showing them. They never go to the desktop opener, even when asked.
var launchers = map[string]bool{
	".desktop": true, ".appimage": true, ".run": true, ".sh": true, ".jar": true,
	".exe": true, ".msi": true, ".bat": true, ".cmd": true, ".com": true, ".scr": true,
}

// Launcher reports whether a local file has the suffix of a launcher.
func Launcher(path string) bool { return launchers[strings.ToLower(filepath.Ext(path))] }

// maxOriginalName : bytes kept of the name of a received file; the file
// systems stop at 255, and the folder around it is named apart.
const maxOriginalName = 200

// OriginalName gives the name the sender gave a file, made safe as one name
// on the disk: a path separator, a control character or a bidi override
// becomes _, and a name too long is cut before its suffix. "" when nothing
// is left (an empty name, "." or ".."). A leading ".part-" becomes "_part-":
// the clean-up at start (cmd/ttyloom cleanFiles) removes the temporary
// download files of that name.
func OriginalName(name string) string {
	n := strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '/', r == '\\', r < 0x20, r >= 0x7f && r <= 0x9f, r >= 0x202a && r <= 0x202e,
			r >= 0x2066 && r <= 0x2069, r == utf8.RuneError:
			return '_'
		}
		return r
	}, name))
	if n == "." || n == ".." {
		return ""
	}
	if strings.HasPrefix(n, ".part-") {
		n = "_" + n[1:]
	}
	if len(n) > maxOriginalName {
		ext := filepath.Ext(n)
		if len(ext) > 16 {
			ext = ""
		}
		n = strings.ToValidUTF8(n[:maxOriginalName-len(ext)], "") + ext
	}
	return n
}

// Save puts a received file at path; write fills it. The directory gets
// 0700 and the file 0600: a private media must not be readable by the other
// accounts of the machine. write gets a temporary file of its own in the same
// directory, ".part-" and digits (cmd/ttyloom cleanFiles removes the ones a
// killed session leaves). Two downloads of the same media do not write to the
// same file, and a symbolic link at path is replaced, never followed. Only a
// whole file gets the name: on an error of write, of the close or of the
// rename, and on a panic of write, the temporary file goes and path stays as
// it was. An error of write comes before an error of the close. A file
// already at path is replaced: the caller decides before.
func Save(path string, write func(*os.File) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".part-*")
	if err != nil {
		return err
	}
	saved := false
	defer func() {
		if !saved {
			f.Close() // a second close only returns an error
			os.Remove(f.Name())
		}
	}()
	err = write(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	saved = err == nil
	return err
}
