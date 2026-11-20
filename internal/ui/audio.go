package ui

// The sound of a voice message or of an audio file, played from its label:
// the ▶ and the key l play and pause, a click on the wave seeks, the key s
// stops. The UI holds one sound at a time. A sound belongs to its media, not
// to a window: it plays on when the window changes or closes and when its
// network goes. It stops with its message (deleted), with its player, when
// mpv takes the terminal for a video, and at the end of Run.

import (
	"errors"
	"time"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/media"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/render"
)

var startAudio = media.StartAudio // seam: the tests put a fake player
var waveform = media.Waveform     // seam

// errNoStart : a start gave neither a player nor an error. It counts as a
// start that failed.
var errNoStart = errors.New("the player did not start")

// audioQuitWait : the time the end of Run gives the players to go (audioQuit).
const audioQuitWait = 2 * time.Second

// evAudio : a report of the player of the sound gen (goroutine of the player
// → UI loop): its position in seconds, then done, once.
type evAudio struct {
	gen  int
	pos  float64
	done bool
	err  error
}

// evAudioStart : the start of the player of the sound gen has ended (start
// goroutine → UI loop). a: the player, nil with err. fell: why mpv did not
// start, when ffplay plays in its place.
type evAudioStart struct {
	gen  int
	a    media.Audio
	fell error
	err  error
}

// evWave : the wave of the file of md is decoded, or err says why not (decode
// goroutine → UI loop).
type evWave struct {
	md   *model.Media
	key  model.ChatKey // the chat of its message, for the cache
	wave []byte
	dur  float64
	err  error
}

// audioPlay : the sound the UI holds, playing or paused.
type audioPlay struct {
	a    media.Audio // its player; nil while it starts
	md   *model.Media
	net  string // the message, for its deletion
	chat int64
	id   int
	who  string // author, cleaned, taken at the start
	gen  int    // its events carry it: the ones of a sound before it are dropped
	// dur : the length a decode gave while the sound was held, 0 with none.
	// The media takes it at rest (audioRest): a length gives the label
	// another width.
	dur float64
}

// playable : it is a message the ▶, the wave and the key l act on.
func playable(it *Item) bool {
	return it != nil && it.Msg != nil && render.Actionable(it.Msg) && render.Playable(it.Msg)
}

// togglePlay : the ▶ of a label and the key l. A video plays as l always did
// (playPause, in the box of the message). A sound starts; the one that holds
// the player pauses, then plays again.
func (u *UI) togglePlay(w *Window, it *Item) {
	if !playable(it) {
		return
	}
	md := it.Msg.Media
	switch {
	case !render.Sound(md):
		u.playPause(md, 0, 0, 0)
	case u.audio != nil && u.audio.md == md:
		u.pauseAudio()
	default:
		u.playAudio(w, it, 0)
	}
}

// seekAudio : a click on the wave of the sound of it, at the fraction frac
// of its length. The sound that holds the player goes there; another one
// starts from there. With no length, the place of the click is not known, and
// ffplay does not seek: the time stays where it is until the next report.
func (u *UI) seekAudio(w *Window, it *Item, frac float64) {
	if !playable(it) || !render.Sound(it.Msg.Media) {
		return
	}
	md := it.Msg.Media
	p := u.audio
	if p == nil || p.md != md {
		u.playAudio(w, it, frac)
		return
	}
	if p.a == nil {
		return // its player still starts: the click waits
	}
	p.a.Seek(frac)
	if md.Duration > 0 {
		md.AudioPos = frac * md.Duration // shown at once; the next report gives the real place
		u.invalidateMedia(md)
	}
}

// playAudio plays the sound of it from the fraction frac of its length, once
// its file is there (withFile). The sound before it stops, and the label
// shows ⏸ at once. The player starts in a goroutine: media.StartAudio holds
// its caller until mpv has opened its socket, 3 s at most. Its end comes
// back as an evAudioStart.
func (u *UI) playAudio(w *Window, it *Item, frac float64) {
	m := it.Msg
	net, chat, id, who := m.Net, m.ChatID, m.ID, u.authorOf(m)
	u.withFile(w, m, func(md *model.Media) {
		u.stopAudio()
		u.audioGen++
		gen := u.audioGen
		u.audio = &audioPlay{md: md, net: net, chat: chat, id: id, who: who, gen: gen}
		md.AudioOn, md.Paused, md.AudioPos = true, false, frac*md.Duration
		u.invalidateMedia(md)
		report := func(pos float64, done bool, err error) { // on a goroutine of the player
			u.post(evAudio{gen: gen, pos: pos, done: done, err: err})
			if done {
				u.audioLive.Done()
			}
		}
		// Captured: the goroutine reads no state of the UI. The seam too: a
		// test that ends early puts it back while a start is in flight.
		start, path, dur, ctx := startAudio, md.Path, md.Duration, u.ctx
		u.audioLive.Add(1)
		u.audioRuns.Go(func() {
			a, fell, err := start(ctx, path, frac, dur, report)
			if a == nil && err == nil {
				err = errNoStart // or the label would keep its ⏸, and the end of Run would wait for a player that is not there
			}
			u.post(evAudioStart{gen: gen, a: a, fell: fell, err: err})
			if err != nil {
				u.audioLive.Done() // no player: no done report comes
			}
		})
	})
}

// authorOf : the author of m as its line names it (render.Message), on one
// line: in a private chat the peer has the local name of the chat (/rename).
func (u *UI) authorOf(m *model.Msg) string {
	from := m.From
	if a := u.aliasOf(m); a != "" && !m.Out && (m.FromID == m.ChatID || m.FromID == 0 && u.chatKindOf(m) == model.ChatUser) {
		from = a
	}
	return render.CleanLine(from)
}

// audioStarted : the start of a player has ended. A sound stopped or
// replaced meanwhile, or one that ended before its start returned, holds the
// player no more: the player that comes is stopped. With neither mpv nor
// ffplay the file goes to the desktop, as the key o does.
func (u *UI) audioStarted(e evAudioStart) {
	p := u.audio
	if p == nil || p.gen != e.gen {
		if e.a != nil {
			e.a.Stop()
		}
		return
	}
	if e.err != nil {
		u.audioRest()
		if errors.Is(e.err, media.ErrNoPlayer) {
			u.open(p.md.Path)
		} else {
			u.sys(i18n.T("audio_failed", e.err))
		}
		return
	}
	if e.fell != nil {
		u.sys(i18n.T("audio_mpv_failed", e.fell))
	}
	p.a = e.a
}

// audioReport : a report of the player. The ones of a sound stopped or
// replaced are dropped. A position moves the label; the end brings it back
// to rest, with a line when the player died.
func (u *UI) audioReport(e evAudio) {
	p := u.audio
	if p == nil || p.gen != e.gen {
		return
	}
	if !e.done {
		p.md.AudioPos = e.pos
		u.invalidateMedia(p.md)
		return
	}
	u.audioRest()
	if e.err != nil {
		u.sys(i18n.T("audio_failed", e.err))
	}
}

// pauseAudio flips the pause of the sound held. Nothing while its player
// still starts.
func (u *UI) pauseAudio() {
	p := u.audio
	if p == nil || p.a == nil {
		return
	}
	p.md.Paused = !p.md.Paused
	p.a.Pause(p.md.Paused)
	u.invalidateMedia(p.md)
}

// stopAudio stops the sound held: its label is at rest at once. A player
// that still starts is stopped when it comes (audioStarted).
func (u *UI) stopAudio() {
	p := u.audio
	if p == nil {
		return
	}
	if p.a != nil {
		p.a.Stop() // its done report comes later, to a sound held no more
	}
	u.audioRest()
}

// audioRest : the sound held is over. Its label goes back to rest (▶, its
// length, no cell lit) and nothing holds the player. The length that came
// while the sound was held lands now, and its chat goes to the cache with it.
func (u *UI) audioRest() {
	p := u.audio
	md := p.md
	md.AudioOn, md.Paused, md.AudioPos = false, false, 0
	if p.dur > 0 { // the media has no length: nothing gives it one while it is held
		md.Duration = p.dur
		u.markDirty(model.ChatKey{Net: p.net, ID: p.chat})
	}
	u.invalidateMedia(md)
	u.audio = nil
}

// audioDeleted stops the sound when its message is one of ids, deleted in
// chat of net. chat 0: a delete that names no chat, which never holds the
// ids of a channel (EvDeleted).
func (u *UI) audioDeleted(net string, chat int64, ids map[int]bool) {
	p := u.audio
	if p == nil || p.net != net || !ids[p.id] {
		return
	}
	if chat == 0 {
		if c := u.chats[model.ChatKey{Net: net, ID: p.chat}]; c != nil && c.Channel {
			return
		}
	} else if chat != p.chat {
		return
	}
	u.stopAudio()
}

// audioQuit : the end of Run. The sound stops, and Run waits until every
// player is gone: none plays on after ttyloom. The end of the context alone
// does not do it, a player lives on when the process exits at once
// (media.StartAudio). The context ends here first, for the Run that ends
// with it alive (the terminal closed): a player that still starts then
// fails or dies, and no report waits for a loop that reads no more. The
// wait stops after audioQuitWait: a killed player is gone in a moment, and
// one that does not report its end must not hold the terminal, still raw.
func (u *UI) audioQuit() {
	u.cancel()
	u.stopAudio()
	gone := make(chan struct{})
	go func() {
		u.audioLive.Wait()
		close(gone)
	}()
	select {
	case <-gone:
	case <-time.After(audioQuitWait):
	}
}

// waveless : md is a sound whose wave and length the network gave neither of
// (Discord), and ffmpeg can give them from its file. Its label does not have
// its width before that, so its file comes by itself (autoMedia). A sound
// whose length is known waits for a play, as before.
func waveless(md *model.Media) bool {
	return render.Sound(md) && md.Loc != nil && md.Wave == nil && md.Duration == 0 && media.HaveFFmpeg
}

// showWave : the label of the sound of it is on the screen. A sound with its
// file, and no wave or no length, gets them from ffmpeg, in the sandbox
// (media.Waveform), once: a file ffmpeg cannot read is not asked again. A
// wave with no length is what the cache holds of a sound whose window closed
// while its first play went on (waveDone).
//
// Two decodes run at a time and the others wait for a lane (waveSlots): a
// screen of sounds kept before the waves starts no burst of ffmpeg. The
// lanes are not the ones of the pictures (decodeSlots): a sound that ffmpeg
// is slow on (2 min at most) holds no picture back, nor a video a wave.
// ponytail: a decode that waits holds a goroutine, and runs at its turn also
// when its line has left the screen: after a long scroll, the sounds on the
// screen wait behind the ones passed. A decode is short and runs once per
// sound. Queue them on the UI loop, the ones on the screen first, if that
// wait shows.
func (u *UI) showWave(it *Item) {
	md := it.Msg.Media
	if !render.Sound(md) || md.Path == "" || md.Wave != nil && md.Duration > 0 || u.waveTried[md] || !media.HaveFFmpeg {
		return
	}
	if u.waveTried == nil {
		u.waveTried = map[*model.Media]bool{}
	}
	u.waveTried[md] = true
	if u.waveSlots == nil {
		u.waveSlots = make(chan struct{}, 2)
	}
	slots := u.waveSlots
	ev, decode, path, ctx := evWave{md: md, key: it.Msg.Key()}, waveform, md.Path, u.ctx // captured, as in playAudio
	u.audioRuns.Go(func() {
		defer func() {
			if r := recover(); r != nil { // a sound the decode chokes on: no wave, the process lives
				ev.err = errors.New(i18n.T("panic", r))
			}
			u.post(ev)
		}()
		// The wait has no way out but a lane: at the end of ttyloom the
		// context stops the decodes that run, and each one that waited then
		// fails at its start.
		slots <- struct{}{}
		defer func() { <-slots }() // runs before the post: the lane is free when the wave lands
		ev.wave, ev.dur, ev.err = decode(ctx, path)
	})
}

// waveDone : a decoded wave lands on its media, with its length when the
// network gave none, and its chat goes to the cache with them. A sound that
// is held takes the wave alone: the wave keeps the width of the label, a
// length does not, so the length waits for the rest (audioRest). A decode
// that failed leaves the flat wave.
func (u *UI) waveDone(e evWave) {
	if e.err != nil {
		return
	}
	e.md.Wave = e.wave
	if e.md.Duration == 0 {
		if p := u.audio; p != nil && p.md == e.md {
			p.dur = e.dur
		} else {
			e.md.Duration = e.dur
		}
	}
	u.invalidateMedia(e.md)
	u.markDirty(e.key)
}
