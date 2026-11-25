package ui

import (
	"maps"
	"slices"

	"github.com/govlog/ttyloom/internal/model"
)

// clearNetWork drops work whose replies can no longer arrive from this session.
func (u *UI) clearNetWork(net string) {
	for id, req := range u.lookups {
		owned := req.wait[net]
		for _, c := range req.chats {
			owned = owned || c.Net == net
		}
		if owned {
			delete(u.lookups, id)
		}
	}
	u.syncQueue = slices.DeleteFunc(u.syncQueue, func(c *model.Chat) bool { return c.Net == net })
	if u.syncCur != nil && u.syncCur.Net == net {
		u.syncCur = nil
	}
	for _, w := range u.ws.List {
		if w.Chat != nil && w.Chat.Net == net {
			w.Loading, w.Loaded = false, false
			for _, it := range w.Items {
				if it.Msg != nil && it.Msg.Media != nil && it.Msg.Media.State == model.MediaLoading && (it.Msg.Media.Path == "" || it.Msg.Media.Loc == nil) {
					it.Msg.Media.State = model.MediaNone
				}
			}
		}
	}
	u.contacts = slices.DeleteFunc(u.contacts, func(c *model.Chat) bool { return c.Net == net })
	u.gotContacts = false
	u.gsearch, u.newChat = nil, nil
	if u.gifs != nil && u.gifs.chat.Net == net {
		u.gifClose()
	}
	if u.stickers != nil && u.stickers.chat.Net == net {
		u.stickerClose()
	}
	if u.mbox != nil && u.mbox.chat.Net == net {
		u.mboxClose()
	}
	for k := range u.partsCache {
		if k.Net == net {
			delete(u.partsCache, k)
		}
	}
	for k := range u.typing {
		if k.Net == net {
			delete(u.typing, k)
		}
	}
	for k := range u.lastTyping {
		if k.Net == net {
			delete(u.lastTyping, k)
		}
	}
	u.syncNext()
}

// clearAccount also removes runtime data, including messages shared by views.
func (u *UI) clearAccount(net string) {
	if u.audio != nil && u.audio.net == net {
		u.stopAudio() // its message goes with the account: its sound too
	}
	u.clearNetWork(net)
	u.closeViewer()
	u.cancelMode()
	u.closeOverlays()
	u.pop, u.spellFix, u.pager = nil, nil, nil
	u.parts, u.who, u.completion = nil, nil, nil
	u.hits, u.placed = nil, nil
	u.cycleHome = nil
	if u.authDraft != nil {
		u.authDraft = &Editor{}
	}
	if u.prompt == nil {
		u.ed = Editor{}
	}
	for _, w := range append(u.views(), u.debug) {
		if w == nil {
			continue
		}
		if (w.Chat != nil && w.Chat.Net == net) || (w.Target != nil && w.Target.Net == net) {
			w.Draft = ""
		}
		w.Items = slices.DeleteFunc(w.Items, func(it *Item) bool {
			if it.Echo != nil && it.Echo.Net == net {
				return true
			}
			if it.Msg == nil || it.Msg.Net != net {
				return false
			}
			if md := it.Msg.Media; md != nil {
				delete(u.fileNext, md)
				u.dropFrames(md)
			}
			return true
		})
		if w.Sel != nil && w.Sel.Msg != nil && w.Sel.Msg.Net == net {
			w.Sel = nil
		}
	}
	for k, md := range u.avatars {
		if k.Net == net {
			if md != nil {
				u.dropFrames(md)
			}
			delete(u.avatars, k)
		}
	}
	for k := range u.presence {
		if k.Net == net {
			delete(u.presence, k)
		}
	}
	// A private chat has the key of its peer on both accounts: the banner
	// would show the pinned text of the first account.
	maps.DeleteFunc(u.pins, func(k model.ChatKey, _ pinInfo) bool { return k.Net == net })
	// The same for the menu of a bot, its keyboard hidden, and the boxes
	// checked in a poll and not sent: a message of the other account can have
	// the same chat and id.
	maps.DeleteFunc(u.botMenus, func(k model.ChatKey, _ model.EvBotMenu) bool { return k.Net == net })
	maps.DeleteFunc(u.kbHidden, func(k model.ChatKey, _ bool) bool { return k.Net == net })
	maps.DeleteFunc(u.checks, func(k msgKey, _ []bool) bool { return k.chat.Net == net })
	for k := range u.whoCache {
		if k.net == net {
			delete(u.whoCache, k)
		}
	}
	// The local names (/rename) and the mutes stay: an id names the same person
	// or room for every account, and a local name erased here was lost for good.
	for _, md := range u.customs {
		u.dropFrames(md)
	}
	u.customs = nil
	delete(u.reactList, net)
	delete(u.reactTop, net)
	delete(u.dialogsSeen, net)
	u.dialogsDirty = true
}
