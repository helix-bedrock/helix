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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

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
type Identity interface {
	// Name is the player's name.
	Name() string
	// XUID is the player's Xbox user ID.
	XUID() string
	// Authenticated says Xbox Live vouched for the name and XUID.
	Authenticated() bool
}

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

// Limits on what an entry may hold.
const (
	// maxXUIDLength is the most digits an XUID has: it is a 64-bit number.
	maxXUIDLength = 20
	// maxNameLength is the most characters a name may have, far above a gamertag's.
	maxNameLength = 64
	// maxFileSize is the largest file read; anything bigger is refused.
	maxFileSize = 8 << 20
)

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
	path    string
	log     *slog.Logger
	trusted bool

	// mu guards everything below, and serializes binding, so two players with the same
	// name joining at once cannot both bind an entry.
	mu      sync.Mutex
	entries []Entry
	// kept are the file's entries that were not valid, written back as they were so a typo
	// is not lost when the list is saved.
	kept []json.RawMessage
	// broken says the file could not be read as a list: the last good list is used, and the
	// file is not overwritten until it reads again.
	broken bool
	// stamp is the file as it was last read or written, to see it change.
	stamp fileStamp

	// changed runs after the levels may have changed: Add, Remove and Reload.
	changed atomic.Pointer[func()]
}

// fileStamp is what tells a file changed: its size and modification time.
type fileStamp struct {
	size int64
	mod  time.Time
	ok   bool
}

// New opens the list at c.Path. A missing file is an empty list, written at once as an empty
// file, as BDS's server ships one, so there is a file to edit; a
// file that cannot be read is logged, the list starts empty and the file is not overwritten
// until it reads. With online mode off and entries in the
// file, a warning says they grant nothing.
func New(c Config) *List {
	l := &List{path: c.Path, log: c.Log, trusted: c.Trusted}
	if l.log == nil {
		l.log = slog.Default()
	}
	if l.path == "" {
		return l
	}
	if err := l.reload(); errors.Is(err, fs.ErrNotExist) {
		l.mu.Lock()
		err = l.save()
		l.mu.Unlock()
		if err != nil {
			l.log.Error("Cannot create the operator list", "file", l.path, "err", err)
		} else {
			l.log.Info("Created an empty operator list", "file", l.path)
		}
		return l
	} else if err != nil {
		l.log.Error("Cannot read the operator list; it is empty until it reads", "file", l.path, "err", err)
	}
	if !l.trusted && len(l.List()) > 0 {
		l.log.Warn("Online mode is off, so the operator list grants nothing: without Xbox Live any client can claim any name or XUID. Use the console, or turn online-mode on.", "file", l.path)
	}
	return l
}

// Trusted says the list matches players: online mode is on.
func (l *List) Trusted() bool { return l.trusted }

// Path is the list's file, empty for a list in memory only.
func (l *List) Path() string { return l.path }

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
	if !l.trusted || id == nil || !id.Authenticated() {
		return "", false
	}
	xuid := id.XUID()
	return xuid, validXUID(xuid)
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
	if i := l.indexXUID(xuid); i >= 0 {
		return l.entries[i].Level, true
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
	name := id.Name()
	l.mu.Lock()
	defer l.mu.Unlock()
	if i := l.indexXUID(xuid); i >= 0 {
		e := &l.entries[i]
		if e.Name != name && validName(name) {
			e.Name = name
			l.saveLogged()
		}
		return e.Level, true
	}
	if !validName(name) {
		return 0, false
	}
	for i := range l.entries {
		e := &l.entries[i]
		if e.XUID == "" && strings.EqualFold(e.Name, name) {
			e.XUID, e.Name = xuid, name
			l.log.Info("Operator list entry bound to the player's XUID", "name", name, "xuid", xuid, "permission", e.Level)
			l.saveLogged()
			return e.Level, true
		}
	}
	return 0, false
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
	i := l.indexName(e.Name)
	if e.XUID != "" {
		i = l.indexXUID(e.XUID)
	}
	if i >= 0 {
		if e.Name == "" {
			e.Name = l.entries[i].Name
		}
		l.entries[i] = e
	} else {
		l.entries = append(l.entries, e)
	}
	err := l.save()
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
	n := len(l.entries)
	l.entries = slices.DeleteFunc(l.entries, func(e Entry) bool {
		return e.XUID == key || strings.EqualFold(e.Name, key)
	})
	removed := len(l.entries) != n
	var err error
	if removed {
		err = l.save()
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
	return slices.Clone(l.entries)
}

// Reload reads the file again. A file that cannot be read is logged and returned, and the last
// good list stays; invalid entries are logged and skipped. Online players get their new levels.
func (l *List) Reload() error {
	if l.path == "" {
		return nil
	}
	err := l.reload()
	if err != nil {
		l.log.Error("Cannot read the operator list; keeping the last good one", "file", l.path, "err", err)
	}
	l.notify()
	return err
}

// ReloadIfChanged reloads the file when its size or time changed since it was last read or
// written: one stat, cheap to call every few seconds.
func (l *List) ReloadIfChanged() {
	if l.path == "" {
		return
	}
	st, err := stampOf(l.path)
	l.mu.Lock()
	same := st == l.stamp || err != nil && !l.stamp.ok
	l.mu.Unlock()
	if !same {
		_ = l.Reload() // Reload logs it.
	}
}

// reload reads the file into the list.
func (l *List) reload() error {
	st, _ := stampOf(l.path)
	data, err := readFile(l.path)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stamp = st // The zero stamp when the file is gone, so a gone file is reloaded once.
	if err != nil {
		l.broken = !errors.Is(err, fs.ErrNotExist)
		return err
	}
	entries, kept, err := l.parse(data)
	if err != nil {
		l.broken = true
		return err
	}
	l.entries, l.kept, l.broken = entries, kept, false
	return nil
}

// readFile reads the list's file, refusing one too big to be a list.
func readFile(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // the path is the server's own setting
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("larger than %d bytes", maxFileSize)
	}
	return data, nil
}

// parse reads the file's JSON: an array of entries. An empty file is an empty list. Invalid
// entries and repeats are logged and kept aside.
func (l *List) parse(data []byte) ([]Entry, []json.RawMessage, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil, nil
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, nil, fmt.Errorf("not a JSON list of entries: %w", err)
	}
	var entries []Entry
	var kept []json.RawMessage
	for n, r := range raw {
		e, err := DecodeEntry(r)
		if err == nil {
			if e.XUID != "" && indexXUIDIn(entries, e.XUID) >= 0 || e.XUID == "" && indexNameIn(entries, e.Name) >= 0 {
				err = errors.New("the same player is listed earlier")
			}
		}
		if err != nil {
			l.log.Warn("Skipping an operator list entry", "file", l.path, "entry", n+1, "err", err)
			kept = append(kept, r)
			continue
		}
		entries = append(entries, e)
	}
	return entries, kept, nil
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
	e := Entry{Name: strings.TrimSpace(fe.Name), XUID: strings.TrimSpace(fe.XUID), Level: lv}
	return e, checkEntry(e)
}

// checkEntry checks an entry has a valid name or XUID and a known level.
func checkEntry(e Entry) error {
	switch {
	case e.Name == "" && e.XUID == "":
		return errors.New("needs a name or an xuid")
	case e.XUID != "" && !validXUID(e.XUID):
		return fmt.Errorf("xuid %q is not a number of up to %d digits", e.XUID, maxXUIDLength)
	case e.Name != "" && !validName(e.Name):
		return fmt.Errorf("name %q is not a player name", e.Name)
	case int(e.Level) >= len(levelNames):
		return fmt.Errorf("permission %d is not visitor, member, operator or custom", e.Level)
	}
	return nil
}

// validXUID says s is an XUID: 1 to 20 digits, not all zero.
func validXUID(s string) bool {
	if s == "" || len(s) > maxXUIDLength {
		return false
	}
	zero := true
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		zero = zero && s[i] == '0'
	}
	return !zero
}

// validName says s may be a player's name: 1 to 64 characters of valid UTF-8, no control
// characters, no space at either end.
func validName(s string) bool {
	if s == "" || s != strings.TrimSpace(s) || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxNameLength {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// indexXUID is the entry with an XUID, or -1. l.mu is held.
func (l *List) indexXUID(xuid string) int { return indexXUIDIn(l.entries, xuid) }

// indexName is the entry with only a name, or -1. l.mu is held.
func (l *List) indexName(name string) int { return indexNameIn(l.entries, name) }

// indexXUIDIn is the entry in entries with an XUID, or -1.
func indexXUIDIn(entries []Entry, xuid string) int {
	return slices.IndexFunc(entries, func(e Entry) bool { return e.XUID == xuid })
}

// indexNameIn is the entry in entries with only a name, in any case, or -1.
func indexNameIn(entries []Entry, name string) int {
	return slices.IndexFunc(entries, func(e Entry) bool { return e.XUID == "" && strings.EqualFold(e.Name, name) })
}

// saveLogged saves the list, logging a failure. l.mu is held.
func (l *List) saveLogged() {
	if err := l.save(); err != nil {
		l.log.Error("Cannot save the operator list", "file", l.path, "err", err)
	}
}

// errBroken is save's error while the file does not read.
var errBroken = errors.New("the file does not read as a list; fix it and reload before it is saved")

// save writes the list to its file atomically: a temporary file in the same folder, synced,
// then renamed over the file, so a crash leaves the old file or the new one. A file that does
// not read is not overwritten. l.mu is held.
func (l *List) save() error {
	if l.path == "" {
		return nil
	}
	if l.broken {
		return errBroken
	}
	data, err := l.encode()
	if err != nil {
		return err
	}
	dir := filepath.Dir(l.path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(l.path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }() // Gone already after the rename.
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil { //nolint:gosec // a settings file others may read, as server.properties
		return err
	}
	if err := os.Rename(name, l.path); err != nil {
		return err
	}
	if st, err := stampOf(l.path); err == nil {
		l.stamp = st
	}
	return nil
}

// encode is the file's JSON: the entries, then the invalid ones kept as they were. l.mu is
// held.
func (l *List) encode() ([]byte, error) {
	out := make([]json.RawMessage, 0, len(l.entries)+len(l.kept))
	for _, e := range l.entries {
		b, err := json.Marshal(FileEntry{Permission: e.Level.String(), Name: e.Name, XUID: e.XUID})
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	out = append(out, l.kept...)
	data, err := json.MarshalIndent(out, "", "\t")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// stampOf is a file's stamp.
func stampOf(path string) (fileStamp, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{}, err
	}
	return fileStamp{size: fi.Size(), mod: fi.ModTime(), ok: true}, nil
}
