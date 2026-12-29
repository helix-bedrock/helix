package player

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestMovedItemsAreSavedTogether has a player's own tick move an item each way there is, and checks
// that the player is then saved with where the item went or came from.
func TestMovedItemsAreSavedTogether(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at := cube.Pos{3, 100, 3}
	disc := ItemStack{Name: "minecraft:music_disc_cat", Count: 1}
	var err error
	if p.s.discs, err = loadDiscs(); err != nil {
		t.Fatal(err)
	}
	onRegion(d, func(r *world.Region) { setNamed(t, p, r, at, blockname.Jukebox, nil) })
	dropped := p.s.SpawnItem(d, disc, mgl32.Vec3{5, 101, 5}, mgl32.Vec3{})
	cart := p.s.SpawnMinecart(d, "minecraft:chest_minecart", mgl32.Vec3{9, 101, 9})
	waitRegion(t, d, func(*world.Region) bool {
		return dropped.entity.Region() != nil && cart.entity.Region() != nil
	})
	acts := []struct {
		name string
		do   func(r *world.Region)
		tied bool
	}{
		{"nothing", func(*world.Region) {}, false},
		{"jukebox", func(r *world.Region) {
			be, _ := r.BlockEntity(at)
			be.(*jukeboxEntity).insert(r, at, disc)
		}, true},
		{"throw", func(r *world.Region) { p.throw(r, p.thrownItem(disc, DropLooking), DropLooking) }, true},
		{"pick up", func(*world.Region) { vanillaPickUp(p, dropped) }, true},
		{"chest cart", func(r *world.Region) { cart.chest.Inventory(r).SetItem(0, disc) }, true},
		{"nothing again", func(*world.Region) {}, false},
	}
	p.ids.MsaID = "tied"
	p.rng, p.flush = rand.New(rand.NewPCG(1, 1)), func() {} //nolint:gosec // a test
	next, tied, done := 0, make([]bool, len(acts)), make(chan struct{})
	onRegion(d, func(*world.Region) { p.entity.Remove() })
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 1)
	p.entity = d.NewEntity(world.EntityConfig{
		UniqueID: 1, RuntimeID: p.s.runtimeIDs.Add(1), Pos: mgl32.Vec3{4, 100, 5}, Viewer: v,
		Spawn: func(*world.Entity) []packet.Packet { return nil }, SavePlayer: p.savedWith,
		Input: func(e *world.Entity) {
			r := e.Region()
			if next == len(acts) || !r.ChunkLoaded(mcdb.ChunkPos{}) {
				return
			}
			acts[next].do(r)
			tied[next] = r.SaveTied(e)
			if next++; next == len(acts) {
				close(done)
			}
		},
	})
	d.Add(p.entity)
	select {
	case <-done:
	case <-time.After(testwait.Limit):
		t.Fatal("the player never acted")
	}
	for i, a := range acts {
		if tied[i] != a.tied {
			t.Errorf("%s: saved with a chunk %v, want %v", a.name, tied[i], a.tied)
		}
	}
}
