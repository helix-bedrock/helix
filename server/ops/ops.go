// Package ops is the server's operator list: BDS's permissions.json, a list of players and
// the permission level each gets when it joins, kept in the server folder.
//
// An entry names a player by XUID, by name, or both. An entry with an XUID matches only that
// XUID. An entry with only a name is bound: the first player with that name to join with an
// identity Xbox Live vouched for has its XUID written into the entry, and from then on the
// entry matches only that XUID; the name stays as a label, kept up to date on join.
//
// Only identities Xbox Live vouched for are trusted. With online mode off, a client may
// claim any name and any XUID, so the list matches no one and binds nothing: it grants
// nothing until online mode is on.
//
// API: internal; plugins reach operators through actor/player's Host.
package ops

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/helix/server/playerlist"
	"github.com/helix-bedrock/protocol/packet"
)

// FileName is the list's file name in the server folder, as BDS names it.
const FileName = "permissions.json"

// Level is a permission level an entry gives, BDS's PermissionLevel numbers.
type Level uint8

// The levels an entry may give, as BDS's permissions.json names them.
const (
	// Visitor may only look around.
	Visitor Level = packet.PermissionLevelVisitor
	// Member plays normally: every player's level when no entry names it.
	Member Level = packet.PermissionLevelMember
	// Operator may run the operators' commands (BDS's game directors).
	Operator Level = packet.PermissionLevelOperator
	// Custom keeps the abilities the player was given one by one, from its own saved data.
	Custom Level = packet.PermissionLevelCustom
)

// levelNames are the levels as the file writes them.
var levelNames = [...]string{Visitor: "visitor", Member: "member", Operator: "operator", Custom: "custom"}

// String is the level as the file writes it: "visitor", "member", "operator" or "custom".
func (l Level) String() string {
	if int(l) < len(levelNames) {
		return levelNames[l]
	}
	return fmt.Sprintf("Level(%d)", uint8(l))
}

// ParseLevel reads a level as the file writes it, in any case.
func ParseLevel(s string) (Level, bool) {
	for i, name := range levelNames {
		if strings.EqualFold(s, name) {
			return Level(i), true //nolint:gosec // four levels
		}
	}
	return 0, false
}

// Entry is one player in the list.
type Entry struct {
	// Name is the player's name. Without an XUID it is what the entry is bound by; with one it
	// is only a label.
	Name string
	// XUID is the player's Xbox user ID, the only thing an entry that has it matches.
	XUID string
	// Level is the permission level the player gets.
	Level Level
}

// Identity is a player as the list sees it. *player.Player implements it.
type Identity = playerlist.Identity

// FileEntry is an entry as the file writes it: BDS's permissions.json fields, and Helix's
// name beside them.
type FileEntry struct {
	// Permission is the level: "visitor", "member", "operator" or "custom".
	Permission string `json:"permission"`
	// Name is the player's name; BDS's file has none.
	Name string `json:"name,omitempty"`
	// XUID is the player's Xbox user ID.
	XUID string `json:"xuid,omitempty"`
}

// Config configures a List.
type Config struct {
	// Path is the file the list is kept in. Empty keeps the list in memory only.
	Path string
	// Log receives the list's warnings. Nil means slog.Default().
	Log *slog.Logger
	// Trusted says logins are checked with Xbox Live (online mode), so an authenticated
	// identity may be trusted. False makes the list match no one.
	Trusted bool
}

// List is the operator list. Safe from any goroutine; never panics on a bad file.
type List struct {
	// trusted is Config.Trusted.
	trusted bool

	// mu guards the store, and serializes binding, so two players with the same
	// name joining at once cannot both bind an entry.
	mu    sync.Mutex
	store playerlist.Store[Entry]

	// changed runs after the levels may have changed: Add, Remove and Reload.
	changed atomic.Pointer[func()]
}

// New opens the list at c.Path. A missing file is an empty list, written at once as an empty
// file, as BDS's server ships one, so there is a file to edit; a
// file that cannot be read is logged, the list starts empty and the file is not overwritten
// until it reads. With online mode off and entries in the
// file, a warning says they grant nothing.
func New(c Config) *List {
	l := &List{trusted: c.Trusted, store: playerlist.Store[Entry]{
		Path: c.Path, Name: "operator list", Log: cmp.Or(c.Log, slog.Default()), Decode: DecodeEntry,
		Encode: func(e Entry) any {
			return FileEntry{Permission: e.Level.String(), Name: e.Name, XUID: e.XUID}
		},
		Same: func(a, b Entry) bool { return a.player().Same(b.player()) },
	}}
	l.store.Open()
	if !l.trusted && len(l.store.Entries) > 0 {
		l.store.Log.Warn("Online mode is off, so the operator list grants nothing: without Xbox Live any client can claim any name or XUID. Use the console, or turn online-mode on.", "file", c.Path)
	}
	return l
}

// player is who the entry is for.
func (e Entry) player() playerlist.Player { return playerlist.Player{Name: e.Name, XUID: e.XUID} }

// Trusted says the list matches players: online mode is on.
func (l *List) Trusted() bool { return l.trusted }

// Path is the list's file, empty for a list in memory only.
func (l *List) Path() string { return l.store.Path }

// OnChange sets fn to run after Add, Remove or Reload, on the goroutine that called them, so
// online players get their new levels. One fn; a later call replaces it.
func (l *List) OnChange(fn func()) { l.changed.Store(&fn) }

// notify runs the OnChange func.
func (l *List) notify() {
	if fn := l.changed.Load(); fn != nil && *fn != nil {
		(*fn)()
	}
}

// trustedXUID is id's XUID when the list may trust it: online mode, Xbox Live vouched for
// it, and it is a valid XUID.
func (l *List) trustedXUID(id Identity) (string, bool) {
	if !l.trusted {
		return "", false
	}
	return playerlist.TrustedXUID(id)
}

// Lookup is the level the list gives id, without binding anything: only an entry with id's
// XUID matches, and only when id may be trusted.
func (l *List) Lookup(id Identity) (Level, bool) {
	xuid, ok := l.trustedXUID(id)
	if !ok {
		return 0, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if i := l.index(playerlist.Player{XUID: xuid}); i >= 0 {
		return l.store.Entries[i].Level, true
	}
	return 0, false
}

// IsOperator says the list makes id an operator (Lookup).
func (l *List) IsOperator(id Identity) bool {
	lv, ok := l.Lookup(id)
	return ok && lv == Operator
}

// Bind is the level the list gives a player joining as id, binding a name entry to it: the
// entry with id's XUID if there is one, its label updated to id's name; else the first entry
// with only id's name, which gets id's XUID and is saved. Nothing matches or binds unless id
// may be trusted. The server calls it when a player joins.
func (l *List) Bind(id Identity) (Level, bool) {
	xuid, ok := l.trustedXUID(id)
	if !ok {
		return 0, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	i, who, changed := playerlist.Bind(l.store.Entries, Entry.player, id.Name(), xuid)
	if i < 0 {
		return 0, false
	}
	e := &l.store.Entries[i]
	if changed {
		if e.XUID == "" {
			l.store.Log.Info("Operator list entry bound to the player's XUID", "name", who.Name, "xuid", who.XUID, "permission", e.Level)
		}
		e.Name, e.XUID = who.Name, who.XUID
		l.store.SaveLogged()
	}
	return e.Level, true
}

// Add puts e in the list and saves it. An entry with the same XUID, or with only the same name
// when e has no XUID, gets e's level and name instead of a second entry. e needs a valid name
// or XUID, and a level the file knows.
func (l *List) Add(e Entry) error {
	e.Name = strings.TrimSpace(e.Name)
	if err := checkEntry(e); err != nil {
		return err
	}
	l.mu.Lock()
	if i := l.index(e.player()); i >= 0 {
		e.Name = cmp.Or(e.Name, l.store.Entries[i].Name)
		l.store.Entries[i] = e
	} else {
		l.store.Entries = append(l.store.Entries, e)
	}
	err := l.store.Save()
	l.mu.Unlock()
	l.notify()
	return err
}

// Remove takes out every entry with the XUID or name given, the name in any case, and saves
// the list. It reports whether any was there.
func (l *List) Remove(nameOrXUID string) (bool, error) {
	key := strings.TrimSpace(nameOrXUID)
	if key == "" {
		return false, nil
	}
	l.mu.Lock()
	n := len(l.store.Entries)
	l.store.Entries = slices.DeleteFunc(l.store.Entries, func(e Entry) bool {
		return e.XUID == key || strings.EqualFold(e.Name, key)
	})
	removed := len(l.store.Entries) != n
	var err error
	if removed {
		err = l.store.Save()
	}
	l.mu.Unlock()
	if removed {
		l.notify()
	}
	return removed, err
}

// List is a copy of the entries, in the file's order.
func (l *List) List() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.store.Entries)
}

// Reload reads the file again. A file that cannot be read is logged and returned, and the last
// good list stays; invalid entries are logged and skipped. Online players get their new levels.
func (l *List) Reload() error {
	if l.store.Path == "" {
		return nil
	}
	l.mu.Lock()
	err := l.store.Load()
	l.mu.Unlock()
	if err != nil {
		l.store.Log.Error("Cannot read the operator list; keeping the last good one", "file", l.store.Path, "err", err)
	}
	l.notify()
	return err
}

// ReloadIfChanged reloads the file when its size or time changed since it was last read or
// written: one stat, cheap to call every few seconds.
func (l *List) ReloadIfChanged() {
	l.mu.Lock()
	changed := l.store.Changed()
	l.mu.Unlock()
	if changed {
		_ = l.Reload() // Reload logs it.
	}
}

// DecodeEntry reads one entry of the file. An entry with no permission is an operator: the file
// is the operator list, so a bare {"name": ...} or {"xuid": ...} means "make this player an
// operator" (Helix's own rule; BDS would read it as a visitor). The level is written out in full
// on the next save.
func DecodeEntry(r json.RawMessage) (Entry, error) {
	var fe FileEntry
	dec := json.NewDecoder(bytes.NewReader(r))
	if err := dec.Decode(&fe); err != nil {
		return Entry{}, fmt.Errorf("not an entry: %w", err)
	}
	if strings.TrimSpace(fe.Permission) == "" {
		fe.Permission = levelNames[Operator]
	}
	lv, ok := ParseLevel(fe.Permission)
	if !ok {
		return Entry{}, fmt.Errorf("permission %q is not visitor, member, operator or custom", fe.Permission)
	}
	who := playerlist.PlayerOf(fe.Name, fe.XUID)
	e := Entry{Name: who.Name, XUID: who.XUID, Level: lv}
	return e, checkEntry(e)
}

// checkEntry checks an entry has a valid name or XUID and a known level.
func checkEntry(e Entry) error {
	if int(e.Level) >= len(levelNames) {
		return fmt.Errorf("permission %d is not visitor, member, operator or custom", e.Level)
	}
	return e.player().Check()
}

// index is the entry for the same player as p, or -1. l.mu is held.
func (l *List) index(p playerlist.Player) int {
	return slices.IndexFunc(l.store.Entries, func(e Entry) bool { return e.player().Same(p) })
}
