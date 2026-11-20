package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"

	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/media"
	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/theme"
)

func texts(lines []Line) []string {
	var out []string
	for _, l := range lines {
		s := ""
		for _, sp := range l.Spans {
			s += sp.Text
		}
		out = append(out, s)
	}
	return out
}

func TestWrapEmojiAndHardCut(t *testing.T) {
	st := theme.Style{}
	got := texts(Wrap([]Span{{"ab 😃cd ef", st}}, 5))
	want := []string{"ab", "😃cd", "ef"}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("emoji: %q", got)
	}
	got = texts(Wrap([]Span{{"abcdefgh", st}}, 3))
	if len(got) != 3 || got[0] != "abc" || got[2] != "gh" {
		t.Fatalf("hard cut: %q", got)
	}
	got = texts(Wrap([]Span{{"a\nb", st}}, 10))
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("newline: %q", got)
	}
	if lines := Wrap([]Span{{"😃", st}}, 1); len(lines) != 1 || texts(lines)[0] != "😃" {
		t.Fatalf("wide rune at width 1: %+v", lines)
	}
	bold := theme.Style{Bold: true}
	lines := Wrap([]Span{{"hello ", st}, {"exam", st}, {"ple", bold}}, 10)
	got = texts(lines)
	if len(got) != 2 || got[0] != "hello" || got[1] != "example" {
		t.Fatalf("word across styles: %q", got)
	}
	if len(lines[1].Spans) != 2 || lines[1].Spans[0].Text != "exam" || lines[1].Spans[1].Text != "ple" || !lines[1].Spans[1].Style.Bold {
		t.Fatalf("word across styles spans: %+v", lines[1].Spans)
	}
	got = texts(Wrap([]Span{{"aaa  bbb", st}}, 3))
	if len(got) != 2 || got[0] != "aaa" || got[1] != "bbb" {
		t.Fatalf("double space: %q", got)
	}
}

func TestWidthVS16(t *testing.T) {
	cases := []struct {
		s    string
		want int
	}{
		{"❤️", 2}, // U+2764 U+FE0F : Ghostty/kitty draw it on 2 cells
		{"a❤️b", 4},
		{"🥺", 2},
		{"❤", 1},       // without vs16: go-runewidth alone
		{"👨‍👩‍👧‍👦", 2}, // ZWJ family: capped at 2, not the sum of the runes
		{"🏳️‍🌈", 2},    // rainbow flag: vs16 + ZWJ
		{"👍🏻", 2},      // thumb + skin tone
		{"🇫🇷", 2},      // FR flag: 2 regional indicators
	}
	for _, c := range cases {
		if got := Width(c.s); got != c.want {
			t.Fatalf("Width(%q) = %d, want %d", c.s, got, c.want)
		}
	}
}

func TestWrapVS16(t *testing.T) {
	st := theme.Style{}
	for i, s := range texts(Wrap([]Span{{"aa ❤️ bb", st}}, 5)) {
		if w := Width(s); w > 5 {
			t.Fatalf("line %d too wide (%d): %q", i, w, s)
		}
	}
}

func TestClean(t *testing.T) {
	// 1 control rune = 1 space (UTF-16 length kept): nothing separates "e" from
	// "f" on the input, so nothing separates them on the output.
	if got := Clean("a\x1bb\tc\nd\x7fef"); got != "a b c\nd ef" {
		t.Fatalf("clean: %q", got)
	}
	// Bidi overrides and isolates spoof what is read: "gpj.exe" drawn "exe.jpg".
	if got := Clean("a\u202Eb\u2066c"); got != "a b c" {
		t.Fatalf("bidi: %q", got)
	}
	// A raw invalid byte (0x9b is an 8-bit CSI) comes out as U+FFFD, one rune
	// for one byte: never as itself.
	if got := Clean("a\x9bb"); got != "a�b" {
		t.Fatalf("invalid UTF-8: %q", got)
	}
	if SafeURL("https://x/\u202Ea") {
		t.Fatal("bidi override in a URL accepted")
	}
}

func TestRunsTextURLControlChars(t *testing.T) {
	ents := []model.Span{{Start: 0, End: 4, Kind: model.SpanURL, URL: "https://x\x1b\\"}}
	spans := Runs("link", ents, theme.Style{}, theme.Terminal())
	if len(spans) != 1 || spans[0].Style.URL != "" || !spans[0].Style.Underline {
		t.Fatalf("control url: %+v", spans)
	}
}

func TestRunsRuneOffsetsBoldURL(t *testing.T) {
	// Offsets in runes: the astral 😃 counts for 1 → "bold" at 5,
	// "example.org" at 10. The UTF-16 conversion is tgc business.
	text := "hi 😃 bold example.org"
	ents := []model.Span{
		{Start: 5, End: 9, Kind: model.SpanBold},
		{Start: 10, End: 21, Kind: model.SpanURL, URL: "https://example.org"},
	}
	th := theme.Terminal()
	spans := Runs(text, ents, theme.Style{}, th)
	if len(spans) != 4 {
		t.Fatalf("spans: %+v", spans)
	}
	if spans[0].Text != "hi 😃 " || spans[1].Text != "bold" || !spans[1].Style.Bold {
		t.Fatalf("bold: %+v", spans[:2])
	}
	if spans[3].Text != "example.org" || spans[3].Style.URL != "https://example.org" || !spans[3].Style.Underline {
		t.Fatalf("url: %+v", spans[3])
	}
}

// Link entities side by side read as one link: a part whose target is not
// that whole text asks before it opens (masked), even when each entity alone
// shows its own target.
func TestRunsAdjacentLinksMasked(t *testing.T) {
	url := func(s, e int, u string) model.Span { return model.Span{Start: s, End: e, Kind: model.SpanURL, URL: u} }
	cases := []struct {
		name, text string
		ents       []model.Span
		want       string // "text=masked" of each clickable span
	}{
		{"two hosts", "paypal.com/x.evil.com",
			[]model.Span{url(0, 11, "https://paypal.com/"), url(11, 21, "https://x.evil.com")},
			"paypal.com/=true x.evil.com=true"},
		{"refused left half", "paypal.com/x.evil.com",
			[]model.Span{url(0, 11, "javascript:alert(1)"), url(11, 21, "https://x.evil.com")},
			"x.evil.com=true"},
		{"one target in two parts", "example.com",
			[]model.Span{url(0, 7, "https://example.com"), url(7, 11, "https://example.com")},
			"example.com=false"},
		{"nested", "paypal.com",
			[]model.Span{url(0, 10, "https://paypal.com"), url(3, 10, "https://pal.com")},
			"pay=false pal.com=true"},
		{"plain text after", "example.com!",
			[]model.Span{url(0, 11, "https://example.com")},
			"example.com=false"},
		{"line break between", "paypal.com/\nx.evil.com",
			[]model.Span{url(0, 11, "https://paypal.com/"), url(12, 22, "https://x.evil.com")},
			"paypal.com/=false x.evil.com=false"},
	}
	for _, c := range cases {
		var got []string
		for _, sp := range Runs(c.text, c.ents, theme.Style{}, theme.Terminal()) {
			if sp.Style.URL != "" {
				got = append(got, fmt.Sprintf("%s=%v", sp.Text, sp.Style.Masked))
			}
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s: %q gives %q, want %q", c.name, c.text, g, c.want)
		}
	}
}

func TestMessageLayout(t *testing.T) {
	o := Opts{Width: 40, Theme: theme.Terminal(), Timestamps: true, Images: "off"}
	m := &model.Msg{ID: 1, Date: time.Date(2026, 8, 29, 12, 1, 0, 0, time.UTC), From: "alice", FromID: 7,
		Text: "salut tout le monde, ça va bien ?", Reply: &model.Quote{From: "bob", Text: "yo"}}
	got := texts(Message(m, o))
	if got[0] != "12:01 <alice> │ bob: yo" {
		t.Fatalf("line0: %q", got[0])
	}
	if got[1] != "              salut tout le monde, ça va" || got[2] != "              bien ?" {
		t.Fatalf("wrap: %q", got)
	}
}

func TestBox(t *testing.T) {
	cols, rows := Box(800, 600, 60, 10, 10, 20) // 10 lines x 20 px = 200 px high → s = 1/3
	if cols != 27 || rows != 10 {
		t.Fatalf("box: %d %d", cols, rows)
	}
	if c, r := Box(100, 40, 60, 10, 10, 20); c != 10 || r != 2 { // never made bigger
		t.Fatalf("no upscale: %d %d", c, r)
	}
}

func TestHalfblocks(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	img.Set(1, 0, color.RGBA{255, 0, 0, 255})
	img.Set(0, 1, color.RGBA{0, 0, 255, 255})
	img.Set(1, 1, color.RGBA{0, 0, 255, 255})
	lines := Halfblocks(img, 2, 1)
	if len(lines) != 1 || len(lines[0].Spans) != 1 || lines[0].Spans[0].Text != "▀▀" {
		t.Fatalf("%+v", lines)
	}
	st := lines[0].Spans[0].Style
	if st.FG.RGB != (theme.RGB{R: 255, G: 0, B: 0}) || st.BG.RGB != (theme.RGB{R: 0, G: 0, B: 255}) {
		t.Fatalf("colors: %+v", st)
	}
}

func TestMessageSelected(t *testing.T) {
	o := Opts{Width: 40, Theme: theme.Terminal(), Images: "off", Self: self7, Caps: allCaps}
	m := &model.Msg{ID: 1, Date: time.Date(2026, 8, 29, 12, 1, 0, 0, time.UTC), From: "moi", FromID: 7,
		Out: true, Text: "salut tout le monde"}
	for i, l := range Message(m, o) {
		if len(l.Spans) > 0 && l.Spans[0].Text == "▌" {
			t.Fatalf("not selected, marker on line %d", i)
		}
	}

	o.Selected = m
	lines := Message(m, o)
	got := texts(lines)
	for i, l := range lines {
		if len(l.Spans) == 0 || l.Spans[0].Text != "▌" {
			t.Fatalf("line %d without marker: %q", i, got[i])
		}
		if Width(got[i]) > o.Width {
			t.Fatalf("line %d too wide: %q", i, got[i])
		}
	}
	// Service message: never selectable.
	svc := &model.Msg{ID: 3, Date: m.Date, Service: "alice a rejoint"}
	for _, l := range Message(svc, Opts{Width: 40, Theme: theme.Terminal(), Images: "off", Selected: svc}) {
		if len(l.Spans) > 0 && l.Spans[0].Text == "▌" {
			t.Fatal("service selected")
		}
	}
}

// halfblockMsg : fixture outside the test — built in place, it fires the
// go1.26.7 miscompile: the first call
// to Message then draws the message as not selected.
func halfblockMsg(t *testing.T) *model.Msg {
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	img.Set(1, 0, color.RGBA{255, 0, 0, 255})
	img.Set(0, 1, color.RGBA{0, 0, 255, 255})
	img.Set(1, 1, color.RGBA{0, 0, 255, 255})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return &model.Msg{ID: 4, From: "alice", FromID: 9, Media: &model.Media{Label: "[photo]",
		State: model.MediaReady, Frames: [][]byte{buf.Bytes()}, FrameW: 2, FrameH: 2}}
}

// A selected half-block image: the marker is there and the background of the
// half blocks (bottom pixel) survives the selection background.
func TestMessageSelectedHalfblock(t *testing.T) {
	m := halfblockMsg(t)
	o := Opts{Width: 40, Theme: theme.Terminal(), Images: "halfblock",
		CellW: 1, CellH: 2, MaxImgCols: 10, MaxImgRows: 5, Self: self7, Selected: m}
	marks, blue := 0, 0
	for _, l := range Message(m, o) {
		if len(l.Spans) > 0 && l.Spans[0].Text == selMark {
			marks++
		}
		for _, sp := range l.Spans {
			if sp.Style.BG == (theme.Color{Kind: 2, RGB: theme.RGB{B: 255}}) {
				blue++
			}
		}
	}
	if marks == 0 { // without the marker, the assertion on the background would prove nothing
		t.Fatal("block not selected")
	}
	if blue == 0 {
		t.Fatal("half-block background overwritten by the selection")
	}
}

// Code block: "┃ " goes in front of each line of the block (like "│ " for the
// blockquote), with the code background already set by the existing Pre.
func TestRunsPreBlock(t *testing.T) {
	ents := []model.Span{{Start: 0, End: 3, Kind: model.SpanPre}}
	spans := Runs("a\nb", ents, theme.Style{}, theme.Terminal())
	if len(spans) != 2 || spans[0].Text != "┃ a\n" || spans[1].Text != "┃ b" {
		t.Fatalf("pre block: %+v", spans)
	}
}

// Blockquote of several lines (Telegram): "│ " in front of each of its
// lines, and on none of the text around it. The quote ends after its last
// "\n": the line that follows is not quoted.
func TestRunsQuoteBlock(t *testing.T) {
	text := "hi\nfirst\nsecond\nbye"
	ents := []model.Span{{Start: 3, End: 16, Kind: model.SpanQuote}}
	got := strings.Join(texts(Wrap(Runs(text, ents, theme.Style{}, theme.Terminal()), 40)), "|")
	if want := "hi|│ first|│ second|bye"; got != want {
		t.Fatalf("quote block: got %q, want %q", got, want)
	}
}

func TestMessageChatLabel(t *testing.T) {
	o := Opts{Width: 60, Theme: theme.Terminal(), Timestamps: true, Images: "off", ShowChat: true}
	m := &model.Msg{ID: 1, ChatID: 42, ChatLabel: "alice", Date: time.Date(2026, 8, 29, 12, 1, 0, 0, time.UTC),
		From: "bob", FromID: 7, Text: "salut"}
	if got := texts(Message(m, o))[0]; got != "12:01 [alice] <bob> salut" {
		t.Fatalf("label: %q", got)
	}
	o.ShowChat = false
	if got := texts(Message(m, o))[0]; got != "12:01 <bob> salut" {
		t.Fatalf("without label: %q", got)
	}
}

// An IRC /me line already names its author: no <nick> before it.
func TestMessageAction(t *testing.T) {
	o := Opts{Width: 60, Theme: theme.Terminal(), Timestamps: true, Images: "off"}
	m := &model.Msg{ID: 1, Date: time.Date(2026, 8, 29, 12, 1, 0, 0, time.UTC),
		From: "bob", FromID: 7, Text: "* bob waves", Action: true}
	if got := texts(Message(m, o))[0]; got != "12:01 * bob waves" {
		t.Fatalf("action: %q", got)
	}
}

func TestMessageAvatarGutter(t *testing.T) {
	o := Opts{Width: 40, Theme: theme.Terminal(), Timestamps: true, Images: "kitty", Avatars: true}
	m := &model.Msg{ID: 1, Date: time.Date(2026, 8, 30, 12, 1, 0, 0, time.UTC), From: "alice", FromID: 7,
		Text: "salut"}
	lines := Message(m, o)
	if got := lines[0].Spans[1].Text; got != "   " { // 3 cells after the timestamp
		t.Fatalf("gutter: %q", got)
	}
	if lines[0].Avatar != 7 || lines[0].AvatarCol != 6 {
		t.Fatalf("avatar: id %d col %d", lines[0].Avatar, lines[0].AvatarCol)
	}
	if got := texts(lines)[0]; got != "12:01    <alice> salut" {
		t.Fatalf("line: %q", got)
	}

	o.Selected = m // the selection marker moves the gutter by one column
	if l := Message(m, o)[0]; l.Avatar != 7 || l.AvatarCol != 7 {
		t.Fatalf("selection: id %d col %d", l.Avatar, l.AvatarCol)
	}
	o.Selected = nil

	o.Avatars = false
	lines = Message(m, o)
	if lines[0].Avatar != 0 || lines[0].AvatarCol != 0 {
		t.Fatalf("avatar with option off: id %d col %d", lines[0].Avatar, lines[0].AvatarCol)
	}
	if got := texts(lines)[0]; got != "12:01 <alice> salut" {
		t.Fatalf("line with option off: %q", got)
	}
}

// TestAvatarPrivateFallback : incoming private message with no FromID (cache
// written before the peer-without-from_id fix) — the avatar uses the chat.
func TestAvatarPrivateFallback(t *testing.T) {
	o := Opts{Width: 40, Theme: theme.Terminal(), Images: "kitty", Avatars: true,
		ChatKind: func(m *model.Msg) model.ChatKind {
			if m.ChatID == 99 {
				return model.ChatUser
			}
			return model.ChatGroup
		}}
	m := &model.Msg{ID: 1, ChatID: 99, Date: time.Date(2026, 8, 30, 12, 1, 0, 0, time.UTC), Text: "salut"}
	if l := Message(m, o)[0]; l.Avatar != 99 {
		t.Fatalf("private fallback: avatar %d", l.Avatar)
	}

	o.ChatKind = func(*model.Msg) model.ChatKind { return model.ChatGroup } // group: no fallback
	if l := Message(m, o)[0]; l.Avatar != 0 {
		t.Fatalf("group without from_id: avatar %d, want 0", l.Avatar)
	}
}

// colText : substring of text that takes exactly the columns [c0, c1).
func colText(text string, c0, c1 int) string {
	off := func(col int) int {
		for i := range text { // rune boundaries
			if Width(text[:i]) == col {
				return i
			}
		}
		if Width(text) == col {
			return len(text)
		}
		return -1
	}
	a, b := off(c0), off(c1)
	if a < 0 || b < 0 || b < a {
		return ""
	}
	return text[a:b]
}

// The columns of each action frame its label exactly in the drawn line,
// selection marker and indent included.
func TestMsgActions(t *testing.T) {
	labels := map[rune]string{KeyTicks: " ✓", KeyFile: "[photo]"}
	m := &model.Msg{ID: 1, Date: time.Date(2026, 8, 30, 12, 1, 0, 0, time.UTC), From: "moi", FromID: 7,
		Out: true, Text: "salut", Media: &model.Media{Label: "[photo]", Loc: &tg.InputPhotoFileLocation{}}}
	seen := map[rune]bool{}
	lines := Message(m, Opts{Width: 100, Theme: theme.Terminal(), Images: "off", Self: self7, Selected: m, Caps: allCaps})
	for _, l := range lines {
		text := LineText(l)
		for _, a := range l.Actions {
			want, ok := labels[a.Key]
			if !ok {
				t.Fatalf("unknown action: %q", a.Key)
			}
			if got := colText(text, a.Col0, a.Col1); got != want {
				t.Fatalf("action %q: columns %d-%d → %q, want %q", a.Key, a.Col0, a.Col1, got, want)
			}
			seen[a.Key] = true
		}
	}
	if len(seen) != len(labels) {
		t.Fatalf("actions placed: %d of %d", len(seen), len(labels))
	}
	// No help line under the selected message: the marker lines are the body only.
	if n := len(lines); n != 2 || strings.Contains(LineText(lines[n-1]), "Esc") {
		t.Fatalf("selected message lines: %q", texts(lines))
	}
}

// SelActs : the entries of the message menu — mine carries edit and delete,
// someone else's does not; no Esc entry, the menu has its own exits.
func TestSelActs(t *testing.T) {
	keys := func(acts []Act) string {
		s := ""
		for _, a := range acts {
			s += string(a.Key)
		}
		return s
	}
	m := &model.Msg{ID: 1, Text: "salut", Media: &model.Media{Label: "[photo]", Loc: &tg.InputPhotoFileLocation{}}}
	if got := keys(SelActs(m, true, false, model.AllCaps())); got != "edpfrnciov" {
		t.Fatalf("mine: %q", got)
	}
	if got := keys(SelActs(m, false, false, model.AllCaps())); got != "pfrnciov" {
		t.Fatalf("someone else's: %q", got)
	}
	if got := keys(SelActs(&model.Msg{ID: 1, Text: "x"}, true, false, model.Caps{})); got != "pci" { // IRC: my line stays
		t.Fatalf("nothing allowed: %q", got)
	}
	m.Buttons = [][]model.Button{{{Label: "ok", Kind: model.BtnCallback, Data: []byte("ok")}}}
	if got := keys(SelActs(m, false, false, model.AllCaps())); got != "bpfrnciov" {
		t.Fatalf("message of a bot: %q", got)
	}
	caps := model.AllCaps()
	caps.Buttons = false
	if got := keys(SelActs(m, false, false, caps)); got != "pfrnciov" {
		t.Fatalf("message of a bot, buttons not allowed: %q", got)
	}
	// A poll: x votes before my vote and takes it back after, never in a
	// quiz answered (final), in a closed poll, or on a network with no vote.
	poll := func(p model.Poll, caps model.Caps) string {
		return keys(SelActs(&model.Msg{ID: 1, Poll: &p}, false, false, caps))
	}
	open := []model.PollOption{{ID: "MA==", Text: "a"}, {ID: "MQ==", Text: "b"}}
	voted := []model.PollOption{{ID: "MA==", Text: "a", Votes: 1, Mine: true}, {ID: "MQ==", Text: "b"}}
	caps = model.AllCaps()
	caps.Polls = false
	for _, c := range []struct{ name, got, want string }{
		{"open poll", poll(model.Poll{Options: open}, model.AllCaps()), "xpfrnci"},
		{"my vote, to take back", poll(model.Poll{Options: voted, Results: true}, model.AllCaps()), "xpfrnci"},
		{"quiz answered", poll(model.Poll{Options: voted, Results: true, Quiz: true}, model.AllCaps()), "pfrnci"},
		{"closed poll", poll(model.Poll{Options: open, Closed: true}, model.AllCaps()), "pfrnci"},
		{"network with no vote", poll(model.Poll{Options: open}, caps), "pfrnci"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
}

func TestTicks(t *testing.T) {
	d := time.Date(2026, 8, 30, 12, 1, 0, 0, time.UTC)
	o := Opts{Width: 40, Theme: theme.Terminal(), Images: "off", Self: self7,
		ReadOutbox: func(*model.Msg) int { return 5 }, Caps: allCaps}
	read := &model.Msg{ID: 5, ChatID: 3, Date: d, From: "moi", FromID: 7, Out: true, Text: "lu"}
	if got := texts(Message(read, o))[0]; got != "<moi> lu ✓✓" {
		t.Fatalf("read: %q", got)
	}
	sent := &model.Msg{ID: 6, ChatID: 3, Date: d, From: "moi", FromID: 7, Out: true, Text: "envoyé"}
	if got := texts(Message(sent, o))[0]; got != "<moi> envoyé ✓" {
		t.Fatalf("sent: %q", got)
	}
	other := &model.Msg{ID: 4, ChatID: 3, Date: d, From: "alice", FromID: 9, Text: "coucou"}
	if got := texts(Message(other, o))[0]; got != "<alice> coucou" {
		t.Fatalf("someone else's message: %q", got)
	}
	// The tick counts in the width available: the body wraps sooner.
	long := &model.Msg{ID: 5, ChatID: 3, Date: d, From: "moi", FromID: 7, Out: true,
		Text: strings.Repeat("mot ", 30)}
	for i, l := range texts(Message(long, o)) {
		if w := Width(l); w > o.Width {
			t.Fatalf("line %d too wide (%d): %q", i, w, l)
		}
	}
}

func TestTicksIncoming(t *testing.T) {
	d := time.Date(2026, 8, 30, 12, 1, 0, 0, time.UTC)
	o := Opts{Width: 40, Theme: theme.Terminal(), Images: "off", Self: self7,
		ReadOutbox: func(*model.Msg) int { return 5 }, ReadInbox: func(*model.Msg) int { return 4 }, Caps: allCaps}
	read := &model.Msg{ID: 4, ChatID: 3, Date: d, From: "alice", FromID: 9, Text: "lu"}
	if got := texts(Message(read, o))[0]; got != "<alice> lu ✓✓" {
		t.Fatalf("read by me: %q", got)
	}
	unread := &model.Msg{ID: 6, ChatID: 3, Date: d, From: "alice", FromID: 9, Text: "pas lu"}
	if got := texts(Message(unread, o))[0]; got != "<alice> pas lu •" {
		t.Fatalf("unread: %q", got)
	}
	// Outgoing: not changed by ReadInbox.
	sent := &model.Msg{ID: 6, ChatID: 3, Date: d, From: "moi", FromID: 7, Out: true, Text: "envoyé"}
	if got := texts(Message(sent, o))[0]; got != "<moi> envoyé ✓" {
		t.Fatalf("outgoing: %q", got)
	}
	// Service: never a tick.
	svc := &model.Msg{ID: 7, ChatID: 3, Date: d, Service: "alice a rejoint"}
	if got := texts(Message(svc, o))[0]; got != "*** alice a rejoint" {
		t.Fatalf("service: %q", got)
	}
}

func TestReactionActions(t *testing.T) {
	m := &model.Msg{ID: 1, Date: time.Date(2026, 8, 30, 12, 1, 0, 0, time.UTC), From: "alice", FromID: 9,
		Text: "coucou", Reactions: []model.Reaction{{Emoji: "👍", Count: 2, Mine: true}, {Emoji: "🔥", Count: 1}}}
	var acts []Action
	var text string
	for _, l := range Message(m, Opts{Width: 60, Theme: theme.Terminal(), Images: "off", Self: self7}) {
		if len(l.Actions) > 0 {
			acts, text = l.Actions, LineText(l)
		}
	}
	if len(acts) != 2 {
		t.Fatalf("actions: %+v", acts)
	}
	for i, want := range []struct{ emoji, label string }{{"👍", "👍 2"}, {"🔥", "🔥 1"}} {
		a := acts[i]
		if a.Key != KeyReact || a.Emoji != want.emoji {
			t.Fatalf("action %d: %+v", i, a)
		}
		if got := colText(text, a.Col0, a.Col1); got != want.label {
			t.Fatalf("action %d: columns %d-%d → %q, want %q", i, a.Col0, a.Col1, got, want.label)
		}
	}
}

// Wrapped reactions: a click sends the reaction drawn under the mouse, even
// when the label of another reaction shows inside it (🔥 2 in ❤‍🔥 2). A label
// cut by the line break is not clickable.
func TestReactionActionsWrapped(t *testing.T) {
	zwj := []model.Reaction{{Emoji: "👍", Count: 2}, {Emoji: "🔥", Count: 2}, {Emoji: "❤‍🔥", Count: 2}}
	cases := []struct {
		name  string
		rs    []model.Reaction
		width int
		sel   bool
		want  string // "emoji=text under its columns" of each action, line by line
	}{
		{"on line 2", zwj, 16, false, "👍=👍 2 🔥=🔥 2 | ❤‍🔥=❤‍🔥 2"},
		{"on line 2, selected", zwj, 17, true, "👍=👍 2 🔥=🔥 2 | ❤‍🔥=❤‍🔥 2"},
		{"cut label", []model.Reaction{{Emoji: "👍", Count: 12}, {Emoji: "🔥", Count: 2}, {Emoji: "❤‍🔥", Count: 2}}, 15, false,
			"👍=👍 12 | ❤‍🔥=❤‍🔥 2"},
		{"cut label, no prefix", zwj, 8, false, "👍=👍 2 | ❤‍🔥=❤‍🔥 2"},
	}
	for _, c := range cases {
		m := &model.Msg{ID: 1, From: "al", FromID: 9, Text: "hi", Reactions: c.rs}
		o := Opts{Width: c.width, Theme: theme.Terminal(), Images: "off", Self: self7}
		if c.sel {
			o.Selected = m
		}
		var got []string
		for _, l := range Message(m, o) {
			var acts []string
			for _, a := range l.Actions {
				acts = append(acts, a.Emoji+"="+colText(LineText(l), a.Col0, a.Col1))
			}
			if len(acts) > 0 {
				got = append(got, strings.Join(acts, " "))
			}
		}
		if g := strings.Join(got, " | "); g != c.want {
			t.Errorf("%s: actions %q, want %q\nlines %q", c.name, g, c.want, texts(Message(m, o)))
		}
	}
}

// TestImageLinesHoverMode : in hover mode the media keeps no line free — the
// label alone — but the label line carries what is needed to draw on top
// (size of the block, end of the label).
func TestImageLinesHoverMode(t *testing.T) {
	m := &model.Msg{ID: 4, From: "alice", FromID: 9, Media: &model.Media{Label: "[photo 640x480]",
		State: model.MediaReady, Frames: [][]byte{{1}}, FrameW: 640, FrameH: 480}}
	o := Opts{Width: 60, Theme: theme.Terminal(), Images: "kitty", ImagesHover: true,
		CellW: 8, CellH: 16, MaxImgCols: 20, MaxImgRows: 10}
	lines := Message(m, o)
	label, hover := false, 0
	for _, l := range lines {
		if l.Img != nil {
			t.Fatal("hover mode: no line should be reserved")
		}
		for _, sp := range l.Spans {
			if strings.Contains(sp.Text, "[photo 640x480]") {
				label = true
			}
		}
		if h := l.Hover; h != nil {
			hover++
			if h.Media != m.Media || h.Cols < 1 || h.Rows < 1 || h.Col < 1 {
				t.Fatalf("overlay: %+v", h)
			}
		}
	}
	if !label || hover != 1 {
		t.Fatalf("label %v, hover lines %d", label, hover)
	}
	// Outside hover mode: the image block comes back, with no on-top mark.
	o.ImagesHover = false
	blocks := 0
	for _, l := range Message(m, o) {
		if l.Hover != nil {
			t.Fatal("normal mode: no overlay")
		}
		if l.Img != nil {
			blocks++
		}
	}
	if blocks == 0 { // otherwise the assertion of the hover mode would prove nothing
		t.Fatal("normal mode: image block missing")
	}
}

// TestVideoModes : /set video. hidden reserves no line for a video — the
// label alone, the v preview and the o key stay available — while show
// keeps the block of the first image. Other media types are not touched.
func TestVideoModes(t *testing.T) {
	vid := &model.Msg{ID: 5, From: "alice", FromID: 9, Media: &model.Media{Kind: model.MediaVideo,
		Label: "[video 12s]", State: model.MediaReady, Frames: [][]byte{{1}}, FrameW: 640, FrameH: 480}}
	pic := &model.Msg{ID: 6, From: "alice", FromID: 9, Media: &model.Media{Kind: model.MediaPhoto,
		Label: "[photo 640x480]", State: model.MediaReady, Frames: [][]byte{{1}}, FrameW: 640, FrameH: 480}}
	o := Opts{Width: 60, Theme: theme.Terminal(), Images: "kitty",
		CellW: 8, CellH: 16, MaxImgCols: 20, MaxImgRows: 10}

	// The label of a video is drawn with its ▶ after the "[": the rest of it
	// tells it is there.
	blocks := func(m *model.Msg, o Opts) (n int, label bool) {
		for _, l := range Message(m, o) {
			if l.Img != nil {
				n++
			}
			if strings.Contains(LineText(l), strings.TrimPrefix(m.Media.Label, "[")) {
				label = true
			}
		}
		return n, label
	}

	o.Video = "hidden"
	if n, label := blocks(vid, o); n != 0 || !label {
		t.Fatalf("hidden: %d lines reserved, label %v", n, label)
	}
	if n, _ := blocks(pic, o); n == 0 {
		t.Fatal("hidden: a photo's block must remain")
	}
	for _, mode := range []string{"show", "autoplay", ""} {
		o.Video = mode
		if n, label := blocks(vid, o); n == 0 || !label {
			t.Fatalf("video=%q: %d lines reserved, label %v", mode, n, label)
		}
	}
}

// "l play" is offered only for a downloaded video, "s stop" once the play has
// started.
func TestHelpActionsVideo(t *testing.T) {
	md := &model.Media{Kind: model.MediaVideo, Label: "[video 00:42 · 38 Mo]", Loc: &tg.InputPhotoFileLocation{}}
	m := &model.Msg{ID: 1, Date: time.Date(2026, 8, 30, 12, 1, 0, 0, time.UTC), From: "alice", FromID: 9, Media: md}
	keys := func() string {
		s := ""
		for _, a := range SelActs(m, false, false, model.AllCaps()) {
			s += string(a.Key)
		}
		return s
	}
	if got := keys(); strings.ContainsRune(got, 'l') {
		t.Fatalf("video not downloaded: %q", got)
	}
	md.Path = "/tmp/v.mp4"
	if got := keys(); !strings.ContainsRune(got, 'l') || strings.ContainsRune(got, 's') {
		t.Fatalf("video downloaded: %q", got)
	}
	md.Frames = [][]byte{{1}, {2}} // play started
	if got := keys(); !strings.ContainsRune(got, 'l') || !strings.ContainsRune(got, 's') {
		t.Fatalf("playback started: %q", got)
	}
}

func TestRenderLinkPreview(t *testing.T) {
	md := &model.Media{Kind: model.MediaWebPage, Label: "[lien · Exemple · Un titre]",
		URL: "https://exemple.fr/article", Name: strings.Repeat("mot ", 40)}
	m := &model.Msg{ID: 1, From: "alice", FromID: 7, Text: "regarde", Media: md}
	o := Opts{Width: 40, Theme: theme.Terminal(), Images: "off", LinkPreviews: true}

	got := texts(Message(m, o))
	quotes := 0
	for _, l := range got {
		if strings.Contains(l, "│ ") {
			quotes++
		}
	}
	if quotes != 1+maxLinkDesc { // label + capped description
		t.Fatalf("│ block: %d lines\n%q", quotes, got)
	}
	if !strings.Contains(got[1], "│ [lien · Exemple · Un titre]") {
		t.Fatalf("label: %q", got)
	}
	if !strings.HasSuffix(got[len(got)-1], "…") {
		t.Fatalf("truncated description: %q", got)
	}
	// The label carries the URL: click and OSC 8 link. It does not show it:
	// the click asks first.
	var url string
	masked := false
	for _, sp := range Message(m, o)[1].Spans {
		if sp.Style.URL != "" {
			url, masked = sp.Style.URL, sp.Style.Masked
		}
	}
	if url != md.URL || !masked {
		t.Fatalf("label url: %q, masked %v", url, masked)
	}

	o.LinkPreviews = false
	for _, l := range texts(Message(m, o)) {
		if strings.Contains(l, "│") {
			t.Fatalf("preview disabled: %q", l)
		}
	}

	// Cut previews: the thumbnail goes with the block, the label stays.
	md.State, md.Frames, md.FrameW, md.FrameH = model.MediaReady, [][]byte{{1}}, 400, 200
	o.Images, o.CellW, o.CellH, o.MaxImgCols, o.MaxImgRows = "kitty", 8, 16, 20, 40
	for _, l := range Message(m, o) {
		if l.Img != nil {
			t.Fatal("preview disabled: image block present")
		}
	}
	imgs := 0
	o.LinkPreviews = true
	for _, l := range Message(m, o) {
		if l.Img != nil {
			imgs++
		}
	}
	if imgs == 0 || imgs > MaxLinkRows { // otherwise the assertion above would prove nothing
		t.Fatalf("image block: %d lines", imgs)
	}
}

func TestSafeURL(t *testing.T) {
	ok := []string{"https://exemple.fr/a?b=1#c", "HTTP://EXEMPLE.FR", "mailto:a@b.fr"}
	ko := []string{"", "/home/v/Downloads/evil.desktop", "file:///etc/passwd", "javascript:alert(1)",
		"data:text/html,<script>", "exemple.fr", "https://exemple.fr/\x1b]8;;x\x07",
		"https://exemple.fr/" + strings.Repeat("a", maxURL),
		"https://exemple.fr/\x9c", "https://exemple.fr/\x9b31m"} // raw 8-bit ST and CSI: invalid UTF-8
	for _, s := range ok {
		if !SafeURL(s) {
			t.Errorf("wrongly refused: %q", s)
		}
	}
	for _, s := range ko {
		if SafeURL(s) {
			t.Errorf("wrongly accepted: %q", s)
		}
	}
}

// TestJumpAction : the quote line of a reply is clickable and aims at the
// quoted message; the palette offers "g quoted", or "g go" in a search
// window.
func TestJumpAction(t *testing.T) {
	o := Opts{Width: 60, Theme: theme.Terminal(), Images: "off", Self: self7}
	m := &model.Msg{ID: 9, Date: time.Date(2026, 8, 30, 9, 0, 0, 0, time.UTC),
		From: "alice", FromID: 3, Text: "oui",
		Reply: &model.Quote{ID: 4, From: "bob", Text: "on y va ?"}}

	var jumps []Action
	for _, l := range Message(m, o) {
		for _, a := range l.Actions {
			if a.Key == KeyJump {
				jumps = append(jumps, a)
			}
		}
	}
	if len(jumps) != 1 {
		t.Fatalf("%d jump zones, want 1", len(jumps))
	}
	if a := jumps[0]; a.ID != 4 || a.Col1 <= a.Col0 {
		t.Fatalf("jump zone: %+v", a)
	}

	// The menu: "g cité" in a chat, "g aller" in a search window (the result
	// points back to its chat).
	if acts := SelActs(m, false, false, model.AllCaps()); acts[0].Key != KeyJump || acts[0].Label != "g cité" || acts[0].ID != 4 {
		t.Fatalf("menu without \"g cité\": %+v", acts)
	}
	if acts := SelActs(m, false, true, model.AllCaps()); acts[0].Label != "g aller" || acts[0].ID != m.ID {
		t.Fatalf("search menu: %+v", acts)
	}
}

// The ✓/✓✓ tick of my messages is a hover zone (KeyTicks), stuck to the end
// of the first line, marker of the selection included.
func TestMessageTickAction(t *testing.T) {
	o := Opts{Width: 40, Theme: theme.Terminal(), Images: "off",
		ReadOutbox: func(*model.Msg) int { return 10 }, Caps: allCaps}
	m := &model.Msg{ID: 5, From: "moi", FromID: 7, Out: true, Text: "salut"}
	tickAct := func(ls []Line) *Action {
		for i := range ls[0].Actions {
			if ls[0].Actions[i].Key == KeyTicks {
				return &ls[0].Actions[i]
			}
		}
		return nil
	}
	ls := Message(m, o)
	a := tickAct(ls)
	if a == nil {
		t.Fatal("no KeyTicks action")
	}
	if w := lineWidth(ls[0]); a.Col1 != w || a.Col0 != w-Width(" ✓✓") {
		t.Fatalf("columns: %+v, width %d", a, w)
	}
	o.Selected = m // marker ▌ in front: the zone follows
	ls = Message(m, o)
	if a = tickAct(ls); a == nil || a.Col1 != lineWidth(ls[0]) {
		t.Fatalf("selection: %+v, width %d", a, lineWidth(ls[0]))
	}
	in := &model.Msg{ID: 5, From: "alice", FromID: 9, Text: "yo"}
	o.Selected, o.ReadInbox = nil, func(*model.Msg) int { return 10 }
	if a = tickAct(Message(in, o)); a != nil {
		t.Fatalf("incoming message: no zone, got %+v", a)
	}
}

// capsFunc : Opts.Caps of a network with the given capabilities.
func capsFunc(c model.Caps) func(*model.Msg) model.Caps {
	return func(*model.Msg) model.Caps { return c }
}

// allCaps : Opts.Caps of a network that can do everything — what the UI poses
// for Telegram.
var allCaps = capsFunc(model.AllCaps())

// A capability off takes what it carries out of the drawing and of the menu:
// no "r réagir" with no reactions, no tick nor KeyTicks zone with no read
// receipts, no "e éditer" with no edit.
func TestCapsGating(t *testing.T) {
	m := &model.Msg{ID: 5, ChatID: 3, Date: time.Date(2026, 9, 1, 12, 1, 0, 0, time.UTC),
		From: "moi", FromID: 7, Out: true, Text: "salut"}
	draw := func(caps model.Caps) (string, []Action) {
		o := Opts{Width: 80, Theme: theme.Terminal(), Images: "off", Self: self7, Selected: m,
			ReadOutbox: func(*model.Msg) int { return 1 }, Caps: capsFunc(caps)}
		lines := Message(m, o)
		var acts []Action
		for _, l := range lines {
			acts = append(acts, l.Actions...)
		}
		return strings.Join(texts(lines), "\n"), acts
	}
	has := func(acts []Action, k rune) bool {
		for _, a := range acts {
			if a.Key == k {
				return true
			}
		}
		return false
	}
	keys := func(caps model.Caps) string {
		s := ""
		for _, a := range SelActs(m, true, false, caps) {
			s += string(a.Key)
		}
		return s
	}

	all, acts := draw(model.AllCaps())
	if !strings.Contains(all, " ✓") || !has(acts, KeyTicks) {
		t.Fatalf("every capability on: %q %+v", all, acts)
	}
	if got := keys(model.AllCaps()); got != "edpfrnci" {
		t.Fatalf("every capability on, menu: %q", got)
	}

	caps := model.AllCaps()
	caps.Reactions = false
	if got := keys(caps); got != "edpfnci" {
		t.Fatalf("no reactions, menu: %q", got)
	}

	caps = model.AllCaps()
	caps.Pin = false
	if got := keys(caps); got != "edpfrci" {
		t.Fatalf("no pin, menu: %q", got)
	}

	caps = model.AllCaps()
	caps.ReadReceipts = false
	all, acts = draw(caps)
	if strings.Contains(all, "✓") || has(acts, KeyTicks) {
		t.Fatalf("no read receipts: %q %+v", all, acts)
	}

	caps = model.AllCaps()
	caps.Edit = false
	if got := keys(caps); got != "dpfrnci" {
		t.Fatalf("no edit, menu: %q", got)
	}

	caps = model.AllCaps()
	caps.Forward = false
	if got := keys(caps); got != "edprnci" {
		t.Fatalf("no forward, menu: %q", got)
	}
}

// A click on the label of a media with a file opens the menu of the file:
// the label carries KeyFile. A map has no file: its label opens the preview
// (KeyView). A link preview keeps its URL — the label opens the page.
func TestMessageLabelAction(t *testing.T) {
	o := Opts{Width: 60, Theme: theme.Terminal(), Images: "off", Caps: func(*model.Msg) model.Caps { return model.AllCaps() }}
	key := func(md *model.Media) rune {
		for _, l := range Message(&model.Msg{ID: 1, From: "a", Media: md}, o) {
			for _, a := range l.Actions {
				if a.Key == KeyFile || a.Key == KeyView {
					return a.Key
				}
			}
		}
		return 0
	}
	cases := []struct {
		md   *model.Media
		want rune
	}{
		{&model.Media{Kind: model.MediaPhoto, Label: "[photo]", Loc: 1}, KeyFile},
		{&model.Media{Kind: model.MediaVideo, Label: "[video]", Loc: 1}, KeyFile},
		{&model.Media{Kind: model.MediaFile, Label: "[file a.pdf]", Loc: 1}, KeyFile},
		{&model.Media{Kind: model.MediaMap, Label: "[map]", Lat: 1, Long: 2}, KeyView},
		{&model.Media{Kind: model.MediaWebPage, Label: "[lien]", URL: "https://x"}, 0},
	}
	for _, c := range cases {
		if got := key(c.md); got != c.want {
			t.Errorf("%s: label action %q, want %q", c.md.Label, got, c.want)
		}
	}
}

// TestMessageSeconds : /set timestamps_seconds on — the prefix carries the seconds.
func TestMessageSeconds(t *testing.T) {
	o := Opts{Width: 40, Theme: theme.Terminal(), Timestamps: true, Seconds: true, Images: "off"}
	m := &model.Msg{ID: 1, Date: time.Date(2026, 8, 29, 12, 1, 5, 0, time.UTC), From: "alice", FromID: 7, Text: "yo"}
	if got := texts(Message(m, o)); got[0] != "12:01:05 <alice> yo" {
		t.Fatalf("line0: %q", got[0])
	}
}

func TestMapAttribution(t *testing.T) {
	m := &model.Msg{Media: &model.Media{Kind: model.MediaMap, Label: "[location]"}}
	var credit string
	for _, line := range Message(m, Opts{Width: 100, Theme: theme.Terminal(), Images: "off"}) {
		for _, span := range line.Spans {
			if span.Style.URL == media.MapCopyrightURL {
				credit += span.Text
			}
		}
	}
	if !strings.Contains(credit, "OpenStreetMap contributors") {
		t.Fatalf("map credit missing: %q", credit)
	}
}

// TestDeletedReveal : a deleted message shows the marker alone; revealed, its
// text comes back with the marker after it.
func TestDeletedReveal(t *testing.T) {
	o := Opts{Width: 40, Theme: theme.Terminal(), Images: "off"}
	m := &model.Msg{ID: 1, From: "alice", FromID: 7, Text: "oups", Deleted: true}
	if got := texts(Message(m, o)); len(got) != 1 || got[0] != "<alice> "+i18n.T("msg_deleted") {
		t.Fatalf("hidden: %q", got)
	}
	o.Reveal = true
	if got := texts(Message(m, o)); len(got) != 1 || got[0] != "<alice> oups "+i18n.T("msg_deleted") {
		t.Fatalf("revealed: %q", got)
	}
}

// A word of clusters heavy with combining marks, cut inside a cluster, ends
// whole: it once looped for ever on a narrow column (a crafted message kept
// in the cache hung every start).
func TestWrapCombiningPile(t *testing.T) {
	word := strings.Repeat("a"+strings.Repeat("\u0301", 15)+"\uFE0F", 230) // 3 910 runes, under Telegram's 4 096
	done := make(chan []Line, 1)
	go func() { done <- Wrap([]Span{{word, theme.Style{}}}, 20) }()
	select {
	case lines := <-done:
		var b strings.Builder
		for _, l := range lines {
			b.WriteString(LineText(l))
		}
		if b.String() != word {
			t.Fatalf("%d lines that do not give the word back", len(lines))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Wrap does not end on a word of combining marks")
	}
}

// Echo : a local transcript in another window — [msg(target)] for what I
// sent, *nick* for a message received, and a notice as it reads ("-nick- …").
func TestEcho(t *testing.T) {
	o := Opts{Width: 60, Theme: theme.Terminal(), Images: "off"}
	for _, c := range []struct {
		m    model.Msg
		want string
	}{
		{model.Msg{Out: true, ChatLabel: "nickserv", From: "gov", Text: "help"}, "[msg(nickserv)] help"},
		{model.Msg{ChatLabel: "nickserv", From: "NickServ", Text: "hello"}, "*NickServ* hello"},
		{model.Msg{ChatLabel: "nickserv", From: "NickServ", Text: "-NickServ- help text", Notice: true}, "-NickServ- help text"},
	} {
		if got := strings.TrimRight(LineText(Echo(&c.m, o)[0]), " "); got != c.want {
			t.Errorf("Echo(%+v) = %q, want %q", c.m, got, c.want)
		}
	}
}

// The buttons of a bot are the last lines of its message, indented like the
// text, in a grid only as wide as its widest label needs, not the whole text
// column: each cell holds that label (with the ↗ of a link) and 2 columns
// each side, one blank column between two cells, and each row spans the
// grid, a row of one button too. A cell is the click zone of its button, its
// label centred, with no bracket. No text to copy.
func TestButtonGrid(t *testing.T) {
	rows := [][]model.Button{
		{{Label: "📅 Calendar", Kind: model.BtnText}, {Label: "🎫 Support", Kind: model.BtnText}},
		{{Label: "🛠 Servers and storage", Kind: model.BtnURL, URL: "https://example.org/servers"},
			{Label: "🕘 Hours", Kind: model.BtnText}},
		{{Label: "👁 Watch list", Kind: model.BtnText}},
	}
	m := &model.Msg{ID: 1, From: "HelpBot", FromID: 9, Text: "Menu", Buttons: rows}
	in := Width("<HelpBot> ") // the indent of the text
	lines := Message(m, Opts{Width: in + 170, Theme: theme.Terminal(), Images: "off"})
	cell := Width("🛠 Servers and storage ↗") + 4
	grid := 2*cell + 1 // far below the 170 columns of the text
	cells := []struct {
		btn        *model.Button
		label      string
		col0, col1 int // columns in the grid
	}{
		{&rows[0][0], "📅 Calendar", 0, cell}, {&rows[0][1], "🎫 Support", cell + 1, grid},
		{&rows[1][0], "🛠 Servers and storage ↗", 0, cell}, {&rows[1][1], "🕘 Hours", cell + 1, grid},
		{&rows[2][0], "👁 Watch list", 0, grid},
	}
	if got := texts(lines); len(got) != 4 || got[0] != "<HelpBot> Menu" {
		t.Fatalf("message: %q, want its text then 3 rows of buttons", got)
	}
	n := 0 // actions seen, in drawing order
	for i, l := range lines[1:] {
		text := LineText(l)
		if w := Width(text); w != in+grid || strings.ContainsAny(text, "[]") || l.Text {
			t.Errorf("row %d: %q, %d columns, Text %v; want %d columns, no bracket, no text to copy", i, text, w, l.Text, in+grid)
		}
		for _, a := range l.Actions {
			if n == len(cells) {
				t.Fatalf("row %d: extra action %+v", i, a)
			}
			c := cells[n]
			got := colText(text, a.Col0, a.Col1)
			lead, trail := len(got)-len(strings.TrimLeft(got, " ")), len(got)-len(strings.TrimRight(got, " "))
			if a.Key != KeyButton || a.Btn != c.btn || a.Col0 != in+c.col0 || a.Col1 != in+c.col1 ||
				strings.TrimSpace(got) != c.label || min(lead, trail) < 2 || max(lead, trail)-min(lead, trail) > 1 {
				t.Errorf("action %d: key %q, button %p want %p, columns %d-%d want %d-%d → %q, want %q centred with 2 columns each side",
					n, a.Key, a.Btn, c.btn, a.Col0, a.Col1, in+c.col0, in+c.col1, got, c.label)
			}
			n++
		}
	}
	if n != len(cells) {
		t.Fatalf("%d buttons clickable, want %d", n, len(cells))
	}
}

// Hostile labels (Review Focus 2): a terminal sequence, a bidi override, an
// empty label and a row of emoji are cleaned and cut by "…", never wider
// than their cell.
func TestButtonLabelsCleaned(t *testing.T) {
	row := []model.Button{{Label: "\x1b[31mrouge"}, {Label: "abc\u202Edef"}, {Label: ""}, {Label: "🏖🏖🏖🏖🏖🏖🏖🏖🏖🏖🏖🏖"}}
	lines := ButtonRows([][]model.Button{row}, 30, theme.Terminal(), nil, Hot{})
	long := ""
	for i, l := range lines {
		text := LineText(l)
		if strings.ContainsAny(text, "\x1b\u202E") || Width(text) > 30 {
			t.Errorf("line %d: %q (%d cells)", i, text, Width(text))
		}
		for _, a := range l.Actions {
			if a.Btn == &row[3] {
				long = colText(text, a.Col0, a.Col1)
			}
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(long), "…") {
		t.Errorf("long label: %q, want it cut by …", long)
	}
}

// A grid wider than its column (Review Focus 3) takes the whole column: a
// row too wide goes on several lines, each as wide as the column, no cell
// under 6 columns, and every button keeps its click zone.
func TestButtonRowSplits(t *testing.T) {
	row := make([]model.Button, 8)
	for i := range row {
		row[i] = model.Button{Label: fmt.Sprintf("Choix %d", i+1), Kind: model.BtnCallback}
	}
	lines := ButtonRows([][]model.Button{row}, 40, theme.Terminal(), nil, Hot{})
	if len(lines) < 2 {
		t.Fatalf("8 buttons on 40 columns: %q", texts(lines))
	}
	n := 0
	for i, l := range lines {
		if w := Width(LineText(l)); w != 40 {
			t.Errorf("line %d: %d cells, want the 40 of the column", i, w)
		}
		for _, a := range l.Actions {
			if a.Key != KeyButton || a.Col1-a.Col0 < 6 || n >= len(row) || a.Btn != &row[n] {
				t.Errorf("line %d: action %+v (button %d)", i, a, n)
			}
			n++
		}
	}
	if n != len(row) {
		t.Fatalf("%d buttons clickable, want %d", n, len(row))
	}
}

// Past 12 rows, one "… N more" line stands for the rest: a click there opens
// the whole list (the palette key b).
func TestButtonRowsCapped(t *testing.T) {
	rows := make([][]model.Button, 15)
	for i := range rows {
		rows[i] = []model.Button{{Label: fmt.Sprintf("Ticket %d", i+1), Kind: model.BtnCallback}}
	}
	lines := ButtonRows(rows, 40, theme.Terminal(), nil, Hot{})
	if len(lines) != 13 {
		t.Fatalf("%d lines: %q", len(lines), texts(lines))
	}
	for i, l := range lines[:12] {
		if len(l.Actions) != 1 || l.Actions[0].Key != KeyButton || l.Actions[0].Btn != &rows[i][0] {
			t.Fatalf("line %d: %+v", i, l.Actions)
		}
	}
	last := lines[12]
	if len(last.Actions) != 1 || last.Actions[0].Key != KeyMoreButtons || !strings.Contains(LineText(last), "3") {
		t.Fatalf("more line: %q %+v", LineText(last), last.Actions)
	}
}

// Each cell sits on the button background, the blank column between two
// cells on none. A button ttyloom does not handle, and the "… N more" line,
// keep that background with a faint text. The cell under the mouse takes the
// hover colours: a button, or the "… N more" line.
func TestButtonStyles(t *testing.T) {
	th := theme.Terminal()
	rows := [][]model.Button{{{Label: "Oui", Kind: model.BtnCallback}, {Label: "Jeu", Kind: model.BtnOff}}}
	for range MaxButtonRows { // the last one goes to the "… 1 more" line
		rows = append(rows, []model.Button{{Label: "Plus", Kind: model.BtnCallback}})
	}
	btn, hov := th.Style(theme.Button), th.Style(theme.ButtonHover)
	faint := btn
	faint.Dim = true
	// look : each span of the first line and of the more line, as
	// [text:style], the text trimmed.
	look := func(hot Hot) string {
		lines := ButtonRows(rows, 60, th, nil, hot)
		var b strings.Builder
		for _, l := range []Line{lines[0], lines[len(lines)-1]} {
			for _, sp := range l.Spans {
				name := fmt.Sprintf("%+v", sp.Style)
				switch sp.Style {
				case btn:
					name = "button"
				case faint:
					name = "faint"
				case hov:
					name = "hover"
				case theme.Style{}:
					name = "none"
				}
				fmt.Fprintf(&b, "[%s:%s]", strings.TrimSpace(sp.Text), name)
			}
		}
		return b.String()
	}
	more := i18n.T(i18n.Plural(1, "buttons_more"), 1)
	for _, c := range []struct {
		name string
		hot  Hot
		want string
	}{
		{"no pointer", Hot{}, "[Oui:button][:none][Jeu:faint][" + more + ":faint]"},
		{"pointer on Jeu", Hot{Btn: &rows[0][1]}, "[Oui:button][:none][Jeu:hover][" + more + ":faint]"},
		{"pointer on the more line", Hot{More: true}, "[Oui:button][:none][Jeu:faint][" + more + ":hover]"},
	} {
		if got := look(c.hot); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// A button pressed, waiting for its bot, is drawn in inverse video on top of
// its colours; the others are not.
func TestButtonPressedStyle(t *testing.T) {
	m := &model.Msg{ID: 1, From: "bot", FromID: 9, Text: "?", Buttons: [][]model.Button{{
		{Label: "Oui", Kind: model.BtnCallback, Data: []byte("yes")},
		{Label: "Non", Kind: model.BtnCallback, Data: []byte("no")},
		{Label: "Peut-être", Kind: model.BtnCallback, Data: []byte("maybe")}}}}
	o := Opts{Width: 60, Theme: theme.Terminal(), Images: "off",
		Pressed: func(pm *model.Msg, b *model.Button) bool { return pm == m && string(b.Data) == "no" }}
	var rev []Span
	for _, l := range Message(m, o) {
		for _, sp := range l.Spans {
			if sp.Style.Reverse {
				rev = append(rev, sp)
			}
		}
	}
	want := o.Theme.Style(theme.Button)
	want.Reverse = true
	if len(rev) != 1 || strings.TrimSpace(rev[0].Text) != "Non" || rev[0].Style != want {
		t.Fatalf("spans in inverse video: %+v, want the cell of Non alone, in %+v", rev, want)
	}
}

// No buttons on a media part (a copy of its message, buttons included), nor
// on a deleted message until it is revealed.
func TestButtonsSkipped(t *testing.T) {
	m := &model.Msg{ID: 1, From: "bot", FromID: 9, Text: "hi", Deleted: true,
		Buttons: [][]model.Button{{{Label: "ok", Kind: model.BtnCallback}}}}
	buttons := func(o Opts) int {
		n := 0
		for _, l := range Message(m, o) {
			for _, a := range l.Actions {
				if a.Key == KeyButton {
					n++
				}
			}
		}
		return n
	}
	o := Opts{Width: 40, Theme: theme.Terminal(), Images: "off"}
	if n := buttons(o); n != 0 {
		t.Errorf("deleted: %d buttons", n)
	}
	o.Reveal = true
	if n := buttons(o); n != 1 {
		t.Errorf("revealed: %d buttons, want 1", n)
	}
	o.Part = true
	if n := buttons(o); n != 0 {
		t.Errorf("media part: %d buttons", n)
	}
}

// An echo transcript (/q, /msg) is a local copy of a message: its buttons
// are not drawn, nothing there can press them.
func TestEchoNoButtons(t *testing.T) {
	m := &model.Msg{ID: 1, From: "bot", FromID: 9, Text: "hi", Buttons: [][]model.Button{{{Label: "ok", Kind: model.BtnCallback}}}}
	o := Opts{Width: 40, Theme: theme.Terminal(), Images: "off"}
	if got := texts(Message(m, o)); len(got) != 2 {
		t.Fatalf("message: %q, want its text and its button", got)
	}
	ls := Echo(m, o)
	if got := texts(ls); len(got) != 1 || strings.Contains(got[0], "ok") {
		t.Fatalf("echo: %q, want the text alone", got)
	}
	for _, l := range ls {
		if len(l.Actions) > 0 {
			t.Fatalf("echo: actions %+v", l.Actions)
		}
	}
}

// An open poll before my vote: its question, a box per option and the
// total, at the indent of the text. Each option line is the click zone of
// its rank; only the question is text a drag copies.
func TestPollBeforeVote(t *testing.T) {
	m := &model.Msg{ID: 1, From: "alice", FromID: 9, Poll: &model.Poll{Question: "Pizza ce soir ?", Total: 3,
		Options: []model.PollOption{{ID: "MA==", Text: "Oui"}, {ID: "MQ==", Text: "Non"}}}}
	lines := Message(m, Opts{Width: 60, Theme: theme.Terminal(), Images: "off"})
	pad := strings.Repeat(" ", Width("<alice> "))
	want := "<alice> 📊 Pizza ce soir ?\n" + pad + "( ) Oui\n" + pad + "( ) Non\n" + pad + "3 votes"
	if got := strings.Join(texts(lines), "\n"); got != want {
		t.Fatalf("poll:\n%s\nwant:\n%s", got, want)
	}
	wantActs := []string{"", "0=( ) Oui", "1=( ) Non", ""} // rank of the option = its columns
	for i, l := range lines {
		if l.Text != (i == 0) {
			t.Errorf("line %d: Text %v, want it on the question alone", i, l.Text)
		}
		var acts []string
		for _, a := range l.Actions {
			if a.Key != KeyVote {
				t.Errorf("line %d: key %q, want KeyVote", i, a.Key)
			}
			acts = append(acts, fmt.Sprintf("%d=%s", a.Opt, colText(LineText(l), a.Col0, a.Col1)))
		}
		if got := strings.Join(acts, " "); got != wantActs[i] {
			t.Errorf("line %d: actions %q, want %q", i, got, wantActs[i])
		}
	}
}

// Once I voted, an option shows its bar of 10 cells, its count and its
// share, the columns lined up, ✓ on my choice; nothing is clickable any
// more.
func TestPollAfterVote(t *testing.T) {
	p := &model.Poll{Question: "Pizza ce soir ?", Total: 10, Results: true,
		Options: []model.PollOption{{Text: "Oui", Votes: 7, Mine: true}, {Text: "Non, merci", Votes: 3}}}
	lines := PollLines(p, 50, theme.Terminal(), nil)
	want := "📊 Pizza ce soir ?\n" +
		"▓▓▓▓▓▓▓░░░ Oui         7  70 % ✓\n" +
		"▓▓▓░░░░░░░ Non, merci  3  30 %\n" +
		"10 votes"
	if got := strings.Join(texts(lines), "\n"); got != want {
		t.Fatalf("poll:\n%s\nwant:\n%s", got, want)
	}
	for i, l := range lines {
		if len(l.Actions) > 0 {
			t.Errorf("line %d: actions %+v after my vote", i, l.Actions)
		}
	}
}

// The share of an option, bar and percentage, is rounded. A count above
// the total fills the bar and never more, a negative one leaves it empty:
// what the network sends never panics.
func TestPollShares(t *testing.T) {
	p := &model.Poll{Question: "?", Total: 3, Results: true, Options: []model.PollOption{
		{Text: "a", Votes: 2}, {Text: "b", Votes: 1}, {Text: "c", Votes: 5}, {Text: "d", Votes: -1}}}
	lines := PollLines(p, 40, theme.Terminal(), nil)
	if len(lines) != 6 {
		t.Fatalf("lines: %q", texts(lines))
	}
	for i, w := range []struct{ bar, pct string }{
		{"▓▓▓▓▓▓▓░░░", " 67 %"}, {"▓▓▓░░░░░░░", " 33 %"}, {"▓▓▓▓▓▓▓▓▓▓", " 100 %"}, {"░░░░░░░░░░", " 0 %"},
	} {
		if got := LineText(lines[i+1]); !strings.HasPrefix(got, w.bar+" ") || !strings.HasSuffix(got, w.pct) {
			t.Errorf("option %d: %q, want %q … %q", i, got, w.bar, w.pct)
		}
	}
}

// Review Focus 4: a poll closed with no voter, which I did not vote in,
// draws its bars empty and 0 % everywhere (no division by zero) and says
// it is closed. Nothing is clickable.
func TestPollZeroVotesClosed(t *testing.T) {
	p := &model.Poll{Question: "Pizza ce soir ?", Closed: true,
		Options: []model.PollOption{{Text: "Oui"}, {Text: "Non"}}}
	lines := PollLines(p, 40, theme.Terminal(), nil)
	got := texts(lines)
	if len(got) != 4 {
		t.Fatalf("lines: %q", got)
	}
	for i, l := range got[1:3] {
		if !strings.HasPrefix(l, "░░░░░░░░░░ ") || !strings.HasSuffix(l, " 0 %") {
			t.Errorf("option %d: %q, want an empty bar and 0 %%", i, l)
		}
	}
	if got[3] != "0 vote · clos" {
		t.Errorf("total: %q", got[3])
	}
	for i, l := range lines {
		if len(l.Actions) > 0 {
			t.Errorf("line %d: actions %+v on a closed poll", i, l.Actions)
		}
	}
}

// The boxes I checked and did not send yet (Opts.Checked): [x] in a
// multiple choice, whose "[ Voter ]" line sends them; a slice shorter than
// the options leaves the rest unchecked. With no box checked there is no
// "[ Voter ]" line, nor ever in a single choice, which votes on the click:
// its box checked is (•).
func TestPollMultiChecked(t *testing.T) {
	m := &model.Msg{ID: 1, From: "alice", FromID: 9, Poll: &model.Poll{Question: "Garnitures ?", Total: 2, Multi: true,
		Options: []model.PollOption{{Text: "Olives"}, {Text: "Anchois"}, {Text: "Câpres"}}}}
	checked := []bool{false, true}
	o := Opts{Width: 60, Theme: theme.Terminal(), Images: "off", Checked: func(*model.Msg) []bool { return checked }}
	pad := strings.Repeat(" ", Width("<alice> "))
	lines := Message(m, o)
	want := "<alice> 📊 Garnitures ? (choix multiple)\n" + pad + "[ ] Olives\n" + pad + "[x] Anchois\n" + pad + "[ ] Câpres\n" +
		pad + "[ Voter ]\n" + pad + "2 votes"
	if got := strings.Join(texts(lines), "\n"); got != want {
		t.Fatalf("multiple choice:\n%s\nwant:\n%s", got, want)
	}
	if send := lines[4]; send.Text || len(send.Actions) != 1 || send.Actions[0].Key != KeyVoteSend ||
		colText(LineText(send), send.Actions[0].Col0, send.Actions[0].Col1) != "[ Voter ]" {
		t.Errorf("send line: Text %v, actions %+v", send.Text, send.Actions)
	}
	checked = nil
	if got := strings.Join(texts(Message(m, o)), "\n"); strings.Contains(got, "Voter") {
		t.Errorf("nothing checked:\n%s", got)
	}
	m.Poll.Multi, checked = false, []bool{false, true}
	want = "<alice> 📊 Garnitures ?\n" + pad + "( ) Olives\n" + pad + "(•) Anchois\n" + pad + "( ) Câpres\n" + pad + "2 votes"
	if got := strings.Join(texts(Message(m, o)), "\n"); got != want {
		t.Errorf("single choice:\n%s\nwant:\n%s", got, want)
	}
}

// A closed quiz draws its right answer in Accent, mine or not, and my wrong
// choice in Error, the other options plain, and its solution, dim, as its
// last line.
func TestPollQuizStyles(t *testing.T) {
	th := theme.Terminal()
	p := &model.Poll{Question: "Capitale de l'Australie ?", Total: 10, Quiz: true, Closed: true, Results: true,
		Solution: "Canberra, depuis 1913.", Options: []model.PollOption{
			{Text: "Sydney", Votes: 4, Mine: true}, {Text: "Canberra", Votes: 5, Correct: true}, {Text: "Perth", Votes: 1}}}
	lines := PollLines(p, 50, th, nil)
	if len(lines) != 6 || LineText(lines[0]) != "📊 Capitale de l'Australie ? (quiz)" {
		t.Fatalf("lines: %q", texts(lines))
	}
	for _, c := range []struct {
		line int
		want theme.Style
		what string
	}{
		{1, th.Style(theme.Error), "my wrong choice"},
		{2, th.Style(theme.Accent), "the right answer"},
		{3, theme.Style{}, "another option"},
		{5, th.Style(theme.Dim), "the solution"},
	} {
		for _, sp := range lines[c.line].Spans {
			if sp.Style != c.want {
				t.Errorf("%s: span %q in %+v, want %+v", c.what, sp.Text, sp.Style, c.want)
			}
		}
	}
	if got := LineText(lines[5]); got != "Canberra, depuis 1913." {
		t.Errorf("solution: %q", got)
	}
	p.Options[0].Mine, p.Options[1].Mine = false, true // my answer is the right one
	lines = PollLines(p, 50, th, nil)
	for i, want := range []theme.Style{{}, th.Style(theme.Accent)} {
		if sp := lines[i+1].Spans; len(sp) != 1 || sp[0].Style != want {
			t.Errorf("right answer mine, option %d: %+v, want %+v", i, sp, want)
		}
	}
}

// A deleted poll stays hidden behind the marker until it is revealed.
func TestPollDeleted(t *testing.T) {
	m := &model.Msg{ID: 1, From: "alice", FromID: 9, Deleted: true,
		Poll: &model.Poll{Question: "Pizza ?", Options: []model.PollOption{{Text: "Oui"}, {Text: "Non"}}}}
	o := Opts{Width: 40, Theme: theme.Terminal(), Images: "off"}
	if got := texts(Message(m, o)); len(got) != 1 || got[0] != "<alice> "+i18n.T("msg_deleted") {
		t.Fatalf("hidden: %q", got)
	}
	o.Reveal = true
	if got := strings.Join(texts(Message(m, o)), "\n"); !strings.Contains(got, "📊 Pizza ?") {
		t.Fatalf("revealed:\n%s", got)
	}
}

// Texts of the network (question, options, solution) lose their control
// characters; an option never wraps, cut by "…" to fit its line, before
// the vote as after.
func TestPollCleaned(t *testing.T) {
	opts := []model.PollOption{{Text: "x\x1b]8;;https://evil.example\x07y", Votes: 1}, {Text: strings.Repeat("très long ", 10), Votes: 1}}
	for _, c := range []struct {
		closed bool
		lines  int // question, options, total, and the solution once closed
	}{{false, 4}, {true, 5}} {
		p := &model.Poll{Question: "Quoi\x1b[31m ?", Total: 2, Quiz: true, Closed: c.closed, Results: c.closed,
			Solution: "parce que\x1b[0m", Options: opts}
		lines := PollLines(p, 30, theme.Terminal(), nil)
		if len(lines) != c.lines {
			t.Fatalf("closed %v: lines %q", c.closed, texts(lines))
		}
		for i, l := range lines {
			if text := LineText(l); strings.ContainsAny(text, "\x1b\x07") || Width(text) > 30 {
				t.Errorf("closed %v, line %d: %q (%d cells)", c.closed, i, text, Width(text))
			}
		}
		if text := LineText(lines[2]); !strings.Contains(text, "très long") || !strings.Contains(text, "…") {
			t.Errorf("closed %v: long option %q, want it cut by …", c.closed, text)
		}
	}
}

// The poll comes after the text of its message and before its reactions.
func TestPollPlacement(t *testing.T) {
	m := &model.Msg{ID: 1, From: "alice", FromID: 9, Text: "Ce soir :",
		Poll:      &model.Poll{Question: "Pizza ?", Total: 1, Options: []model.PollOption{{Text: "Oui"}, {Text: "Non"}}},
		Reactions: []model.Reaction{{Emoji: "👍", Count: 1}}}
	got := texts(Message(m, Opts{Width: 60, Theme: theme.Terminal(), Images: "off"}))
	at := func(s string) int {
		for i, l := range got {
			if strings.Contains(l, s) {
				return i
			}
		}
		return -1
	}
	if text, question, total, react := at("Ce soir :"), at("📊 Pizza ?"), at("1 vote"), at("👍 1"); text < 0 || text >= question || total >= react {
		t.Fatalf("order: %q", got)
	}
}

// An echo transcript (/q, /msg) draws the poll, but nothing there votes:
// no click zone, no box checked, no "[ Voter ]" line.
func TestEchoPollNoActions(t *testing.T) {
	m := &model.Msg{ID: 1, From: "alice", FromID: 9, Poll: &model.Poll{Question: "Garnitures ?", Multi: true,
		Options: []model.PollOption{{Text: "Olives"}, {Text: "Anchois"}}}}
	o := Opts{Width: 60, Theme: theme.Terminal(), Images: "off", Checked: func(*model.Msg) []bool { return []bool{true, true} }}
	acts := func(ls []Line) (n int) {
		for _, l := range ls {
			n += len(l.Actions)
		}
		return n
	}
	if n := acts(Message(m, o)); n == 0 {
		t.Fatal("message: no click zone on its poll")
	}
	ls := Echo(m, o)
	pad := strings.Repeat(" ", Width("*alice* "))
	want := "*alice* 📊 Garnitures ? (choix multiple)\n" + pad + "[ ] Olives\n" + pad + "[ ] Anchois\n" + pad + "0 vote"
	if got := strings.Join(texts(ls), "\n"); got != want {
		t.Fatalf("echo:\n%s\nwant:\n%s", got, want)
	}
	if n := acts(ls); n != 0 {
		t.Fatalf("echo: %d click zones", n)
	}
}
