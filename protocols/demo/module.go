//go:build demo

// Package demo is a scripted network for the animated pictures of the
// documentation: the real client, fictional people and messages. It is
// compiled only with the "demo" build tag and is never in a released binary.
package demo

import (
	"cmp"
	"context"
	"errors"
	"os"
	"time"

	"github.com/govlog/ttyloom/internal/model"
	"github.com/govlog/ttyloom/internal/module"
)

// Module : one demo network, under the name of a real one ("telegram",
// "discord", "irc") so that the tabs, the sections and the labels of the
// client are the ones a user sees.
type Module struct {
	name, label  string
	media, scene string
}

func NewModule(name, label string) *Module { return &Module{name: name, label: label} }

// Modules gives the three demo networks, or an error when the run has no
// directory of its own. The demo networks have the names of the real ones
// and the client writes its cache when it quits: without TTYLOOM_DIR a demo
// run would work in the directories of the real accounts. main asks here
// before it reads or makes any configuration file.
func Modules() ([]module.Module, error) {
	if err := checkDir(); err != nil {
		return nil, err
	}
	return []module.Module{NewModule("telegram", "Telegram"), NewModule("discord", "Discord"), NewModule("irc", "IRC")}, nil
}

func checkDir() error {
	if os.Getenv("TTYLOOM_DIR") == "" {
		return errors.New("demo: TTYLOOM_DIR is not set; a demo run needs a directory of its own")
	}
	return nil
}

func (m *Module) Name() string { return m.name }

// net : the network of the module. IRC names its networks "irc:<instance>".
func (m *Module) net() string {
	if m.name == "irc" {
		return "irc:libera"
	}
	return m.name
}

// Load reads the environment only: config.toml has nothing for a demo
// network. It checks the directory again (see Modules): a module made by
// hand must not start in the directories of the real accounts either.
func (m *Module) Load(module.ConfigSource) error {
	if err := checkDir(); err != nil {
		return err
	}
	if m.media = os.Getenv("TTYLOOM_DEMO_MEDIA"); m.media == "" {
		return errors.New("demo: TTYLOOM_DEMO_MEDIA is not set; it names the directory of the demo media")
	}
	m.scene = cmp.Or(os.Getenv("TTYLOOM_DEMO_SCENE"), "live")
	return checkScene(m.scene) // an unknown scene stops the start, before the terminal goes raw
}

func (m *Module) Save(module.ConfigSink)          {}
func (m *Module) Template() string                { return "" }
func (m *Module) Networks() []string              { return []string{m.net()} }
func (m *Module) Cache(net string) (string, bool) { return net, false }
func (m *Module) Commands() []module.Command      { return nil }
func (m *Module) Claims(string) bool              { return false }
func (m *Module) Label() string                   { return m.label }
func (m *Module) CanAdd() bool                    { return false }
func (m *Module) OpenSetup(module.Host)           {}

// Launch builds the world of net on the demo media. A media that is not
// there stops the launch with the name of the file.
func (m *Module) Launch(ctx context.Context, h module.Host, net string, ev chan<- model.Event) (model.Backend, error) {
	w, err := newWorld(net, m.media, time.Now())
	if err != nil {
		return nil, err
	}
	b := newBackend(net, w, ev)
	if b.steps, err = scene(m.scene, net, w); err != nil {
		return nil, err
	}
	return b, nil
}
