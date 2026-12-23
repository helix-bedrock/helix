package player

import (
	"sync"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// packetLog keeps what a player's viewer was sent.
type packetLog struct {
	mu  sync.Mutex
	pks []packet.Packet
}

func (l *packetLog) add(pk packet.Packet) {
	l.mu.Lock()
	l.pks = append(l.pks, pk)
	l.mu.Unlock()
}

// aboutItem returns the packets that name the item.
func (l *packetLog) aboutItem(runtimeID uint64, uniqueID int64) []packet.Packet {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []packet.Packet
	for _, pk := range l.pks {
		switch v := pk.(type) {
		case *packet.AddItemActor:
			if v.EntityRuntimeID == runtimeID {
				out = append(out, pk)
			}
		case *packet.MoveActorAbsolute:
			if v.EntityRuntimeID == runtimeID {
				out = append(out, pk)
			}
		case *packet.ActorEvent:
			if v.EntityRuntimeID == runtimeID {
				out = append(out, pk)
			}
		case *packet.SetActorData:
			if v.EntityRuntimeID == runtimeID {
				out = append(out, pk)
			}
		case *packet.RemoveActor:
			if v.EntityUniqueID == uniqueID {
				out = append(out, pk)
			}
		}
	}
	return out
}

// TestItemHiddenFromOthers runs a real region with two players standing by an
// item only the first may see: the second is sent nothing about it at all, not
// even when the stack changes, and may not pick it up.
func TestItemHiddenFromOthers(t *testing.T) {
	t.Parallel()
	seer, hidden := testPlayer(t), testPlayer(t)
	hidden.s = seer.s
	reg := seer.s.reg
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
	freeze(d)

	logs := map[*Player]*packetLog{seer: {}, hidden: {}}
	pos := mgl32.Vec3{8, -58, 8}
	for p, l := range logs {
		p.viewer = d.AddViewer(l.add, func() {})
		defer p.viewer.Close()
		p.viewer.Move(world.ChunkPos(8, 8), 2)
		waitZone(t, p.viewer)
		p.entity = d.NewEntity(world.EntityConfig{UniqueID: int64(p.s.runtimeIDs.Add(1)), RuntimeID: p.s.runtimeIDs.Add(1), Pos: pos, Viewer: p.viewer, Owner: p})
		d.Add(p.entity)
	}

	it := seer.s.newItem(ItemStack{Name: "minecraft:emerald", Count: 3}, mgl32.Vec3{0, 0.2, 0}, dropPickupDelay, dropThrowTime)
	it.SetVisibility(func(p *Player) bool { return p == seer })
	d.Add(it.enter(d, mgl32.Vec3{9, -55, 9}, world.Rotation{}))

	// The world's own ticks are counted, not the time they take: a slow computer may take
	// longer for one tick than any wait here.
	id, unique := it.entity.RuntimeID(), it.entity.UniqueID()
	waitRegion(t, d, func(*world.Region) bool { return len(logs[seer].aboutItem(id, unique)) != 0 })
	// Enough ticks for moves, then a stack change through the world's sends.
	const moves = 6
	left := moves
	some := func(*world.Region) bool { left--; return left < 0 }
	waitRegion(t, d, some)
	onRegion(d, func(*world.Region) { it.SetStack(ItemStack{Name: "minecraft:emerald", Count: 5}) })
	left = moves
	waitRegion(t, d, some)

	if got := logs[hidden].aboutItem(id, unique); len(got) != 0 {
		t.Fatalf("hidden player was sent %d packets about the item: %T", len(got), got[0])
	}
	if it.CanSee(hidden) || !it.CanSee(seer) {
		t.Fatal("CanSee does not follow the rule")
	}
	var sawCount bool
	for _, pk := range logs[seer].aboutItem(id, unique) {
		if e, ok := pk.(*packet.ActorEvent); ok && e.EventData == 5 {
			sawCount = true
		}
	}
	if !sawCount {
		t.Fatal("the player who sees the item was not told its new count")
	}
}

// TestItemLifetime checks an item's own lifetime wins over the server's, which
// wins over vanilla's.
func TestItemLifetime(t *testing.T) {
	p := testPlayer(t)
	p.s.game = &gameplay{itemLifetime: plugin.Value[int32](itemLifetime)}
	i := p.s.newItem(ItemStack{Name: "minecraft:emerald", Count: 1}, mgl32.Vec3{}, 0, 0)
	i.age = 100
	if got := i.TicksLeft(); got != itemLifetime-100 {
		t.Fatalf("vanilla: %d", got)
	}
	p.s.SetItemLifetime(nil, 200)
	if got := i.TicksLeft(); got != 100 {
		t.Fatalf("server: %d", got)
	}
	i.SetLifetime(ItemLifetimeForever)
	if got := i.TicksLeft(); got != ItemLifetimeForever {
		t.Fatalf("own: %d", got)
	}
	o := p.s.newItem(ItemStack{Name: "minecraft:emerald", Count: 1}, mgl32.Vec3{}, 0, 0)
	if i.merge(nil, o) {
		t.Fatal("an item with its own lifetime merged")
	}
}

// TestItemsSetApartDoNotMerge checks the merge rule.
func TestItemsSetApartDoNotMerge(t *testing.T) {
	p := testPlayer(t)
	stack := ItemStack{Name: "minecraft:emerald", Count: 3}
	a := p.s.newItem(stack, mgl32.Vec3{}, 0, 0)
	b := p.s.newItem(stack, mgl32.Vec3{}, 0, 0)
	b.SetVisibility(func(*Player) bool { return true })
	if a.merge(nil, b) || b.merge(nil, a) {
		t.Fatal("an item with a visibility rule merged")
	}
	c := p.s.newItem(stack, mgl32.Vec3{}, 0, 0)
	c.SetView(func(*Player, *ItemView) {})
	if a.setApart(c) || c.setApart(a) {
		t.Fatal("an item with only a view was kept apart")
	}
}

// TestItemTellsWhereFrom checks an item's packet names who dropped it and says that a rod caught it,
// and that an item from neither says nothing.
func TestItemTellsWhereFrom(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	at := mgl32.Vec3{10.5, float32(y) + 1, 5.5}
	onRegion(d, func(r *world.Region) {
		for _, c := range []struct {
			thrower behavior.ID
			fished  bool
		}{{behavior.NoID, false}, {77, false}, {behavior.NoID, true}} {
			i := p.s.newItem(ItemStack{Name: "minecraft:diamond", Count: 1}, mgl32.Vec3{}, 0, 0)
			i.thrower, i.fished = c.thrower, c.fished
			p.s.placeItem(r, i, at)
			pk, ok := i.addPacket(i.entity, ItemView{Stack: i.stack}).(*packet.AddItemActor)
			if !ok {
				t.Error("no packet")
				return
			}
			owner, has := pk.EntityMetadata[protocol.EntityDataKeyOwner]
			if has != (c.thrower != behavior.NoID) || has && owner != int64(c.thrower) || pk.FromFishing != c.fished {
				t.Errorf("thrower %d fished %v: owner %v, from fishing %v", c.thrower, c.fished, owner, pk.FromFishing)
			}
		}
	})
}
