// Package banlist is Helix's own bans; BDS has none. Two lists, each in its own JSON file in the
// server folder, kept as the allowlist is (package playerlist): banned-players.json, the players
// kept out by Xbox user ID (XUID) or by name, and banned-ips.json, the addresses and ranges of
// addresses kept out. A third, the owner's list of VPN ranges, is a plain text file (Ranges).
//
// A ban may end: an entry whose time is up is left out at once, and taken out of the file at the
// next save or reload.
//
// API: internal; the server and its commands use it.
package banlist

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/helix-bedrock/helix/server/playerlist"
)

// Terms are what every ban says besides who it is for.
type Terms struct {
	// Reason is what the player is told; may be empty.
	Reason string `json:"reason,omitempty"`
	// Created is when the ban was made.
	Created time.Time `json:"created"`
	// Expires is when it ends; zero for never.
	Expires time.Time `json:"expires,omitzero"`
	// Source is who made it: a player's name, or the console.
	Source string `json:"source,omitempty"`
}

// Over says the ban has ended at now.
func (t Terms) Over(now time.Time) bool { return !t.Expires.IsZero() && !now.Before(t.Expires) }

// TimeLayout is how a ban's end is written to players and operators: in UTC, to the minute.
const TimeLayout = "2006-01-02 15:04 UTC"

// Messages are what a player kept out is shown. Owners may change them (server settings).
type Messages struct {
	// Player is the first line for a banned player, Address for a banned address and VPN for an
	// address of the VPN list.
	Player, Address, VPN string
	// Reason is the line with the ban's reason, its %s the reason; left out without one.
	Reason string
	// Until is the line with the ban's end, its %s the time; Forever when it never ends.
	Until, Forever string
}

// DefaultMessages are Helix's words.
func DefaultMessages() Messages {
	return Messages{
		Player:  "You are banned from this server.",
		Address: "Your address is banned from this server.",
		VPN:     "Connections through a VPN or proxy are not allowed on this server.",
		Reason:  "Reason: %s",
		Until:   "Until: %s",
		Forever: "This ban does not end.",
	}
}

// Text is what a player kept out by a ban with these terms is shown, head the first line.
func (m Messages) Text(head string, t Terms) string {
	return strings.Join(append([]string{head}, m.Lines(t)...), "\n")
}

// Lines are the lines of a ban's terms: its reason, when it has one, and its end.
func (m Messages) Lines(t Terms) []string {
	var lines []string
	if t.Reason != "" {
		lines = append(lines, fmt.Sprintf(m.Reason, t.Reason))
	}
	if t.Expires.IsZero() {
		return append(lines, m.Forever)
	}
	return append(lines, fmt.Sprintf(m.Until, t.Expires.UTC().Format(TimeLayout)))
}

// durationUnits are the units a ban's length is written in, by their letter.
var durationUnits = map[byte]time.Duration{
	's': time.Second, 'm': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour, 'w': 7 * 24 * time.Hour,
}

// ErrDuration is why a length of a ban does not read.
var ErrDuration = errors.New("a length is numbers each with a unit: s, m, h, d or w, such as 1d12h")

// ParseDuration reads the length of a ban: numbers each followed by a unit, s, m, h, d (days) or
// w (weeks), such as 30m, 1d12h or 2w. It is more than zero.
func ParseDuration(s string) (time.Duration, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	var total time.Duration
	for s != "" {
		i := strings.IndexFunc(s, func(r rune) bool { return !unicode.IsDigit(r) })
		if i <= 0 {
			return 0, ErrDuration
		}
		unit, ok := durationUnits[s[i]]
		n, err := strconv.ParseInt(s[:i], 10, 64)
		if !ok || err != nil || n > int64(maxDuration/unit) {
			return 0, ErrDuration
		}
		if total += time.Duration(n) * unit; total > maxDuration {
			return 0, ErrDuration
		}
		s = s[i+1:]
	}
	if total <= 0 {
		return 0, ErrDuration
	}
	return total, nil
}

// maxDuration is the longest ban with an end: a hundred years. Longer is one that never ends.
const maxDuration = 100 * 365 * 24 * time.Hour

// FormatDuration writes d as ParseDuration reads it, largest units first: 1d12h.
func FormatDuration(d time.Duration) string {
	units := []byte{'w', 'd', 'h', 'm', 's'}
	var b strings.Builder
	for _, u := range units {
		if n := d / durationUnits[u]; n > 0 {
			b.WriteString(strconv.FormatInt(int64(n), 10))
			b.WriteByte(u)
			d -= n * durationUnits[u]
		}
	}
	return cmp.Or(b.String(), "0s")
}

// Config configures the ban lists.
type Config struct {
	// Path is the file the list is kept in. Empty keeps it in memory only.
	Path string
	// Log receives the list's warnings. Nil means slog.Default().
	Log *slog.Logger
	// Now is the time; nil means time.Now. For tests.
	Now func() time.Time
}

// now is the time by c.Now.
func (c Config) now() func() time.Time {
	if c.Now == nil {
		return time.Now
	}
	return c.Now
}

// ErrNotBanned is why an unban found nothing.
var ErrNotBanned = errors.New("banlist: not banned")

// book is the part both ban lists share: the entries, their file and their ends. Safe from any
// goroutine.
type book[E any] struct {
	// mu guards store, and binding entries to players.
	mu    sync.Mutex
	store playerlist.Store[E]
	// terms are an entry's terms.
	terms func(*E) *Terms
	now   func() time.Time
	// changed is called with mu held after the entries changed, read or not.
	changed func()
}

// open reads the file for the first time.
func (b *book[E]) open() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.store.Open()
	b.pruneAndSave()
	b.changed()
}

// pruneAndSave takes out the bans that ended and saves the list when there were any. b.mu is held.
func (b *book[E]) pruneAndSave() {
	now := b.now()
	n := len(b.store.Entries)
	b.store.Entries = slices.DeleteFunc(b.store.Entries, func(e E) bool { return b.terms(&e).Over(now) })
	if len(b.store.Entries) != n {
		b.store.SaveLogged()
	}
}

// put adds e, or puts it in place of the entry same finds, and saves; replaced says it was there.
func (b *book[E]) put(e E, same func(E) bool) (replaced bool, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneAndSave()
	if i := slices.IndexFunc(b.store.Entries, same); i >= 0 {
		b.store.Entries[i], replaced = e, true
	} else {
		b.store.Entries = append(b.store.Entries, e)
	}
	b.changed()
	return replaced, b.store.Save()
}

// remove takes out the entry match finds and saves; ErrNotBanned when there is none.
func (b *book[E]) remove(match func(E) bool) (E, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneAndSave()
	i := slices.IndexFunc(b.store.Entries, match)
	if i < 0 {
		var zero E
		return zero, ErrNotBanned
	}
	e := b.store.Entries[i]
	b.store.Entries = slices.Delete(b.store.Entries, i, i+1)
	b.changed()
	return e, b.store.Save()
}

// list is a copy of the bans that hold, in the file's order.
func (b *book[E]) list() []E {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneAndSave()
	return slices.Clone(b.store.Entries)
}

// Reload reads the file again. When it cannot be read that is logged and returned, and the last
// good list stays.
func (b *book[E]) Reload() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reload()
}

// reload is Reload with b.mu held.
func (b *book[E]) reload() error {
	err := b.store.Load()
	if err != nil {
		b.store.Log.Error("Cannot read the "+b.store.Name+"; keeping the last good one", "file", b.store.Path, "err", err)
	}
	b.pruneAndSave()
	b.changed()
	return err
}

// ReloadIfChanged reloads the file when it changed since it was last read or written, and takes
// out the bans that ended: one stat, cheap to call every few seconds.
func (b *book[E]) ReloadIfChanged() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.store.Changed() {
		_ = b.reload() // reload logs it.
		return
	}
	n := len(b.store.Entries)
	b.pruneAndSave()
	if len(b.store.Entries) != n {
		b.changed()
	}
}

// Lists are the server's ban lists together, and what they tell the players they keep out. Safe
// from any goroutine.
type Lists struct {
	// Players are the banned players.
	Players *Players
	// Addresses are the banned addresses.
	Addresses *Addresses
	// VPN is the owner's list of VPN and proxy ranges; it holds nothing when the owner set none.
	VPN *Ranges
	// Downloaded are the lists of VPN ranges the owner named on the web (Download); they hold
	// nothing when the owner named none.
	Downloaded *Ranges
	// VPNAllowlisted lets the players the allowlist names join through a VPN.
	VPNAllowlisted bool
	// Allowlisted says the allowlist names a player joining; nil names nobody.
	Allowlisted func(playerlist.Identity) bool
	// Messages are what players kept out are shown.
	Messages Messages
}

// Screen says whether a connection from addr is turned away before any of its login is read, and
// what it is told: a banned address, or one of the VPN list when no player is exempt from it. It
// allocates nothing for an address let through.
func (l *Lists) Screen(addr netip.Addr) (refused bool, message string) {
	if b, ok := l.Addresses.Find(addr); ok {
		return true, l.Messages.Text(l.Messages.Address, b.Terms)
	}
	if !l.VPNAllowlisted && l.vpn(addr) {
		return true, l.Messages.VPN
	}
	return false, ""
}

// Login says whether a player whose identity was read is kept out, and what it is told: a banned
// player, or one through a VPN the allowlist does not name when those are exempt. hasAddr is false
// for a player with no address of its own (network.PlayerAddr).
func (l *Lists) Login(id playerlist.Identity, addr netip.Addr, hasAddr bool) (refused bool, message string) {
	if b, ok := l.Players.Find(id); ok {
		return true, l.Messages.Text(l.Messages.Player, b.Terms)
	}
	if l.VPNAllowlisted && hasAddr && l.vpn(addr) && (l.Allowlisted == nil || !l.Allowlisted(id)) {
		return true, l.Messages.VPN
	}
	return false, ""
}

// Reload reads all three files again; the error joins those of the files that do not read, each
// of which keeps its last good list.
func (l *Lists) Reload() error {
	return errors.Join(l.Players.Reload(), l.Addresses.Reload(), l.VPN.Reload(), l.Downloaded.Reload())
}

// ReloadIfChanged reloads the files that changed and takes out the bans that ended: a few stats,
// cheap to call every few seconds.
func (l *Lists) ReloadIfChanged() {
	l.Players.ReloadIfChanged()
	l.Addresses.ReloadIfChanged()
	l.VPN.ReloadIfChanged()
	l.Downloaded.ReloadIfChanged()
}

// vpn says the owner's list or a downloaded one holds addr.
func (l *Lists) vpn(addr netip.Addr) bool { return l.VPN.Holds(addr) || l.Downloaded.Holds(addr) }
