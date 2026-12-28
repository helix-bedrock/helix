package sim_test

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// vehiclePlugin hears boats and minecarts hit and broken, and paintings hung and taken down,
// refusing each kind while told to.
type vehiclePlugin struct {
	helix.Plugin
	mu     sync.Mutex
	heard  []vehicleHeard
	refuse sync.Map
	// hitWith, when not 0, is what every hit on a vehicle is changed to.
	hitWith atomic.Int32
	// alts, when set, are motives a painting hung is changed to: the first not picked.
	alts atomic.Pointer[[]player.Motive]
}

// vehicleHeard is one event heard.
type vehicleHeard struct {
	kind, player, motive string
	// swapped is the motive the listener changed a hanging to.
	swapped  string
	vehicle  any
	painting *player.Painting
	damage   float32
	cause    player.HangingCause
}

func (*vehiclePlugin) Info() helix.Info {
	return helix.Info{Name: "Vehicles", Description: "Hears vehicles and paintings."}
}

// hear keeps h and reports whether its kind is refused.
func (vp *vehiclePlugin) hear(h vehicleHeard) bool {
	vp.mu.Lock()
	vp.heard = append(vp.heard, h)
	vp.mu.Unlock()
	_, no := vp.refuse.Load(h.kind)
	return no
}

// set refuses kind, or lets it through.
func (vp *vehiclePlugin) set(kind string, refuse bool) {
	if refuse {
		vp.refuse.Store(kind, true)
	} else {
		vp.refuse.Delete(kind)
	}
}

// of is what was heard of kind.
func (vp *vehiclePlugin) of(kind string) []vehicleHeard {
	vp.mu.Lock()
	defer vp.mu.Unlock()
	var out []vehicleHeard
	for _, h := range vp.heard {
		if h.kind == kind {
			out = append(out, h)
		}
	}
	return out
}

// nameOf is p's name, empty for none.
func nameOf(p *player.Player) string {
	if p == nil {
		return ""
	}
	return p.Name()
}

func (vp *vehiclePlugin) Setup(s *helix.Setup) error {
	if err := player.OnVehicleDamage(s.Player, func(e *player.VehicleDamageEvent) {
		if by := vp.hitWith.Load(); by != 0 {
			e.Damage = float32(by)
		}
		if vp.hear(vehicleHeard{kind: "damage", vehicle: e.Vehicle, player: nameOf(e.Attacker), damage: e.Damage}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnVehicleDestroy(s.Player, func(e *player.VehicleDestroyEvent) {
		if vp.hear(vehicleHeard{kind: "destroy", vehicle: e.Vehicle, player: nameOf(e.Attacker)}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnHangingBreak(s.Player, func(e *player.HangingBreakEvent) {
		if vp.hear(vehicleHeard{kind: "break", painting: e.Painting, player: nameOf(e.Player), cause: e.Cause}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	return player.OnHangingPlace(s.Player, func(e *player.HangingPlaceEvent) {
		h := vehicleHeard{kind: "place", player: nameOf(e.Player), motive: e.Motive.Name}
		if alts := vp.alts.Load(); alts != nil {
			for _, m := range *alts {
				if m.Name != e.Motive.Name {
					e.Motive, h.swapped = m, m.Name
					break
				}
			}
		}
		if vp.hear(h) {
			e.Cancel()
		}
	}, player.Normal)
}

// A plugin hears, refuses and lets through a player's hits on a boat and its breaking, changes
// a hit on a minecart so one breaks it, and hears, refuses and lets through a player hanging a
// painting and taking it down, an explosion taking one down and one whose wall went.
func TestVehicleAndHangingEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	vp := &vehiclePlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{vp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat)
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
	feet := world.BlockAt(stood.Add(mgl32.Vec3{0, 0.5, 0}))
	heardMore := func(kind string, than int) func() bool {
		return func() bool { return len(vp.of(kind)) > than }
	}
	// hit attacks the entity with runtime ID id with an empty hand.
	hit := func(e *world.Entity) {
		t.Helper()
		// Look at it first: an attack counts only on what the player looked at.
		var at mgl32.Vec3
		on(func(*player.Player) { at = e.Position().Add(mgl32.Vec3{0, 0.2, 0}) })
		d := at.Sub(alpha.Pos)
		yaw := float32(math.Atan2(float64(-d[0]), float64(d[2])) * 180 / math.Pi)
		pitch := float32(-math.Atan2(float64(d[1]), math.Hypot(float64(d[0]), float64(d[2]))) * 180 / math.Pi)
		alpha.NextInput.Yaw, alpha.NextInput.HeadYaw, alpha.NextInput.InteractYaw = yaw, yaw, yaw
		alpha.NextInput.Pitch, alpha.NextInput.InteractPitch = pitch, pitch
		if err := alpha.Input(alpha.Pos, nil); err != nil {
			t.Fatal(err)
		}
		id := e.RuntimeID()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
			TargetEntityRuntimeID: id, ActionType: protocol.UseItemOnEntityActionAttack, Position: alpha.Pos,
		}}); err != nil {
			t.Fatal(err)
		}
	}
	// hitHeard hits until one more of kind is heard: hits too close together are not taken.
	hitHeard := func(e *world.Entity, kind string) {
		t.Helper()
		was := len(vp.of(kind))
		for end := time.Now().Add(testwait.Limit); len(vp.of(kind)) == was; {
			if time.Now().After(end) {
				t.Fatalf("no %s heard for a hit", kind)
			}
			hit(e)
			time.Sleep(150 * time.Millisecond)
		}
	}
	gone := func(e *world.Entity) func() bool {
		return func() bool {
			g := false
			on(func(*player.Player) { g = e.Region() == nil })
			return g
		}
	}

	// A boat's hits refused: it takes none, however many.
	var boat *player.Boat
	on(func(p *player.Player) {
		boat = p.Host().SpawnBoat(p.Dimension(), 0, false, stood.Add(mgl32.Vec3{0, 0, -1.5}), 0)
	})
	vp.set("damage", true)
	for range 8 {
		hitHeard(boat.Entity(), "damage")
	}
	if h := vp.of("damage")[0]; h.vehicle != any(boat) || h.player != "alpha" || h.damage <= 0 {
		t.Errorf("the boat's hit heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if gone(boat.Entity())() {
		t.Error("refused hits broke the boat")
	}
	if n := len(vp.of("destroy")); n != 0 {
		t.Errorf("%d breakings heard of refused hits", n)
	}
	// Hits let through, its breaking refused: it stays, worn out, and each hit asks again.
	vp.set("damage", false)
	vp.set("destroy", true)
	for range 8 {
		hit(boat.Entity())
	}
	eventually(t, "the boat's breaking heard twice", heardMore("destroy", 1))
	if h := vp.of("destroy")[0]; h.vehicle != any(boat) || h.player != "alpha" {
		t.Errorf("the boat's breaking heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if gone(boat.Entity())() {
		t.Error("refused, the boat broke")
	}
	vp.set("destroy", false)
	hit(boat.Entity())
	eventually(t, "the boat broken", gone(boat.Entity()))

	// A minecart's hit made 100: one breaks it.
	var cart *player.Minecart
	on(func(p *player.Player) {
		cart = p.Host().SpawnMinecart(p.Dimension(), "minecraft:minecart", stood.Add(mgl32.Vec3{1.5, 0, 0}))
	})
	vp.hitWith.Store(100)
	destroys := len(vp.of("destroy"))
	hit(cart.Entity())
	eventually(t, "the minecart broken by one hit", gone(cart.Entity()))
	vp.hitWith.Store(0)
	if d := vp.of("damage"); d[len(d)-1].vehicle != any(cart) || d[len(d)-1].damage != 100 {
		t.Errorf("the minecart's hit heard as %+v", d[len(d)-1])
	}
	if d := vp.of("destroy"); len(d) != destroys+1 || d[destroys].vehicle != any(cart) {
		t.Errorf("the minecart's breaking heard as %+v", d[destroys:])
	}

	// A painting hung on a stone wall: refused, nothing hangs and it stays in hand; then hung.
	stone, ok := blocks.Block(blockname.Stone)
	if !ok {
		t.Fatal("no stone")
	}
	air := blocks.Air()
	wall := feet.Add(cube.Pos{0, 1, 3})
	setBlock := func(pos cube.Pos, b uint32) {
		t.Helper()
		on(func(p *player.Player) { p.Entity().Region().SetBlock(pos, 0, b) })
	}
	setBlock(wall, stone)
	held := func() string {
		t.Helper()
		var n string
		on(func(p *player.Player) { n = p.Inventory().Item(0).Name })
		return n
	}
	on(func(p *player.Player) {
		p.Inventory().SetItem(0, player.ItemStack{Name: itemname.Painting, Count: 1})
	})
	paintingItem, ok := items.ByName(itemname.Painting)
	if !ok {
		t.Fatal("no painting item")
	}
	hang := func() {
		t.Helper()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			BlockPosition: protocol.BlockPos{int32(wall[0]), int32(wall[1]), int32(wall[2])}, BlockFace: int32(cube.FaceNorth),
			Position: alpha.Pos, ClickedPosition: mgl32.Vec3{0.5, 0.5, 0},
			HeldItem: protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: int32(paintingItem.ID)}, Count: 1}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	// hung is the paintings near the wall.
	hung := func() (out []*player.Painting) {
		on(func(p *player.Player) {
			at := mgl32.Vec3{float32(wall[0]), 0, float32(wall[2])}
			for _, e := range p.Entity().Region().AppendEntitiesIn(nil, at[0]-2, at[2]-2, at[0]+3, at[2]+3) {
				if o, ok := e.Owner().(*player.Painting); ok {
					out = append(out, o)
				}
			}
		})
		return out
	}
	vp.set("place", true)
	hang()
	eventually(t, "the hanging heard", heardMore("place", 0))
	if h := vp.of("place")[0]; h.player != "alpha" || h.motive == "" {
		t.Errorf("the hanging heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if n, it := len(hung()), held(); n != 0 || it != itemname.Painting {
		t.Errorf("refused, %d paintings hang and alpha holds %q", n, it)
	}
	// Let through, with the picture changed to another that fits the one block of wall.
	on(func(p *player.Player) {
		var small []player.Motive
		for _, m := range p.Host().Motives() {
			if m.Width == 16 && m.Height == 16 && m.Placeable {
				small = append(small, m)
			}
		}
		vp.alts.Store(&small)
	})
	vp.set("place", false)
	hang()
	eventually(t, "the painting hung", func() bool { return len(hung()) == 1 })
	painting := hung()[0]
	if h := vp.of("place")[1]; h.swapped == "" || painting.Motive().Name != h.swapped {
		t.Errorf("hung %s, picked %s and changed to %s", painting.Motive().Name, h.motive, h.swapped)
	}
	// The empty hand may take up the minecart dropped before.
	if it := held(); it == itemname.Painting {
		t.Errorf("hung, alpha still holds %q", it)
	}

	// Hit: refused, it stays up; then it comes down.
	vp.set("break", true)
	hit(painting.Entity())
	eventually(t, "the painting's hit heard", heardMore("break", 0))
	if h := vp.of("break")[0]; h.painting != painting || h.player != "alpha" || h.cause != player.HangingHit {
		t.Errorf("the painting's hit heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if gone(painting.Entity())() {
		t.Error("refused, the painting came down")
	}
	// An explosion refused too.
	on(func(*player.Player) { painting.BlastHit(4, player.DamageSource{}) })
	if h := vp.of("break"); len(h) != 2 || h[1].painting != painting || h[1].player != "" || h[1].cause != player.HangingExplosion {
		t.Errorf("the explosion heard as %+v", h[1:])
	}
	vp.set("break", false)
	hit(painting.Entity())
	eventually(t, "the painting down", gone(painting.Entity()))

	// One whose wall went: refused, it hangs on and asks again; then it comes down.
	var bare *player.Painting
	on(func(p *player.Player) {
		bare = p.Host().SpawnPainting(p.Entity().Region(), wall, 2, painting.Motive())
	})
	vp.set("break", true)
	breaks := len(vp.of("break"))
	setBlock(wall, air)
	eventually(t, "the bare painting's break heard twice", heardMore("break", breaks+1))
	if h := vp.of("break")[breaks]; h.painting != bare || h.player != "" || h.cause != player.HangingNoWall {
		t.Errorf("the bare painting's break heard as %+v", h)
	}
	if gone(bare.Entity())() {
		t.Error("refused, the bare painting came down")
	}
	vp.set("break", false)
	eventually(t, "the bare painting down", gone(bare.Entity()))
}
