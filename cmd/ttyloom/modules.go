//go:build !demo

package main

import (
	"github.com/govlog/ttyloom/internal/module"
	"github.com/govlog/ttyloom/protocols/dsc"
	"github.com/govlog/ttyloom/protocols/irc"
	"github.com/govlog/ttyloom/protocols/tgc"
)

// modules : the networks the client knows, in the order they start and their
// blocks are written in config.toml. Adding one is a line here.
func modules() []module.Module {
	return []module.Module{tgc.NewModule(), dsc.NewModule(), irc.NewModule()}
}
