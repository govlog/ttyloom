//go:build demo

package demo

import (
	"strings"
	"testing"
)

// The demo networks are named like the real ones and the client writes its
// cache when it quits: without a directory of its own, a demo run would
// overwrite the cache of the real accounts.
func TestLoadRefusesTheRealDirectories(t *testing.T) {
	t.Setenv("TTYLOOM_DIR", "")
	err := NewModule("telegram", "Telegram").Load(nil)
	if err == nil || !strings.Contains(err.Error(), "TTYLOOM_DIR") {
		t.Fatalf("Load with no TTYLOOM_DIR = %v, want an error that names TTYLOOM_DIR", err)
	}
}

func TestNetworks(t *testing.T) {
	for name, want := range map[string]string{"telegram": "telegram", "discord": "discord", "irc": "irc:libera"} {
		if got := NewModule(name, name).Networks(); len(got) != 1 || got[0] != want {
			t.Errorf("Networks of %s = %v, want [%s]", name, got, want)
		}
	}
}

// The scene is checked at Load, before the terminal goes raw.
func TestLoadChecksTheScene(t *testing.T) {
	t.Setenv("TTYLOOM_DIR", t.TempDir())
	t.Setenv("TTYLOOM_DEMO_MEDIA", t.TempDir())
	for scene, ok := range map[string]bool{"": true, "files": true, "nope": false} {
		t.Setenv("TTYLOOM_DEMO_SCENE", scene)
		err := NewModule("telegram", "Telegram").Load(nil)
		if ok && err != nil {
			t.Errorf("Load with the scene %q = %v, want no error", scene, err)
		}
		if !ok && (err == nil || !strings.Contains(err.Error(), scene)) {
			t.Errorf("Load with the scene %q = %v, want an error that names it", scene, err)
		}
	}
}

// The client makes its configuration file before it loads a module: with no
// directory of its own, a demo run must get no module at all, before that.
func TestModulesNeedADirectory(t *testing.T) {
	t.Setenv("TTYLOOM_DIR", "")
	mods, err := Modules()
	if err == nil || mods != nil || !strings.Contains(err.Error(), "TTYLOOM_DIR") {
		t.Fatalf("Modules with no TTYLOOM_DIR = %d modules, %v; want none and an error that names TTYLOOM_DIR", len(mods), err)
	}
}

func TestModulesAreTheThreeNetworks(t *testing.T) {
	t.Setenv("TTYLOOM_DIR", t.TempDir())
	mods, err := Modules()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range mods {
		names = append(names, m.Name())
	}
	if got := strings.Join(names, " "); got != "telegram discord irc" {
		t.Fatalf("modules = %s, want telegram discord irc", got)
	}
}
