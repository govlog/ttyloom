package tgc

import (
	"bytes"
	"context"
	"encoding/base64"

	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/tg"

	"github.com/govlog/ttyloom/internal/model"
)

// pollRef : the message a poll was last seen in, and its latest form.
type pollRef struct {
	chatID int64
	msgID  int
	poll   tg.Poll
}

// pollOf turns a Telegram poll and its results into a model.Poll. Texts stay
// raw: the UI cleans them. The id of an option is its bytes in base64.
func pollOf(p tg.Poll, r tg.PollResults) *model.Poll {
	out := &model.Poll{Question: p.Question.Text, Total: r.TotalVoters, Multi: p.MultipleChoice, Quiz: p.Quiz,
		Closed: p.Closed, Results: r.Results != nil, Solution: r.Solution}
	for _, a := range p.Answers {
		pa, ok := a.(*tg.PollAnswer) // the other form (inputPollAnswer) is only ever sent
		if !ok {
			continue
		}
		o := model.PollOption{ID: base64.StdEncoding.EncodeToString(pa.Option), Text: pa.Text.Text}
		for _, v := range r.Results {
			if bytes.Equal(v.Option, pa.Option) {
				o.Votes, o.Mine, o.Correct = v.Voters, v.Chosen, v.Correct
			}
		}
		out.Options = append(out.Options, o)
	}
	return out
}

// keepPoll notes that the poll p is in message msgID of chat chatID, for the
// updates that name the poll alone, and gives it with its results r.
func (c *Client) keepPoll(chatID int64, msgID int, p tg.Poll, r tg.PollResults) *model.Poll {
	c.mu.Lock()
	c.polls[p.ID] = pollRef{chatID: chatID, msgID: msgID, poll: p}
	c.mu.Unlock()
	return pollOf(p, r)
}

// pollUpdate gives the EvPoll of a live update of a poll: for the message the
// update names, else the one the poll was last seen in; with the poll the
// update brings, else the one kept. Both are kept for the next update. ok is
// false when the message or the poll stays unknown: nothing to show.
func (c *Client) pollUpdate(u *tg.UpdateMessagePoll) (ev model.EvPoll, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ref, known := c.polls[u.PollID]
	pr, hasPeer := u.GetPeer()
	p, hasPoll := u.GetPoll()
	if !known && (!hasPeer || !hasPoll) {
		return ev, false
	}
	if hasPeer {
		ref.chatID, ref.msgID = tdlibID(pr), u.MsgID // one flag for the peer and the message
	}
	if hasPoll {
		ref.poll = p
	}
	c.polls[u.PollID] = ref
	return model.EvPoll{ChatID: ref.chatID, ID: ref.msgID, Poll: pollOf(ref.poll, u.Results), Min: u.Results.Min}, true
}

// Vote sends my answer to the poll of message id: the options of the network
// decoded from their ids, none to take my vote back. Nothing is posted on
// success: the updates the server answers with go through hook.UpdateHook
// (see New) to the dispatcher like any other, and OnMessagePoll posts the
// new state. A refusal comes back as an EvAnswer with its reason. A
// FLOOD_WAIT opens the breaker for the lookups, as Press does; a vote itself
// is never held: one request per click.
func (c *Client) Vote(ctx context.Context, chat *model.Chat, id int, optionIDs []string) {
	go func() {
		fail := func(err string) { c.Post(model.EvAnswer{ChatID: chat.ID, ID: id, Err: err}) }
		defer c.Guard("Vote", fail)
		opts := make([][]byte, len(optionIDs))
		for i, o := range optionIDs {
			b, err := base64.StdEncoding.DecodeString(o)
			if err != nil {
				fail(err.Error())
				return
			}
			opts[i] = b
		}
		if _, err := c.api.MessagesSendVote(ctx, &tg.MessagesSendVoteRequest{Peer: c.peer(chat), MsgID: id, Options: opts}); err != nil {
			c.floodTrip(err)
			fail(err.Error())
		}
	}()
}

// SendPoll creates a poll in chat (/poll): messages.sendMedia, each answer
// named by its rank ('0', '1'…). EvSent back like a text send.
func (c *Client) SendPoll(ctx context.Context, chat *model.Chat, p model.PollSpec, tmpID int64) {
	answers := make([]tg.PollAnswerClass, len(p.Options))
	for i, o := range p.Options {
		answers[i] = &tg.PollAnswer{Text: tg.TextWithEntities{Text: o}, Option: []byte{byte('0' + i)}}
	}
	poll := &tg.InputMediaPoll{Poll: tg.Poll{Question: tg.TextWithEntities{Text: p.Question}, Answers: answers, MultipleChoice: p.Multi}}
	c.sent("SendPoll", chat, tmpID, func() (tg.UpdatesClass, error) {
		return c.sender.To(c.peer(chat)).Media(ctx, message.Media(poll))
	})
}
