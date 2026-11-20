package tgc

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram/message/peer"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/govlog/ttyloom/internal/model"
)

// Caps.Polls and Caps.PollCreate are on: the UI finds the methods by assertion.
var (
	_ model.Voter      = (*Client)(nil)
	_ model.PollSender = (*Client)(nil)
)

// b64 : the id the UI holds for the option of bytes s.
func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// pizza : the poll of these tests, two answers.
func pizza() tg.Poll {
	return tg.Poll{ID: 777, Question: tg.TextWithEntities{Text: "Pizza ?"}, Answers: []tg.PollAnswerClass{
		&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Oui"}, Option: []byte("0")},
		&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Non"}, Option: []byte("1")},
	}}
}

// gophers : the group of these tests (Telegram chat 5).
func gophers() *model.Chat {
	return &model.Chat{ID: -5, Kind: model.ChatGroup, Title: "Gophers", Peer: &tg.InputPeerChat{ChatID: 5}}
}

// pollIn converts message 42 of the group, which carries the poll p with its
// results r.
func pollIn(t *testing.T, c *Client, p tg.Poll, r tg.PollResults) model.Msg {
	t.Helper()
	mc := &tg.Message{ID: 42, PeerID: &tg.PeerChat{ChatID: 5}, Date: 1, Media: &tg.MessageMediaPoll{Poll: p, Results: r}}
	m, _, ok := c.convert(context.Background(), mc, peer.Entities{}, gophers())
	if !ok {
		t.Fatal("poll message dropped")
	}
	return m
}

// TestPollConvert : a poll is no media. The message carries it whole: the
// answers, my vote and the counts.
func TestPollConvert(t *testing.T) {
	p := pizza()
	p.MultipleChoice, p.Closed = true, true
	m := pollIn(t, fakeClient(&fakeInvoker{}, nil), p, tg.PollResults{TotalVoters: 10, Results: []tg.PollAnswerVoters{
		{Chosen: true, Option: []byte("0"), Voters: 7},
		{Option: []byte("1"), Voters: 3},
	}})
	want := &model.Poll{Question: "Pizza ?", Total: 10, Multi: true, Closed: true, Results: true, Options: []model.PollOption{
		{ID: b64("0"), Text: "Oui", Votes: 7, Mine: true},
		{ID: b64("1"), Text: "Non", Votes: 3},
	}}
	if m.Media != nil || !reflect.DeepEqual(m.Poll, want) {
		t.Fatalf("media %+v, poll %+v; want no media and %+v", m.Media, m.Poll, want)
	}
}

// TestPollConvertNotVoted : before my vote the server gives the number of
// voters, not the counts: no results to show yet.
func TestPollConvertNotVoted(t *testing.T) {
	m := pollIn(t, fakeClient(&fakeInvoker{}, nil), pizza(), tg.PollResults{TotalVoters: 3})
	if m.Poll == nil || m.Poll.Results || m.Poll.Total != 3 {
		t.Fatalf("poll %+v: want 3 voters and no results", m.Poll)
	}
}

// TestPollQuiz : a quiz says which answer is right, and why.
func TestPollQuiz(t *testing.T) {
	p := pizza()
	p.Quiz = true
	m := pollIn(t, fakeClient(&fakeInvoker{}, nil), p, tg.PollResults{TotalVoters: 4, Solution: "parce que", Results: []tg.PollAnswerVoters{
		{Chosen: true, Option: []byte("0"), Voters: 1},
		{Correct: true, Option: []byte("1"), Voters: 3},
	}})
	q := m.Poll
	if q == nil || !q.Quiz || len(q.Options) != 2 || q.Options[0].Correct || !q.Options[1].Correct || q.Solution != "parce que" {
		t.Fatalf("quiz %+v: want the 2nd answer right, and the solution", q)
	}
}

// TestPollQuotedFromOtherChat : a reply to a poll of another chat quotes its
// question, as a reply to a poll of the same chat does (Summary).
func TestPollQuotedFromOtherChat(t *testing.T) {
	h := &tg.MessageReplyHeader{ReplyToMsgID: 5}
	h.SetReplyToPeerID(&tg.PeerChannel{ChannelID: 1234})
	h.SetReplyMedia(&tg.MessageMediaPoll{Poll: pizza()})
	mc := &tg.Message{ID: 10, PeerID: &tg.PeerChat{ChatID: 5}, Date: 1, Message: "regardez"}
	mc.SetReplyTo(h)
	m, _, ok := fakeClient(&fakeInvoker{}, nil).convert(context.Background(), mc, peer.Entities{}, gophers())
	if !ok || m.Reply == nil || m.Reply.Text != "📊 Pizza ?" {
		t.Fatalf("quote %+v: want the question of the poll", m.Reply)
	}
}

// feedPoll gives u to the handlers registered on d, as the update loop does.
func feedPoll(t *testing.T, d tg.UpdateDispatcher, u *tg.UpdateMessagePoll) {
	t.Helper()
	if err := d.Handle(context.Background(), &tg.Updates{Updates: []tg.UpdateClass{u}}); err != nil {
		t.Fatal(err)
	}
}

// TestPollUpdateByTable : the new results of a poll may come with neither
// chat nor message. The poll seen at the conversion says where it sits. A
// poll never seen posts nothing: no window shows it.
func TestPollUpdateByTable(t *testing.T) {
	ev := make(chan model.Event, 4)
	c := fakeClient(&fakeInvoker{}, ev)
	d := tg.NewUpdateDispatcher()
	c.registerHandlers(d)
	pollIn(t, c, pizza(), tg.PollResults{})
	r := tg.PollResults{TotalVoters: 1, Results: []tg.PollAnswerVoters{{Option: []byte("1"), Voters: 1}}}
	feedPoll(t, d, &tg.UpdateMessagePoll{PollID: 777, Results: r})
	feedPoll(t, d, &tg.UpdateMessagePoll{PollID: 778, Results: r})
	got := next(t, ev)
	if e, ok := got.(model.EvPoll); !ok || e.ChatID != -5 || e.ID != 42 || e.Poll == nil || len(e.Poll.Options) != 2 || e.Poll.Options[1].Votes != 1 {
		t.Fatalf("update: %+v, want the new counts of message 42 of the group", got)
	}
	select {
	case e := <-ev:
		t.Fatalf("%+v: a poll never seen posts nothing", e)
	default:
	}
}

// TestPollUpdateNamesMessage : an update that names its message and brings
// its poll goes there, even for a poll never converted (a window read from
// the disk cache). Min, my votes left out, goes through for the UI. The
// table keeps both for the next update that names the poll alone.
func TestPollUpdateNamesMessage(t *testing.T) {
	ev := make(chan model.Event, 4)
	c := fakeClient(&fakeInvoker{}, ev)
	d := tg.NewUpdateDispatcher()
	c.registerHandlers(d)
	u := &tg.UpdateMessagePoll{PollID: 777, Results: tg.PollResults{Min: true, TotalVoters: 2}}
	u.SetPeer(&tg.PeerUser{UserID: 7})
	u.SetMsgID(43)
	closed := pizza()
	closed.Closed = true
	u.SetPoll(closed)
	feedPoll(t, d, u)
	got := next(t, ev)
	if e, ok := got.(model.EvPoll); !ok || e.ChatID != 7 || e.ID != 43 || e.Poll == nil || !e.Poll.Closed || e.Poll.Total != 2 || !e.Min {
		t.Fatalf("update: %+v, want the closed poll of message 43 of chat 7, Min", got)
	}
	feedPoll(t, d, &tg.UpdateMessagePoll{PollID: 777, Results: tg.PollResults{TotalVoters: 3}})
	got = next(t, ev)
	if e, ok := got.(model.EvPoll); !ok || e.ChatID != 7 || e.ID != 43 || e.Poll == nil || !e.Poll.Closed || e.Poll.Total != 3 || e.Min {
		t.Fatalf("next update: %+v, want the closed poll of message 43 of chat 7 again", got)
	}
}

// TestVoteRequest : a vote sends back the options of the network, decoded
// from the ids the UI holds. No option takes my vote back.
func TestVoteRequest(t *testing.T) {
	reqs := make(chan *tg.MessagesSendVoteRequest, 1)
	inv := &fakeInvoker{answer: func(req bin.Encoder) (any, error) {
		r, ok := req.(*tg.MessagesSendVoteRequest)
		if !ok {
			return nil, fmt.Errorf("unexpected request %T", req)
		}
		reqs <- r
		return &tg.Updates{}, nil
	}}
	c := fakeClient(inv, make(chan model.Event, 4))
	chat := gophers()
	for _, tc := range []struct {
		ids  []string
		want [][]byte
	}{
		{[]string{b64("1")}, [][]byte{{'1'}}},
		{nil, nil},
	} {
		c.Vote(context.Background(), chat, 42, tc.ids)
		select {
		case r := <-reqs:
			if r.MsgID != 42 || !reflect.DeepEqual(r.Peer, chat.Peer) || !slices.EqualFunc(r.Options, tc.want, bytes.Equal) {
				t.Fatalf("vote %q: %+v, want options %q on message 42 of the group", tc.ids, r, tc.want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("vote %q: nothing sent", tc.ids)
		}
	}
}

// TestVoteError : a vote the server refuses (the poll closed meanwhile)
// comes back with its reason, for the message.
func TestVoteError(t *testing.T) {
	ev := make(chan model.Event, 4)
	inv := &fakeInvoker{answer: func(bin.Encoder) (any, error) { return nil, tgerr.New(400, "MESSAGE_POLL_CLOSED") }}
	fakeClient(inv, ev).Vote(context.Background(), gophers(), 42, []string{b64("0")})
	got := next(t, ev)
	if e, ok := got.(model.EvAnswer); !ok || e.ChatID != -5 || e.ID != 42 || !strings.Contains(e.Err, "MESSAGE_POLL_CLOSED") {
		t.Fatalf("refusal: %+v, want the reason of the server for message 42", got)
	}
}

// TestSendPollRequest : /poll sends the question and the answers, each with
// an option of its own, and gets its receipt like a text send.
func TestSendPollRequest(t *testing.T) {
	ev := make(chan model.Event, 4)
	inv := &fakeInvoker{answer: func(req bin.Encoder) (any, error) {
		if _, ok := req.(*tg.MessagesSendMediaRequest); !ok {
			return nil, fmt.Errorf("unexpected request %T", req)
		}
		return &tg.Updates{Updates: []tg.UpdateClass{
			&tg.UpdateNewMessage{Message: &tg.Message{ID: 43, PeerID: &tg.PeerChat{ChatID: 5}}},
		}}, nil
	}}
	fakeClient(inv, ev).SendPoll(context.Background(), gophers(), model.PollSpec{Question: "Pizza ?", Options: []string{"Oui", "Non"}, Multi: true}, 99)
	if e := next(t, ev); e != (model.EvSent{ChatID: -5, TmpID: 99, ID: 43}) {
		t.Fatalf("receipt: %+v, want message 43 for the pending line 99", e)
	}
	req := inv.calls[0].(*tg.MessagesSendMediaRequest)
	in, ok := req.Media.(*tg.InputMediaPoll)
	if !ok || req.RandomID == 0 || in.Poll.Question.Text != "Pizza ?" || !in.Poll.MultipleChoice {
		t.Fatalf("request %+v: want a multiple choice poll \"Pizza ?\", with a random id", req)
	}
	var texts []string
	options := map[string]bool{}
	for _, a := range in.Poll.Answers {
		if pa, ok := a.(*tg.PollAnswer); ok && len(pa.Option) > 0 {
			texts, options[string(pa.Option)] = append(texts, pa.Text.Text), true
		}
	}
	if !slices.Equal(texts, []string{"Oui", "Non"}) || len(options) != 2 {
		t.Fatalf("answers %+v: want Oui and Non, each with an option of its own", in.Poll.Answers)
	}
}
