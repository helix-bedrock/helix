package sim_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
)

// projectilePlugin hears projectiles launched and hitting things, and refuses them while told
// to: every launch, or the hits on entities.
type projectilePlugin struct {
	helix.Plugin
	mu                                         sync.Mutex
	launches                                   []launchHeard
	hits                                       []hitHeard
	refuseLaunch, refuseOnMobs, refuseOnBlocks atomic.Bool
}

// launchHeard is a launch heard: the projectile and who shot it ("" for no player).
type launchHeard struct {
	id, owner string
	cancelled bool
}

// hitHeard is a hit heard: the projectile and the mob it hit ("" for a block).
type hitHeard struct {
	id, mob   string
	block     cube.Pos
	cancelled bool
}

func (*projectilePlugin) Info() helix.Info {
	return helix.Info{Name: "Projectiles", Description: "Hears projectiles."}
}

func (pp *projectilePlugin) Setup(s *helix.Setup) error {
	if err := player.OnProjectileLaunch(s.Player, func(e *player.ProjectileLaunchEvent) {
		if pp.refuseLaunch.Load() {
			e.Cancel()
		}
		h := launchHeard{id: e.Projectile.Spec().ID, cancelled: e.Cancelled()}
		if o := e.Projectile.Owner(); o != nil {
			h.owner = o.Name()
		}
		pp.mu.Lock()
		pp.launches = append(pp.launches, h)
		pp.mu.Unlock()
	}, player.Normal); err != nil {
		return err
	}
	return player.OnProjectileHit(s.Player, func(e *player.ProjectileHitEvent) {
		h := hitHeard{id: e.Projectile.Spec().ID, block: e.Block}
		if e.Mob != nil {
			h.mob = e.Mob.Type()
			if pp.refuseOnMobs.Load() {
				e.Cancel()
			}
		} else if e.Entity == nil && pp.refuseOnBlocks.Load() {
			e.Cancel()
		}
		h.cancelled = e.Cancelled()
		pp.mu.Lock()
		pp.hits = append(pp.hits, h)
		pp.mu.Unlock()
	}, player.Normal)
}

// heard is a copy of what the plugin heard so far.
func (pp *projectilePlugin) heard() ([]launchHeard, []hitHeard) {
	pp.mu.Lock()
	defer pp.mu.Unlock()
	return append([]launchHeard(nil), pp.launches...), append([]hitHeard(nil), pp.hits...)
}

// A plugin hears, refuses and lets through a player's snowballs, their hits on a cow (refused,
// they fly on through it to the ground) and a dispenser's arrows.
func TestProjectileEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	pp := &projectilePlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{pp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDAddActor, packet.IDInventorySlot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	reg := w.Server.Registry()
	blocks, items := reg.Blocks, reg.Items
	var stood mgl32.Vec3
	on(func(p *player.Player) {
		stood = p.Position()
		p.SetGameMode(player.GameModeSurvival)
	})
	alpha.MoveTo(stood)
	added := func(typ string) int {
		n := 0
		for _, pk := range alpha.Received(packet.IDAddActor) {
			if pk.(*packet.AddActor).EntityType == typ {
				n++
			}
		}
		return n
	}

	// A cow two and a half blocks south, looked at.
	var cow *player.Mob
	cowAt := stood.Add(mgl32.Vec3{0, 0, 2.5})
	on(func(p *player.Player) {
		cow, _ = p.Host().SpawnMobEvent(p.Dimension(), entityname.Cow, cowAt, 0, "minecraft:spawn_adult")
	})
	if cow == nil {
		t.Fatal("no cow")
	}
	eventually(t, "the cow shown", func() bool { return added(entityname.Cow) == 1 })
	snowball, ok := items.ByName("minecraft:snowball")
	if !ok {
		t.Fatal("no snowball item")
	}
	on(func(p *player.Player) {
		p.Inventory().SetItem(0, player.ItemStack{Name: "minecraft:snowball", Count: 16})
		p.LookAt(cowAt.Add(mgl32.Vec3{0, 0.7, 0}))
	})
	throw := func() {
		t.Helper()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickAir, TriggerType: protocol.TriggerTypePlayerInput, BlockFace: -1,
			Position: alpha.Pos,
			HeldItem: protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: int32(snowball.ID)}, Count: 1}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	held := func() uint8 {
		var n uint8
		on(func(p *player.Player) { n = p.Inventory().Item(0).Count })
		return n
	}
	launches := func(n int) []launchHeard {
		t.Helper()
		eventually(t, "a launch heard", func() bool { l, _ := pp.heard(); return len(l) >= n })
		l, _ := pp.heard()
		return l
	}

	// Refused: the snowball stays in hand and never shows.
	pp.refuseLaunch.Store(true)
	throw()
	if l := launches(1); l[0] != (launchHeard{id: "minecraft:snowball", owner: "alpha", cancelled: true}) {
		t.Errorf("the refused throw heard as %+v", l[0])
	}
	pp.refuseLaunch.Store(false)
	if n := held(); n != 16 {
		t.Errorf("%d snowballs after a refused throw, want 16", n)
	}
	// Its hits refused: it flies on through the cow to the ground beyond.
	pp.refuseOnMobs.Store(true)
	time.Sleep(100 * time.Millisecond)
	throw()
	if l := launches(2); l[1] != (launchHeard{id: "minecraft:snowball", owner: "alpha"}) {
		t.Errorf("the throw heard as %+v", l[1])
	}
	if n := held(); n != 15 {
		t.Errorf("%d snowballs after a throw, want 15", n)
	}
	eventually(t, "the snowball shown", func() bool { return added("minecraft:snowball") == 1 })
	eventually(t, "the snowball on the ground", func() bool {
		_, h := pp.heard()
		return len(h) > 0 && h[len(h)-1].mob == ""
	})
	_, hits := pp.heard()
	if len(hits) != 2 || hits[0] != (hitHeard{id: "minecraft:snowball", mob: entityname.Cow, cancelled: true}) || hits[1].cancelled {
		t.Fatalf("hits heard %+v, want a refused one on the cow and one on the ground", hits)
	}
	if b := hits[1].block; float32(b[2]) <= cowAt[2] {
		t.Errorf("the snowball landed at %v, not beyond the cow at %v", b, cowAt)
	}
	// Let through: it stops at the cow.
	pp.refuseOnMobs.Store(false)
	time.Sleep(100 * time.Millisecond)
	throw()
	launches(3)
	eventually(t, "the snowball on the cow", func() bool { _, h := pp.heard(); return len(h) >= 3 })
	time.Sleep(time.Second)
	_, hits = pp.heard()
	if len(hits) != 3 || hits[2] != (hitHeard{id: "minecraft:snowball", mob: entityname.Cow}) {
		t.Errorf("hits heard %+v, want a third on the cow alone", hits)
	}

	// Thrown at the ground with its block hits refused: it falls on through block after block.
	before := len(hits)
	pp.refuseOnBlocks.Store(true)
	on(func(p *player.Player) { p.LookAt(stood.Add(mgl32.Vec3{0.3, -3, 0.3})) })
	time.Sleep(100 * time.Millisecond)
	throw()
	launches(4)
	eventually(t, "the snowball through two blocks", func() bool { _, h := pp.heard(); return len(h) >= before+2 })
	pp.refuseOnBlocks.Store(false)
	_, hits = pp.heard()
	if a, b := hits[before], hits[before+1]; !a.cancelled || !b.cancelled || a.mob != "" || b.mob != "" || b.block[1] >= a.block[1] {
		t.Errorf("hits heard %+v, want refused block hits going down", hits[before:])
	}

	// A dispenser's arrow: refused, the dispenser keeps it; then shot, by no player.
	at := world.BlockAt(stood.Add(mgl32.Vec3{0, 0.5, 0})).Add(cube.Pos{3, 0, -3})
	arrows := func() uint8 {
		var n uint8
		on(func(p *player.Player) {
			n = p.Host().ChestAt(p.Entity().Region(), at).Inventory(p.Entity().Region()).Item(0).Count
		})
		return n
	}
	on(func(p *player.Player) {
		r := p.Entity().Region()
		id, ok := blocks.Block(blockname.Dispenser)
		if !ok {
			t.Fatal("no dispenser")
		}
		states := blocks.States(id)
		states[statename.FacingDirection] = int32(5)
		if id, ok = blocks.StateID(blockname.Dispenser, states); !ok {
			t.Fatal("no dispenser facing east")
		}
		r.SetBlock(at, 0, id)
		p.Host().ChestAt(r, at).Inventory(r).SetItem(0, player.ItemStack{Name: "minecraft:arrow", Count: 2})
	})
	dispense := func() {
		on(func(p *player.Player) {
			r := p.Entity().Region()
			b, _ := r.Block(at, 0)
			p.Host().Dispense(r, at, b)
		})
	}
	pp.refuseLaunch.Store(true)
	dispense()
	if l := launches(5); l[4] != (launchHeard{id: "minecraft:arrow", cancelled: true}) {
		t.Errorf("the refused arrow heard as %+v", l[4])
	}
	pp.refuseLaunch.Store(false)
	if n := arrows(); n != 2 {
		t.Errorf("%d arrows after a refused shot, want 2", n)
	}
	dispense()
	if l := launches(6); l[5] != (launchHeard{id: "minecraft:arrow"}) {
		t.Errorf("the arrow heard as %+v", l[5])
	}
	if n := arrows(); n != 1 {
		t.Errorf("%d arrows after a shot, want 1", n)
	}
	eventually(t, "the arrow shown", func() bool { return added("minecraft:arrow") == 1 })
}
