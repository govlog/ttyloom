//go:build demo

package demo

import (
	"cmp"
	"fmt"
	"image"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
)

// The people of the demo. The account is chris on every network.
const (
	selfID   = 1
	selfName = "chris"
	aliceID  = 7
	bobID    = 8
	daveID   = 9
	carolID  = 11
)

// world : the chats and the history of one demo network, in memory. The UI
// goroutine reads it (the requests) while the scene writes it: mu guards
// hist and lastID.
type world struct {
	net      string
	dir      string // the demo media: gifs/<net>/, stickers/, files/
	now      time.Time
	chats    []*model.Chat
	gifs     []string // clips of the GIF box, in the order of their dates
	stickers []string

	mu     sync.Mutex
	hist   map[int64][]model.Msg // by chat, from the oldest to the newest
	lastID int
}

// newWorld builds the chats and the history of net ("telegram", "discord",
// "irc:libera") on the media of dir. A media the network shows and dir does
// not have is an error that names the file: a clip with an empty frame is
// worse than no clip.
func newWorld(net, dir string, now time.Time) (*world, error) {
	w := &world{net: net, dir: dir, now: now, hist: map[int64][]model.Msg{}}
	var err error
	switch model.NetModule(net) {
	case "telegram":
		if w.gifs, err = w.list("gifs/telegram", ".mp4"); err != nil {
			return nil, err
		}
		if w.stickers, err = w.list("stickers", ".webp"); err != nil {
			return nil, err
		}
		for _, f := range []string{"meetup-slides.pdf", "voice.ogg", "photo.png"} {
			if _, err := os.Stat(w.path(f)); err != nil {
				return nil, fmt.Errorf("demo media: %w", err)
			}
		}
		w.telegram()
	case "discord":
		if w.gifs, err = w.list("gifs/discord", ".mp4"); err != nil {
			return nil, err
		}
		w.discord()
	case "irc":
		w.irc()
	default:
		return nil, fmt.Errorf("demo: no world for the network %q", net)
	}
	return w, nil
}

// path : a file of files/.
func (w *world) path(name string) string { return filepath.Join(w.dir, "files", name) }

// list gives the files of sub with the extension ext, the oldest first (the
// order the real GIF box showed them in), then by name. None is an error.
func (w *world) list(sub, ext string) ([]string, error) {
	dir := filepath.Join(w.dir, sub)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("demo media: %w", err)
	}
	type file struct {
		path string
		at   time.Time
	}
	var files []file
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ext) {
			files = append(files, file{filepath.Join(dir, e.Name()), info.ModTime()})
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("demo media: no %s file in %s", ext, dir)
	}
	slices.SortFunc(files, func(a, b file) int {
		return cmp.Or(a.at.Compare(b.at), strings.Compare(a.path, b.path))
	})
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.path
	}
	return out, nil
}

// --- media ---

func size(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

// gif : a clip of the GIF box, the mp4 the real boxes give.
func gif(path string) *model.Media {
	return &model.Media{Kind: model.MediaGIF, Label: "[gif]", Mime: "video/mp4", Ext: ".mp4", Size: size(path), Loc: path}
}

func sticker(path string) *model.Media {
	return &model.Media{Kind: model.MediaSticker, Label: "[sticker]", Mime: "image/webp", Ext: ".webp", Size: size(path), Loc: path}
}

func (w *world) file(name string) *model.Media {
	p := w.path(name)
	return &model.Media{Kind: model.MediaFile, Name: name, Mime: "application/pdf", Ext: filepath.Ext(name), Size: size(p), Loc: p,
		Label: i18n.T("media_file", name, render.HumanSize(size(p)))}
}

// voiceSeconds : the length of files/voice.ogg, as scripts/demo-media.sh makes it.
const voiceSeconds = 9

func (w *world) voice() *model.Media {
	p := w.path("voice.ogg")
	wave := make([]byte, 100)
	for i := range wave { // words and breaths: three slow bumps under a fast one
		slow := (i*7)%34 - 17
		fast := (i*13)%9 - 4
		wave[i] = byte(max(2, min(31, 24-abs(slow)+fast)))
	}
	return &model.Media{Kind: model.MediaVoice, Label: fmt.Sprintf("[voice 0:%02d]", voiceSeconds), Duration: voiceSeconds,
		Mime: "audio/ogg", Ext: ".ogg", Size: size(p), Loc: p, Wave: wave}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (w *world) photo() *model.Media {
	p := w.path("photo.png")
	md := &model.Media{Kind: model.MediaPhoto, Mime: "image/png", Ext: ".png", Size: size(p), Loc: p}
	if f, err := os.Open(p); err == nil {
		if cfg, _, err := image.DecodeConfig(f); err == nil {
			md.W, md.H = cfg.Width, cfg.Height
		}
		f.Close()
	}
	md.Label = fmt.Sprintf("[photo %dx%d · %s]", md.W, md.H, render.HumanSize(md.Size))
	return md
}

// --- chats and messages ---

func (w *world) add(c *model.Chat) *model.Chat {
	w.chats = append(w.chats, c)
	return c
}

// chat : the chat of that title.
func (w *world) chat(title string) *model.Chat {
	for _, c := range w.chats {
		if c.Title == title {
			return c
		}
	}
	panic("demo: no chat " + title)
}

// msg : a message of from in c, ago before now. put files it and gives its id.
func (w *world) msg(c *model.Chat, from string, fromID int64, ago time.Duration, text string) model.Msg {
	return model.Msg{ChatID: c.ID, Date: w.now.Add(-ago), From: from, FromID: fromID, Out: fromID == selfID, Text: text}
}

// put files m at the end of its chat with the next id, and gives it back.
func (w *world) put(m model.Msg) model.Msg {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lastID++
	m.ID = w.lastID
	w.hist[m.ChatID] = append(w.hist[m.ChatID], m)
	return m
}

// find gives a pointer to the message id of chat; the caller holds mu.
func (w *world) find(chat int64, id int) *model.Msg {
	for i := range w.hist[chat] {
		if w.hist[chat][i].ID == id {
			return &w.hist[chat][i]
		}
	}
	return nil
}

// span : the entity over sub in text, offsets in runes like the model.
func span(text, sub string, kind model.SpanKind, url string) model.Span {
	start := len([]rune(text[:strings.Index(text, sub)]))
	return model.Span{Start: start, End: start + len([]rune(sub)), Kind: kind, URL: url}
}

const (
	minute = time.Minute
	hour   = time.Hour
)

func (w *world) telegram() {
	gophers := w.add(&model.Chat{ID: 100, Kind: model.ChatGroup, Title: "Gophers", Username: "gophers", Pinned: true, LastDate: w.now.Add(-6 * minute)})
	alice := w.add(&model.Chat{ID: aliceID, Kind: model.ChatUser, Title: "Alice", Username: "alice", LastDate: w.now.Add(-9 * minute)})
	bob := w.add(&model.Chat{ID: bobID, Kind: model.ChatUser, Title: "Bob", Username: "bob", LastDate: w.now.Add(-3 * hour)})
	news := w.add(&model.Chat{ID: 101, Kind: model.ChatChannel, Title: "Go Announcements", Username: "golang_news", Channel: true, LastDate: w.now.Add(-26 * hour)})

	m := w.msg(gophers, "alice", aliceID, 52*minute, "Morning! Has anyone tried the kitty graphics protocol from Go yet?")
	m.Entities = []model.Span{span(m.Text, "kitty graphics protocol", model.SpanBold, "")}
	first := w.put(m)
	m = w.msg(gophers, "bob", bobID, 50*minute, "Yes: pixels over the text, no cgo, no surprises.")
	m.Reply = &model.Quote{ID: first.ID, From: "alice", Text: "Has anyone tried the kitty graphics protocol"}
	m.Reactions = []model.Reaction{{Emoji: "👍", Count: 3, Mine: true}, {Emoji: "🔥", Count: 1}}
	w.put(m)
	m = w.msg(gophers, selfName, selfID, 47*minute, "TTYloom: many networks, one terminal. Code at https://github.com/govlog/ttyloom")
	m.Entities = []model.Span{span(m.Text, "https://github.com/govlog/ttyloom", model.SpanURL, "https://github.com/govlog/ttyloom")}
	w.put(m)
	m = w.msg(gophers, "carol", carolID, 31*minute, "")
	m.Media = gif(w.gifs[0])
	w.put(m)
	m = w.msg(gophers, "carol", carolID, 30*minute, "That is the build passing on the first try.")
	m.Reactions = []model.Reaction{{Emoji: "😂", Count: 4}}
	w.put(m)
	m = w.msg(gophers, "bob", bobID, 12*minute, "go test ./... is green on my side too")
	m.Entities = []model.Span{span(m.Text, "go test ./...", model.SpanCode, "")}
	w.put(m)

	w.put(w.msg(alice, "Alice", aliceID, 40*minute, "Do you have the slides of the meetup?"))
	w.put(w.msg(alice, selfName, selfID, 38*minute, "Yes, I send them tonight."))
	w.put(w.msg(alice, "Alice", aliceID, 9*minute, "Thanks!"))
	w.put(w.msg(bob, "Bob", bobID, 3*hour, "Lunch on Friday?"))
	m = w.msg(news, "Go Announcements", 101, 26*hour, "Go 1.27.4 is released. It includes security fixes to the go command and the net/http package.")
	m.Entities = []model.Span{span(m.Text, "Go 1.27.4", model.SpanBold, "")}
	w.put(m)
}

func (w *world) discord() {
	dave := w.add(&model.Chat{ID: daveID, Kind: model.ChatUser, Title: "dave", Username: "dave", LastDate: w.now.Add(-40 * minute)})
	general := w.add(&model.Chat{ID: 201, Kind: model.ChatGroup, Title: "Gophers / #general", Group: "Gophers", Undeletable: true, LastDate: w.now.Add(-20 * minute)})
	help := w.add(&model.Chat{ID: 202, Kind: model.ChatGroup, Title: "Gophers / #help", Group: "Gophers", Undeletable: true, LastDate: w.now.Add(-2 * hour)})
	w.add(&model.Chat{ID: 203, Kind: model.ChatGroup, Title: "Gophers / #offtopic", Group: "Gophers", Undeletable: true, LastDate: w.now.Add(-5 * hour)})

	w.put(w.msg(general, "dave", daveID, 44*minute, "Who is at the meetup tonight?"))
	m := w.msg(general, "erin", 12, 41*minute, "Me! I bring the stickers.")
	m.Reactions = []model.Reaction{{Emoji: "🎉", Count: 2}}
	w.put(m)
	m = w.msg(general, "dave", daveID, 22*minute, "")
	m.Media = gif(w.gifs[0])
	w.put(m)
	w.put(w.msg(general, selfName, selfID, 20*minute, "I am there at 19:00."))

	m = w.msg(help, "frank", 13, 2*hour, "How do I cross-compile for arm64?")
	w.put(m)
	m = w.msg(help, "erin", 12, 2*hour-minute, "GOOS=linux GOARCH=arm64 go build ./...")
	m.Entities = []model.Span{span(m.Text, "GOOS=linux GOARCH=arm64 go build ./...", model.SpanCode, "")}
	w.put(m)
	w.put(w.msg(dave, "dave", daveID, 40*minute, "Did you see the new release?"))
}

func (w *world) irc() {
	room := w.add(&model.Chat{ID: 900, Kind: model.ChatGroup, Title: "#go", LastDate: w.now.Add(-3 * minute)})
	alice := w.add(&model.Chat{ID: 901, Kind: model.ChatUser, Title: "alice", LastDate: w.now.Add(-7 * minute)})
	w.put(w.msg(room, "gary", 21, 15*minute, "is there a way to read a struct tag at compile time?"))
	w.put(w.msg(room, "heidi", 22, 14*minute, "no, only with reflect at run time, or with go generate"))
	w.put(w.msg(room, "gary", 21, 13*minute, "go generate it is, thanks"))
	w.put(w.msg(alice, "alice", 23, 7*minute, "are you in #go-nuts too?"))
}
