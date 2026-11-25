package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/govlog/ttyloom/internal/config"
	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/media"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
)

// evFrames : decoded frames (UI goroutine → UI loop).
type evFrames struct {
	Media  *model.Media
	Frames *media.Frames
	Gen    int // generation of the preview (0: window media)
	// ctx : context of the decoding that produced this result. Cancelled =
	// nobody waits for it any more ("s", window closed, media freed), and it
	// lands on nothing.
	ctx context.Context
	// CellW/CellH : cell size of the decoding, carried to the media on arrival.
	// A stale result that comes last leaves its stale mark there: the next
	// placement starts again, and the state settles.
	CellW, CellH int
	// Partial : middle report of a video decoding that runs; the frames grow,
	// the decoding goes on.
	Partial bool
	Err     string
}

// avatarsOn tells whether avatars show (kitty only, the image is 2 cells).
func (u *UI) avatarsOn() bool { return u.images == "kitty" && u.cfg.Avatars }

// noteAvatar keeps the profile photo of a peer without downloading anything:
// the load starts at the first display (avatarAt).
// ponytail: no refresh when the peer changes photo; the cached file and the
// kitty image live for the session. To follow it, one would have to compare
// PhotoID and start again from MediaNone.
func (u *UI) noteAvatar(k model.ChatKey, loc any) {
	if k.ID == 0 || loc == nil || u.avatars[k] != nil {
		return
	}
	u.avatars[k] = &model.Media{Kind: model.MediaAvatar, Loc: loc, Ext: ".jpg", Mime: "image/jpeg"}
}

// avatarAt gives the avatar ready to place for the peer k, nil otherwise; it
// starts the load at the first display. The net of the key comes from what
// shows the avatar (the message, or the chat of the sidebar line): a photo
// handle only means something to the network that gave it.
func (u *UI) avatarAt(k model.ChatKey) *model.Media {
	md := u.avatars[k]
	if md == nil || !u.avatarsOn() {
		return nil
	}
	if md.State == model.MediaNone {
		b := u.netOf(k.Net)
		if b == nil {
			return nil
		}
		md.State = model.MediaLoading
		b.Download(u.backendContext(b), md, avatarPath(config.Expand(u.cfg.DownloadDir), k))
	}
	if md.State != model.MediaReady || len(md.Frames) == 0 {
		return nil
	}
	return md
}

// avatarPath : file of the avatar of the peer k, under its network — ids
// collide between networks, and "file already there" would otherwise hand one
// network the photo of another.
func avatarPath(dir string, k model.ChatKey) string {
	return filepath.Join(dir, "avatars", k.Net, strconv.FormatInt(k.ID, 10)+".jpg")
}

// resetAvatars : avatars to load again (change of image mode or of cell
// size). u.t.Kitty and not u.images: the mode may already have switched.
func (u *UI) resetAvatars() {
	for _, md := range u.avatars {
		u.cancelDecode(md)
		u.dropImage(md)
		md.State, md.Frames = model.MediaNone, nil
	}
}

// autoMedia starts the download when the media can be previewed and is under
// the limit. So does a sound with no wave and no length (waveless), whatever
// the image mode: its wave is text.
func (u *UI) autoMedia(m *model.Msg, visible bool) {
	md := m.Media
	if md == nil || md.State != model.MediaNone || !(waveless(md) || md.Previewable() && u.images != "off") {
		return
	}
	if md.Kind == model.MediaMap && (!u.cfg.Maps || !visible) { // third-party network: the user turns it on
		return
	}
	if md.Kind == model.MediaWebPage && !u.cfg.LinkPreviews { // cut previews: nothing to show
		return
	}
	if !u.autoSize(md) {
		return
	}
	u.download(m)
}

// autoSize : md is under the size limit of the downloads nobody asked for
// (auto_media_max_kb; 0: none of them).
func (u *UI) autoSize(md *model.Media) bool {
	return u.cfg.AutoMediaMaxKB > 0 && md.Size <= int64(u.cfg.AutoMediaMaxKB)*1024
}

// autoMediaPage : items swept by autoMediaWin, as many as one history page
// (loadHistory asks for 100). A window replayed from the disk cache holds up
// to cache_messages messages: starting every one of their downloads would
// flood the link for messages nobody scrolls back to.
//
// The cached messages older than that page load when their line shows
// (showItem, from draw).
const autoMediaPage = 100

// autoMediaWin starts the download of the media of the last items of w. The
// history replayed from the disk cache (bindChat) is covered by nothing else:
// history() only sweeps the ids of the network page, and there is no page at
// all when the sync brought nothing back — the window is then already Loaded
// and its media would stay labels until the next F4. Called where a window is
// shown (goTo, attach); the State != MediaNone guard of autoMedia makes every
// later pass a no-op, so no media is downloaded twice.
func (u *UI) autoMediaWin(w *Window) {
	items := w.Items
	if len(items) > autoMediaPage {
		items = items[len(items)-autoMediaPage:]
	}
	for _, it := range items {
		if it.Msg != nil {
			u.autoMedia(it.Msg, false)
		}
	}
}

func (u *UI) download(m *model.Msg) {
	b := u.netOf(m.Net)
	if b == nil {
		return
	}
	if m.Media.Kind == model.MediaMap {
		u.downloadMap(b, m.Media)
		return
	}
	u.fetch(b, m, m.Media, "")
}

// downloadFull : the larger variant of the photo of m (Media.Full), to a file
// of its own — the media of the line itself when the backend gave no variant.
func (u *UI) downloadFull(m *model.Msg) {
	md := full(m)
	if md == m.Media {
		u.download(m)
		return
	}
	if b := u.netOf(m.Net); b != nil {
		u.fulls[md] = true
		u.fetch(b, m, md, "_full")
	}
}

// full : the media the preview and "o" show — the larger variant when the
// backend gave one (a Telegram photo above 800 px), the media of the line otherwise.
func full(m *model.Msg) *model.Media {
	if f := m.Media.Full; f != nil {
		return f
	}
	return m.Media
}

// fetch downloads md, the media of m or its larger variant, into download_dir;
// suffix tells the file of the variant from the file of the line.
func (u *UI) fetch(b model.Backend, m *model.Msg, md *model.Media, suffix string) {
	if u.dls == nil {
		u.dls = map[*model.Media]dlOf{}
	}
	u.dls[md] = dlOf{key: m.Key(), id: m.ID, date: m.Date, path: u.filePath(m, md, suffix), b: b}
	u.startDL(md)
}

// dlOf : a download on its way — where it goes, and its message: the file
// takes the date of the message, and a dead Telegram reference is asked
// again through it (refetch).
type dlOf struct {
	key  model.ChatKey
	id   int
	date time.Time
	path string
	b    model.Backend
}

// startDL starts the download of md that u.dls holds.
func (u *UI) startDL(md *model.Media) {
	d := u.dls[md]
	md.State = model.MediaLoading
	u.invalidateMedia(md)
	// The file that went out (keepSent) is still there, whole: the backend
	// finds it and downloads nothing. d.path stays the one of download_dir,
	// so downloaded() leaves the time of the file of the user alone.
	path := d.path
	if st, err := os.Stat(md.Path); md.Path != "" && err == nil && st.Size() == md.Size {
		path = md.Path
	}
	d.b.Download(u.backendContext(d.b), md, path)
}

// filePath : where the file of md, the media of m or its larger variant
// (suffix), goes in download_dir. A file that keeps the name its sender gave
// it (keptName) goes to the folder of its conversation (namedPath); any
// other takes the name of its message.
func (u *UI) filePath(m *model.Msg, md *model.Media, suffix string) string {
	title := ""
	if c := u.chats[m.Key()]; c != nil {
		title = c.Title
	}
	return fileSpot(config.Expand(u.cfg.DownloadDir), title, u.dls, m, md, suffix)()
}

// fileSpot : filePath in two steps, with what it reads of the UI given —
// download_dir, the title of the conversation, the downloads on their way.
// It reads them, m and md at once; the function it gives looks at the disk
// and may run on another goroutine (the file browser).
func fileSpot(dir, title string, dls map[*model.Media]dlOf, m *model.Msg, md *model.Media, suffix string) func() string {
	// A media of m.More takes a file of its own, and so does its larger
	// variant: Download gives the lead back at once on a file already there,
	// and the name of the message alone would hand each one the file of the
	// first. Named by what the media is, not by its rank: an edit that drops
	// an attachment moves the ones after it a rank up.
	// ponytail: the first attachment keeps the name of the message, so an
	// edit that drops it gives its file to the new first one — as before this
	// change. Put the id of the attachment on Media and name every file by it
	// if that ever shows.
	if slices.Contains(m.More, m.Media) {
		h := fnv.New32a()
		fmt.Fprint(h, identOf(m.Media))
		suffix = "_" + strconv.FormatUint(uint64(h.Sum32()), 36) + suffix
	}
	path := filepath.Join(dir, media.FileName(m.Key(), title, m.ID, m.Date, suffix+md.Ext))
	if orig := keptName(md, path); orig != "" {
		return namedPath(dir, title, m, md, orig, strconv.Itoa(m.ID)+suffix, path, func(p string) bool {
			for other, d := range dls {
				if other != md && d.path == p {
					return true
				}
			}
			return false
		})
	}
	return func() string { return path }
}

// keptName : the name the sender gave the file of md when its file keeps
// it, else "" — the file then takes old, the name of its message. A
// document keeps it whatever its suffix: nothing decodes it. A photo, a
// video, an audio or a GIF keeps it only when its suffix is the one of
// md.Ext, the safe one (the suffix steers the decoders), and when it was not
// downloaded under old before the names were kept: it is not fetched twice.
func keptName(md *model.Media, old string) string {
	orig := media.OriginalName(md.Name)
	switch md.Kind {
	case model.MediaFile:
		return orig
	case model.MediaPhoto, model.MediaVideo, model.MediaAudio, model.MediaGIF:
		if _, err := os.Stat(old); err != nil && strings.EqualFold(filepath.Ext(orig), md.Ext) {
			return orig
		}
	}
	return ""
}

// namedPath : where a file that keeps its name goes — the folder of its
// conversation, download_dir/<network>/<conversation>/<name>. A name taken
// by the file of another message gets the tag of its own media: "report
// (1234).pdf"; so does a name another download on its way goes to (busy).
// The file of the message downloaded before under the name of the message
// (legacy) moves there: nothing is fetched twice. It reads m, md and busy at
// once; the function it gives does the disk part (fileSpot).
func namedPath(dir, chat string, m *model.Msg, md *model.Media, orig, tag, legacy string, busy func(string) bool) func() string {
	folder := filepath.Join(dir, media.SafeName(m.Net), cmp.Or(media.OriginalName(chat), strconv.FormatInt(m.ChatID, 10)))
	named := filepath.Join(folder, orig)
	ext := filepath.Ext(orig)
	tagged := filepath.Join(folder, strings.TrimSuffix(orig, ext)+" ("+tag+")"+ext)
	other, cur, size, date := busy(named), md.Path, md.Size, m.Date
	// Two names of before: the name of the message, and the folder of its own
	// the first version of the kept names gave it.
	own := filepath.Join(strings.TrimSuffix(legacy, md.Ext), orig)
	return func() string {
		path := named
		if taken(path, cur, size, date) || other {
			path = tagged
		}
		moveLegacy(path, date, legacy, own)
		return path
	}
}

// taken : a file is at path, and it is not the file of the media — cur, the
// file the media knows; the time of the file is not the date of its message
// (downloaded gives it that date), or its size differs from size.
func taken(path, cur string, size int64, date time.Time) bool {
	fi, err := os.Stat(path)
	if err != nil || cur == path {
		return false
	}
	return fi.ModTime().Unix() != date.Unix() || (size > 0 && fi.Size() != size)
}

// moveLegacy moves the file of a name of before to path when path is free,
// with the date of its message; flat is a file of download_dir, folder a
// file in a folder of its own, which goes once empty.
func moveLegacy(path string, date time.Time, flat, folder string) {
	if _, err := os.Stat(path); err == nil {
		return
	}
	for _, l := range []string{flat, folder} {
		if fi, err := os.Stat(l); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if os.MkdirAll(filepath.Dir(path), 0o700) == nil && os.Rename(l, path) == nil {
			os.Chtimes(path, date, date)
		}
		break
	}
	if fi, err := os.Stat(filepath.Dir(folder)); err == nil && fi.IsDir() {
		os.Remove(filepath.Dir(folder)) // an empty folder only
	}
}

// refetch : a Telegram file reference lasts a while, and a message kept on
// the disk may carry a dead one (FILE_REFERENCE_EXPIRED). The page around
// its message is asked once (refreshRefs takes the answer); md stays
// loading meanwhile. false: nothing to ask, the failure stands.
func (u *UI) refetch(md *model.Media, d dlOf, err string) bool {
	c := u.chats[d.key]
	if !strings.Contains(err, "FILE_REFERENCE") || u.refreshed[md] || c == nil {
		return false
	}
	if u.refreshed == nil {
		u.refreshed, u.refs = map[*model.Media]bool{}, map[model.ChatKey][]refAsk{}
	}
	u.refreshed[md] = true
	u.refs[d.key] = append(u.refs[d.key], refAsk{md, d})
	d.b.LoadHistoryAround(u.backendContext(d.b), c, d.id, 3)
	return true
}

// refAsk : a media waiting for the fresh reference of its message.
type refAsk struct {
	md *model.Media
	d  dlOf
}

// refreshRefs : a page around a message (refetch). Each media waiting for
// that message takes the reference the network gives now, and its download
// starts over; one whose message is no longer there fails. With no window
// on the chat to keep them, the fresh messages go to the disk: the next
// opening finds live references.
func (u *UI) refreshRefs(key model.ChatKey, e model.EvHistory) {
	if !e.Around || len(u.refs[key]) == 0 {
		return
	}
	var keep []refAsk
	var fresh []model.Msg
	for _, a := range u.refs[key] {
		if a.d.id != e.AroundID {
			keep = append(keep, a)
			continue
		}
		i := slices.IndexFunc(e.Msgs, func(m model.Msg) bool { return m.ID == a.d.id })
		var src *model.Media
		if i >= 0 {
			src = sameMedia(&e.Msgs[i], a.md)
		}
		if src == nil || src.Loc == nil {
			u.downloaded(model.EvDownloaded{Media: a.md, Err: cmp.Or(e.Err, i18n.T("file_ref_gone"))})
			continue
		}
		a.md.Loc = src.Loc
		fresh = append(fresh, e.Msgs[i])
		u.dls[a.md] = a.d
		u.startDL(a.md)
	}
	u.refs[key] = keep
	if cc := u.cacheFor(key.Net); cc != nil && len(fresh) > 0 && u.ws.ForChat(key) < 0 {
		u.bg(func() { saveMerged(cc, key.ID, fresh) })
	}
}

// sameMedia : the media of m that is md as the network gives it now — the
// media, its larger variant or an attachment with the same identity.
func sameMedia(m *model.Msg, md *model.Media) *model.Media {
	all := append([]*model.Media{m.Media}, m.More...)
	if m.Media != nil && m.Media.Full != nil {
		all = append(all, m.Media.Full)
	}
	for _, c := range all {
		if c != nil && identOf(c) == identOf(md) {
			return c
		}
	}
	return nil
}

// downloadMap : "download" of an OSM map — no Telegram Loc, a separate
// network path (Backend.DownloadMap) but the same event back
// (model.EvDownloaded): downloaded() treats it like a photo. The backend is
// handed down by download(): a Media alone names no network.
func (u *UI) downloadMap(b model.Backend, md *model.Media) {
	path := filepath.Join(config.Expand(u.cfg.DownloadDir), "maps", media.MapName(md.Lat, md.Long))
	md.State = model.MediaLoading
	u.invalidateMedia(md)
	b.DownloadMap(u.backendContext(b), md, path)
}

// invalidateMedia : the lines that show md are drawn again.
// ponytail: every window is swept — a Media names no chat, and most callers
// (download done, frames decoded) hold nothing else. Index the media by window
// at Upsert time if the downloads of a window open ever stutter.
func (u *UI) invalidateMedia(md *model.Media) {
	for _, w := range u.ws.List {
		w.InvalidateMedia(md)
	}
	u.agg.InvalidateMedia(md)
}

func (u *UI) downloaded(e model.EvDownloaded) {
	md := e.Media
	md.DLDone, md.DLTotal = 0, 0
	if u.gridOrphan[md] { // picture of a box closed meanwhile: nobody waits for it
		delete(u.gridOrphan, md)
		return
	}
	d, mine := u.dls[md]
	delete(u.dls, md)
	if e.Err != "" && mine && u.refetch(md, d, e.Err) {
		return // the download starts over with a fresh reference
	}
	isFull := u.fulls[md]
	delete(u.fulls, md)
	if e.Err != "" {
		if u.fileNext[md] != nil { // asked by a key or a menu: the failure is said
			u.sys(i18n.T("file_failed", render.CleanLine(cmp.Or(md.Name, md.Label)), e.Err))
		}
		delete(u.fileNext, md) // the next download of md, whatever starts it, opens nothing
		md.State, md.Err, md.Refused = model.MediaFailed, e.Err, false
		if v := u.viewer; v != nil && v.src == md {
			v.md.State, v.md.Err = model.MediaFailed, e.Err
		}
		u.invalidateMedia(md)
		return
	}
	md.Path = e.Path
	// The file takes the date of its message (taken). Only the file asked
	// for: one the network gives of its own (an IRC send, the file that
	// went out) belongs to the user and keeps its time.
	if mine && e.Path == d.path {
		os.Chtimes(e.Path, d.date, d.date)
	}
	if do := u.fileNext[md]; do != nil {
		delete(u.fileNext, md)
		do(md)
	}
	if v := u.viewer; v != nil && v.src == md {
		u.viewLoad() // preview open, waiting for the file
	}
	if isFull { // larger variant: no line shows it, nothing to decode inline
		md.State = model.MediaReady
		return
	}
	if !md.Previewable() || u.images == "off" {
		md.State = model.MediaReady
		u.invalidateMedia(md)
		return
	}
	// A GIF off the screen: up to 100 frames that nobody may scroll back to
	// see. The file is there, the line decodes it when it shows (showItem).
	if md.Kind == model.MediaGIF && !u.mediaShown(md) {
		md.State = model.MediaReady
		u.invalidateMedia(md)
		return
	}
	u.decodeFor(md)
}

// mediaShown tells whether md shows: on a line of the last frame, or in a cell
// of the picture box or of the picker.
func (u *UI) mediaShown(md *model.Media) bool {
	for _, h := range u.hits {
		if h.item != nil && h.item.Msg != nil && h.item.Msg.Media == md {
			return true
		}
	}
	t := u.thumbBox()
	return t != nil && ownsThumb(t, md) || u.customOwns(md)
}

// decodeFor decodes md in the box of what shows it: a cell of the GIF box
// or of the media browser, an emoji of the picker, else the line of a message.
func (u *UI) decodeFor(md *model.Media) {
	switch t := u.thumbBox(); {
	case t != nil && ownsThumb(t, md):
		u.gridDecode(t.grid(), md)
	case u.customOwns(md):
		u.customDecode(md)
	default:
		maxW, maxH := u.imageBox(md)
		u.loadFrames(md, maxW, maxH, u.frameCount(md), 0)
	}
}

// frameCount gives the frames to decode for md — 1 for a still image as well
// as for the thumbnail of a video, the whole GIF, the config cap for a video
// whose play has started.
func (u *UI) frameCount(md *model.Media) int {
	switch {
	case md.Kind == model.MediaGIF:
		return 100
	case render.Playing(md):
		return u.videoFrames()
	}
	return 1
}

// autoplay : video = autoplay, the whole clip decoded so that animate() runs
// it and loops it with no key press ("s" stops it, "l" takes the lead back).
// Called from draw() for the lines on the screen only: it used to start from
// the download on, so a hidden window or a message far above the view decoded
// its videos whole for nothing.
func (u *UI) autoplay(it *Item) {
	if u.cfg.Video != "autoplay" || u.images == "off" {
		return
	}
	md := mediaOfItem(it) // downloaded and decoded: State ready
	// Want != 0 : a decoding already runs. Paused : stopped by "s", or a clip
	// with a single frame (framesLoaded), and neither asks to be played again.
	if md == nil || md.Kind != model.MediaVideo || md.Path == "" ||
		md.Paused || md.Want != 0 || len(md.Frames) > 1 {
		return
	}
	maxW, maxH := u.imageBox(md)
	u.loadFrames(md, maxW, maxH, u.videoFrames(), 0)
}

// showItem : the line of it is on the screen. Its media starts its download
// when nothing holds it — never asked, or frames dropped by framesBudget: the
// file on disk gives the lead back at once —, its decoding when it was
// downloaded off the screen, and an autoplay video takes its frames. it is
// nil on a separator line.
func (u *UI) showItem(it *Item) {
	if it == nil || it.Msg == nil {
		return
	}
	u.autoMedia(it.Msg, true)
	if md := it.Msg.Media; md != nil && md.State == model.MediaReady && len(md.Frames) == 0 && md.Want == 0 &&
		md.Path != "" && md.Previewable() && u.images != "off" {
		md.State = model.MediaLoading // the label says so for the time of the decoding
		u.decodeFor(md)
	}
	u.autoplay(it)
	u.showWave(it)
}

// videoFrames gives the frame cap of a video play (media bounds it in turn in
// number and in bytes). Two at least: under that, nothing to animate.
func (u *UI) videoFrames() int { return max(u.cfg.VideoFrames, 2) }

// playPause : key "l" on a downloaded video — mpv when there is one (playOut),
// otherwise the frames of ffmpeg inline (playInline). A video playing inline
// (autoplay, mpv fallback) keeps "l" as its pause; once stopped by "s", it is
// at rest and "l" goes to mpv.
func (u *UI) playPause(md *model.Media, maxW, maxH, gen int) {
	if !u.playOut(md, maxW, maxH, gen) {
		u.playInline(md, maxW, maxH, gen)
	}
}

// player starts the external player; a test puts a fake one.
var player = media.MPV

// evPlayed : the external player has ended (player goroutine → UI loop).
// W, H and Gen are the box of the "l" that started it, for the fallback.
type evPlayed struct {
	Media     *model.Media
	W, H, Gen int
	Err       error
	back      func()
}

// playOut : mpv takes the whole terminal — sound, seek,
// its own keys, "q" quits — until it ends; meanwhile the events keep coming
// and nothing is drawn. false: no mpv here.
// ponytail: the frames of the inline GIFs are still encoded for nothing while
// mpv plays (writes dropped by the terminal); skip animate if it ever costs.
func (u *UI) playOut(md *model.Media, maxW, maxH, gen int) bool {
	if render.Stoppable(md) || !media.HaveMPV || md.Kind != model.MediaVideo || md.Path == "" {
		return false
	}
	u.stopAudio() // one player with sound: mpv has the one of the video
	ct := os.Getenv("COLORTERM")
	cmd := player(u.ctx, md.Path, media.Screen{Kitty: u.t.Kitty, Shm: u.t.KittyShm, Anim: u.t.KittyAnim, Sixel: u.t.Sixel,
		Ghostty:   os.Getenv("TERM_PROGRAM") == "ghostty" || strings.Contains(os.Getenv("TERM"), "ghostty"),
		TrueColor: ct == "truecolor" || ct == "24bit"})
	cmd.Stdin, cmd.Stdout = os.Stdin, os.Stdout
	back := u.t.Hand()
	go func() {
		err := cmd.Run()
		// Exit 4: quit by Ctrl+C (its binding "quit 4"), not a failure.
		if ee := (*exec.ExitError)(nil); errors.As(err, &ee) && ee.ExitCode() == 4 {
			err = nil
		}
		u.post(evPlayed{Media: md, W: maxW, H: maxH, Gen: gen, Err: err, back: back})
	}()
	return true
}

// played : the terminal comes back. The player cleared the screen and every
// kitty image: everything is sent again, as at the first frame. A player that
// failed (old mpv, file it cannot read) leaves the play to ffmpeg.
func (u *UI) played(e evPlayed) {
	e.back()
	u.dropKitty()
	u.kplaced = nil
	u.clear()
	if e.Err != nil {
		u.sys(i18n.T("mpv_failed", e.Err))
		u.playInline(e.Media, e.W, e.H, e.Gen)
	}
}

// playInline : first press, the frames decode in the background in maxW x
// maxH px (0x0: the box of the image block of the message), and the animation
// starts at the first partial report. After that: pause / resume.
// ponytail: no sound — mpv plays it, or "o" opens the desktop player.
func (u *UI) playInline(md *model.Media, maxW, maxH, gen int) {
	if render.Playing(md) {
		md.Paused = !md.Paused
		md.Next = time.Now().Add(md.Delay)
		u.invalidateMedia(md) // the palette switches "l play" ↔ "l pause"
		return
	}
	if u.images == "off" {
		u.sys(i18n.T("images_off"))
		return
	}
	if !media.HaveFFmpeg {
		u.sys(i18n.T("ffmpeg_missing"))
		return
	}
	if maxW <= 0 || maxH <= 0 {
		maxW, maxH = u.imageBox(md)
	}
	md.Paused = false
	u.loadFrames(md, maxW, maxH, u.videoFrames(), gen)
}

// stopVideo : key "s" — back to the first frame, play stopped. The frames
// stay in memory, "l" starts again at once.
func (u *UI) stopVideo(md *model.Media) {
	if u.cancelDecode(md) {
		// The decoding stopped in the middle: what it had already given is a
		// truncated clip. Kept whole, render.Playing would stay true and "l"
		// would only flip the pause, looping that stump for ever. One frame
		// left, and "l" goes back through loadFrames. A new array: the old one
		// would keep every frame past the first alive, out of sight of the budget.
		md.Frames = slices.Clone(md.Frames[:min(1, len(md.Frames))])
	}
	md.Paused, md.Frame = true, 0
	u.retireKitty(md) // the screen carries the last animated frame
	u.invalidateMedia(md)
}

// cancelDecode ends the decoding running on md, if there is one: the ffmpeg
// goes with it and the result, should it still come, lands on nothing
// (framesLoaded). One decoding at a time per media, preview included — the
// marks md.Want and md.CellW are already shared by the two paths.
// true when a decoding was really running.
func (u *UI) cancelDecode(md *model.Media) bool {
	cancel := u.decodes[md]
	if cancel == nil {
		return false
	}
	cancel()
	delete(u.decodes, md)
	md.Want = 0 // the "decoding %" label stops with the decoding
	return true
}

// loadFrames decodes md in the background in maxW x maxH px; the result comes
// back through evFrames, tagged gen (generation of the preview, 0 elsewhere).
func (u *UI) loadFrames(md *model.Media, maxW, maxH, frames, gen int) {
	path, mime, kind := md.Path, md.Mime, md.Kind // captured: the goroutine does not read the state of the UI
	cw, ch, _, _ := u.cells()
	if cw <= 0 || ch <= 0 {
		// Kitty with a cell size not known yet: render.Box would give a block of
		// zero line, the image would never be placed, and redecode — which runs
		// at placement time — would never start it again. The media stays
		// loading rather than failing; the mode is resolved again, and the
		// media decoded again, at the first size that carries the cell.
		return
	}
	u.cancelDecode(md)          // the decoding before, if one is still running
	md.CellW, md.CellH = cw, ch // mark set at start: only one decoding in flight
	md.Want = frames            // progress shown in the label
	ctx, cancel := context.WithCancel(u.ctx)
	if u.decodes == nil {
		u.decodes = map[*model.Media]context.CancelFunc{}
	}
	u.decodes[md] = cancel
	if u.decodeSlots == nil {
		u.decodeSlots = make(chan struct{}, 2)
	}
	slots := u.decodeSlots
	go func() {
		post := func(ev evFrames) {
			select {
			case u.events <- ev:
				return
			default:
			}
			select {
			case u.events <- ev:
			case <-ctx.Done():
			}
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			post(evFrames{Media: md, Gen: gen, ctx: ctx})
			return
		}
		// No cancel() here: the result is on its way to the UI loop, which reads
		// the context to know whether anybody still wants it. framesLoaded ends
		// the context once it has taken the frames.
		defer func() {
			if r := recover(); r != nil {
				post(evFrames{Media: md, Gen: gen, ctx: ctx, Err: i18n.T("panic", r)})
			}
		}()
		var progress []func(*media.Frames)
		if kind == model.MediaVideo && frames > 1 { // play: shown from the first frames on
			progress = append(progress, func(f *media.Frames) {
				post(evFrames{Media: md, Frames: f, Gen: gen, ctx: ctx, CellW: cw, CellH: ch, Partial: true})
			})
		}
		load := media.Load // a line, a box, an emoji: nobody asked for it
		if gen != 0 {      // the preview: the user asked for this media (v, a click)
			load = media.LoadAsked
		}
		f, err := load(ctx, path, mime, maxW, maxH, frames, progress...)
		ev := evFrames{Media: md, Frames: f, Gen: gen, ctx: ctx, CellW: cw, CellH: ch}
		if err != nil {
			ev.Err = err.Error()
		}
		post(ev)
		if note := media.SandboxNote(); note != "" { // after the first run of ffmpeg: its mode, once
			u.post(model.EvLog{Level: "INFO", Msg: note})
		}
	}()
}

// imageBox gives the target size in pixels for the display mode.
func (u *UI) imageBox(md *model.Media) (int, int) {
	cellW, cellH, maxCols, maxRows := u.cells()
	if md.Kind == model.MediaAvatar {
		return 2 * cellW, cellH
	}
	if md.Kind == model.MediaWebPage {
		maxRows = min(maxRows, render.MaxLinkRows) // same cap as the block of the message
	}
	cols, rows := maxCols, maxRows
	if md.W > 0 && md.H > 0 {
		cols, rows = render.Box(md.W, md.H, maxCols, maxRows, cellW, cellH)
	}
	return cols * cellW, rows * cellH
}

func (u *UI) framesLoaded(e evFrames) {
	// Decoding cancelled ("s", window closed, media freed): its result, partial
	// or final, is of no use to anybody.
	if e.ctx != nil && e.ctx.Err() != nil {
		return
	}
	if !e.Partial {
		if cancel := u.decodes[e.Media]; cancel != nil {
			cancel() // decoding over, result taken: the context ends with it
			delete(u.decodes, e.Media)
		}
	}
	// Preview: a decoding started for a stale box (resize) or for a preview
	// already closed does not overwrite the current result.
	if e.Gen != 0 {
		if v := u.viewer; v == nil || v.md != e.Media || v.gen != e.Gen {
			return
		}
	}
	md := e.Media
	// Decoding back after a free (window closed, display mode changed):
	// MediaNone is set only by those paths, so the media must not come back to
	// life with its frames and start animating again.
	if e.Gen == 0 && md.State == model.MediaNone {
		return
	}
	if e.Err != "" {
		md.State, md.Err, md.Want = model.MediaFailed, e.Err, 0
		md.Refused = true // the file is there: a new download would bring the same refusal
		u.invalidateMedia(md)
		return
	}
	// Video play: the frames only grow, the image in place stays good and the
	// animation does not start from zero at each report.
	grow := e.Partial || (render.Playing(md) && len(e.Frames.PNG) >= len(md.Frames))
	if !grow {
		md.Frame, md.Next = 0, time.Now().Add(e.Frames.Delay)
	}
	// New frames (first decoding or zoom): the image sent to the terminal is
	// stale. Its id leaves the media — the next placement sends it again — but
	// it is freed only at the end of the next frame, after the new one is
	// placed. A play that runs keeps its own: the next frame goes right after
	// through animate(), with no blink — but on pause, where nothing would be
	// sent again.
	if !e.Partial && (!grow || md.Paused) {
		u.retireKitty(md)
	}
	want := md.Want // frames asked of this decoding, before the counter is cleared
	md.Frames, md.FrameW, md.FrameH, md.Delay = e.Frames.PNG, e.Frames.W, e.Frames.H, e.Frames.Delay
	md.CellW, md.CellH = e.CellW, e.CellH
	if !e.Partial {
		md.Want = 0
	}
	md.State, md.Err = model.MediaReady, ""
	// A play decoding that comes back with a single frame has nothing to
	// animate: the media stays at rest, and autoplay does not ask for it again
	// at each repaint.
	if !e.Partial && want > 1 && len(md.Frames) < 2 {
		md.Paused = true
	}
	u.framesLRU.note(md)
	u.evictFrames(md)
	u.invalidateMedia(md) // the kitty send starts from draw(), at placement time
}

// animate moves the visible GIFs of the current window on. true when a repaint is needed (halfblock).
// In kitty the frame is sent straight to its position, on the second buffer —
// unless the terminal plays the animation itself (animKitty).
func (u *UI) animate(now time.Time) bool {
	redraw := false
	wrote := false
	x0, _ := u.layout()
	stream := kittyStream
	for i, p := range u.placed {
		md := p.img.Media
		if slices.ContainsFunc(u.placed[:i], func(q placed) bool { return q.img.Media == md }) {
			continue // one more placement of a media stepped already (a part around a box, the hover): done with it
		}
		if md.KittyAnim > 0 && u.images == "kitty" {
			wrote = u.animKitty(md, &stream) || wrote
			continue
		}
		if len(md.Frames) < 2 || md.Paused || now.Before(md.Next) || u.gifStill(md) {
			continue
		}
		md.Frame = (md.Frame + 1) % len(md.Frames)
		md.Next = now.Add(md.Delay)
		if u.images == "kitty" {
			// Double buffer: the new frame is sent and placed on the other id, and
			// it covers the old one; the placement of the old one is erased only
			// after (d=i: placements only, data kept). Erasing first gave a black
			// hole for the time of the decoding.
			old := md.KittyID
			if md.KittyAlt == 0 {
				u.kittyID++
				md.KittyAlt = u.kittyID
			}
			// The bytes of the frame go first, with the cursor where it is: the
			// placement that follows moves it onto the image, hidden meanwhile —
			// the terminal would draw it there between two writes, an erratic
			// blink on the input line. A placement is a few bytes, the frame
			// tens of kilobytes: hidden around the whole of it, the cursor went
			// out for a good part of every frame.
			u.t.WriteString(media.KittyTransmit(md.KittyAlt, md.Frames[md.Frame]))
			u.t.WriteString("\x1b[?25l\x1b[s")
			if u.kplaced == nil {
				u.kplaced = map[kplace]bool{}
			}
			for _, q := range u.placed[i:] { // every placement of md: d=i below takes them all
				if q.img.Media != md {
					continue
				}
				u.t.WriteString("\x1b[" + strconv.Itoa(q.row+1) + ";" + strconv.Itoa(x0+q.img.Col+1) + "H")
				// q.pid : same pid as draw(), replacement in place; q.crop : the
				// zoomed preview or the part keeps its sub-rectangle.
				u.t.WriteString(media.KittyPlace(md.KittyAlt, q.pid, q.img.Cols, q.img.Rows, u.kittyZ(), q.crop))
			}
			if old != 0 {
				u.t.WriteString(media.KittyDeletePlacement(old, 0))
			}
			u.t.WriteString("\x1b[u")
			// d=i took every placement of the old id: without this update, the
			// diff of the next frame would drop the new ones.
			u.forgetKitty(old)
			for _, q := range u.placed[i:] {
				if q.img.Media == md {
					u.kplaced[kplace{id: md.KittyAlt, pid: q.pid}] = true
				}
			}
			md.KittyID, md.KittyAlt = md.KittyAlt, old
			wrote = true
		}
	}
	if u.images == "halfblock" {
		if t := u.thumbBox(); t != nil && u.viewer == nil { // picture box: its live cell alone plays
			g := t.grid()
			if lo, hi := g.visible(); g.live >= lo && g.live < hi {
				if md := t.thumb(g.live); md != nil && len(md.Frames) > 1 && !now.Before(md.Next) {
					md.Frame = (md.Frame + 1) % len(md.Frames)
					md.Next = now.Add(md.Delay)
					redraw = true
				}
			}
		}
		if v := u.viewer; v != nil { // preview: only its image is drawn
			md := v.md
			if len(md.Frames) > 1 && !md.Paused && !now.Before(md.Next) {
				md.Frame = (md.Frame + 1) % len(md.Frames)
				md.Next = now.Add(md.Delay)
				redraw = true
			}
		} else {
			// The rows of the last frame only: a GIF off the screen holds. A block
			// takes several rows; past the first, md.Next makes them no-ops.
			for _, h := range u.hits {
				it := h.item
				if it == nil {
					continue
				}
				if md := mediaOfItem(it); md != nil && len(md.Frames) > 1 && !md.Paused && !now.Before(md.Next) && !u.gifStill(md) {
					md.Frame = (md.Frame + 1) % len(md.Frames)
					md.Next = now.Add(md.Delay)
					it.lines = nil
					redraw = true
				}
			}
		}
	}
	if wrote {
		if u.cursorShown() {
			u.t.WriteString("\x1b[?25h")
		}
		u.t.Flush()
	}
	return redraw
}

// kittyStream : bytes of frames sent a tick to the terminals that animate,
// every media together: a long GIF goes out over a few ticks and never holds
// the screen (ssh), while it plays what it already has.
const kittyStream = 256 << 10

// animBudget : RGBA bytes the animations played by the terminal may take
// there. Ghostty composes every frame whole (W x H x 4) and keeps 320 MB of
// images a screen, evicting others to make room for a frame: half of it
// leaves the still images their place. Over it, a GIF goes back to the frames
// sent one at a time.
const animBudget = 160 << 20

// animNative tells whether the terminal can play md itself, as its image is
// sent. Videos stay on the frames sent one at a time: hundreds of frames, and
// they grow while they decode.
func (u *UI) animNative(md *model.Media) bool {
	if len(md.Frames) < 2 || md.Kind == model.MediaVideo || !u.t.KittyAnim {
		return false
	}
	used := 0
	for _, o := range u.kittyLRU.list {
		if o != md && o.KittyAnim > 0 {
			used += animSize(o)
		}
	}
	return used+animSize(md) <= animBudget
}

// animSize : what the frames of md take in the terminal, in RGBA.
func animSize(md *model.Media) int { return md.FrameW * md.FrameH * 4 * len(md.Frames) }

// animKitty : a media the terminal plays itself. Its frames follow the root
// one within the stream budget, only while it plays (gifplay off or hover:
// nothing sent for a GIF that holds), and the play state follows gifStill and
// the pause. true when something was written.
func (u *UI) animKitty(md *model.Media, stream *int) bool {
	wrote := false
	play := !md.Paused && !u.gifStill(md)
	for play && md.KittyAnim < len(md.Frames) && *stream > 0 {
		f := md.Frames[md.KittyAnim]
		u.t.WriteString(media.KittyFrame(md.KittyID, f, md.Delay))
		*stream -= len(f)
		md.KittyAnim++
		wrote = true
	}
	run := 1 // stopped: the terminal holds the frame shown
	switch {
	case !play:
	case md.KittyAnim < len(md.Frames):
		run = 2 // plays what it has, waits on the last frame for the rest
	default:
		run = 3
	}
	if run != md.KittyRun {
		u.t.WriteString(media.KittyAnimate(md.KittyID, run, md.Delay))
		md.KittyRun, wrote = run, true
	}
	return wrote
}

// gifStill : /set gifplay — a GIF of the messages holds its frame: off, or
// hover with the pointer on another message. The preview plays whatever the
// setting, a picture box its live cell alone (grid.go); videos have /set
// video.
func (u *UI) gifStill(md *model.Media) bool {
	if still, ok := u.gridStill(md); ok {
		return still
	}
	if u.cfg == nil || md.Kind != model.MediaGIF || (u.viewer != nil && u.viewer.md == md) {
		return false
	}
	switch u.cfg.GifPlay {
	case "off":
		return true
	case "hover":
		return u.hover == nil || u.hover.Msg == nil || u.hover.Msg.Media != md
	}
	return false
}

// gifRewind : /set gifplay off — the GIFs on the screen go back to their
// first frame. The frames stay decoded: always and hover start again at
// once, nothing is downloaded nor decoded again.
// ponytail: off still decodes every frame of a new GIF (framesBudget bounds
// the memory); decode one the day that matters.
func (u *UI) gifRewind() {
	for _, w := range u.ws.List {
		for _, it := range w.Items {
			if md := mediaOfItem(it); md != nil && md.Kind == model.MediaGIF && md.Frame != 0 {
				md.Frame = 0
				u.retireKitty(md) // the terminal holds the frame last sent
				u.invalidateMedia(md)
			}
		}
	}
}

func mediaOfItem(it *Item) *model.Media {
	if it.Msg == nil || it.Msg.Media == nil || it.Msg.Media.State != model.MediaReady {
		return nil
	}
	return it.Msg.Media
}

// openMedia opens the nth media (from the end) of the window with xdg-open.
func (u *UI) openMedia(w *Window, n int) {
	for i := len(w.Items) - 1; i >= 0; i-- {
		it := w.Items[i]
		if it.Msg == nil || !render.Openable(it.Msg.Media) || !w.shown(it) {
			continue // shown: the nth from the end is counted on the screen, filter included
		}
		n--
		if n > 0 {
			continue
		}
		u.openItemMedia(w, it)
		return
	}
	w.AddSys(i18n.T("no_media"))
}

// openItemMedia opens the media of an item: the file when it is already
// there, else we download it and open it on arrival.
func (u *UI) openItemMedia(w *Window, it *Item) {
	if it.Msg == nil || !render.Openable(it.Msg.Media) {
		return
	}
	md := it.Msg.Media
	if render.SafeURL(md.URL) { // link preview: the page, never the thumbnail
		u.openHidden(md.URL)
		return
	}
	u.withFile(w, it.Msg, func(md *model.Media) { u.open(md.Path) })
}

// withFile runs do on the file of m — its larger variant when the backend
// gave one: at once when it is on the disk, else when its download lands.
// The line saying so goes to w.
func (u *UI) withFile(w *Window, m *model.Msg, do func(*model.Media)) {
	md := full(m)
	if _, err := os.Stat(md.Path); md.Path != "" && err == nil {
		do(md)
		return
	}
	// Gone since (moved, removed): it downloads again, or is found where it is now.
	md.Path = ""
	u.fileNext[md] = do                 // the last asked wins
	if md.State == model.MediaLoading { // already running: done on arrival
		return
	}
	w.AddSys(i18n.T("downloading", md.Label))
	u.downloadFull(m)
}

// openHidden asks before opening a URL the screen does not show: a link
// preview names its page by a title the network chose (A07).
func (u *UI) openHidden(url string) {
	u.askOpen(i18n.T("confirm_open_link", render.CleanLine(url)), func() { u.open(url) })
}

// askOpen asks q on the input line before do opens something. The preview
// and the box with the lead take every key: they close first, or the y would
// go to them and the question would stay.
func (u *UI) askOpen(q string, do func()) {
	u.closeViewer()
	u.closeOverlays()
	u.confirm(q, do)
}

// openable : last net before xdg-open. The URLs from the network are already
// filtered by render.SafeURL (spans and link previews); only our own paths
// are left here, plus the scheme guard just in case.
func openable(s string) bool {
	if i := strings.IndexAny(s, ":/"); i < 0 || s[i] != ':' {
		return true // no scheme in front: a path
	}
	return render.SafeURL(s)
}

func (u *UI) open(path string) {
	if !openable(path) {
		u.sys(i18n.T("open_refused", render.Truncate(render.CleanLine(path), 60, "…")))
		return
	}
	if i := strings.IndexAny(path, ":/"); (i < 0 || path[i] != ':') && !media.OpenableFile(path) {
		// A type off the allow list: a launcher never goes, the rest asks.
		name := render.Truncate(render.CleanLine(filepath.Base(path)), 60, "…")
		if media.Launcher(path) {
			u.sys(i18n.T("open_denied_type", name))
			return
		}
		u.askOpen(i18n.T("confirm_open_type", name), func() { u.xdgOpen(path) })
		return
	}
	u.xdgOpen(path)
}

// xdgOpen hands path to the desktop, past every check of open.
func (u *UI) xdgOpen(path string) {
	cmd := exec.Command("xdg-open", path)
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Start(); err != nil {
		u.sys(i18n.T("xdg_open_error", err))
		return
	}
	go cmd.Wait()
}

// reloadMedia starts again from zero for every media (image mode change).
// Only the last page of the shown window loads at once, as at its opening;
// the rest loads when its line shows or its window opens. Backend.Download
// gives the lead back at once when the file is already there.
func (u *UI) reloadMedia() {
	u.dropKitty() // first of all: otherwise draw would place the old images again
	u.resetAvatars()
	for _, w := range u.ws.List {
		u.freeImages(w)
		for _, it := range w.Items {
			// No filter on State: freeImages has just set the kitty images back to MediaNone.
			if it.Msg != nil && it.Msg.Media != nil {
				u.cancelDecode(it.Msg.Media)
				it.Msg.Media.State, it.Msg.Media.Frames, it.Msg.Media.Err = model.MediaNone, nil, ""
				it.Msg.Media.Want, it.Msg.Media.Frame = 0, 0
				it.lines = nil
			}
		}
	}
	u.autoMediaWin(u.view())
}

// lru : media whose image lives in the terminal, from the oldest to the
// newest. The terminal has a quota: above the cap we free the oldest ones,
// the frames stay in memory and sending them again is free.
// ponytail: linear search over cap entries — kitty_images (48 by default),
// raised by draw() to what is on the screen; an index map if the cap ever
// gets large.
type lru struct {
	cap  int
	list []*model.Media
}

// note moves md to last used.
func (l *lru) note(md *model.Media) {
	l.drop(md)
	l.list = append(l.list, md)
}

// touch : note, and gives back the media dropped over the cap.
func (l *lru) touch(md *model.Media) []*model.Media {
	l.note(md)
	if len(l.list) <= l.cap {
		return nil
	}
	n := len(l.list) - l.cap
	out := slices.Clone(l.list[:n])
	l.list = slices.Delete(l.list, 0, n)
	return out
}

// drop takes md out of the tracking (image freed elsewhere).
func (l *lru) drop(md *model.Media) {
	if i := slices.Index(l.list, md); i >= 0 {
		l.list = slices.Delete(l.list, i, i+1)
	}
}

// framesBudget : bytes of decoded frames kept in memory, every media together.
// A Discord GIF at the inline box weighs 12 to 15 MB of PNG, a played video
// up to videoBudget; kept for the life of the window, a session of GIFs went
// past 7 GB. Over the budget, the media not shown for the longest time lose
// their frames and decode again from their file when they show again.
// ponytail: a constant — a config key if 256 MB proves wrong on some machine.
var framesBudget = 256 << 20

// framesBytes : what the frames of md hold, spare capacity included.
func framesBytes(md *model.Media) int {
	n := 0
	for _, f := range md.Frames {
		n += cap(f)
	}
	return n
}

// noteShown : the media on the screen go to the tail of framesLRU, at the end
// of each draw — eviction starts from the head, the ones not seen for the longest.
func (u *UI) noteShown() {
	for _, h := range u.hits {
		if h.item != nil && h.item.Msg != nil && h.item.Msg.Media != nil && len(h.item.Msg.Media.Frames) > 0 {
			u.framesLRU.note(h.item.Msg.Media)
		}
	}
	for _, p := range u.placed {
		u.framesLRU.note(p.img.Media)
	}
}

// evictFrames keeps the frames of every media under framesBudget: from the
// head of framesLRU, the media off the screen lose theirs (dropFrames) until
// what is left fits. What the screen shows and the frames that just landed
// (keep) stay whatever the budget — dropped, they would be decoded again at
// the next repaint, for ever.
func (u *UI) evictFrames(keep *model.Media) {
	l := &u.framesLRU
	l.list = slices.DeleteFunc(l.list, func(md *model.Media) bool { return len(md.Frames) == 0 }) // freed elsewhere
	total := 0
	for _, md := range l.list {
		total += framesBytes(md)
	}
	if total <= framesBudget {
		return
	}
	shown := map[*model.Media]bool{keep: true}
	for _, h := range u.hits {
		if h.item != nil && h.item.Msg != nil {
			shown[h.item.Msg.Media] = true
		}
	}
	for _, p := range u.placed {
		shown[p.img.Media] = true
	}
	if v := u.viewer; v != nil {
		shown[v.md], shown[v.src] = true, true
	}
	if t := u.thumbBox(); t != nil { // half blocks place nothing: the cells on the screen count here
		lo, hi := t.grid().visible()
		for i := lo; i < hi; i++ {
			shown[t.thumb(i)] = true
		}
	}
	for i := 0; i < len(l.list) && total > framesBudget; {
		md := l.list[i]
		if shown[md] {
			i++
			continue
		}
		total -= framesBytes(md)
		u.dropFrames(md) // takes md out of the list: the next one is at i
	}
}

// dropFrames frees the frames of md and its image in the terminal. The media
// goes back to MediaNone: shown again, showItem starts it again from its file
// (Path stays). A decoding running on it ends with them.
func (u *UI) dropFrames(md *model.Media) {
	u.cancelDecode(md)
	u.framesLRU.drop(md)
	if md.KittyID == 0 && md.Frames == nil {
		return
	}
	u.dropImage(md)
	md.State, md.Frames = model.MediaNone, nil
	md.Want, md.Frame, md.Paused = 0, 0, false // a video being played goes with the rest
	u.invalidateMedia(md)                      // the aggregate and the search windows share the media
}

// kittyFree gives the sequences that free the images of the media in the
// terminal, with ids and LRU reset. The frames stay in memory: the next visit
// sends them again.
func (u *UI) kittyFree(md *model.Media) string {
	s := ""
	for _, id := range [...]uint32{md.KittyID, md.KittyAlt} {
		if id != 0 {
			s += media.KittyFree(id)
			u.forgetKitty(id) // d=I took the placements: nothing left to drop
		}
	}
	md.KittyID, md.KittyAlt, md.KittyAnim, md.KittyRun = 0, 0, 0, 0
	u.kittyLRU.drop(md)
	return s
}

// dropImage frees the images of md in the terminal: ids and LRU cleaned even
// when the mode has changed, the sequences written when it speaks kitty.
func (u *UI) dropImage(md *model.Media) {
	if s := u.kittyFree(md); s != "" && u.t.Kitty {
		u.t.WriteString(s)
	}
}

// retireKitty : the image sent is stale (frames decoded again). The media
// loses its id — the next placement sends it again — but the old one is freed
// only at the end of the frame, after the new one is placed: freeing first
// left the screen with no image for the time of the decoding (blink on zoom).
func (u *UI) retireKitty(md *model.Media) {
	for _, id := range [...]uint32{md.KittyID, md.KittyAlt} {
		if id != 0 {
			u.kittyOld = append(u.kittyOld, id)
		}
	}
	md.KittyID, md.KittyAlt, md.KittyAnim, md.KittyRun = 0, 0, 0, 0
}

// forgetKitty drops from the set of the placements the ones of an image the
// terminal knows nothing about any more.
func (u *UI) forgetKitty(id uint32) {
	for k := range u.kplaced {
		if k.id == id {
			delete(u.kplaced, k)
		}
	}
}

// redecode : frames decoded for another cell size (font zoom) — we start the
// decoding again in the new box. Nothing is freed: the frames and the
// placement in place hold the screen (the terminal stretches them) until the
// result comes, hence no hole.
//
// Called at placement time, so only for what is on the screen: sweeping every
// window started up to one decoding per message. An image outside the view
// keeps its stale frames and is made again at its next placement — one
// repaint where its block is still in the old geometry, then it is settled.
func (u *UI) redecode(md *model.Media) {
	cellW, cellH, _, _ := u.cells()
	if md.Path == "" || (md.CellW == cellW && md.CellH == cellH) {
		return
	}
	u.decodeFor(md)
}

// dropKitty : display mode change; we free everything, the next placement
// sends it again. A resize no longer goes through here: the placements of the
// next frame are enough.
func (u *UI) dropKitty() {
	list := u.kittyLRU.list
	u.kittyLRU.list = nil
	for _, md := range list {
		u.dropImage(md)
	}
}
