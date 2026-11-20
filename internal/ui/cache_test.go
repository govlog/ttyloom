package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"

	"github.com/govlog/ttyloom/internal/cache"
	"github.com/govlog/ttyloom/internal/config"
	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/media"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/term"
	"github.com/govlog/ttyloom/protocols/tgc"
)

func TestMergeDialogs(t *testing.T) {
	cached := []*model.Chat{
		{ID: 1, Title: "vieux titre"},
		{ID: 2, Title: "absent du réseau"},
	}
	fresh := []*model.Chat{
		{ID: 3, Title: "nouveau"},
		{ID: 1, Title: "titre à jour"},
	}
	got := mergeDialogs(cached, fresh)
	want := []model.Chat{
		{ID: 3, Title: "nouveau"},
		{ID: 1, Title: "titre à jour"},
		{ID: 2, Title: "absent du réseau"},
	}
	if len(got) != len(want) {
		t.Fatalf("%d chats, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].ID != w.ID || got[i].Title != w.Title {
			t.Fatalf("chat %d: %d %q, want %d %q", i, got[i].ID, got[i].Title, w.ID, w.Title)
		}
	}
}

func TestWindowMsgs(t *testing.T) {
	w := &Window{}
	w.AddSys("ligne système")
	m := &model.Msg{ID: 7, Text: "salut", Media: &model.Media{
		Label: "[photo]", Frames: [][]byte{{1, 2}}, State: model.MediaReady},
		More: []*model.Media{{Label: "[photo 2]", Frames: [][]byte{{3}}, State: model.MediaReady}}}
	w.Upsert(m)
	w.Upsert(&model.Msg{TmpID: 1, Text: "en attente"}) // never confirmed: outside the cache

	msgs := w.Msgs()
	if len(msgs) != 1 || msgs[0].ID != 7 {
		t.Fatalf("msgs: %+v", msgs)
	}
	if msgs[0].Media == m.Media {
		t.Fatal("Media shared with the item")
	}
	if len(msgs[0].More) != 1 || msgs[0].More[0] == m.More[0] {
		t.Fatalf("More shared with the item: %v", msgs[0].More)
	}
	if msgs[0].Media.Frames != nil || msgs[0].More[0].Frames != nil {
		t.Fatal("frames copied into the cache")
	}
	msgs[0].Text = "modifié"
	msgs[0].Media.Label = "modifié"
	msgs[0].More[0].Label = "modifié"
	if m.Text != "salut" || m.Media.Label != "[photo]" || len(m.Media.Frames) != 1 ||
		m.More[0].Label != "[photo 2]" || len(m.More[0].Frames) != 1 {
		t.Fatalf("the item followed the copy: %+v %+v %+v", m, m.Media, m.More[0])
	}
}

// The pictures of a message come back with it from the disk cache (a
// restart), each once.
func TestAttachmentsSurviveCache(t *testing.T) {
	c := cache.New(t.TempDir(), 20)
	w := &Window{}
	w.Upsert(album(1))
	if err := c.SaveHistory(1, w.Msgs()); err != nil {
		t.Fatal(err)
	}
	u := newCacheUI(t, c)
	back := u.ws.New(true)
	u.bindChat(back, &model.Chat{Net: netTelegram, ID: 1, Title: "Alice"})
	onceEach(t, "after the restart", shownText(back), "[photo a]", "[photo b]", "[photo c]")
}

func TestFinalCacheFlushWaitsForOlderWrite(t *testing.T) {
	c := cache.New(t.TempDir(), 20)
	u := newCacheUI(t, c)
	w := u.ws.New(true)
	w.Chat = &model.Chat{Net: netTelegram, ID: 1}
	w.Upsert(&model.Msg{ID: 7, ChatID: 1, Text: "latest"})
	u.dirty[w.Chat.Key()] = true
	release := make(chan struct{})
	u.bg(func() {
		<-release
		c.SaveHistory(1, []model.Msg{{ID: 7, ChatID: 1, Text: "older"}})
	})
	time.AfterFunc(20*time.Millisecond, func() { close(release) })
	u.flushCache(true)
	u.bgWait.Wait()
	msgs, err := c.LoadHistory(1)
	if err != nil || len(msgs) != 1 || msgs[0].Text != "latest" {
		t.Fatalf("final cache: %+v, %v", msgs, err)
	}
}

func msgRange(from, to int) []*model.Msg {
	var out []*model.Msg
	for id := from; id <= to; id++ {
		out = append(out, &model.Msg{ID: id, ChatID: 1})
	}
	return out
}

func TestMergeAppendsNewer(t *testing.T) {
	w := &Window{}
	w.Merge(msgRange(800, 1000)) // cached history
	w.Merge(msgRange(950, 1010)) // network answer: overlap then new messages
	if len(w.Items) != 211 {
		t.Fatalf("%d items, want 211 (800..1010 no duplicate)", len(w.Items))
	}
	for i, it := range w.Items {
		if it.Msg == nil || it.Msg.ID != 800+i {
			t.Fatalf("item %d: %+v, want ID %d", i, it.Msg, 800+i)
		}
	}
}

// TestMergeOlderAfterCache : lazy loading — a window built from the cache (ids
// 100..300) loads an older page from the network (1..99, PgUp at the top of
// the window), then gets a recent page (301..310, plain network).
func TestMergeOlderAfterCache(t *testing.T) {
	w := &Window{}
	w.Merge(msgRange(100, 300)) // cached slice
	w.Merge(msgRange(1, 99))    // older page, loaded on the way up
	w.Merge(msgRange(301, 310)) // recent network page
	if len(w.Items) != 310 {
		t.Fatalf("%d items, want 310 (1..310 no duplicate)", len(w.Items))
	}
	for i, it := range w.Items {
		if it.Msg == nil || it.Msg.ID != 1+i {
			t.Fatalf("item %d: %+v, want ID %d", i, it.Msg, 1+i)
		}
	}
	if got := w.OldestID(); got != 1 {
		t.Fatalf("OldestID = %d, want 1", got)
	}
}

func newCacheUI(t *testing.T, c *cache.Cache) *UI {
	t.Helper()
	return &UI{ws: NewWindows(), agg: &Window{}, cfg: &config.Config{AutoOpenDays: 7},
		caches: map[string]*cache.Cache{netTelegram: c},
		chats:  map[model.ChatKey]*model.Chat{}, dirty: map[model.ChatKey]bool{},
		self: map[string]selfInfo{}, dialogsSeen: map[string]bool{}, reactList: map[string][]string{}}
}

func TestLoadCache(t *testing.T) {
	c := cache.New(t.TempDir(), 2000)
	recent := model.Chat{ID: 1, Title: "récent", LastDate: time.Now().Add(-time.Hour)}
	vieux := model.Chat{ID: 2, Title: "vieux", LastDate: time.Now().AddDate(0, 0, -30)}
	if err := c.SaveDialogs([]model.Chat{recent, vieux}, 10); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{1, 2} {
		if err := c.SaveHistory(id, []model.Msg{{ID: 4, ChatID: id, Text: "bonjour"}}); err != nil {
			t.Fatal(err)
		}
	}

	u := newCacheUI(t, c)
	u.loadCache()

	if len(u.chatList) != 2 || u.chats[tgk(1)] == nil || u.cacheSelf[netTelegram] != 10 {
		t.Fatalf("chatList %+v, selfID %+v", u.chatList, u.cacheSelf)
	}
	// The gob does not carry a network: with no stamp at load time, u.net
	// would give nil and every call on the chat would go nowhere.
	if u.chats[tgk(1)].Net != netTelegram {
		t.Fatalf("cache chat not stamped: Net %q", u.chats[tgk(1)].Net)
	}
	i := u.ws.ForChat(tgk(1))
	if i <= 0 || u.ws.Cur != 0 {
		t.Fatalf("window %d, current %d: want a hidden window", i, u.ws.Cur)
	}
	if u.ws.ForChat(tgk(2)) >= 0 {
		t.Fatal("window open for a chat outside auto-open")
	}
	w := u.ws.List[i]
	if w.Loaded || w.Full {
		t.Fatalf("Loaded %v, Full %v: the network must keep control", w.Loaded, w.Full)
	}
	if len(w.Items) != 2 || w.Items[0].Msg == nil || w.Items[1].Sys != cacheMark() {
		t.Fatalf("items: %+v", w.Items)
	}
	w.dropCacheMark()
	if len(w.Items) != 1 || w.Items[0].Msg.ID != 4 {
		t.Fatalf("after dropCacheMark: %+v", w.Items)
	}

	// Chat outside the automatic opening window: its history comes when the
	// window is bound.
	tard := u.ws.New(true)
	u.bindChat(tard, u.chats[tgk(2)])
	if tard.Chat.ID != 2 || len(tard.Items) != 2 || tard.Loaded || tard.Full {
		t.Fatalf("late bindChat: %+v", tard.Items)
	}
	if tard.Items[0].Msg.Net != netTelegram {
		t.Fatalf("cache message not stamped: Net %q", tard.Items[0].Msg.Net)
	}
}

// TestLoadCacheAutreReseau: the Net set at load time is that of the cache
// read, not a constant — a cache filed under another network comes back
// under that network, chats and messages.
func TestLoadCacheAutreReseau(t *testing.T) {
	c := cache.New(t.TempDir(), 2000)
	if err := c.SaveDialogs([]model.Chat{{ID: 1, Title: "salon", LastDate: time.Now()}}, 10); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveHistory(1, []model.Msg{{ID: 4, ChatID: 1, Text: "bonjour"}}); err != nil {
		t.Fatal(err)
	}

	u := newCacheUI(t, c)
	u.caches = map[string]*cache.Cache{"discord": c}
	u.loadCache()

	k := model.ChatKey{Net: "discord", ID: 1}
	if u.chats[k] == nil {
		t.Fatalf("cache chat not stamped under its network: %+v", u.chats)
	}
	i := u.ws.ForChat(k)
	if i <= 0 {
		t.Fatalf("window %d: want a hidden window for %+v", i, k)
	}
	w := u.ws.List[i]
	if len(w.Items) == 0 || w.Items[0].Msg == nil || w.Items[0].Msg.Net != "discord" {
		t.Fatalf("cache message not stamped: %+v", w.Items)
	}
}

func TestLoadCacheAutreCompte(t *testing.T) {
	c := cache.New(t.TempDir(), 2000)
	if err := c.SaveDialogs([]model.Chat{{ID: 1, Title: "récent", LastDate: time.Now()}}, 10); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveHistory(1, []model.Msg{{ID: 4, ChatID: 1}}); err != nil {
		t.Fatal(err)
	}

	u := newCacheUI(t, c)
	u.nets = map[string]model.Backend{netTelegram: &fakeBackend{caps: model.Caps{History: true}}}
	u.loadCache()
	if u.ws.ForChat(tgk(1)) < 0 {
		t.Fatal("cache window missing before EvReady")
	}
	// Bot: no network call; dispatched, since the drop reads the net of the envelope.
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvReady{SelfID: 99, Bot: true}})

	if len(u.ws.List) != 1 || len(u.chatList) != 0 || len(u.chats) != 0 {
		t.Fatalf("cache not discarded: %d windows, %d chats", len(u.ws.List), len(u.chatList))
	}
	if msgs, _ := c.LoadHistory(1); msgs != nil {
		t.Fatalf("history file kept: %+v", msgs)
	}
}

func TestSyncQueueOrder(t *testing.T) {
	now := time.Now()
	sans := &model.Chat{ID: 3, Title: "sans date"}
	vieux := &model.Chat{ID: 2, Title: "vieux", LastDate: now.AddDate(0, 0, -30)}
	frais := &model.Chat{ID: 1, Title: "récent", LastDate: now}
	in := []*model.Chat{sans, vieux, frais, frais} // pinned: twice in the list

	got := syncOrder(in)

	want := []*model.Chat{frais, vieux, sans}
	if len(got) != len(want) {
		t.Fatalf("%d chats, want %d", len(got), len(want))
	}
	for i, c := range want {
		if got[i] != c {
			t.Fatalf("position %d: %q, want %q", i, got[i].Title, c.Title)
		}
	}
	if in[0] != sans {
		t.Fatal("the original list was reordered")
	}
}

// The startup sync only sweeps a network whose Caps carry Sync. On Discord a
// history page costs two REST reads per chat: sweeping the whole chat list at
// every login would be a self-bot fingerprint, and would bring nothing —
// opening a window loads its page anyway.
func TestSyncSkipsNetWithoutSync(t *testing.T) {
	u := newCacheUI(t, cache.New(t.TempDir(), 2000))
	u.ctx = context.Background()
	dc := &fakeBackend{}                      // zero Caps: no Sync
	tg := &fakeBackend{caps: model.AllCaps()} // Telegram: swept as before
	u.nets = map[string]model.Backend{netDiscord: dc, netTelegram: tg}
	u.chatList = []*model.Chat{
		{Net: netDiscord, ID: 1, Title: "#general"},
		{Net: netTelegram, ID: 2, Title: "Céline"},
	}

	u.syncStart(netDiscord)
	if dc.since != 0 {
		t.Fatalf("discord: %d history reads at login, want none", dc.since)
	}

	u.syncStart(netTelegram)
	if tg.since != 1 {
		t.Fatalf("telegram: %d history reads, want 1", tg.since)
	}
}

func TestSyncMergeHistory(t *testing.T) {
	old := []model.Msg{{ID: 8, Text: "vieux"}, {ID: 9, Text: "connu"}}
	got := mergeHistory(old, []model.Msg{{ID: 9, Text: "doublon"}, {ID: 10, Text: "neuf"}})
	if len(got) != 3 {
		t.Fatalf("%d messages, want 3: %+v", len(got), got)
	}
	for i, want := range []int{8, 9, 10} {
		if got[i].ID != want {
			t.Fatalf("message %d: id %d, want %d", i, got[i].ID, want)
		}
	}
	if got[1].Text != "doublon" {
		t.Fatalf("duplicate: %q, want the refreshed server version", got[1].Text)
	}
}

// TestBindChatAutoMedia: media replayed from the disk cache starts
// downloading when the window opens. Real bug case: the startup sync
// answered "0 new messages", so the window is already Loaded and no
// EvHistory will come to cover these ids — without autoMediaWin the photos
// stay labels until the next F4.
func TestBindChatAutoMedia(t *testing.T) {
	dir := t.TempDir()
	c := cache.New(dir, 2000)
	date := time.Date(2026, 8, 29, 10, 0, 0, 0, time.UTC)
	chat := &model.Chat{Net: netTelegram, ID: 1, Title: "Céline"} // stamped the way loadCache does it
	msgs := []model.Msg{
		{ID: 4, ChatID: 1, Date: date, Media: &model.Media{Kind: model.MediaPhoto,
			Loc: &tg.InputPhotoFileLocation{ID: 4}, Ext: ".jpg", Size: 43 * 1024}},
		{ID: 5, ChatID: 1, Date: date, Media: &model.Media{Kind: model.MediaPhoto,
			Loc: &tg.InputPhotoFileLocation{ID: 5}, Ext: ".jpg", Size: 40 << 20}}, // above the threshold
	}
	if err := c.SaveHistory(1, msgs); err != nil {
		t.Fatal(err)
	}
	// File already there: tgc.Download returns control on the os.Stat, no network.
	if err := os.WriteFile(filepath.Join(dir, media.FileName(chat.Key(), chat.Title, 4, date, ".jpg")), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	u := newCacheUI(t, c)
	u.chats[chat.Key()] = chat
	u.images = "kitty"
	u.cfg.AutoMediaMaxKB = 5120
	u.cfg.DownloadDir = dir
	u.t = &term.Term{Cols: 80, Rows: 24}
	ev := make(chan model.Event, 8)
	u.nets = map[string]model.Backend{netTelegram: tgc.New(tgc.Config{}, ev)}

	w := u.ws.New(true)
	u.bindChat(w, chat)
	w.Loaded = true // sync: "0 new messages"
	for _, it := range w.Items {
		if it.Msg != nil && it.Msg.Media != nil && it.Msg.Media.State != model.MediaNone {
			t.Fatalf("media %d replayed in state %v", it.Msg.ID, it.Msg.Media.State)
		}
	}

	u.goTo(u.ws.ForChat(chat.Key())) // click in the sidebar on an already open chat

	states := map[int]model.MediaState{}
	for _, it := range w.Items {
		if it.Msg != nil && it.Msg.Media != nil {
			states[it.Msg.ID] = it.Msg.Media.State
		}
	}
	if states[4] != model.MediaLoading {
		t.Fatalf("cache media: state %v, want MediaLoading", states[4])
	}
	if states[5] != model.MediaNone {
		t.Fatalf("media above the threshold: state %v, want MediaNone", states[5])
	}
	// Download is fire-and-forget: wait for its event, else the goroutine
	// re-creates the directory behind the cleanup of t.TempDir().
	select {
	case <-ev:
	case <-time.After(2 * time.Second):
		t.Fatal("no EvDownloaded")
	}
}

// TestSaveDialogsWithoutIdentity: a network that has not said who we are yet
// keeps its file untouched. Writing 0 as its self id would make the cache look
// like nobody's, and the "other account" drop would never fire again.
func TestSaveDialogsWithoutIdentity(t *testing.T) {
	a, b := cache.New(t.TempDir(), 2000), cache.New(t.TempDir(), 2000)
	if err := a.SaveDialogs([]model.Chat{{ID: 1, Title: "a"}}, 10); err != nil {
		t.Fatal(err)
	}
	if err := b.SaveDialogs([]model.Chat{{ID: 2, Title: "b"}}, 20); err != nil {
		t.Fatal(err)
	}
	u := newCacheUI(t, a)
	u.caches["discord"] = b                               // no EvReady on discord
	u.self[netTelegram] = selfInfo{ID: 10, Name: "alice"} // telegram alone knows us
	u.chatList = []*model.Chat{{Net: netTelegram, ID: 1, Title: "a"}}

	u.saveDialogs()
	u.bgWait.Wait() // every write landed: what follows is a decision, not a race

	if chats, self, err := a.LoadDialogs(); err != nil || self != 10 || len(chats) != 1 {
		t.Fatalf("telegram gob not written: %+v selfID %d err %v", chats, self, err)
	}
	chats, self, err := b.LoadDialogs()
	if err != nil || self != 20 || len(chats) != 1 || chats[0].ID != 2 {
		t.Fatalf("discord gob rewritten with no identity: %+v selfID %d err %v", chats, self, err)
	}
}

// TestMergeFillsHole : a page holding messages missing from the middle of the
// window (gateway down while they came, then live messages after it) puts them
// at their place, not at the top of the window where nobody sees them.
func TestMergeFillsHole(t *testing.T) {
	w := &Window{}
	w.Merge(msgRange(1, 100))
	w.Merge(msgRange(201, 210)) // live messages after the cut
	w.Merge(msgRange(150, 210)) // recent page after the reconnection
	if len(w.Items) != 161 {
		t.Fatalf("%d items, want 161 (1..100, 150..210 no duplicate)", len(w.Items))
	}
	for i := 1; i < len(w.Items); i++ {
		if w.Items[i].Msg.ID <= w.Items[i-1].Msg.ID {
			t.Fatalf("item %d: id %d after %d", i, w.Items[i].Msg.ID, w.Items[i-1].Msg.ID)
		}
	}
}

// TestCacheSnapshotOwnsFull : the snapshot handed to the cache writer shares
// nothing with the window — the larger variant of a photo included, which a
// download fills on the UI goroutine while the writer reads it.
func TestCacheSnapshotOwnsFull(t *testing.T) {
	full := &model.Media{Kind: model.MediaPhoto, Loc: 2}
	w := &Window{Items: []*Item{{Msg: &model.Msg{ID: 1, Media: &model.Media{Kind: model.MediaPhoto, Loc: 1, Full: full}}}}}
	snap := w.Msgs()
	full.Path, full.State = "/x_full.jpg", model.MediaReady // downloadFull lands
	if got := snap[0].Media.Full; got.Path != "" || got.State != model.MediaNone {
		t.Fatalf("the snapshot follows the window: %+v", got)
	}
}

// An IRC chat list carries no read state: it lists a room at 0 unread, which
// is not news. The unread count kept in the dialogs file stays, and the
// window opened at login counts it.
func TestRegressionDialogsWithoutReadStateKeepUnread(t *testing.T) {
	const net = "irc:libera"
	c := cache.New(t.TempDir(), 2000)
	now := time.Now()
	if err := c.SaveDialogs([]model.Chat{{ID: 42, Title: "#go", Kind: model.ChatGroup, Unread: 7, LastDate: now}}, 1001); err != nil {
		t.Fatal(err)
	}
	u := ircCacheUI(net, c)
	u.cfg.AutoOpenDays = 7
	u.loadCache()
	u.dispatch(model.Envelope{Net: net, Ev: model.EvDialogs{Chats: []*model.Chat{{ID: 42, Title: "#go", Kind: model.ChatGroup, LastDate: now}}}})
	u.bgWait.Wait()
	k := model.ChatKey{Net: net, ID: 42}
	i := u.ws.ForChat(k)
	if got := u.chats[k].Unread; got != 7 || i < 0 || u.ws.List[i].Act != 7 {
		t.Fatalf("after the IRC list: unread %d, window %d; want 7 unread and 7 in the window activity", got, i)
	}
}

// Each sync counts its own chats and messages: after a stop in the middle of
// the first sync, the next login of the session counts from zero and says
// when it is done.
func TestRegressionSecondSyncCountsAlone(t *testing.T) {
	u := newCacheUI(t, cache.New(t.TempDir(), 2000))
	u.ctx, u.conn, u.events = context.Background(), map[string]bool{}, make(chan model.Event, 8)
	b := &fakeBackend{caps: model.AllCaps()}
	u.nets = map[string]model.Backend{netTelegram: b}
	step := func() { // the answer of the step in flight: one new message
		c := u.syncCur
		u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvHistory{ChatID: c.ID, Since: true,
			Msgs: []model.Msg{{ChatID: c.ID, ID: 1, Text: "new"}}}})
		u.syncNext() // the pause of the sync, without the wait
	}
	list := func() {
		var chats []*model.Chat
		for id := range int64(3) {
			chats = append(chats, &model.Chat{ID: id + 1, Title: fmt.Sprint(id + 1)})
		}
		u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvDialogs{Chats: chats}})
	}
	list()
	step()
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvStopped{}}) // two chats left in the queue
	u.nets[netTelegram] = b                                             // login again
	list()
	step()
	step()
	step()
	u.bgWait.Wait()
	got := shownText(u.ws.List[0])
	if !strings.HasSuffix(strings.TrimSpace(got), i18n.T("sync_start", 3)+"\n*** "+i18n.T("sync_done", 3)) {
		t.Fatalf("window 0 after the second sync:\n%s\nwant %q then %q", got, i18n.T("sync_start", 3), i18n.T("sync_done", 3))
	}
}

// The window shown is read: the first chat list of its network does not put
// the unread count of the list into it.
func TestDialogsLeaveShownWindowCounters(t *testing.T) {
	c := cache.New(t.TempDir(), 2000)
	if err := c.SaveDialogs([]model.Chat{{ID: 1, Title: "Alice", Kind: model.ChatUser, LastDate: time.Now()}}, 10); err != nil {
		t.Fatal(err)
	}
	u := newCacheUI(t, c)
	u.loadCache()
	u.goTo(u.ws.ForChat(tgk(1)))
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvDialogs{Chats: []*model.Chat{
		{ID: 1, Title: "Alice", Kind: model.ChatUser, Unread: 3, ReadInboxMaxID: 4, LastDate: time.Now()}}}})
	if w := u.view(); w.Chat == nil || w.Chat.ID != 1 || w.Act != 0 {
		t.Fatalf("shown window %q: activity %d, want the chat shown with 0", w.Name(), w.Act)
	}
}

// A dialogs file written before Chat.Bot existed reads Bot false. The fresh
// list of the network says the chat is a bot: the chat kept says so too, or
// the menu of the bot never shows.
func TestDialogsBringBot(t *testing.T) {
	c := cache.New(t.TempDir(), 2000)
	if err := c.SaveDialogs([]model.Chat{{ID: 42, Title: "Gophers", Kind: model.ChatUser, LastDate: time.Now()}}, 10); err != nil {
		t.Fatal(err)
	}
	u := newCacheUI(t, c)
	u.loadCache()
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvDialogs{Chats: []*model.Chat{
		{ID: 42, Title: "Gophers", Kind: model.ChatUser, Bot: true, LastDate: time.Now()}}}})
	u.bgWait.Wait()
	if got := u.chats[tgk(42)]; got == nil || !got.Bot {
		t.Fatalf("chat after the list: %+v, want Bot", got)
	}
}

// An account change closes the windows of its network: when the shown one
// goes, the window before it comes with its draft.
func TestAccountChangeLandsOnWindowBefore(t *testing.T) {
	u := listUI()
	u.ctx = context.Background()
	b := &fakeBackend{caps: model.AllCaps()}
	u.nets = map[string]model.Backend{netTelegram: b, netDiscord: b}
	u.chats, u.dirty, u.self, u.conn = map[model.ChatKey]*model.Chat{}, map[model.ChatKey]bool{}, map[string]selfInfo{}, map[string]bool{}
	u.cacheSelf = map[string]int64{netTelegram: 111}
	general := &model.Chat{Net: netDiscord, ID: 9, Title: "#general", Kind: model.ChatGroup}
	room := &model.Chat{Net: netTelegram, ID: 1, Title: "room", Kind: model.ChatGroup}
	for _, c := range []*model.Chat{general, room} {
		u.listChat(u.remember(c))
		u.winFor(c)
	}
	u.goTo(1)
	u.ed.Set("draft for general")
	u.goTo(2)
	u.dispatch(model.Envelope{Net: netTelegram, Ev: model.EvReady{SelfID: 222, SelfName: "another account"}})
	if v := u.view(); v.Chat != general || u.ed.String() != "draft for general" {
		t.Fatalf("after the account change: in %q, input %q; want #general with its draft", v.Name(), u.ed.String())
	}
}
