package sim_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
)

// joinQuitPlugin records who joins and leaves, and changes or hides some players' messages.
type joinQuitPlugin struct {
	helix.Plugin
	mu           sync.Mutex
	joined, left []string
}

func (*joinQuitPlugin) Info() helix.Info {
	return helix.Info{Name: "Greeter", Description: "Says who comes and goes."}
}

func (p *joinQuitPlugin) Setup(s *helix.Setup) error {
	if err := player.OnJoin(s.Player, func(e *player.JoinEvent) {
		p.mu.Lock()
		p.joined = append(p.joined, e.Player.Name())
		p.mu.Unlock()
		switch e.Player.Name() {
		case "custom":
			e.Message, e.Params = "custom.welcome", []string{"hi", e.Player.Name()}
		case "silent":
			e.Message = ""
		}
	}, player.Normal); err != nil {
		return err
	}
	return player.OnQuit(s.Player, func(e *player.QuitEvent) {
		p.mu.Lock()
		p.left = append(p.left, e.Player.Name())
		p.mu.Unlock()
		if e.Player.Name() == "silent" {
			e.Message = ""
		}
	}, player.Normal)
}

func (p *joinQuitPlugin) seen() (joined, left []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.joined), slices.Clone(p.left)
}

// texts are the messages a bot was sent, as "key|param|param...".
func texts(b *sim.Bot) []string {
	var out []string
	for _, t := range b.Texts() {
		if t.TextType != packet.TextTypeTranslation || !t.NeedsTranslation {
			continue
		}
		s := t.Message
		for _, p := range t.Parameters {
			s += "|" + p
		}
		out = append(out, s)
	}
	return out
}

// Players are told, as BDS tells them, when someone joins or leaves; a plugin hears of each
// and can change or hide the message.
func TestJoinQuit(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	p := &joinQuitPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{p}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	join := func(name string) *sim.Bot {
		t.Helper()
		b, err := sim.NewBot(ctx, w.Memory, name, 1, &lat)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	has := func(b *sim.Bot, msg string) func() bool {
		return func() bool { return slices.Contains(texts(b), msg) }
	}

	alpha := join("alpha")
	defer func() { _ = alpha.Close() }()
	bravo := join("bravo")
	eventually(t, "alpha told bravo joined", has(alpha, player.JoinMessage+"|bravo"))

	custom := join("custom")
	defer func() { _ = custom.Close() }()
	eventually(t, "the changed message", has(alpha, "custom.welcome|hi|custom"))
	eventually(t, "bravo sees the changed message too", has(bravo, "custom.welcome|hi|custom"))

	silent := join("silent")
	eventually(t, "the plugin to hear of silent", func() bool { j, _ := p.seen(); return slices.Contains(j, "silent") })

	if err := bravo.Close(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "alpha told bravo left", has(alpha, player.QuitMessage+"|bravo"))
	eventually(t, "custom told bravo left", has(custom, player.QuitMessage+"|bravo"))

	if err := silent.Close(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the plugin to hear silent leave", func() bool { _, l := p.seen(); return slices.Contains(l, "silent") })
	// Let anything about silent that was wrongly sent arrive before looking.
	time.Sleep(300 * time.Millisecond)

	joined, left := p.seen()
	if want := []string{"alpha", "bravo", "custom", "silent"}; !slices.Equal(joined, want) {
		t.Errorf("joins heard %v, want %v", joined, want)
	}
	if want := []string{"bravo", "silent"}; !slices.Equal(left, want) {
		t.Errorf("leaves heard %v, want %v", left, want)
	}
	for _, b := range []*sim.Bot{alpha, custom} {
		for _, m := range texts(b) {
			if m == player.JoinMessage+"|silent" || m == player.QuitMessage+"|silent" {
				t.Errorf("%s was told %q though the plugin hid it", b.Name, m)
			}
		}
	}
	// No one is told of their own joining, as in BDS.
	for _, c := range []struct {
		b    *sim.Bot
		self string
	}{{alpha, player.JoinMessage + "|alpha"}, {custom, "custom.welcome|hi|custom"}} {
		if slices.Contains(texts(c.b), c.self) {
			t.Errorf("%s was told of its own joining", c.b.Name)
		}
	}
	// alpha joined before anyone: it hears of each later player once.
	if got, want := texts(alpha), []string{
		player.JoinMessage + "|bravo", "custom.welcome|hi|custom", player.QuitMessage + "|bravo",
	}; !slices.Equal(got, want) {
		t.Errorf("alpha was told %v, want %v", got, want)
	}
}
