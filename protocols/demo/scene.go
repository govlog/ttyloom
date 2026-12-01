//go:build demo

package demo

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/govlog/ttyloom/internal/model"
)

// step : one event of a scene, At after the signal of the recording script.
// Do files what it shows in the world, so that a history read later holds
// it, then posts it.
type step struct {
	At time.Duration
	Do func(b *Backend)
}

// sceneNames : the scenes scripts/demo-record.sh records, one clip each.
var sceneNames = []string{"live", "files", "gifs"}

// scene gives the steps of net in the scene name. A scene where a network
// has nothing to say gives no step; a name that is not a scene is an error.
func scene(name, net string, w *world) ([]step, error) {
	if err := checkScene(name); err != nil {
		return nil, err
	}
	s := &script{w: w}
	switch name + " " + model.NetModule(net) {
	case "live telegram":
		s.liveTelegram()
	case "live discord":
		s.liveDiscord()
	case "live irc":
		s.liveIRC()
	case "files telegram":
		s.filesTelegram()
	}
	slices.SortStableFunc(s.steps, func(a, b step) int { return int(a.At - b.At) })
	return s.steps, nil
}

func checkScene(name string) error {
	if !slices.Contains(sceneNames, name) {
		return fmt.Errorf("demo: no scene %q (the scenes: %s)", name, strings.Join(sceneNames, ", "))
	}
	return nil
}

// script builds the steps of a scene. Times are seconds after the signal.
type script struct {
	w     *world
	steps []step
}

func (s *script) at(sec float64, do func(b *Backend)) {
	s.steps = append(s.steps, step{At: time.Duration(sec * float64(time.Second)), Do: do})
}

func (s *script) typing(sec float64, c *model.Chat, who string) {
	s.at(sec, func(b *Backend) { b.Post(model.EvTyping{ChatID: c.ID, Who: who}) })
}

// say : a message of from in c. fill, when not nil, completes it at the time
// it goes out (a reply needs the id of a message of the scene). The id of
// the message is in the int say gives back, once the step ran.
func (s *script) say(sec float64, c *model.Chat, from string, fromID int64, text string, fill func(m *model.Msg)) *int {
	id := new(int)
	s.at(sec, func(b *Backend) {
		m := model.Msg{ChatID: c.ID, Date: time.Now(), From: from, FromID: fromID, Text: text}
		if fill != nil {
			fill(&m)
		}
		m = s.w.put(m)
		*id = m.ID
		b.Post(model.EvNewMessage{Msg: m, Chat: c})
	})
	return id
}

// react : the reactions of message id become rs.
func (s *script) react(sec float64, c *model.Chat, id *int, rs ...model.Reaction) {
	s.at(sec, func(b *Backend) {
		s.w.mu.Lock()
		if m := s.w.find(c.ID, *id); m != nil {
			m.Reactions = rs
		}
		s.w.mu.Unlock()
		b.Post(model.EvReactions{ChatID: c.ID, ID: *id, Reactions: rs})
	})
}

func (s *script) liveTelegram() {
	c := s.w.chat("Gophers")
	s.typing(0.8, c, "alice")
	q := s.say(2.4, c, "alice", aliceID, "v0.19 is out: voice messages play in place, with their waveform 🎉", func(m *model.Msg) {
		m.Entities = []model.Span{span(m.Text, "v0.19", model.SpanBold, "")}
	})
	s.typing(3.2, c, "bob")
	s.say(4.6, c, "bob", bobID, "And the polls! I vote from the terminal now.", func(m *model.Msg) {
		m.Reply = &model.Quote{ID: *q, From: "alice", Text: "v0.19 is out: voice messages play in place"}
	})
	s.react(5.4, c, q, model.Reaction{Emoji: "🔥", Count: 2}, model.Reaction{Emoji: "👍", Count: 1})
	s.typing(6.0, c, "carol")
	g := s.say(7.2, c, "carol", carolID, "", func(m *model.Msg) { m.Media = gif(s.w.gifs[1%len(s.w.gifs)]) })
	s.say(9.4, c, "alice", aliceID, "", func(m *model.Msg) { m.Media = sticker(s.w.stickers[0]) })
	s.react(10.4, c, g, model.Reaction{Emoji: "😂", Count: 3})
}

func (s *script) liveDiscord() {
	c := s.w.chat("Gophers / #general")
	s.typing(3.6, c, "dave")
	s.say(5.0, c, "dave", daveID, "The room is open, the coffee is hot.", nil)
	s.say(8.2, c, "erin", 12, "", func(m *model.Msg) { m.Media = gif(s.w.gifs[1%len(s.w.gifs)]) })
}

func (s *script) liveIRC() {
	c := s.w.chat("#go")
	s.say(2.0, c, "heidi", 22, "anyone at the meetup tonight?", nil)
	s.say(6.6, c, "gary", 21, "yes, see you there", nil)
}

func (s *script) filesTelegram() {
	c := s.w.chat("Gophers")
	s.typing(0.6, c, "bob")
	f := s.say(1.8, c, "bob", bobID, "The slides of tonight", func(m *model.Msg) { m.Media = s.w.file("meetup-slides.pdf") })
	s.typing(2.4, c, "alice")
	s.say(3.6, c, "alice", aliceID, "", func(m *model.Msg) { m.Media = s.w.voice() })
	s.say(4.8, c, "carol", carolID, "The view from the room", func(m *model.Msg) { m.Media = s.w.photo() })
	s.react(5.6, c, f, model.Reaction{Emoji: "🙏", Count: 2})
	s.say(6.6, c, "carol", carolID, "", func(m *model.Msg) {
		m.Poll = &model.Poll{Question: "Next meetup?", Total: 7, Options: []model.PollOption{
			{ID: "1", Text: "Thursday", Votes: 4}, {ID: "2", Text: "Friday", Votes: 2}, {ID: "3", Text: "Saturday", Votes: 1}}}
	})
}

// waitFile gives the wait of a backend: until path exists. The recording
// script makes that file once the screen is ready and the film runs.
func waitFile(path string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		for {
			if _, err := os.Stat(path); err == nil {
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// play runs the steps, then closes played.
func (b *Backend) play(ctx context.Context) {
	var at time.Duration
	for _, st := range b.steps {
		b.sleep(ctx, st.At-at)
		if ctx.Err() != nil {
			return
		}
		at = st.At
		st.Do(b)
	}
	close(b.played)
}

// Played is closed once the last step of the scene is posted.
func (b *Backend) Played() <-chan struct{} { return b.played }
