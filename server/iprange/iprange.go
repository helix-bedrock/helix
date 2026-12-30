// Package iprange looks up network addresses in sets of address ranges (CIDR prefixes) fast and
// without allocating: the banned addresses and the owner's list of VPN ranges. IPv4 and IPv6 share
// one space of 128-bit addresses, IPv4 in its IPv4-mapped IPv6 form, so an IPv4-mapped IPv6
// address is the IPv4 address it maps.
//
// API: internal; the server's lists use it.
package iprange

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// mappedBits is how many leading bits of an IPv4-mapped IPv6 address are the mapping
// (::ffff:0:0/96): an IPv4 prefix of n bits is the mapped prefix of mappedBits+n.
const mappedBits = 96

// key is an address as one 128-bit number, hi its first 64 bits.
type key struct{ hi, lo uint64 }

// keyOf is a's number: IPv4 in its mapped form, any zone left out.
func keyOf(a netip.Addr) key {
	b := a.As16()
	return key{hi: be64(b[:8]), lo: be64(b[8:])}
}

// be64 is the big-endian number of 8 bytes.
func be64(b []byte) uint64 {
	var n uint64
	for _, c := range b[:8] {
		n = n<<8 | uint64(c)
	}
	return n
}

// less says k comes before o.
func (k key) less(o key) bool { return k.hi < o.hi || k.hi == o.hi && k.lo < o.lo }

// compare orders keys, for sorting and searching.
func (k key) compare(o key) int {
	if c := cmp.Compare(k.hi, o.hi); c != 0 {
		return c
	}
	return cmp.Compare(k.lo, o.lo)
}

// next is the key after k, and false when k is the last one.
func (k key) next() (key, bool) {
	if k.lo != ^uint64(0) {
		return key{k.hi, k.lo + 1}, true
	}
	if k.hi == ^uint64(0) {
		return k, false
	}
	return key{k.hi + 1, 0}, true
}

// prev is the key before k; k is not the first one.
func (k key) prev() key {
	if k.lo != 0 {
		return key{k.hi, k.lo - 1}
	}
	return key{k.hi - 1, ^uint64(0)}
}

// bounds are the first and last address of p, a valid prefix.
func bounds(p netip.Prefix) (first, last key) {
	bits := p.Bits()
	if p.Addr().Is4() {
		bits += mappedBits
	}
	first = keyOf(p.Masked().Addr())
	last = first
	// The host bits of the last address are all ones.
	switch host := 128 - bits; {
	case host >= 64:
		last.lo = ^uint64(0)
		if host > 64 {
			last.hi |= ^uint64(0) >> (128 - host)
		}
	case host > 0:
		last.lo |= ^uint64(0) >> (64 - host)
	}
	return first, last
}

// Holds says the range p holds the address a, IPv4 and its mapped form alike.
func Holds(p netip.Prefix, a netip.Addr) bool {
	if !p.IsValid() || !a.IsValid() {
		return false
	}
	first, last := bounds(p)
	k := keyOf(a)
	return !k.less(first) && !last.less(k)
}

// ErrZone is why an address with a zone (fe80::1%eth0) is not a range: a zone names a link of
// this machine, which the address of a player never has.
var ErrZone = errors.New("an address with a zone is not a range")

// Parse reads an address (one address is the range of only it) or a range in CIDR form, IPv4 or
// IPv6, and returns it as Canonical does.
func Parse(s string) (netip.Prefix, error) {
	s = strings.TrimSpace(s)
	var p netip.Prefix
	var err error
	if strings.Contains(s, "/") {
		p, err = netip.ParsePrefix(s)
	} else {
		var a netip.Addr
		if a, err = netip.ParseAddr(s); err == nil {
			if a.Zone() != "" {
				return netip.Prefix{}, ErrZone
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
	}
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("%q is not an address or a range of addresses: %w", s, err)
	}
	return Canonical(p), nil
}

// Canonical is p with its host bits cleared, and an IPv4-mapped range of IPv4 addresses written as
// the IPv4 range, so one range has one form.
func Canonical(p netip.Prefix) netip.Prefix {
	a, bits := p.Addr(), p.Bits()
	if a.Is4In6() && bits >= mappedBits {
		p = netip.PrefixFrom(a.Unmap(), bits-mappedBits)
	}
	return p.Masked()
}

// AddrOf is a as the lists keep and compare it: IPv4 for an IPv4-mapped address, no zone.
func AddrOf(a netip.Addr) netip.Addr { return a.Unmap().WithZone("") }

// Single is the range of only a.
func Single(a netip.Addr) netip.Prefix {
	a = AddrOf(a)
	return netip.PrefixFrom(a, a.BitLen())
}

// Range is one range of a table and its value.
type Range[V comparable] struct {
	// Prefix is the range.
	Prefix netip.Prefix
	// Value is what an address in it looks up to.
	Value V
}

// Table maps address ranges to values. Where ranges overlap the narrowest that holds an address
// wins, and of two equal ranges the first. Built once, it is safe for any number of goroutines and a
// lookup allocates nothing: one binary search.
type Table[V comparable] struct {
	// first and last are the addresses each piece starts and ends at, the pieces in order and
	// apart; values are what they look up to.
	first, last []key
	values      []V
}

// span is one range as numbers, for building.
type span[V comparable] struct {
	first, last key
	value       V
}

// Build is the table of ranges. Invalid prefixes are left out.
func Build[V comparable](ranges []Range[V]) *Table[V] {
	spans := make([]span[V], 0, len(ranges))
	for _, r := range ranges {
		if r.Prefix.IsValid() {
			first, last := bounds(r.Prefix)
			spans = append(spans, span[V]{first, last, r.Value})
		}
	}
	// Ranges are apart or one holds the other: in order of start, wider first, each holds the
	// ones after it up to its end. Stable, so of equal ranges the first stays in front.
	slices.SortStableFunc(spans, func(a, b span[V]) int {
		return cmp.Or(a.first.compare(b.first), b.last.compare(a.last))
	})
	t := &Table[V]{}
	t.cut(spans)
	return t
}

// cut fills t with the pieces of spans, sorted: a stack holds the ranges that hold the point
// reached, and each piece goes to the narrowest of them.
func (t *Table[V]) cut(spans []span[V]) {
	var open []span[V]
	var at key    // The first address not yet in a piece.
	done := false // at went past the last address.
	// close ends the innermost open range: its rest up to its end is a piece.
	closeTop := func() {
		top := open[len(open)-1]
		open = open[:len(open)-1]
		if !done && !top.last.less(at) {
			t.add(at, top.last, top.value)
			at, done = nextOr(top.last)
		}
	}
	for _, s := range spans {
		for len(open) > 0 && open[len(open)-1].last.less(s.first) {
			closeTop()
		}
		if len(open) > 0 {
			top := open[len(open)-1]
			if top.first == s.first && top.last == s.last {
				continue // The same range again: the first one wins.
			}
			if at.less(s.first) {
				t.add(at, s.first.prev(), top.value)
			}
		}
		at, done = s.first, false
		open = append(open, s)
	}
	for len(open) > 0 {
		closeTop()
	}
}

// nextOr is the key after k, and whether k was the last one.
func nextOr(k key) (key, bool) {
	n, ok := k.next()
	return n, !ok
}

// add appends the piece first..last, joined to the one before when that ends just before it with
// the same value.
func (t *Table[V]) add(first, last key, v V) {
	if n := len(t.last); n > 0 && t.values[n-1] == v {
		if after, ok := t.last[n-1].next(); ok && after == first {
			t.last[n-1] = last
			return
		}
	}
	t.first, t.last, t.values = append(t.first, first), append(t.last, last), append(t.values, v)
}

// Lookup is the value of the narrowest range that holds a, and whether one does. It allocates
// nothing. A nil table holds nothing.
func (t *Table[V]) Lookup(a netip.Addr) (v V, ok bool) {
	if t == nil || !a.IsValid() {
		return v, false
	}
	k := keyOf(a)
	// The last piece that starts at or before k.
	lo, hi := 0, len(t.first)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if k.less(t.first[mid]) {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	if lo == 0 || t.last[lo-1].less(k) {
		return v, false
	}
	return t.values[lo-1], true
}

// Pieces is how many pieces apart the table keeps: at most twice its ranges, one when they all
// join into one.
func (t *Table[V]) Pieces() int {
	if t == nil {
		return 0
	}
	return len(t.first)
}
