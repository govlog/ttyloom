//go:build demo

package main

import (
	"fmt"
	"os"

	"github.com/govlog/ttyloom/internal/module"
	"github.com/govlog/ttyloom/protocols/demo"
)

// modules : with the "demo" build tag, the scripted networks of the animated
// pictures of the documentation take the place of the real ones. A demo run
// with no directory of its own stops here, before the client reads or makes
// a configuration file.
func modules() []module.Module {
	mods, err := demo.Modules()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ttyloom:", err)
		os.Exit(1)
	}
	return mods
}
