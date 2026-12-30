package banlist_test

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/server/banlist"
	"github.com/helix-bedrock/helix/server/iprange"
	"github.com/helix-bedrock/helix/server/playerlist"
)

// who is an identity joining.
type who struct {
	name, xuid string
	trusted    bool
}

func (w who) Name() string        { return w.name }
func (w who) XUID() string        { return w.xuid }
func (w who) Authenticated() bool { return w.trusted }

// clock is a time tests move.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newClock() *clock { return &clock{time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)} }

func TestPlayerBanByNameBindsAndFollowsRename(t *testing.T) {
	path := filepath.Join(t.TempDir(), banlist.PlayersFileName)
	c := newClock()
	l := banlist.NewPlayers(banlist.PlayersConfig{Config: banlist.Config{Path: path, Now: c.now}, Trusted: true})
	if _, err := l.Ban(who{name: "Griefer"}, banlist.Terms{Reason: "lava", Created: c.t}); err != nil {
		t.Fatal(err)
	}
	// Another account with another name is not kept out.
	if _, ok := l.Find(who{"Builder", "111", true}); ok {
		t.Fatal("a player not banned is kept out")
	}
	// The first account with the name binds the ban, in any case.
	if b, ok := l.Find(who{"griefer", "222", true}); !ok || b.XUID != "222" || b.Reason != "lava" {
		t.Fatalf("Find = %+v, %v; want the ban bound to 222", b, ok)
	}
	// Restart: the bound ban is in the file.
	l = banlist.NewPlayers(banlist.PlayersConfig{Config: banlist.Config{Path: path, Now: c.now}, Trusted: true})
	// The same account under a new name stays banned, and the label follows.
	if b, ok := l.Find(who{"NewName", "222", true}); !ok || b.Name != "NewName" {
		t.Fatalf("after a rename Find = %+v, %v", b, ok)
	}
	// Another account that took the old name is not banned.
	if _, ok := l.Find(who{"Griefer", "333", true}); ok {
		t.Fatal("a new owner of the name is kept out")
	}
	if _, err := l.Unban("newname"); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.Find(who{"NewName", "222", true}); ok {
		t.Fatal("still banned after the unban")
	}
	if _, err := l.Unban("NewName"); !errors.Is(err, banlist.ErrNotBanned) {
		t.Fatalf("second unban: %v", err)
	}
}

func TestPlayerBanOnlineKeepsTheXUID(t *testing.T) {
	c := newClock()
	l := banlist.NewPlayers(banlist.PlayersConfig{Config: banlist.Config{Now: c.now}, Trusted: true})
	if _, err := l.Ban(who{"Steve", "42", true}, banlist.Terms{}); err != nil {
		t.Fatal(err)
	}
	if replaced, err := l.Ban(who{"Steve", "42", true}, banlist.Terms{Reason: "again"}); err != nil || !replaced {
		t.Fatalf("second ban: replaced %v, %v", replaced, err)
	}
	list := l.List()
	if len(list) != 1 || list[0].XUID != "42" || list[0].Reason != "again" {
		t.Fatalf("list = %+v", list)
	}
	// An untrusted login claiming the XUID with no Xbox Live word: offline rules, by XUID too.
	if _, ok := l.Find(who{"Alex", "42", false}); !ok {
		t.Fatal("a claimed banned XUID passes")
	}
}

func TestPlayerBanOffline(t *testing.T) {
	c := newClock()
	l := banlist.NewPlayers(banlist.PlayersConfig{Config: banlist.Config{Now: c.now}})
	// Online mode off: an XUID is not trusted, the ban holds by name only and is never bound.
	if _, err := l.Ban(who{"Steve", "42", true}, banlist.Terms{}); err != nil {
		t.Fatal(err)
	}
	if l.List()[0].XUID != "" {
		t.Fatal("an XUID was kept with online mode off")
	}
	if _, ok := l.Find(who{"STEVE", "1", false}); !ok {
		t.Fatal("the banned name passes")
	}
	if l.List()[0].XUID != "" {
		t.Fatal("bound to a claimed XUID")
	}
	if _, ok := l.Find(who{"Alex", "42", false}); ok {
		t.Fatal("another name is kept out")
	}
}

func TestBanExpires(t *testing.T) {
	path := filepath.Join(t.TempDir(), banlist.PlayersFileName)
	c := newClock()
	l := banlist.NewPlayers(banlist.PlayersConfig{Config: banlist.Config{Path: path, Now: c.now}, Trusted: true})
	d, err := banlist.ParseDuration("1h30m")
	if err != nil || d != 90*time.Minute {
		t.Fatalf("ParseDuration = %v, %v", d, err)
	}
	if _, err := l.Ban(who{name: "Steve"}, banlist.Terms{Created: c.t, Expires: c.t.Add(d)}); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Hour)
	if _, ok := l.Find(who{"Steve", "1", true}); !ok {
		t.Fatal("ended too early")
	}
	c.t = c.t.Add(31 * time.Minute)
	if _, ok := l.Find(who{"Steve", "1", true}); ok {
		t.Fatal("still banned after the end")
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "Steve") {
		t.Fatalf("the ended ban stays in the file: %s, %v", data, err)
	}
}

func TestReloadReadsEditedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), banlist.PlayersFileName)
	l := banlist.NewPlayers(banlist.PlayersConfig{Config: banlist.Config{Path: path}, Trusted: true})
	if err := os.WriteFile(path, []byte(`[{"name":"Steve","reason":"by hand","created":"2026-12-30T00:00:00Z"}, {"oops":1}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	l.ReloadIfChanged()
	if list := l.List(); len(list) != 1 || list[0].Reason != "by hand" {
		t.Fatalf("after editing the file the list is %+v", list)
	}
	if err := os.WriteFile(path, []byte(`not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Reload(); err == nil {
		t.Fatal("a broken file reads")
	}
	if len(l.List()) != 1 {
		t.Fatal("a broken file lost the last good list")
	}
}

func TestDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{"30m": 30 * time.Minute, "1d12h": 36 * time.Hour, "2W": 14 * 24 * time.Hour, "45s": 45 * time.Second} {
		if got, err := banlist.ParseDuration(in); err != nil || got != want {
			t.Errorf("banlist.ParseDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
		if got := banlist.FormatDuration(want); got != strings.ToLower(in) {
			t.Errorf("banlist.FormatDuration(%v) = %q; want %q", want, got, strings.ToLower(in))
		}
	}
	for _, bad := range []string{"", "0d", "d", "5", "5x", "griefing", "1h-2m", "99999999999w"} {
		if d, err := banlist.ParseDuration(bad); err == nil {
			t.Errorf("banlist.ParseDuration(%q) = %v, want an error", bad, d)
		}
	}
}

func TestMessages(t *testing.T) {
	m := banlist.DefaultMessages()
	end := time.Date(2027, 1, 2, 3, 4, 0, 0, time.UTC)
	got := m.Text(m.Player, banlist.Terms{Reason: "lava", Expires: end})
	want := "You are banned from this server.\nReason: lava\nUntil: 2027-01-02 03:04 UTC"
	if got != want {
		t.Errorf("Text = %q; want %q", got, want)
	}
	if got := m.Text(m.Address, banlist.Terms{}); got != m.Address+"\n"+m.Forever {
		t.Errorf("Text without reason or end = %q", got)
	}
}

func TestAddressBans(t *testing.T) {
	path := filepath.Join(t.TempDir(), banlist.AddressesFileName)
	c := newClock()
	l := banlist.NewAddresses(banlist.Config{Path: path, Now: c.now})
	ban := func(s string, tm banlist.Terms) {
		t.Helper()
		p, err := iprange.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.Ban(p, tm); err != nil {
			t.Fatalf("ban %s: %v", s, err)
		}
	}
	ban("203.0.113.7", banlist.Terms{Reason: "one"})
	ban("198.51.100.0/24", banlist.Terms{Reason: "range"})
	ban("2001:db8:1::/48", banlist.Terms{Reason: "six"})
	ban("::ffff:192.0.2.9", banlist.Terms{Reason: "mapped", Expires: c.t.Add(time.Hour)})
	for addr, want := range map[string]string{
		"203.0.113.7": "one", "::ffff:203.0.113.7": "one", "198.51.100.200": "range",
		"2001:db8:1:ffff::1": "six", "192.0.2.9": "mapped", "203.0.113.8": "", "2001:db8:2::1": "",
	} {
		b, ok := l.Find(netip.MustParseAddr(addr))
		if ok != (want != "") || b.Reason != want {
			t.Errorf("Find(%s) = %q, %v; want %q", addr, b.Reason, ok, want)
		}
	}
	if list := l.List(); list[3].IP != "192.0.2.9" || list[1].IP != "198.51.100.0/24" {
		t.Errorf("the file's forms: %+v", list)
	}
	// Restart, then the hour passes.
	l = banlist.NewAddresses(banlist.Config{Path: path, Now: c.now})
	if _, ok := l.Find(netip.MustParseAddr("192.0.2.9")); !ok {
		t.Fatal("lost at the restart")
	}
	c.t = c.t.Add(time.Hour)
	if _, ok := l.Find(netip.MustParseAddr("192.0.2.9")); ok {
		t.Fatal("still banned after its end")
	}
	if _, err := l.Unban(netip.MustParsePrefix("198.51.100.0/24")); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.Find(netip.MustParseAddr("198.51.100.200")); ok {
		t.Fatal("still banned after the unban")
	}
	for _, s := range []string{"127.0.0.1", "127.5.0.0/16", "::1", "0.0.0.0/0", "::/0", "::ffff:127.0.0.1"} {
		p, _ := iprange.Parse(s)
		if _, err := l.Ban(p, banlist.Terms{}); !errors.Is(err, banlist.ErrProtected) {
			t.Errorf("ban %s: %v, want ErrProtected", s, err)
		}
	}
}

func TestAddressFindAllocatesNothing(t *testing.T) {
	l := banlist.NewAddresses(banlist.Config{})
	p, _ := iprange.Parse("198.51.100.0/24")
	if _, err := l.Ban(p, banlist.Terms{}); err != nil {
		t.Fatal(err)
	}
	a := netip.MustParseAddr("198.51.100.1")
	if n := testing.AllocsPerRun(100, func() { l.Find(a) }); n != 0 {
		t.Errorf("Find allocates %v times", n)
	}
}

func TestRanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vpn.txt")
	text := "# VPN ranges\n198.51.100.0/24\n2001:db8:5::/48 # a comment\n\nnot a range\n10.0.0.0/8\n0.0.0.0/0\n203.0.113.9\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	r := banlist.NewRanges(path, nil)
	if r.Len() != 3 {
		t.Fatalf("%d ranges, want 3", r.Len())
	}
	for addr, want := range map[string]bool{"198.51.100.3": true, "::ffff:198.51.100.3": true, "2001:db8:5::9": true, "203.0.113.9": true, "10.1.1.1": false, "8.8.8.8": false} {
		if got := r.Holds(netip.MustParseAddr(addr)); got != want {
			t.Errorf("Holds(%s) = %v", addr, got)
		}
	}
	if err := os.WriteFile(path, []byte("192.0.2.0/24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Minute)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	r.ReloadIfChanged()
	if r.Holds(netip.MustParseAddr("198.51.100.3")) || !r.Holds(netip.MustParseAddr("192.0.2.1")) {
		t.Fatal("not reloaded")
	}
	var empty *banlist.Ranges
	if empty.Holds(netip.MustParseAddr("192.0.2.1")) || banlist.NewRanges("", nil).Holds(netip.MustParseAddr("192.0.2.1")) {
		t.Fatal("no list holds an address")
	}
}

// BenchmarkRangesHolds looks up addresses in a list of 120,000 ranges read from a file.
func BenchmarkRangesHolds(b *testing.B) {
	var sb strings.Builder
	for i := range 100_000 {
		fmt.Fprintf(&sb, "%d.%d.%d.0/24\n", 20+i%100, i/100%256, i%256)
	}
	for i := range 20_000 {
		fmt.Fprintf(&sb, "2001:db8:%x::/48\n", i)
	}
	path := filepath.Join(b.TempDir(), "vpn.txt")
	if err := os.WriteFile(path, []byte(sb.String()), 0o600); err != nil {
		b.Fatal(err)
	}
	r := banlist.NewRanges(path, nil)
	if r.Len() != 120_000 {
		b.Fatalf("%d ranges", r.Len())
	}
	addrs := []netip.Addr{netip.MustParseAddr("21.0.1.5"), netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("2001:db8:10::1"), netip.MustParseAddr("2001:db9::1")}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		r.Holds(addrs[i%len(addrs)])
	}
}

func TestVPNExemptsAllowlisted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vpn.txt")
	if err := os.WriteFile(path, []byte("198.51.100.0/24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := &banlist.Lists{
		Players: banlist.NewPlayers(banlist.PlayersConfig{}), Addresses: banlist.NewAddresses(banlist.Config{}),
		VPN: banlist.NewRanges(path, nil), Messages: banlist.DefaultMessages(),
		Allowlisted: func(id playerlist.Identity) bool { return id.Name() == "Friend" },
	}
	vpn, home := netip.MustParseAddr("198.51.100.4"), netip.MustParseAddr("203.0.113.4")
	if refused, msg := l.Screen(vpn); !refused || msg != l.Messages.VPN {
		t.Fatalf("with nobody exempt a VPN address is let through: %v %q", refused, msg)
	}
	l.VPNAllowlisted = true
	if refused, _ := l.Screen(vpn); refused {
		t.Fatal("a VPN address is turned away before the allowlist was asked")
	}
	if refused, _ := l.Login(who{"Friend", "1", true}, vpn, true); refused {
		t.Fatal("an allowlisted player is kept out of the VPN")
	}
	if refused, msg := l.Login(who{"Other", "2", true}, vpn, true); !refused || msg != l.Messages.VPN {
		t.Fatalf("a player not allowlisted joins through a VPN: %v %q", refused, msg)
	}
	if refused, _ := l.Login(who{"Other", "2", true}, home, true); refused {
		t.Fatal("a player from home is kept out")
	}
	if n := testing.AllocsPerRun(100, func() { l.Screen(home) }); n != 0 {
		t.Errorf("screening an address let through allocates %v times", n)
	}
}
