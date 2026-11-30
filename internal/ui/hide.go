package ui

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/govlog/ttyloom/internal/config"
	"github.com/govlog/ttyloom/internal/i18n"
	"github.com/govlog/ttyloom/internal/model"
)

// Hidden messages (/hide, /unhide): a message of someone else whose text a
// pattern matches is left out of every window, and counts for nothing: no
// unread, no bell, no notification. The items stay in memory, so a pattern
// removed shows them again. Local to ttyloom: the network is not told.

// hidePats : the compiled /hide patterns, in the order they were added.
// Package state because the windows draw with no UI at hand (Window.shown);
// only the UI goroutine reads and writes it, through setHidePats.
var (
	hidePats []*regexp.Regexp
	hideGen  uint64 // one more at each change of hidePats: the items judge again
)

func setHidePats(p []*regexp.Regexp) { hidePats, hideGen = p, hideGen+1 }

// hidden : hiddenMsg of the message of it, kept until its text or the
// patterns change. A frame asks it of every item of the window: 2000
// messages and two patterns took 3.6 ms per frame with no cache.
func (it *Item) hidden() bool {
	if len(hidePats) == 0 || it.Msg == nil {
		return false
	}
	if it.hideGen != hideGen || it.hideText != it.Msg.Text {
		it.hideGen, it.hideText, it.hid = hideGen, it.Msg.Text, hiddenMsg(it.Msg)
	}
	return it.hid
}

// hiddenFile : TOML form of hidden.toml — patterns = ["^\\.\\.\\.$", …].
type hiddenFile struct {
	Patterns []string `toml:"patterns"`
}

func hiddenPath() string { return filepath.Join(config.Dir(), "hidden.toml") }

// hiddenMsg : m is a message of someone else, with a text, that a /hide
// pattern matches. Your own messages, the service lines and a media with no
// caption never hide.
func hiddenMsg(m *model.Msg) bool {
	if len(hidePats) == 0 || m == nil || m.Out || m.Service != "" || m.Text == "" {
		return false
	}
	return slices.ContainsFunc(hidePats, func(re *regexp.Regexp) bool { return re.MatchString(m.Text) })
}

// loadHidden gives the patterns of path. A missing file hides nothing; a
// pattern broken by hand is dropped and named in the error.
func loadHidden(path string) ([]*regexp.Regexp, error) {
	var f hiddenFile
	if err := loadTOML(path, &f); err != nil {
		return nil, err
	}
	var pats []*regexp.Regexp
	var bad []string
	for _, s := range f.Patterns {
		if re, err := regexp.Compile(s); err == nil {
			pats = append(pats, re)
		} else {
			bad = append(bad, s)
		}
	}
	if len(bad) > 0 {
		return pats, badPatterns(bad)
	}
	return pats, nil
}

type badPatterns []string

func (b badPatterns) Error() string { return "bad regex: " + strings.Join(b, ", ") }

func saveHidden(path string, pats []*regexp.Regexp) error {
	f := hiddenFile{Patterns: []string{}}
	for _, re := range pats {
		f.Patterns = append(f.Patterns, re.String())
	}
	return saveTOML(path, f)
}

// hideCmd : /hide [regex] adds a pattern, /hide alone lists them, /unhide
// regex removes one (written as /hide lists it).
func (u *UI) hideCmd(w *Window, pat string, on bool) {
	i := slices.IndexFunc(hidePats, func(re *regexp.Regexp) bool { return re.String() == pat })
	switch {
	case pat == "" && on:
		if len(hidePats) == 0 {
			w.AddSys(i18n.T("hide_none"))
			return
		}
		names := make([]string, len(hidePats))
		for k, re := range hidePats {
			names[k] = re.String()
		}
		w.AddSys(i18n.T("hide_list", strings.Join(names, "   ")))
		return
	case pat == "":
		w.AddSys(i18n.T("usage_unhide"))
		return
	case on && i >= 0:
		w.AddSys(i18n.T("hide_already", pat))
		return
	case !on && i < 0:
		w.AddSys(i18n.T("unhide_unknown", pat))
		return
	case on:
		re, err := regexp.Compile(pat)
		if err != nil {
			w.AddSys(i18n.T("hide_bad", err))
			return
		}
		setHidePats(append(hidePats, re))
	default:
		setHidePats(slices.Delete(hidePats, i, i+1))
	}
	for _, x := range append(slices.Clone(u.ws.List), u.agg) { // a selected message just hidden
		if !x.shown(x.Sel) {
			u.setSel(x, nil)
		}
	}
	if err := saveHidden(hiddenPath(), hidePats); err != nil {
		w.AddSys(i18n.T("hide_error", err))
	}
	if on {
		w.AddSys(i18n.T("hide_done", pat))
	} else {
		w.AddSys(i18n.T("unhide_done", pat))
	}
}
