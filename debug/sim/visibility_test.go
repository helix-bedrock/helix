package sim

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"
)

// vanishPlugin keeps its Setup, which the test hides and shows entities with.
type vanishPlugin struct {
	helix.Plugin
	setup *player.Setup
}

func (*vanishPlugin) Info() helix.Info {
	return helix.Info{Name: "Vanish", Description: "Hides entities from players."}
}

func (p *vanishPlugin) Setup(s *helix.Setup) error {
	p.setup = s.Player
	return nil
}

// recorded is every packet the bot recorded, in the order it got them.
func recorded(b *Bot) []packet.Packet {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.got)
}

// spawnsOf counts the packets that showed the bot the player named name.
func spawnsOf(b *Bot, name string) int {
	n := 0
	for _, pk := range b.Received(packet.IDAddPlayer) {
		if a, ok := pk.(*packet.AddPlayer); ok && a.Username == name {
			n++
		}
	}
	return n
}

// removalsOf counts the packets that told the bot the entity with unique ID id is gone.
func removalsOf(b *Bot, id int64) int {
	n := 0
	for _, pk := range b.Received(packet.IDRemoveActor) {
		if r, ok := pk.(*packet.RemoveActor); ok && r.EntityUniqueID == id {
			n++
		}
	}
	return n
}

// listings counts the player list entries the bot was sent for the player with UUID id:
// added and removed.
func listings(b *Bot, id uuid.UUID) (added, removed int) {
	for _, pk := range b.Received(packet.IDPlayerList) {
		l, ok := pk.(*packet.PlayerList)
		if !ok {
			continue
		}
		for _, e := range l.Entries {
			switch {
			case e.UUID != id:
			case e.ActionType == protocol.PlayerListActionAdd:
				added++
			default:
				removed++
			}
		}
	}
	return added, removed
}

// pigs are the pigs the bot was shown, by unique ID.
func pigs(b *Bot) []int64 {
	var out []int64
	for _, pk := range b.Received(packet.IDAddActor) {
		if a, ok := pk.(*packet.AddActor); ok && a.EntityType == entityname.Pig {
			out = append(out, a.EntityUniqueID)
		}
	}
	return out
}

// worldEntity is an entity found in the world, for HideEntity.
type worldEntity struct{ e *world.Entity }

func (w worldEntity) Entity() *world.Entity { return w.e }

// A plugin hides a player and a mob from one player alone: the client is told they are gone
// and the hidden player leaves its player list. Turning the plugin off shows them again, on
// shows them no more, and a hidden player who comes back stays hidden. An entity hidden by
// default is seen only by the players shown it.
func TestHideEntity(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	vp := &vanishPlugin{}
	w, err := Start(ctx, Config{Plugins: []helix.AnyPlugin{vp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat latencies
	join := func(name string) *Bot {
		t.Helper()
		b, err := newBot(ctx, w.memory, name, 1, &lat, packet.IDAddPlayer, packet.IDAddActor, packet.IDRemoveActor, packet.IDPlayerList)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	alpha, bravo := join("alpha"), join("bravo")
	eventually(t, "the two players to see each other", func() bool { return spawnsOf(alpha, "bravo") == 1 && spawnsOf(bravo, "alpha") == 1 })
	pa, _ := w.Host.FindName("alpha")
	pb, _ := w.Host.FindName("bravo")
	bravoID, bravoUUID := bravo.UniqueID, pb.UUID()

	// A pig between them, which both see.
	at := alpha.Feet().Add(mgl32.Vec3{2, 0, 2})
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		if !p.Host().Summon(p.Dimension(), entityname.Pig, at, 0, "", "") {
			t.Error("no pig summoned")
		}
	})
	eventually(t, "both players to see the pig", func() bool { return len(pigs(alpha)) == 1 && len(pigs(bravo)) == 1 })
	pigID := pigs(alpha)[0]
	var pig player.AnyEntity
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		r := p.Entity().Region()
		for _, e := range r.AppendEntitiesIn(nil, at[0]-1, at[2]-1, at[0]+1, at[2]+1) {
			if e.UniqueID() == pigID {
				pig = worldEntity{e}
			}
		}
	})
	if pig == nil {
		t.Fatal("the pig is not in the world")
	}

	// alpha hides bravo and the pig; bravo still sees both.
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		p.HideEntity(vp.setup, pb)
		p.HideEntity(vp.setup, pig)
		p.HideEntity(vp.setup, p)
		if p.CanSee(pb) || p.CanSee(pig) || !p.CanSee(p) {
			t.Errorf("after hiding: sees bravo %v, the pig %v, itself %v", p.CanSee(pb), p.CanSee(pig), p.CanSee(p))
		}
	})
	eventually(t, "alpha to lose bravo and the pig", func() bool {
		_, unlisted := listings(alpha, bravoUUID)
		return removalsOf(alpha, bravoID) == 1 && removalsOf(alpha, pigID) == 1 && unlisted == 1
	})
	onPlayer(ctx, t, w, bravo, func(p *player.Player) {
		if !p.CanSee(pa) || !p.CanSee(pig) {
			t.Error("bravo cannot see what only alpha hid")
		}
	})
	if removalsOf(bravo, alpha.UniqueID) != 0 || removalsOf(bravo, pigID) != 0 {
		t.Error("bravo lost an entity only alpha hid")
	}

	// Off, the plugin's hides go: bravo is listed again before it is shown.
	addedAtHide, _ := listings(alpha, bravoUUID)
	if err := w.Server.Plugins().Disable("Vanish"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "alpha to see bravo and the pig again", func() bool { return spawnsOf(alpha, "bravo") == 2 && len(pigs(alpha)) == 2 })
	if added, _ := listings(alpha, bravoUUID); added != addedAtHide+1 {
		t.Errorf("bravo listed %d times for alpha when shown again, want once", added-addedAtHide)
	}
	listed, shown := -1, -1
	for i, pk := range recorded(alpha) {
		switch pk := pk.(type) {
		case *packet.PlayerList:
			if len(pk.Entries) == 1 && pk.Entries[0].UUID == bravoUUID && pk.Entries[0].ActionType == protocol.PlayerListActionAdd {
				listed = i
			}
		case *packet.AddPlayer:
			if pk.Username == "bravo" {
				shown = i
			}
		}
	}
	if listed < 0 || listed > shown {
		t.Errorf("bravo listed at %d and shown at %d of alpha's packets: listed first is needed", listed, shown)
	}

	// On again, they are hidden again.
	if err := w.Server.Plugins().Enable("Vanish"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "alpha to lose them again", func() bool { return removalsOf(alpha, bravoID) == 2 && removalsOf(alpha, pigID) == 2 })

	// bravo comes back: still hidden, and kept off alpha's list.
	addedBefore, _ := listings(alpha, bravoUUID)
	_ = bravo.Close()
	eventually(t, "bravo gone", func() bool { _, ok := w.Host.FindName("bravo"); return !ok })
	again, err := joinAs(ctx, w.memory, bravo.id, bravo.selfSigned, 1, &lat, packet.IDAddPlayer, packet.IDAddActor, packet.IDRemoveActor, packet.IDPlayerList)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	if again.UniqueID != bravoID {
		t.Fatalf("bravo came back with unique ID %d, not its own %d", again.UniqueID, bravoID)
	}
	eventually(t, "bravo back", func() bool { _, ok := w.Host.FindName("bravo"); return ok })
	eventually(t, "bravo to see alpha", func() bool { return spawnsOf(again, "alpha") == 1 })
	time.Sleep(500 * time.Millisecond)
	if added, _ := listings(alpha, bravoUUID); spawnsOf(alpha, "bravo") != 2 || added != addedBefore {
		t.Errorf("alpha was shown the hidden bravo coming back: %d spawns, %d listings", spawnsOf(alpha, "bravo"), added-addedBefore)
	}
	pb, _ = w.Host.FindName("bravo")
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		if p.CanSee(pb) {
			t.Error("alpha can see the hidden bravo who came back")
		}
		// The plugin shows them both.
		p.ShowEntity(vp.setup, pb)
		p.ShowEntity(vp.setup, pig)
	})
	eventually(t, "alpha to see bravo and the pig once shown", func() bool { return spawnsOf(alpha, "bravo") == 3 && len(pigs(alpha)) == 3 })

	// Hidden by default: both lose the pig; alpha alone is shown it.
	onPlayer(ctx, t, w, alpha, func(*player.Player) { pig.Entity().SetVisibleByDefault(false) })
	eventually(t, "both to lose the pig hidden by default", func() bool { return removalsOf(alpha, pigID) == 3 && removalsOf(again, pigID) == 1 })
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		p.ShowEntity(vp.setup, pig)
		if !p.CanSee(pig) {
			t.Error("alpha cannot see the pig it was shown")
		}
	})
	eventually(t, "alpha alone to see the pig", func() bool { return len(pigs(alpha)) == 4 })
	time.Sleep(300 * time.Millisecond)
	if n := len(pigs(again)); n != 1 {
		t.Errorf("bravo was shown the pig hidden by default %d times", n-1)
	}
}
