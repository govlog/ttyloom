//go:build demo

package demo

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/govlog/ttyloom/internal/model"
)

// mediaDir writes a directory of demo media with small files of the right
// names. The clips of each network get dates that grow with their name.
func mediaDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	for i, f := range []string{
		"gifs/telegram/c-first.mp4", "gifs/telegram/a-second.mp4", "gifs/telegram/b-third.mp4",
		"gifs/discord/one.mp4", "gifs/discord/two.mp4",
		"stickers/hello.webp", "stickers/thanks.webp",
		"files/meetup-slides.pdf", "files/voice.ogg", "files/photo.png",
	} {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("content of "+f), 0o644); err != nil {
			t.Fatal(err)
		}
		d := at.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(p, d, d); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// start gives the backend of net on the media of mediaDir, and its events.
func start(t *testing.T, net string) (model.Backend, chan model.Event) {
	t.Helper()
	w, err := newWorld(net, mediaDir(t), time.Date(2026, 12, 1, 15, 42, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	ev := make(chan model.Event, 64)
	return newBackend(net, w, ev), ev
}

// next reads the events up to the first one of type T.
func next[T model.Event](t *testing.T, ev <-chan model.Event) T {
	t.Helper()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case e := <-ev:
			if v, ok := e.(T); ok {
				return v
			}
		case <-timeout:
			var zero T
			t.Fatalf("no %T event", zero)
			return zero
		}
	}
}

func TestDialogsAndHistory(t *testing.T) {
	b, ev := start(t, "telegram")
	ctx := context.Background()
	b.LoadDialogs(ctx)
	d := next[model.EvDialogs](t, ev)
	if d.Err != "" || !d.Complete || len(d.Chats) < 3 {
		t.Fatalf("dialogs = %d chats, complete %v, err %q; want 3 chats or more, complete", len(d.Chats), d.Complete, d.Err)
	}
	b.LoadHistory(ctx, d.Chats[0], 0, 50)
	h := next[model.EvHistory](t, ev)
	if h.Err != "" || h.ChatID != d.Chats[0].ID || len(h.Msgs) == 0 {
		t.Fatalf("history of %q = %d messages, chat %d, err %q", d.Chats[0].Title, len(h.Msgs), h.ChatID, h.Err)
	}
	for i := 1; i < len(h.Msgs); i++ {
		if h.Msgs[i].ID <= h.Msgs[i-1].ID || h.Msgs[i].Date.Before(h.Msgs[i-1].Date) {
			t.Fatalf("history not from the oldest to the newest at message %d", i)
		}
	}
}

func TestDownloadCopiesTheLocalFile(t *testing.T) {
	b, ev := start(t, "telegram")
	ctx := context.Background()
	b.SearchGifs(ctx, nil, "")
	md := next[model.EvGifs](t, ev).Gifs[0].Preview
	dst := filepath.Join(t.TempDir(), "sub", "clip.mp4")
	b.Download(ctx, md, dst)
	got := next[model.EvDownloaded](t, ev)
	if got.Err != "" || got.Path != dst || got.Media != md {
		t.Fatalf("downloaded = path %q, err %q, same media %v", got.Path, got.Err, got.Media == md)
	}
	want, _ := os.ReadFile(md.Loc.(string))
	have, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(have, want) {
		t.Fatalf("the file at %s is not the copy of %s (%v)", dst, md.Loc, err)
	}
}

func TestGifSearchServesTheClipsByDate(t *testing.T) {
	b, ev := start(t, "telegram")
	b.SearchGifs(context.Background(), nil, "")
	got := next[model.EvGifs](t, ev)
	var names []string
	for _, g := range got.Gifs {
		if g.Preview.Kind != model.MediaGIF || g.Preview.Ext != ".mp4" {
			t.Errorf("gif %v: kind %v, ext %q; want a GIF in .mp4", g.Preview.Loc, g.Preview.Kind, g.Preview.Ext)
		}
		names = append(names, filepath.Base(g.Preview.Loc.(string)))
	}
	if want := "c-first.mp4 a-second.mp4 b-third.mp4"; strings.Join(names, " ") != want {
		t.Fatalf("clips = %v, want %s (the order of their dates)", names, want)
	}
}

func TestSendComesBack(t *testing.T) {
	b, ev := start(t, "telegram")
	ctx := context.Background()
	b.LoadDialogs(ctx)
	chat := next[model.EvDialogs](t, ev).Chats[0]
	b.SearchGifs(ctx, chat, "")
	gif := next[model.EvGifs](t, ev).Gifs[0]
	b.SearchStickers(ctx, chat, "")
	sticker := next[model.EvStickerSearch](t, ev).Stickers[0]
	for name, send := range map[string]func(tmp int64){
		"Send":        func(tmp int64) { b.Send(ctx, chat, "hello", tmp) },
		"SendGif":     func(tmp int64) { b.SendGif(ctx, chat, gif, tmp) },
		"SendSticker": func(tmp int64) { b.SendSticker(ctx, chat, sticker, tmp) },
	} {
		tmp := int64(len(name)) * 1000
		send(tmp)
		got := next[model.EvSent](t, ev)
		if got.Err != "" || got.TmpID != tmp || got.ID == 0 || got.ChatID != chat.ID {
			t.Errorf("%s: sent = %+v, want tmp %d, an id, chat %d, no error", name, got, tmp, chat.ID)
		}
	}
}

// A real network sends a media I post back as a whole message: the line the
// client drew while it waited has no picture to show before that.
func TestSentMediaComesBackWhole(t *testing.T) {
	b, ev := start(t, "telegram")
	ctx := context.Background()
	b.LoadDialogs(ctx)
	chat := next[model.EvDialogs](t, ev).Chats[0]
	b.SearchGifs(ctx, chat, "")
	gif := next[model.EvGifs](t, ev).Gifs[0]
	b.SendGif(ctx, chat, gif, 42)
	sent := next[model.EvSent](t, ev)
	got := next[model.EvNewMessage](t, ev).Msg
	if got.ID != sent.ID || !got.Out || got.Media == nil || got.Media.Kind != model.MediaGIF || got.Media.Loc != gif.Preview.Loc {
		t.Fatalf("message back = id %d (sent %d), out %v, media %+v; want my message %d with the clip", got.ID, sent.ID, got.Out, got.Media, sent.ID)
	}
}

func TestEveryRequestIsAnswered(t *testing.T) {
	b, ev := start(t, "telegram")
	ctx := context.Background()
	b.LoadDialogs(ctx)
	chat := next[model.EvDialogs](t, ev).Chats[0]
	answered := func(name, err string) {
		if err != "" {
			t.Errorf("%s: error %q", name, err)
		}
	}
	b.Contacts(ctx)
	answered("Contacts", next[model.EvContacts](t, ev).Err)
	b.SearchContacts(ctx, "al", 10)
	answered("SearchContacts", next[model.EvContactsFound](t, ev).Err)
	b.Search(ctx, chat, "kitty", 10)
	answered("Search", next[model.EvSearch](t, ev).Err)
	b.SearchGlobal(ctx, "kitty", 10)
	answered("SearchGlobal", next[model.EvSearchGlobal](t, ev).Err)
	b.Participants(ctx, chat)
	answered("Participants", next[model.EvParticipants](t, ev).Err)
	b.(model.MediaSearcher).SearchMedia(ctx, chat, model.TabGIFs, 0)
	answered("SearchMedia", next[model.EvMedia](t, ev).Err)
	b.LoadStickers(ctx, chat)
	answered("LoadStickers", next[model.EvStickers](t, ev).Err)
}

func TestMissingMediaIsNamed(t *testing.T) {
	dir := mediaDir(t)
	if err := os.Remove(filepath.Join(dir, "files", "meetup-slides.pdf")); err != nil {
		t.Fatal(err)
	}
	_, err := newWorld("telegram", dir, time.Now())
	if err == nil || !strings.Contains(err.Error(), "meetup-slides.pdf") {
		t.Fatalf("newWorld with no meetup-slides.pdf = %v, want an error that names meetup-slides.pdf", err)
	}
}
