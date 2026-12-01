//go:build demo

package demo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/govlog/ttyloom/internal/model"
)

// kind names an event of a scene; "" for the ones of the connection.
func kind(e model.Event) string {
	switch v := e.(type) {
	case model.EvTyping:
		return "typing"
	case model.EvReactions:
		return "reactions"
	case model.EvNewMessage:
		switch {
		case v.Msg.Poll != nil:
			return "message+poll"
		case v.Msg.Media == nil:
			return "message"
		}
		return "message+" + map[model.MediaKind]string{model.MediaGIF: "gif", model.MediaSticker: "sticker",
			model.MediaFile: "file", model.MediaVoice: "voice", model.MediaPhoto: "photo"}[v.Msg.Media.Kind]
	}
	return ""
}

// play runs the scene of net with no waiting and gives the kinds of its
// events, in order, once the scene is over.
func play(t *testing.T, name, net string) string {
	t.Helper()
	b, ev := start(t, net)
	d := b.(*Backend)
	var err error
	if d.steps, err = scene(name, net, d.w); err != nil {
		t.Fatal(err)
	}
	d.wait = func(context.Context) error { return nil }
	d.sleep = func(context.Context, time.Duration) {}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var kinds []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case e := <-ev:
				if k := kind(e); k != "" {
					kinds = append(kinds, k)
				}
			case <-d.Played():
				for { // what the scene posted before it closed Played
					select {
					case e := <-ev:
						if k := kind(e); k != "" {
							kinds = append(kinds, k)
						}
					default:
						return
					}
				}
			}
		}
	}()
	go d.Run(ctx)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the scene did not end")
	}
	return strings.Join(kinds, " ")
}

func TestLiveSceneOrder(t *testing.T) {
	want := "typing message typing message reactions typing message+gif message+sticker reactions"
	if got := play(t, "live", "telegram"); got != want {
		t.Fatalf("live scene of telegram:\n got %s\nwant %s", got, want)
	}
}

func TestFilesSceneOrder(t *testing.T) {
	want := "typing message+file typing message+voice message+photo reactions message+poll"
	if got := play(t, "files", "telegram"); got != want {
		t.Fatalf("files scene of telegram:\n got %s\nwant %s", got, want)
	}
}

// A slow machine decodes the first pictures late: nothing of the scene goes
// out before the recording script gives its signal.
func TestSceneWaitsForTheSignal(t *testing.T) {
	b, ev := start(t, "telegram")
	d := b.(*Backend)
	d.steps, _ = scene("live", "telegram", d.w)
	entered, gate := make(chan struct{}), make(chan struct{})
	d.wait = func(context.Context) error { close(entered); <-gate; return nil }
	d.sleep = func(context.Context, time.Duration) {}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)
	<-entered
	for len(ev) > 0 { // all that was posted before the wait
		if k := kind(<-ev); k != "" {
			t.Fatalf("a %q event went out before the signal", k)
		}
	}
	close(gate)
	if m := next[model.EvNewMessage](t, ev); m.Msg.ID == 0 {
		t.Fatal("the first message of the scene has no id")
	}
}

func TestUnknownScene(t *testing.T) {
	b, _ := start(t, "telegram")
	_, err := scene("nope", "telegram", b.(*Backend).w)
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("scene nope = %v, want an error that names it", err)
	}
}

func TestSignalFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo-go")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitFile(path)(ctx); err == nil {
		t.Fatal("waitFile with no file and a context that is over = nil, want its error")
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := waitFile(path)(context.Background()); err != nil {
		t.Fatalf("waitFile with the file there = %v", err)
	}
}
