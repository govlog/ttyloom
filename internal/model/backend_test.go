package model

import (
	"context"
	"testing"
	"time"
)

func TestPosterStopsWithSession(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := Poster{Events: make(chan Event)}
	p.SetContext(ctx)
	done := make(chan struct{})
	go func() { p.Post(EvLog{}); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("event delivery blocked after session ended")
	}
}

// Guard turns a panic into an ERROR event and hands its text to the callback;
// PostNB drops on a full channel instead of blocking.
func TestPosterGuard(t *testing.T) {
	ev := make(chan Event, 2)
	p := Poster{Events: ev}
	var got string
	func() {
		defer p.Guard("boom", func(err string) { got = err })
		panic("broken")
	}()
	if got != "broken" {
		t.Fatalf("callback: %q", got)
	}
	if e, ok := (<-ev).(EvLog); !ok || e.Level != "ERROR" {
		t.Fatalf("event: %+v", e)
	}
	Poster{Events: make(chan Event)}.PostNB(EvLog{}) // no reader: must not block
}

// NetModule : the part of a network key before ":", the whole key when it
// has none.
func TestNetModule(t *testing.T) {
	if NetModule("irc:libera") != "irc" || NetModule("telegram") != "telegram" || NetModule("") != "" {
		t.Fatal("NetModule")
	}
}

// Summary : the service line wins (it has no text of its own), then the text,
// then the label of a media with no caption, then the question of a poll.
func TestMsgSummary(t *testing.T) {
	media := &Media{Label: "[photo]"}
	for _, c := range []struct {
		m    Msg
		want string
	}{
		{Msg{Service: "alice joined", Text: "x", Media: media}, "alice joined"},
		{Msg{Text: "look", Media: media}, "look"},
		{Msg{Media: media}, "[photo]"},
		{Msg{Poll: &Poll{Question: "Pizza ?"}}, "📊 Pizza ?"},
		{Msg{}, ""},
	} {
		if got := c.m.Summary(); got != c.want {
			t.Errorf("Summary(%+v) = %q, want %q", c.m, got, c.want)
		}
	}
}
