package player

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// TestItemFallsAndIsTouched runs a real region: a dropped item falls to the
// ground, its delays end, and the player standing by it touches it.
func TestItemFallsAndIsTouched(t *testing.T) {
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
	pos := mgl32.Vec3{8, feetY + posHeight, 8}
	p.viewer = d.AddViewer(func(packet.Packet) {}, func() {})
	defer p.viewer.Close()
	p.viewer.Move(world.ChunkPos(8, 8), 2)
	waitZone(t, p.viewer)
	// The entity ticks as soon as it is added; p.entity is set before the region is told of it.
	var ready atomic.Bool
	var ticks atomic.Int32
	p.entity = d.NewEntity(world.EntityConfig{
		UniqueID: 1, RuntimeID: p.s.runtimeIDs.Add(1), Pos: pos, Viewer: p.viewer,
		Input: func(*world.Entity) {
			if ready.Load() {
				p.tickPickup()
				ticks.Add(1)
			}
		},
	})
	d.Add(p.entity)
	ready.Store(true)
	it := p.s.spawnItem(d, ItemStack{Name: "minecraft:emerald", Count: 3}, mgl32.Vec3{8.5, feetY + 1.12, 8.5}, mgl32.Vec3{}, dropPickupDelay, dropThrowTime)

	// Counted in ticks: on a busy machine one can take seconds.
	for last := ticks.Load() + 2*dropThrowTime; touched.Load() == nil; {
		if ticks.Load() > last {
			t.Fatalf("never touched: delay %d, throw %d, age %d", it.pickupDelay, it.throwTime, it.age)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if touched.Load() != it {
		t.Fatal("touched another item")
	}
}

// TestItemsMergeInRegion runs a real region: two coal items lying together,
// one with a view, merge into one stack of 63 at their 25th tick.
func TestItemsMergeInRegion(t *testing.T) {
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
	p.s.game = &gameplay{gameTables: &gameTables{}}
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	v.Move(world.ChunkPos(8, 8), 2)
	waitZone(t, v)

	at := mgl32.Vec3{8.5, -59.875, 8.5}
	a := p.s.spawnItem(d, ItemStack{Name: "minecraft:coal", Count: 30}, at, mgl32.Vec3{}, chestPickupDelay, 0)
	b := p.s.spawnItem(d, ItemStack{Name: "minecraft:coal", Count: 33}, at.Add(mgl32.Vec3{0.6, 0, 0.6}), mgl32.Vec3{}, chestPickupDelay, 0)
	var done atomic.Bool
	d.RunAt(world.ChunkPos(8, 8), func(*world.Region) { a.SetView(func(*Player, *ItemView) {}) })
	// A slow machine running the package's other tests beside it under the race detector may
	// take a while to load the chunk and tick it 25 times.
	deadline := time.Now().Add(testwait.Limit)
	for !done.Load() {
		if time.Now().After(deadline) {
			t.Fatalf("never merged: %d taken %v, %d taken %v", a.stack.Count, a.taken, b.stack.Count, b.taken)
		}
		d.RunAt(world.ChunkPos(8, 8), func(*world.Region) {
			done.Store(a.taken && !b.taken && b.stack.Count == 63 && b.view != nil)
		})
		time.Sleep(50 * time.Millisecond)
	}
}

// TestItemMergeScanAllocs checks an item in a pile of 40 that cannot merge scans its
// neighbours with no allocation once warm, and so does an XP orb in the pile looking for
// a player or for orbs to merge with.
func TestItemMergeScanAllocs(t *testing.T) {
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
	// With nothing holding it the chunk may unload between the posts, and an unloaded
	// item never comes back as the same entity.
	ticket := d.KeepLoaded(world.Radius(0, 0, 1), true)
	defer ticket.Release()
	p.s.game = &gameplay{gameTables: &gameTables{}}
	at := mgl32.Vec3{8.5, -59.875, 8.5}
	names := []string{"minecraft:coal", "minecraft:stone", "minecraft:dirt", "minecraft:diamond"}
	items := make([]*ItemActor, 0, 40)
	for n := range 40 {
		// Full stacks never merge.
		items = append(items, p.s.spawnItem(d, ItemStack{Name: names[n%len(names)], Count: 64}, at, mgl32.Vec3{}, chestPickupDelay, 0))
	}
	orb := &XPOrb{s: p.s}
	allocs, seek, near := -1.0, -1.0, -1.0
	var measured atomic.Bool // the three are the region's until then
	deadline := time.Now().Add(testwait.Limit)
	for !measured.Load() && time.Now().Before(deadline) {
		d.RunAt(world.ChunkPos(8, 8), func(r *world.Region) {
			if measured.Load() || items[0].entity.Region() != r {
				return
			}
			allocs = testing.AllocsPerRun(100, func() { items[0].mergeNearby(r, at) })
			seek = testing.AllocsPerRun(100, func() { orb.nearestPlayer(r, at) })
			near = testing.AllocsPerRun(100, func() { p.s.orbsNear(r, at.Sub(mgl32.Vec3{0.5, 0, 0.5}), nil) })
			measured.Store(true)
		})
		time.Sleep(20 * time.Millisecond)
	}
	if !measured.Load() {
		t.Fatal("the items never came into the world")
	}
	if allocs != 0 || seek != 0 || near != 0 {
		t.Fatalf("allocs per scan: item merge %v, orb seek %v, orbs near %v, want 0", allocs, seek, near)
	}
}
