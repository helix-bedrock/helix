package vanilla_test

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/protocol/login"
)

// banWorld is a server bots join from addresses of their own.
type banWorld struct {
	t   *testing.T
	ctx context.Context
	w   *sim.World
	lat sim.Latencies
}

// startBans starts a server for the ban tests.
func startBans(t *testing.T) *banWorld {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	t.Cleanup(cancel)
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return &banWorld{t: t, ctx: ctx, w: w}
}

// join has the player name join from addr: the bot, or the error that kept it out.
func (b *banWorld) join(name, addr string) (*sim.Bot, error) {
	id := login.IdentityData{Identity: uuid.NewString(), DisplayName: name}
	return sim.JoinFrom(b.ctx, b.w.Memory, netip.MustParseAddr(addr), id, id.Identity, 1, &b.lat)
}

// in has the player join and fails when it is kept out.
func (b *banWorld) in(name, addr string) *sim.Bot {
	b.t.Helper()
	bot, err := b.join(name, addr)
	if err != nil {
		b.t.Fatalf("%s from %s kept out: %v", name, addr, err)
	}
	return bot
}

// out checks the player is kept out, told every one of words.
func (b *banWorld) out(name, addr string, words ...string) {
	b.t.Helper()
	bot, err := b.join(name, addr)
	if err == nil {
		_ = bot.Close()
		b.t.Fatalf("%s from %s joined", name, addr)
	}
	for _, w := range words {
		if !strings.Contains(err.Error(), w) {
			b.t.Errorf("%s from %s was told %q, without %q", name, addr, err, w)
		}
	}
}

// run runs a console command and returns what it said, failing on a failure unless fails.
func (b *banWorld) run(line string, fails bool) string {
	b.t.Helper()
	o := b.w.Server.RunCommandAndWait(line)
	if o == nil {
		b.t.Fatalf("/%s did not run", line)
	}
	text := said(o)
	if o.Failed() != fails {
		b.t.Fatalf("/%s failed %v, want %v: %s", line, o.Failed(), fails, text)
	}
	return text
}

// said is an output's lines, keys with their parameters.
func said(o *command.Output) string {
	msgs := o.Messages()
	lines := make([]string, 0, len(msgs))
	for _, m := range msgs {
		lines = append(lines, strings.Join(append([]string{m.Text}, m.Params...), " "))
	}
	return strings.Join(lines, "\n")
}

// gone waits until nobody of names is online.
func (b *banWorld) gone(names ...string) {
	b.t.Helper()
	for end := time.Now().Add(testwait.Limit); ; time.Sleep(10 * time.Millisecond) {
		online := false
		for _, p := range b.w.Host.Online() {
			for _, n := range names {
				online = online || p.Name() == n
			}
		}
		if !online {
			return
		}
		if time.Now().After(end) {
			b.t.Fatalf("%v still online", names)
		}
	}
}

// TestBanPlayer bans a player online, who is kicked and kept out, and a name of nobody online.
func TestBanPlayer(t *testing.T) {
	t.Parallel()
	b := startBans(t)
	b.in("Griefer", "203.0.113.7")
	if s := b.run("ban Griefer 1h lava everywhere", false); !strings.Contains(s, messagekey.CommandsBanSuccess+" Griefer") || !strings.Contains(s, "Reason: lava everywhere") {
		t.Fatalf("/ban said %q", s)
	}
	b.gone("Griefer")
	b.out("griefer", "198.51.100.1", "You are banned", "Reason: lava everywhere", "Until: ")
	if s := b.run("banlist", false); !strings.Contains(s, messagekey.CommandsBanlistPlayers+" 1") || !strings.Contains(s, "Griefer") {
		t.Fatalf("/banlist said %q", s)
	}
	// A name of nobody online, with a reason only: the first word is no length.
	b.run("ban Ghost griefing again", false)
	b.out("Ghost", "198.51.100.2", "Reason: griefing again", "does not end")
	b.run("unban griefer", false)
	b.run("unban Griefer", true)
	b.in("Griefer", "203.0.113.7")
	b.run("ban @a[name=Nobody]", true)
}

// TestBanAddress bans addresses and ranges of both families, and an online player's address with
// its account.
func TestBanAddress(t *testing.T) {
	t.Parallel()
	b := startBans(t)
	b.in("Alex", "198.51.100.20")
	if s := b.run("ipban 198.51.100.0/24 1d proxy", false); !strings.Contains(s, messagekey.CommandsBanipSuccessPlayers+" 198.51.100.0/24 Alex") {
		t.Fatalf("/ipban said %q", s)
	}
	b.gone("Alex")
	b.out("Other", "198.51.100.99", "Your address is banned", "Reason: proxy")
	b.out("Other", "::ffff:198.51.100.99", "Your address is banned")
	b.in("Other", "198.51.101.1")

	b.run("ipban 2001:db8:7::/48", false)
	b.out("Six", "2001:db8:7:1::5", "Your address is banned")
	b.in("Six", "2001:db8:8::5")

	// An online player's address, and with "account" its account too.
	b.in("Steve", "192.0.2.10")
	if s := b.run("ipban Steve account", false); !strings.Contains(s, messagekey.CommandsBanipSuccessPlayers+" 192.0.2.10 Steve") || !strings.Contains(s, messagekey.CommandsBanSuccess+" Steve") {
		t.Fatalf("/ipban account said %q", s)
	}
	b.gone("Steve")
	b.out("Steve", "203.0.113.50", "You are banned")
	b.run("unban Steve", false)
	b.out("Steve", "192.0.2.10", "Your address is banned")

	// Never this machine, nor everything.
	for _, line := range []string{"ipban 127.0.0.1", "ipban ::1", "ipban 0.0.0.0/0", "ipban ::/0", "ipban nobody-online"} {
		b.run(line, true)
	}
	if s := b.run("banlist ips", false); !strings.Contains(s, messagekey.CommandsBanlistIps+" 3") {
		t.Fatalf("/banlist ips said %q", s)
	}
	b.run("unbanip 198.51.100.0/24", false)
	b.run("unbanip 198.51.100.0/24", true)
	b.run("unbanip not-an-address", true)
	b.in("Back", "198.51.100.99")
}
