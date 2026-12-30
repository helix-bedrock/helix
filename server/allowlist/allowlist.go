// Package allowlist is the server's allowlist: BDS's allowlist.json, the players who may join while
// the list is on, kept in the server folder.
//
// An entry names a player by XUID, by name, or both, as the operator list's entries do
// (package ops): one with only a name is bound to the first Xbox Live account with that name that
// joins, and from then on matches only its XUID.
//
// Only identities Xbox Live vouched for match, so the list cannot be turned on with online mode off:
// any client could claim a listed name.
//
// API: internal; plugins reach the list through the server.
package allowlist

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"github.com/helix-bedrock/helix/server/playerlist"
)

// FileName is the list's file name in the server folder, as BDS names it.
const FileName = "allowlist.json"

// Entry is one player in the list, as the file writes it.
type Entry struct {
	// IgnoresPlayerLimit lets the player join a full server.
	IgnoresPlayerLimit bool `json:"ignoresPlayerLimit"`
	// Name is the player's name. Without an XUID it is what the entry is bound by.
	Name string `json:"name"`
	// XUID is the player's Xbox user ID; left out until it is known.
	XUID string `json:"xuid,omitempty"`
}

// player is who the entry is for.
func (e Entry) player() playerlist.Player { return playerlist.Player{Name: e.Name, XUID: e.XUID} }

// Config configures a List.
type Config struct {
	// Path is the file the list is kept in. Empty keeps the list in memory only.
	Path string
	// Log receives the list's warnings. Nil means slog.Default().
	Log *slog.Logger
	// Trusted says logins are checked with Xbox Live (online mode). The list cannot be on without.
	Trusted bool
	// On has the list keep out players it does not name from the start.
	On bool
}

// List is the allowlist. Safe from any goroutine; never panics on a bad file.
type List struct {
	// trusted is Config.Trusted.
	trusted bool

	// mu guards everything below, and serializes binding, so two players with the same
	// name joining at once cannot both bind an entry.
	mu sync.Mutex
	// on says only the listed players may join.
	on    bool
	store playerlist.Store[Entry]
}

// ErrNotTrusted is why the list cannot be turned on with online mode off.
var ErrNotTrusted = errors.New("allowlist: needs online mode: without Xbox Live any client can claim a listed name")

// ErrListed and ErrNotListed are why a name was not added to or removed from the list.
var (
	ErrListed    = errors.New("allowlist: the name is listed already")
	ErrNotListed = errors.New("allowlist: the name is not listed")
)

// New opens the list at c.Path. A missing file is an empty list and is written; one that cannot be
// read is logged and names nobody, so a list that is on keeps everybody out until it reads.
func New(c Config) *List {
	l := &List{trusted: c.Trusted, store: playerlist.Store[Entry]{
		Path: c.Path, Name: "list of allowed players", Log: cmp.Or(c.Log, slog.Default()), Decode: decode,
		Encode: func(e Entry) any { return e },
		Same:   func(a, b Entry) bool { return a.player().Same(b.player()) },
	}}
	l.store.Open()
	if c.On {
		if err := l.SetOn(true); err != nil {
			l.store.Log.Error("The allowlist stays off, so anybody can join", "err", err)
		}
	}
	return l
}

// decode reads one entry of the file.
func decode(r json.RawMessage) (Entry, error) {
	var e Entry
	if err := json.Unmarshal(r, &e); err != nil {
		return Entry{}, fmt.Errorf("not an entry: %w", err)
	}
	who := playerlist.PlayerOf(e.Name, e.XUID)
	e.Name, e.XUID = who.Name, who.XUID
	return e, who.Check()
}

// SetOn turns the list on or off until the server stops. Players online stay. It cannot be on
// with online mode off (ErrNotTrusted).
func (l *List) SetOn(on bool) error {
	if on && !l.trusted {
		return ErrNotTrusted
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.on = on
	return nil
}

// On says only the listed players may join.
func (l *List) On() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.on
}

// Admits says what the list does with a player joining: whether it may join, and whether even when
// the server is full. The first player with the name of an entry without an XUID binds it.
func (l *List) Admits(id playerlist.Identity) (allowed, pastLimit bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entryOf(id)
	if e == nil {
		return !l.on, false
	}
	return true, e.IgnoresPlayerLimit
}

// Names says the list names a player joining, whether the list is on or not, binding an entry as
// Admits does.
func (l *List) Names(id playerlist.Identity) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.entryOf(id) != nil
}

// entryOf is the entry of a player joining, binding it and saving the list when it changed; nil
// without one or without Xbox Live's word for the player. l.mu is held.
func (l *List) entryOf(id playerlist.Identity) *Entry {
	xuid, ok := playerlist.TrustedXUID(id)
	if !ok || !l.trusted {
		return nil
	}
	i, who, changed := playerlist.Bind(l.store.Entries, Entry.player, id.Name(), xuid)
	if i < 0 {
		return nil
	}
	e := &l.store.Entries[i]
	if changed {
		e.Name, e.XUID = who.Name, who.XUID
		l.store.SaveLogged()
	}
	return e
}

// Add lists a player by name and saves the list. As on BDS a name listed exactly so already is
// refused.
func (l *List) Add(name string) error {
	e := Entry{Name: name}
	if err := e.player().Check(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.named(name) >= 0 {
		return ErrListed
	}
	l.store.Entries = append(l.store.Entries, e)
	return l.store.Save()
}

// Remove takes the player with exactly that name off the list and saves it. Nobody is
// disconnected.
func (l *List) Remove(name string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := l.named(name)
	if i < 0 {
		return ErrNotListed
	}
	l.store.Entries = slices.Delete(l.store.Entries, i, i+1)
	return l.store.Save()
}

// named is the entry with exactly that name, or -1. l.mu is held.
func (l *List) named(name string) int {
	return slices.IndexFunc(l.store.Entries, func(e Entry) bool { return e.Name == name })
}

// List is a copy of the entries, in the file's order; nil when there are none.
func (l *List) List() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Entry(nil), l.store.Entries...)
}

// Reload reads the file again. When it cannot be read that is logged and returned, and the last good
// list stays.
func (l *List) Reload() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	err := l.store.Load()
	if err != nil {
		l.store.Log.Error("Cannot read the allowlist; keeping the last good one", "file", l.store.Path, "err", err)
	}
	return err
}
