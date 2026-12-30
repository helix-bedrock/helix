package banlist

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"sync/atomic"

	"github.com/helix-bedrock/helix/server/iprange"
	"github.com/helix-bedrock/helix/server/playerlist"
)

// AddressesFileName is the banned addresses' file name in the server folder.
const AddressesFileName = "banned-ips.json"

// Address is one banned address or range of addresses, as the file writes it.
type Address struct {
	// IP is the address, or the range in CIDR form: 203.0.113.7, 203.0.113.0/24, 2001:db8::/48.
	IP string `json:"ip"`
	Terms
	// prefix is IP read.
	prefix netip.Prefix
}

// Prefix is the range the ban holds for.
func (a Address) Prefix() netip.Prefix { return a.prefix }

// AddressOf is the ban of p, IP written in its one form: an address alone without its length.
func AddressOf(p netip.Prefix, t Terms) Address {
	p = iprange.Canonical(p)
	ip := p.String()
	if p.IsSingleIP() {
		ip = p.Addr().String()
	}
	return Address{IP: ip, Terms: t, prefix: p}
}

// Addresses is the list of banned addresses. A lookup takes no lock and allocates nothing, so it
// can run for every connection before any of its login is read.
type Addresses struct {
	book[Address]
	// table is the list as looked up: each range's index in entries.
	table atomic.Pointer[addressTable]
}

// addressTable is the list at one time, for lookups.
type addressTable struct {
	ranges  *iprange.Table[int]
	entries []Address
}

// NewAddresses opens the list at c.Path. A missing file is an empty list and is written; one that
// cannot be read is logged and bans nothing until it reads.
func NewAddresses(c Config) *Addresses {
	l := &Addresses{}
	l.book = book[Address]{
		store: playerlist.Store[Address]{
			Path: c.Path, Name: "list of banned addresses", Log: cmp.Or(c.Log, slog.Default()), Decode: decodeAddress,
			Encode: func(a Address) any { return a },
			Same:   func(a, b Address) bool { return a.prefix == b.prefix },
		},
		terms: func(a *Address) *Terms { return &a.Terms }, now: c.now(), changed: l.rebuild,
	}
	l.open()
	return l
}

// decodeAddress reads one entry of the file.
func decodeAddress(r json.RawMessage) (Address, error) {
	var a Address
	if err := json.Unmarshal(r, &a); err != nil {
		return Address{}, fmt.Errorf("not an entry: %w", err)
	}
	p, err := iprange.Parse(a.IP)
	if err != nil {
		return Address{}, err
	}
	return AddressOf(p, a.Terms), nil
}

// rebuild makes the lookup table of the entries. l.mu is held.
func (l *Addresses) rebuild() {
	// A copy: the store's entries change in place, under readers of the table.
	entries := slices.Clone(l.store.Entries)
	ranges := make([]iprange.Range[int], len(entries))
	for i, e := range entries {
		ranges[i] = iprange.Range[int]{Prefix: e.prefix, Value: i}
	}
	l.table.Store(&addressTable{ranges: iprange.Build(ranges), entries: entries})
}

// ErrProtected is why a range is not banned: it holds the loopback address, this machine's own,
// which the console's tools and local proxies come from.
var ErrProtected = errors.New("banlist: the range holds the loopback address")

// loopbacks are one loopback address of each family: a range that holds a loopback address
// and is not inside the loopback range holds one of these.
var loopbacks = []netip.Addr{netip.AddrFrom4([4]byte{127, 0, 0, 1}), netip.IPv6Loopback()}

// Protected says the range p holds a loopback address.
func Protected(p netip.Prefix) bool {
	if iprange.AddrOf(p.Addr()).IsLoopback() {
		return true
	}
	for _, a := range loopbacks {
		if iprange.Holds(p, a) {
			return true
		}
	}
	return false
}

// Ban bans the range p and saves the list. A range banned already gets the new terms (replaced).
// A range that holds the loopback address is refused (ErrProtected).
func (l *Addresses) Ban(p netip.Prefix, t Terms) (replaced bool, err error) {
	if !p.IsValid() {
		return false, errors.New("banlist: not a range")
	}
	a := AddressOf(p, t)
	if Protected(a.prefix) {
		return false, ErrProtected
	}
	return l.put(a, func(e Address) bool { return e.prefix == a.prefix })
}

// Unban lifts the ban of exactly the range p and saves the list. ErrNotBanned when there is none.
func (l *Addresses) Unban(p netip.Prefix) (Address, error) {
	p = iprange.Canonical(p)
	return l.remove(func(e Address) bool { return e.prefix == p })
}

// List is a copy of the bans that hold, in the file's order.
func (l *Addresses) List() []Address { return l.list() }

// Find is the ban of the narrowest banned range that holds addr, if one holds now. It takes no lock
// and allocates nothing.
func (l *Addresses) Find(addr netip.Addr) (Address, bool) {
	t := l.table.Load()
	if t == nil {
		return Address{}, false
	}
	i, ok := t.ranges.Lookup(addr)
	if !ok || t.entries[i].Over(l.now()) {
		return Address{}, false
	}
	return t.entries[i], true
}
