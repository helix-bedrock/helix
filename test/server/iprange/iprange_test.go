package iprange_test

import (
	"math/rand/v2"
	"net"
	"net/netip"
	"testing"

	"github.com/helix-bedrock/helix/server/iprange"
)

func TestParse(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"1.2.3.4", "1.2.3.4/32"},
		{" 10.1.2.3/8 ", "10.0.0.0/8"},
		{"::ffff:1.2.3.4", "1.2.3.4/32"},
		{"::ffff:1.2.3.0/120", "1.2.3.0/24"},
		{"2001:db8::1/32", "2001:db8::/32"},
		{"2001:db8::1", "2001:db8::1/128"},
		{"::ffff:0:0/95", "::fffe:0:0/95"},
	} {
		got, err := iprange.Parse(c.in)
		if err != nil || got.String() != c.want {
			t.Errorf("iprange.Parse(%q) = %v, %v; want %s", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "1.2.3", "1.2.3.4/33", "fe80::1%eth0", "player"} {
		if p, err := iprange.Parse(bad); err == nil {
			t.Errorf("iprange.Parse(%q) = %v, want an error", bad, p)
		}
	}
}

func TestHoldsMapped(t *testing.T) {
	p := netip.MustParsePrefix("1.2.3.0/24")
	for _, a := range []string{"1.2.3.9", "::ffff:1.2.3.9"} {
		if !iprange.Holds(p, netip.MustParseAddr(a)) {
			t.Errorf("%v does not hold %s", p, a)
		}
	}
	all4 := netip.MustParsePrefix("::ffff:0:0/96")
	if !iprange.Holds(all4, netip.MustParseAddr("8.8.8.8")) {
		t.Error("the mapped range of every IPv4 address does not hold 8.8.8.8")
	}
	if iprange.Holds(p, netip.MustParseAddr("1.2.4.0")) || iprange.Holds(p, netip.MustParseAddr("2001:db8::1")) {
		t.Error("holds an address outside it")
	}
}

func TestTableNarrowestWins(t *testing.T) {
	tab := iprange.Build([]iprange.Range[int]{
		{Prefix: netip.MustParsePrefix("10.0.0.0/8"), Value: 1},
		{Prefix: netip.MustParsePrefix("10.1.0.0/16"), Value: 2},
		{Prefix: netip.MustParsePrefix("10.1.0.0/16"), Value: 3}, // the same again: the first wins
		{Prefix: netip.MustParsePrefix("10.1.2.3/32"), Value: 4},
		{Prefix: netip.MustParsePrefix("::/0"), Value: 5},
		{Prefix: netip.MustParsePrefix("2001:db8::/32"), Value: 6},
	})
	for _, c := range []struct {
		addr string
		want int
	}{
		{"10.9.9.9", 1}, {"10.1.9.9", 2}, {"10.1.2.3", 4}, {"::ffff:10.1.2.3", 4}, {"10.1.2.4", 2},
		{"11.0.0.0", 5}, {"2001:db8::5", 6}, {"ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", 5}, {"::", 5},
	} {
		if v, ok := tab.Lookup(netip.MustParseAddr(c.addr)); !ok || v != c.want {
			t.Errorf("Lookup(%s) = %d, %v; want %d", c.addr, v, ok, c.want)
		}
	}
	if _, ok := (*iprange.Table[int])(nil).Lookup(netip.MustParseAddr("1.1.1.1")); ok {
		t.Error("a nil table holds an address")
	}
}

// TestTableMatchesScan builds tables of random nested ranges and checks every lookup against a scan
// of the ranges for the narrowest that holds the address.
func TestTableMatchesScan(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for round := range 50 {
		const count = 40
		ranges := make([]iprange.Range[int], 0, count)
		for i := range count {
			ranges = append(ranges, iprange.Range[int]{Prefix: randomPrefix(r), Value: i})
		}
		tab := iprange.Build(ranges)
		for range 2000 {
			a := randomNear(r, ranges)
			got, ok := tab.Lookup(a)
			want, wantOK := scan(ranges, a)
			if ok != wantOK || ok && got != want {
				t.Fatalf("round %d: Lookup(%v) = %d, %v; the scan says %d, %v", round, a, got, ok, want, wantOK)
			}
		}
	}
}

// scan is the narrowest range of ranges that holds a, the first of equal ones.
func scan(ranges []iprange.Range[int], a netip.Addr) (int, bool) {
	best, bits := -1, -1
	for _, rg := range ranges {
		// Bits in the one 128-bit space: an IPv4 range's bits follow the mapping's.
		b := rg.Prefix.Bits() + net.IPv6len*8 - rg.Prefix.Addr().BitLen()
		if iprange.Holds(rg.Prefix, a) && b > bits {
			best, bits = rg.Value, b
		}
	}
	return best, best >= 0
}

// randomPrefix is a range in a small space, so ranges nest often: IPv4 under 10/8 or IPv6 under
// 2001:db8::/112.
func randomPrefix(r *rand.Rand) netip.Prefix {
	if r.IntN(2) == 0 {
		a := netip.AddrFrom4([4]byte{10, 0, byte(r.IntN(4)), byte(r.IntN(256))})
		return netip.PrefixFrom(a, 14+r.IntN(19)).Masked()
	}
	b := netip.MustParseAddr("2001:db8::").As16()
	b[14], b[15] = byte(r.IntN(4)), byte(r.IntN(256))
	return netip.PrefixFrom(netip.AddrFrom16(b), 110+r.IntN(19)).Masked()
}

// randomNear is an address in or next to one of the ranges.
func randomNear(r *rand.Rand, ranges []iprange.Range[int]) netip.Addr {
	a := ranges[r.IntN(len(ranges))].Prefix.Addr()
	for range r.IntN(300) {
		if r.IntN(2) == 0 {
			a = a.Next()
		} else if p := a.Prev(); p.IsValid() {
			a = p
		}
	}
	if a.Is4() && r.IntN(3) == 0 {
		return netip.AddrFrom16(a.As16()) // the mapped form
	}
	return a
}

// BenchmarkLookup looks up addresses in a table of over 100,000 ranges.
func BenchmarkLookup(b *testing.B) {
	r := rand.New(rand.NewPCG(3, 4))
	ranges := make([]iprange.Range[struct{}], 0, 120_000)
	for range 100_000 {
		a := netip.AddrFrom4([4]byte{byte(r.IntN(224)), byte(r.IntN(256)), byte(r.IntN(256)), 0})
		ranges = append(ranges, iprange.Range[struct{}]{Prefix: netip.PrefixFrom(a, 16+r.IntN(9)).Masked()})
	}
	for range 20_000 {
		b := [16]byte{0x20, 0x01, byte(r.IntN(256)), byte(r.IntN(256)), byte(r.IntN(256))}
		ranges = append(ranges, iprange.Range[struct{}]{Prefix: netip.PrefixFrom(netip.AddrFrom16(b), 32+r.IntN(17)).Masked()})
	}
	tab := iprange.Build(ranges)
	addrs := make([]netip.Addr, 1024)
	for i := range addrs {
		addrs[i] = netip.AddrFrom4([4]byte{byte(r.IntN(256)), byte(r.IntN(256)), byte(r.IntN(256)), byte(r.IntN(256))})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		tab.Lookup(addrs[i%len(addrs)])
	}
}

func TestLookupAllocatesNothing(t *testing.T) {
	tab := iprange.Build([]iprange.Range[struct{}]{{Prefix: netip.MustParsePrefix("10.0.0.0/8")}})
	a := netip.MustParseAddr("10.1.2.3")
	if n := testing.AllocsPerRun(100, func() { tab.Lookup(a) }); n != 0 {
		t.Errorf("a lookup allocates %v times", n)
	}
}
