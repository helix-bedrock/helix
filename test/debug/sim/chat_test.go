package sim_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/server/chat"
	"github.com/helix-bedrock/helix/server/skin"
	"github.com/helix-bedrock/protocol/packet"
)

// chatPlugin moderates chat where it fires and keeps a log of it on the global owner.
type chatPlugin struct {
	helix.Plugin
	mu sync.Mutex
	// log is every message the Global listener heard, "!" before a cancelled one; wrong
	// counts Global calls off the global owner.
	log   []string
	wrong int
}

func (*chatPlugin) Info() helix.Info {
	return helix.Info{Name: "Moderator", Description: "Moderates chat."}
}

func (p *chatPlugin) Setup(s *helix.Setup) error {
	err := chat.OnChat(s.Player, func(e *chat.Event) {
		switch {
		case e.Message == "secret":
			e.Cancel()
		case strings.HasPrefix(e.Message, "shout "):
			e.Message = strings.ToUpper(strings.TrimPrefix(e.Message, "shout "))
		case e.Message == "only-me":
			e.Recipients = []*player.Player{e.Player}
		case e.Message == "fancy":
			from := e.Player.Name()
			e.Format = func(to *player.Player) string { return "[VIP] " + from + " > fancy, " + to.Name() }
		}
	}, player.Normal)
	if err != nil {
		return err
	}
	return chat.OnChat(s.Player, func(e *chat.Event) {
		p.mu.Lock()
		defer p.mu.Unlock()
		line := e.Message
		if e.Cancelled() {
			line = "!" + line
		}
		p.log = append(p.log, line)
		if !onGlobal() {
			p.wrong++
		}
	}, player.Monitor, player.Global())
}

func (p *chatPlugin) heard() ([]string, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.log), p.wrong
}

// chats are the chat lines a bot was sent: "name: message" for chat, the text for raw lines.
func chats(b *sim.Bot) []string {
	var out []string
	notice := skin.Notice(nil)
	for _, t := range b.Texts() {
		// Bots join without a picture, which is refused.
		if t.Message == notice {
			continue
		}
		switch t.TextType {
		case packet.TextTypeChat:
			out = append(out, t.SourceName+": "+t.Message)
		case packet.TextTypeRaw:
			out = append(out, t.Message)
		}
	}
	return out
}

// Helix's chat, a plugin of its own: messages reach everyone as the server says who sent
// them; a plugin cancels, changes, narrows and formats them where the event fires, and hears
// every one in order on the global owner; turning "chat" off stops chat until it is back on.
func TestChat(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	p := &chatPlugin{}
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
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	alpha, bravo := join("alpha"), join("bravo")
	eventually(t, "both players online", func() bool { return len(w.Server.Players()) == 2 })
	say := func(b *sim.Bot, msg string) {
		t.Helper()
		if err := b.Send(&packet.Text{TextType: packet.TextTypeChat, SourceName: "spoofed", Message: msg}); err != nil {
			t.Fatal(err)
		}
	}
	gets := func(b *sim.Bot, line string) func() bool {
		return func() bool { return slices.Contains(chats(b), line) }
	}

	say(alpha, "hello")
	eventually(t, "alpha's hello to bravo", gets(bravo, "alpha: hello"))
	eventually(t, "alpha's hello to alpha", gets(alpha, "alpha: hello"))

	say(alpha, "secret")
	say(alpha, "after")
	eventually(t, "the message after the secret", gets(bravo, "alpha: after"))

	say(bravo, "shout hi")
	eventually(t, "the changed message", gets(alpha, "bravo: HI"))

	say(alpha, "only-me")
	eventually(t, "only-me to its sender", gets(alpha, "alpha: only-me"))
	say(alpha, "after only-me")
	eventually(t, "the message after only-me", gets(bravo, "alpha: after only-me"))

	say(bravo, "fancy")
	eventually(t, "the format for alpha", gets(alpha, "[VIP] bravo > fancy, alpha"))
	eventually(t, "the format for bravo", gets(bravo, "[VIP] bravo > fancy, bravo"))

	// A client's raw text is not chat.
	if err := alpha.Send(&packet.Text{TextType: packet.TextTypeRaw, Message: "raw"}); err != nil {
		t.Fatal(err)
	}

	if err := w.Server.Plugins().Disable("chat"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "chat to be off", func() bool { st, _ := w.Server.Plugins().Status("chat"); return st.State == helix.PluginOff })
	say(alpha, "while off")
	// Let the message reach the server and be dropped before chat comes back.
	time.Sleep(500 * time.Millisecond)
	if slices.Contains(chats(bravo), "alpha: while off") {
		t.Error("a message was sent with chat off")
	}
	if err := w.Server.Plugins().Enable("chat"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "chat to be on", func() bool { st, _ := w.Server.Plugins().Status("chat"); return st.State == helix.PluginOn })
	say(alpha, "back")
	eventually(t, "chat after turning it on", gets(bravo, "alpha: back"))
	eventually(t, "alpha's own message back", gets(alpha, "alpha: back"))

	want := []string{"alpha: hello", "alpha: after", "bravo: HI", "alpha: after only-me", "[VIP] bravo > fancy, bravo", "alpha: back"}
	if got := chats(bravo); !slices.Equal(got, want) {
		t.Errorf("bravo was sent %q, want %q", got, want)
	}
	want = []string{"alpha: hello", "alpha: after", "bravo: HI", "alpha: only-me", "alpha: after only-me", "[VIP] bravo > fancy, alpha", "alpha: back"}
	if got := chats(alpha); !slices.Equal(got, want) {
		t.Errorf("alpha was sent %q, want %q", got, want)
	}
	eventually(t, "the log to have the last message", func() bool { l, _ := p.heard(); return slices.Contains(l, "back") })
	log, wrong := p.heard()
	if want := []string{"hello", "!secret", "after", "HI", "only-me", "after only-me", "fancy", "back"}; !slices.Equal(log, want) {
		t.Errorf("the Global listener heard %q, want %q", log, want)
	}
	if wrong != 0 {
		t.Errorf("%d Global listener calls were not on the global owner", wrong)
	}
}

// A plugin of the server's named "chat" takes the place of Helix's own: there is no second
// chat plugin, and chat is the plugin's to do.
func TestChatReplaced(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	own := &ownChat{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{own}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	st, ok := w.Server.Plugins().Status("chat")
	if !ok || st.Description != own.Info().Description {
		t.Fatalf("the plugin named chat is %+v, want the server's", st)
	}
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	if err := b.Send(&packet.Text{TextType: packet.TextTypeChat, Message: "hello"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the server's chat to answer", func() bool { return slices.Contains(chats(b), "own: hello") })
	if slices.Contains(chats(b), "alpha: hello") {
		t.Error("Helix's chat ran beside the server's")
	}
}

// ownChat is a server's own chat plugin, answering every message itself.
type ownChat struct{ helix.Plugin }

func (*ownChat) Info() helix.Info {
	return helix.Info{Name: "chat", Description: "The server's own chat."}
}

func (*ownChat) Setup(s *helix.Setup) error {
	return player.Handle(s.Player, func(p *player.Player, pk *packet.Text) {
		p.Message("own: " + pk.Message)
	})
}
