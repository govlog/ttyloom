package theme

import (
	"strings"
	"testing"
)

const sample = `palette = 0=#45475a
palette = 1=#f38ba8
palette = 4=#89b4fa
background = #1e1e2e
foreground = #cdd6f4
cursor-color = #f5e0dc
`

func TestParse(t *testing.T) {
	th, err := Parse(strings.NewReader(sample), "Test")
	if err != nil {
		t.Fatal(err)
	}
	if th.Name != "Test" || th.Palette[1] != (Color{Kind: 2, RGB: RGB{0xf3, 0x8b, 0xa8}}) {
		t.Fatalf("palette: %+v", th.Palette[1])
	}
	if th.BG != (Color{Kind: 2, RGB: RGB{0x1e, 0x1e, 0x2e}}) || th.FG.Kind != 2 {
		t.Fatalf("bg/fg: %+v %+v", th.BG, th.FG)
	}
	if th.Palette[2] != Ansi(2) { // missing → ANSI
		t.Fatalf("palette[2]: %+v", th.Palette[2])
	}
	if th.Style(Link).FG != th.Palette[4] || !th.Style(Link).Underline {
		t.Fatalf("link style: %+v", th.Style(Link))
	}
}

// A bot button is the text colour on palette 8; under the mouse, palette 0
// on palette 7, bold: dark on light grey, legible in nearly every palette.
// Both are underlined in the colour of the background: a thin gap between
// two rows of buttons, with no line spent on it.
func TestButtonRoles(t *testing.T) {
	th, err := Parse(strings.NewReader(sample), "Test")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := th.Style(Button), (Style{FG: th.FG, BG: th.Palette[8], Underline: true, UL: th.BG}); got != want {
		t.Errorf("button: %+v, want %+v", got, want)
	}
	if got, want := th.Style(ButtonHover), (Style{FG: th.Palette[0], BG: th.Palette[7], Bold: true, Underline: true, UL: th.BG}); got != want {
		t.Errorf("button under the mouse: %+v, want %+v", got, want)
	}
	// The terminal theme has no background colour to underline with: no
	// underline at all, not one in the text colour.
	if s := Terminal().Style(Button); s.Underline {
		t.Errorf("button of the terminal theme underlined: %+v", s)
	}
}

// A straight underline takes its own colour (58) when it has one in RGB; a
// colour the terminal keeps for itself leaves the underline in the text
// colour.
func TestSGRUnderlineColour(t *testing.T) {
	bg, _ := Hex("#1e1e2e")
	if got := (Style{Underline: true, UL: bg}).SGR(); got != "\x1b[0;4;58;2;30;30;46m" {
		t.Fatalf("underline colour: %q", got)
	}
	if got := (Style{Underline: true, UL: Ansi(0)}).SGR(); got != "\x1b[0;4m" {
		t.Fatalf("ANSI underline colour: %q", got)
	}
	if got := (Style{UL: bg}).SGR(); got != "\x1b[0m" {
		t.Fatalf("colour with no underline: %q", got)
	}
}

func TestSGR(t *testing.T) {
	c, _ := Hex("#ff0000")
	if got := (Style{FG: c, Bold: true}).SGR(); got != "\x1b[0;1;38;2;255;0;0m" {
		t.Fatalf("rgb: %q", got)
	}
	if got := (Style{FG: Ansi(9), BG: Ansi(0)}).SGR(); got != "\x1b[0;91;40m" {
		t.Fatalf("ansi: %q", got)
	}
	if got := (Style{}).SGR(); got != "\x1b[0m" {
		t.Fatalf("default: %q", got)
	}
	// Every attribute in its order, and each kind of colour as text and as
	// background: the intro writes these bytes too.
	for _, c := range []struct {
		st   Style
		want string
	}{
		{Style{Bold: true, Dim: true, Italic: true, Reverse: true, Strike: true}, "\x1b[0;1;2;3;7;9m"},
		{Style{FG: Ansi(3), BG: Ansi(12)}, "\x1b[0;33;104m"},
		{Style{BG: Color{Kind: 2, RGB: RGB{R: 255, G: 128}}}, "\x1b[0;48;2;255;128;0m"},
		{Style{FG: Ansi(4), Underline: true, Curly: true}, "\x1b[0;4:3;34m"}, // no 58 for an ANSI colour
		{Style{Curly: true}, "\x1b[0m"},                                      // Curly alone: no underline
	} {
		if got := c.st.SGR(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.st, got, c.want)
		}
	}
}

func TestSGRCurly(t *testing.T) {
	c, _ := Hex("#ff0000")
	got := (Style{FG: c, Underline: true, Curly: true}).SGR()
	if !strings.Contains(got, "4:3") || !strings.Contains(got, "58;2;255;0;0") {
		t.Fatalf("curly: %q", got)
	}
}

func TestSGRUnderlineFallback(t *testing.T) {
	c, _ := Hex("#ff0000")
	got := (Style{FG: c, Underline: true}).SGR()
	if strings.Contains(got, "4:3") || strings.Contains(got, "58;") || !strings.Contains(got, ";4;") {
		t.Fatalf("fallback: %q", got)
	}
}

func TestGhosttyThemeName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Bluloco Dark", "Bluloco Dark"},
		{"dark:rose-pine,light:rose-pine-dawn", "rose-pine"},
		{"light:rose-pine-dawn,dark:rose-pine", "rose-pine"},
		{"light:only", "only"},
		{"light:rose-pine-dawn, dark:rose-pine", "rose-pine"},
		{"dark:rose-pine , light:x", "rose-pine"},
		{"light: rose-pine-dawn", "rose-pine-dawn"},
	}
	for _, c := range cases {
		if got := ghosttyThemeName(c.in); got != c.want {
			t.Errorf("ghosttyThemeName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
