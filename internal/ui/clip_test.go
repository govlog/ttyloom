package ui

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/govlog/ttyloom/internal/config"
	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/term"
)

func TestPasteImageName(t *testing.T) {
	at := time.Date(2026, 8, 30, 5, 32, 1, 0, time.UTC)
	for mime, want := range map[string]string{
		"image/png":  "20260830-053201.png",
		"image/jpeg": "20260830-053201.jpg",
		"image/gif":  "20260830-053201.gif",
		"image/webp": "20260830-053201.webp",
		"text/plain": "", // not an image: nothing to write
	} {
		if got := pasteImageName(at, mime); got != want {
			t.Fatalf("%s: %q, want %q", mime, got, want)
		}
	}
}

// A path with a space goes in double quotes: /send sends that file, never a
// shorter path that also exists, and the rest of the line is the caption.
func TestRegressionSendQuotedPath(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"report", "report final.pdf"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	u, b, room, _ := queryUI()
	u.goTo(u.ws.ForChat(room.Key()))
	input(u, `/send "`+dir+`/report final.pdf" for you`)
	w := u.winFor(room)
	if b.file != 1 || len(w.Items) != 1 || w.Items[0].Msg == nil || w.Items[0].Msg.Media == nil {
		t.Fatalf("one file must go: %d SendFile call(s), %d line(s): %q", b.file, len(w.Items), lastSys(w))
	}
	m := w.Items[0].Msg
	if !strings.Contains(m.Media.Label, "report final.pdf") || m.Text != "for you" {
		t.Fatalf("sent %q with caption %q, want report final.pdf with caption %q", m.Media.Label, m.Text, "for you")
	}
}

// Without quotes the path is the first word: when it does not exist and more
// text follows, the error tells the user to quote the path.
func TestRegressionSendSpaceAsksQuotes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "my file.pdf"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	u, b, room, _ := queryUI()
	u.goTo(u.ws.ForChat(room.Key()))
	w := u.view()
	input(u, "/send "+dir+"/my file.pdf")
	got := lastSys(w)
	if b.file != 0 || !strings.Contains(got, dir+"/my") || !strings.Contains(got, `"`) {
		t.Fatalf("unquoted path with a space: %d SendFile call(s), message %q; want an error that names %q and shows the double quotes", b.file, got, dir+"/my")
	}
}

func TestClipPick(t *testing.T) {
	// wl-paste lists one type per line, with spaces possible.
	list := "TARGETS\ntext/plain;charset=utf-8 \ntext/plain\nimage/png\n"
	if got := clipPick(list, "image/png", "image/jpeg"); got != "image/png" {
		t.Fatalf("image: %q", got)
	}
	if got := clipPick(list, "image/jpeg"); got != "" {
		t.Fatalf("missing: %q", got)
	}
}

func TestRepeatedImagePasteKeepsSeparateFiles(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "clipboard")
	script := "#!/bin/sh\ncase \"$*\" in *--list-types*) printf 'image/png\\n';; *) printf '\\211PNG\\r\\n\\032\\n12345678';; esac\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	a, ok := readClip(context.Background(), bin, true, dir).(evClipImage)
	if !ok || a.Err != "" || a.Path == "" {
		t.Fatalf("first paste: %+v", a)
	}
	b, ok := readClip(context.Background(), bin, true, dir).(evClipImage)
	if !ok || b.Err != "" || a.Path == b.Path {
		t.Fatalf("second paste replaced the first: %+v", b)
	}
	if err := os.Remove(a.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b.Path); err != nil {
		t.Fatal("cancelling the first paste removed the second", err)
	}
}

// TestClipTextCapped : Ctrl+V of a big text is refused while it is read. It
// used to be read whole, up to 64 MB, then cleaned on the UI goroutine —
// input frozen — to be refused there at 64 KB.
func TestClipTextCapped(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "clipboard")
	script := "#!/bin/sh\ncase \"$*\" in *--list-types*) printf 'text/plain\\n';; *) head -c 1000000 /dev/zero | tr '\\0' a;; esac\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if e, ok := readClip(context.Background(), bin, true, dir).(evClipImage); !ok || e.Err == "" {
		t.Fatal("1 MB of text read whole, to be refused later")
	}
}

// TestPasteClipAfterQuit : with the UI stopped (/quit), nobody reads the
// events: the clipboard read gives its result up instead of blocking for ever.
func TestPasteClipAfterQuit(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "clipboard")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf 'text/plain\\n'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	defer func(b string, w bool) { clipBin, clipWayland = b, w }(clipBin, clipWayland)
	clipBin, clipWayland = bin, true
	u, _ := gifUI()
	u.ws.Cur = 1
	ctx, cancel := context.WithCancel(context.Background())
	u.ctx, u.events = ctx, make(chan model.Event) // nobody reads it any more
	cancel()
	u.pasteClip()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		buf := make([]byte, 1<<20)
		if !strings.Contains(string(buf[:runtime.Stack(buf, true)]), "pasteClip") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the clipboard read still blocks on its result 2 s after /quit")
		}
	}
}

// TestSendPathPending : a photo send shows at once as a pending line with its
// media placeholder, before the backend is even called. Until then the
// message appeared only after the upload, the RPC and the server echo — the
// "my own messages come late" report.
func TestSendPathPending(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.png")
	if err := os.WriteFile(path, []byte("\x89PNG\r\n\x1a\n0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &model.Chat{Net: netTelegram, ID: 7, Title: "alice"}
	b := &fakeBackend{}
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{},
		chats: map[model.ChatKey]*model.Chat{c.Key(): c},
		self:  map[string]selfInfo{netTelegram: {ID: 10, Name: "moi"}},
		nets:  map[string]model.Backend{netTelegram: b}}
	w := u.ws.New(false)
	w.Chat = c

	u.sendPath(c, path, "légende", false)

	if len(w.Items) != 1 || w.Items[0].Msg == nil {
		t.Fatalf("no pending line: %d items", len(w.Items))
	}
	m := w.Items[0].Msg
	if !m.Pending || !m.Out || m.TmpID == 0 || m.Text != "légende" || m.From != "moi" || m.FromID != 10 {
		t.Fatalf("pending message: %+v", m)
	}
	if m.Media == nil || m.Media.Kind != model.MediaPhoto || m.Media.State != model.MediaLoading {
		t.Fatalf("media placeholder: %+v", m.Media)
	}
	if b.photo != 1 || b.photoTmp != m.TmpID {
		t.Fatalf("SendPhoto: %d call(s), tmpID %d, want %d", b.photo, b.photoTmp, m.TmpID)
	}
	if len(u.agg.Items) != 1 { // my sends show in the aggregate too
		t.Fatalf("aggregate: %d items", len(u.agg.Items))
	}

	// Receipt then echo: one line, no longer pending, and the real media of
	// the network replaces the placeholder.
	w.Sent(m.TmpID, 55, "")
	real := &model.Media{Kind: model.MediaPhoto, Label: "[photo 1x1 · 12 B]", Loc: "loc"}
	w.Upsert(&model.Msg{Net: netTelegram, ChatID: 7, ID: 55, Out: true, Text: "légende", Media: real})
	if len(w.Items) != 1 {
		t.Fatalf("echo doubled the message: %d items", len(w.Items))
	}
	if got := w.Items[0].Msg; got.Pending || got.Media != real {
		t.Fatalf("after the echo: pending=%v media=%+v", got.Pending, got.Media)
	}
}

// TestSentFileIsNotDownloadedAgain : a file sent from here is still on the
// disk — playing it must not download it again (50 MB sent, 50 MB fetched
// back). Whichever comes first of the receipt and the echo, the download of
// the real media asks the backend for the local file, which it finds there.
func TestSentFileIsNotDownloadedAgain(t *testing.T) {
	for _, echoFirst := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "clip.mp4")
		if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
			t.Fatal(err)
		}
		c := &model.Chat{Net: netTelegram, ID: 7, Title: "alice"}
		b := &fakeBackend{}
		u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{DownloadDir: t.TempDir()},
			chats: map[model.ChatKey]*model.Chat{c.Key(): c},
			self:  map[string]selfInfo{netTelegram: {ID: 10, Name: "moi"}},
			nets:  map[string]model.Backend{netTelegram: b}}
		w := u.ws.New(false)
		w.Chat = c

		u.sendPath(c, path, "", false)
		tmpID := w.Items[0].Msg.TmpID
		echo := &model.Msg{Net: netTelegram, ChatID: 7, ID: 55, Out: true,
			Media: &model.Media{Kind: model.MediaVideo, Size: 10, Ext: ".mp4", Loc: "loc"}}
		if echoFirst {
			w.Upsert(echo)
			w.Sent(tmpID, 55, "")
		} else {
			w.Sent(tmpID, 55, "")
			w.Upsert(echo)
		}
		u.download(echo)

		if len(b.downloads) != 1 || b.downloads[0] != path {
			t.Fatalf("echo first %v: download asked at %q, want the file sent %q", echoFirst, b.downloads, path)
		}
	}
}

// TestSendPathRoutedWindow : sent from a /search result, the pending line
// lands in the window of the chat — the only one the send receipt reaches —
// and the status bar says where it went, since that window is not the one on
// the screen.
func TestSendPathRoutedWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.txt")
	if err := os.WriteFile(path, []byte("bonjour"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &model.Chat{Net: netTelegram, ID: 7, Title: "alice"}
	b := &fakeBackend{}
	u := &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{},
		chats: map[model.ChatKey]*model.Chat{c.Key(): c},
		self:  map[string]selfInfo{netTelegram: {ID: 10, Name: "moi"}},
		nets:  map[string]model.Backend{netTelegram: b}}
	chatWin := u.ws.New(true)
	chatWin.Chat = c
	sw := u.ws.New(false) // /search result on the same chat: the current window
	sw.Chat, sw.Search = c, "bonjour"

	u.sendPath(c, path, "", false)

	if len(sw.Items) != 0 {
		t.Fatalf("the search window took the line: %d items", len(sw.Items))
	}
	if len(chatWin.Items) != 1 || chatWin.Items[0].Msg == nil || !chatWin.Items[0].Msg.Pending {
		t.Fatalf("window of the chat: %d items", len(chatWin.Items))
	}
	if md := chatWin.Items[0].Msg.Media; md == nil || md.Kind != model.MediaFile {
		t.Fatalf("a text file goes as a document: %+v", md)
	}
	if b.file != 1 || b.fileTmp != chatWin.Items[0].Msg.TmpID {
		t.Fatalf("SendFile: %d call(s), tmpID %d", b.file, b.fileTmp)
	}
	if want := i18n.T("sent_to_window", 1, "alice"); u.flashMsg != want {
		t.Fatalf("status bar: %q, want %q", u.flashMsg, want)
	}
}

// A window switch while a caption is typed drops the image: the draft broken
// off by the "l" stays with its window, and the window reached shows its own
// draft, never the one of the window left.
func TestRegressionCaptionSwitchKeepsDrafts(t *testing.T) {
	u, _, room, peer := queryUI()
	iRoom, iPeer := u.ws.ForChat(room.Key()), u.ws.ForChat(peer.Key())
	u.goTo(iPeer)
	u.ed.Set("draft of peer")
	u.goTo(iRoom)
	u.ed.Set("draft of room")
	p := filepath.Join(t.TempDir(), "x.png")
	if err := os.WriteFile(p, []byte("\x89PNG\r\n\x1a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	u.sendAsk = &sendAsk{path: p, size: 8, chat: room, title: room.Title, tmp: true}
	u.key(term.Key{Rune: 'l'})
	u.key(term.Key{Rune: 'x'}) // the caption
	u.key(term.Key{Rune: '0' + rune(iPeer), Alt: true})
	if got := u.ed.String(); u.sendAsk != nil || got != "draft of peer" {
		t.Fatalf("after Alt+%d in caption mode: input %q, image prompt %v; want %q and no prompt", iPeer, got, u.sendAsk != nil, "draft of peer")
	}
	u.goTo(iRoom)
	if got := u.ed.String(); got != "draft of room" {
		t.Fatalf("back in the room: input %q, want %q", got, "draft of room")
	}
}

// The image prompt of Ctrl+V opens when the background read ends, between two
// typed keys. An l or an e within 300 ms is typing, not an answer: it is
// swallowed and the prompt stays. Later, e sends.
func TestRegressionImagePromptIgnoresTypedKey(t *testing.T) {
	u, b, room, _ := queryUI()
	u.goTo(u.ws.ForChat(room.Key()))
	p := filepath.Join(t.TempDir(), "x.png")
	if err := os.WriteFile(p, []byte("\x89PNG\r\n\x1a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	u.event(evClipImage{Path: p, Size: 8})
	u.key(term.Key{Rune: 'l'})
	u.key(term.Key{Rune: 'e'})
	if b.photo+b.file != 0 || u.sendAsk == nil || u.sendAsk.caption {
		t.Fatalf("l and e typed right after Ctrl+V: %d send(s), prompt open %v; want nothing sent and the prompt kept", b.photo+b.file, u.sendAsk != nil)
	}
	u.sendAsk.at = time.Now().Add(-promptGuard)
	u.key(term.Key{Rune: 'e'})
	if b.photo+b.file != 1 || u.sendAsk != nil {
		t.Fatalf("e 300 ms after the prompt: %d send(s), prompt open %v; want the image sent once", b.photo+b.file, u.sendAsk != nil)
	}
}

// "c" in the viewer: the file goes to the clipboard under its image type,
// read from its bytes; a video or a text file is refused.
func TestCopyImage(t *testing.T) {
	dir := t.TempDir()
	png := filepath.Join(dir, "a.png")
	os.WriteFile(png, append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...), 0o600)
	txt := filepath.Join(dir, "a.txt")
	os.WriteFile(txt, []byte("hello"), 0o600)
	if m := copyMime(png); m != "image/png" {
		t.Fatalf("png: %q", m)
	}
	if m := copyMime(txt); m != "" {
		t.Fatalf("text: %q", m)
	}
	want := []string{"--type", "image/png"}
	if got := copyArgs(true, "image/png", png); !slices.Equal(got, want) {
		t.Fatalf("wl-copy: %v", got)
	}
	want = []string{"-selection", "clipboard", "-t", "image/png", "-i", png}
	if got := copyArgs(false, "image/png", png); !slices.Equal(got, want) {
		t.Fatalf("xclip: %v", got)
	}
}
