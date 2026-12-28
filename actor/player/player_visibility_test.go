package player

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// TestHiddenItemNotPickedUp runs a real region: a player never picks up an item hidden from
// it, and picks it up once the item is shown again.
func TestHiddenItemNotPickedUp(t *testing.T) {
	t.Parallel()
	p := testPlayer(t)
	reg := p.s.reg
	db, err := mcdb.Config{Blocks: reg.Blocks, Upgrader: regtest.Upgrader(t)}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	r, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, r)
	if err != nil {
		t.Fatal(err)
	}
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, reg.Blocks, reg.Biomes, flat
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()

	var touched atomic.Pointer[ItemActor]
	p.s.game = &gameplay{gameTables: &gameTables{}}
	p.s.game.sys.PickUp = func(_ *Player, i *ItemActor) { touched.Store(i) }
	p.attributes = DefaultAttributes()
	feetY := float32(-60)
	p.viewer = d.AddViewer(func(packet.Packet) {}, func() {})
	defer p.viewer.Close()
	p.viewer.Move(world.ChunkPos(8, 8), 2)
	waitZone(t, p.viewer)
	var ready atomic.Bool
	p.entity = d.NewEntity(world.EntityConfig{
		UniqueID: 1, RuntimeID: p.s.runtimeIDs.Add(1), Pos: mgl32.Vec3{8, feetY + posHeight, 8}, Viewer: p.viewer, Owner: p,
		Input: func(*world.Entity) {
			if ready.Load() {
				p.tickPickup()
			}
		},
	})
	d.Add(p.entity)
	vanilla := &Setup{owner: vanillaOwner}
	at := mgl32.Vec3{8.5, feetY + 1.12, 8.5}
	on := func(fn func()) {
		regiontest.Run(d, world.ChunkPos(int32(at[0]), int32(at[2])), func(*world.Region) { fn() })
	}
	var it *ItemActor
	on(func() {
		it = p.s.spawnItem(d, ItemStack{Name: "minecraft:emerald", Count: 3}, at, mgl32.Vec3{}, dropPickupDelay, dropThrowTime)
	})
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		for deadline := time.Now().Add(testwait.Limit); !cond(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("waited too long for %s", what)
			}
		}
	}
	waitFor("the item in the world", func() bool {
		in := false
		on(func() { in = it.entity != nil && it.entity.Region() != nil })
		return in
	})
	on(func() {
		p.HideEntity(vanilla, it)
		if p.CanSee(it) {
			t.Error("the player can see the item it hid")
		}
	})
	ready.Store(true)
	// Long past the item's delays.
	time.Sleep(time.Duration(dropPickupDelay+dropThrowTime+20) * world.TickDuration)
	if touched.Load() != nil {
		t.Fatal("the player picked up an item hidden from it")
	}
	on(func() { p.ShowEntity(vanilla, it) })
	waitFor("the shown item to be picked up", func() bool { return touched.Load() == it })
}
