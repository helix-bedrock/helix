package sim_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// ridePlugin hears players getting on vehicles and leashing mobs, refusing each kind while
// told to.
type ridePlugin struct {
	helix.Plugin
	mu     sync.Mutex
	heard  []rideHeard
	refuse sync.Map
}

// rideHeard is one event heard.
type rideHeard struct {
	kind, player string
	vehicle      any
	mob          *player.Mob
}

func (*ridePlugin) Info() helix.Info {
	return helix.Info{Name: "Rides", Description: "Hears mounts and leads."}
}

// hear keeps h and reports whether its kind is refused.
func (rp *ridePlugin) hear(h rideHeard) bool {
	rp.mu.Lock()
	rp.heard = append(rp.heard, h)
	rp.mu.Unlock()
	_, no := rp.refuse.Load(h.kind)
	return no
}

// set refuses kind, or lets it through.
func (rp *ridePlugin) set(kind string, refuse bool) {
	if refuse {
		rp.refuse.Store(kind, true)
	} else {
		rp.refuse.Delete(kind)
	}
}

// of is what was heard of kind.
func (rp *ridePlugin) of(kind string) []rideHeard {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	var out []rideHeard
	for _, h := range rp.heard {
		if h.kind == kind {
			out = append(out, h)
		}
	}
	return out
}

func (rp *ridePlugin) Setup(s *helix.Setup) error {
	if err := player.OnMount(s.Player, func(e *player.MountEvent) {
		if rp.hear(rideHeard{kind: "mount", player: e.Player.Name(), vehicle: e.Vehicle}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnLeash(s.Player, func(e *player.LeashEvent) {
		if rp.hear(rideHeard{kind: "leash", player: e.Player.Name(), mob: e.Mob}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnDismount(s.Player, func(e *player.DismountEvent) {
		if rp.hear(rideHeard{kind: "dismount", player: e.Player.Name(), vehicle: e.Vehicle}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	return player.OnUnleash(s.Player, func(e *player.UnleashEvent) {
		if rp.hear(rideHeard{kind: "unleash", player: e.Player.Name(), mob: e.Mob}) {
			e.Cancel()
		}
	}, player.Normal)
}

// A plugin hears, refuses and lets through a player getting into a boat and onto a wild
// horse, and tying a cow to itself with a lead and taking the lead off.
func TestMountAndLeashEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	rp := &ridePlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{rp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDSetActorLink, packet.IDInventorySlot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	items := w.Server.Registry().Items
	var stood mgl32.Vec3
	var self int64
	on(func(p *player.Player) {
		stood = p.Position()
		self = p.Entity().UniqueID()
		p.SetGameMode(player.GameModeSurvival)
	})
	alpha.MoveTo(stood)
	heardMore := func(kind string, than int) func() bool {
		return func() bool { return len(rp.of(kind)) > than }
	}
	held := func() player.ItemStack {
		t.Helper()
		var it player.ItemStack
		on(func(p *player.Player) { it = p.Inventory().Item(0) })
		return it
	}
	// use interacts with the entity with runtime ID id, holding what slot 0 holds.
	use := func(id uint64) {
		t.Helper()
		var stack protocol.ItemStack
		if it := held(); !it.Empty() {
			item, ok := items.ByName(it.Name)
			if !ok {
				t.Fatalf("no item %s", it.Name)
			}
			stack = protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: int32(item.ID)}, Count: uint16(it.Count)}
		}
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
			TargetEntityRuntimeID: id, ActionType: protocol.UseItemOnEntityActionInteract, Position: alpha.Pos,
			ClickedPosition: mgl32.Vec3{0, 0.5, 0}, HeldItem: protocol.ItemInstance{Stack: stack},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	leave := func(id uint64) {
		t.Helper()
		if err := alpha.Send(&packet.Interact{ActionType: packet.InteractActionLeaveVehicle, TargetEntityRuntimeID: id}); err != nil {
			t.Fatal(err)
		}
	}

	// A boat: refused, alpha stays out; then gets in.
	var boat *player.Boat
	on(func(p *player.Player) {
		boat = p.Host().SpawnBoat(p.Dimension(), 0, false, alpha.Feet().Add(mgl32.Vec3{0, 0, -1.5}), 0)
	})
	driver := func() (d *player.Player) {
		on(func(*player.Player) { d = boat.Driver() })
		return d
	}
	rp.set("mount", true)
	use(boat.Entity().RuntimeID())
	eventually(t, "the boat's mount heard", heardMore("mount", 0))
	if h := rp.of("mount")[0]; h.player != "alpha" || h.vehicle != any(boat) {
		t.Errorf("the boat's mount heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if d := driver(); d != nil {
		t.Errorf("refused, %s got in", d.Name())
	}
	rp.set("mount", false)
	use(boat.Entity().RuntimeID())
	eventually(t, "alpha in the boat", func() bool { return driver() != nil })
	// Getting off refused: alpha stays in, told so. Holding the sneak key alone asks for nothing.
	rp.set("dismount", true)
	links := len(alpha.Received(packet.IDSetActorLink))
	leave(boat.Entity().RuntimeID())
	eventually(t, "the boat's dismount heard", heardMore("dismount", 0))
	if h := rp.of("dismount")[0]; h.player != "alpha" || h.vehicle != any(boat) {
		t.Errorf("the boat's dismount heard as %+v", h)
	}
	alpha.NextInput.InputData.Set(packet.InputFlagStartSneaking)
	if err := alpha.Input(alpha.Pos, nil); err != nil {
		t.Fatal(err)
	}
	alpha.NextInput.InputData.Unset(packet.InputFlagStartSneaking)
	alpha.NextInput.InputData.Set(packet.InputFlagStopSneaking)
	if err := alpha.Input(alpha.Pos, nil); err != nil {
		t.Fatal(err)
	}
	alpha.NextInput.InputData.Unset(packet.InputFlagStopSneaking)
	time.Sleep(300 * time.Millisecond)
	if n := len(rp.of("dismount")); n != 1 {
		t.Errorf("%d dismounts heard after the sneak key alone, want 1", n)
	}
	if driver() == nil {
		t.Error("refused, alpha got out")
	}
	if n := len(alpha.Received(packet.IDSetActorLink)); n == links {
		t.Error("no seat link sent again for a refused dismount")
	}
	rp.set("dismount", false)
	leave(boat.Entity().RuntimeID())
	eventually(t, "alpha out of the boat", func() bool { return driver() == nil })

	// A wild horse: refused, alpha stays off; then gets on.
	spawn := func(typ string) *player.Mob {
		t.Helper()
		var m *player.Mob
		on(func(p *player.Player) {
			var ok bool
			if m, ok = p.Host().SpawnMobEvent(p.Dimension(), typ, stood.Add(mgl32.Vec3{1.5, 0, 0}), 0, "minecraft:spawn_adult"); !ok {
				t.Errorf("no %s", typ)
			}
		})
		if m == nil {
			t.FailNow()
		}
		eventually(t, typ+" in the world", func() bool {
			in := false
			on(func(*player.Player) { in = m.Dimension() != nil })
			return in
		})
		return m
	}
	// near brings the mob back beside alpha, as it wanders.
	near := func(m *player.Mob) {
		t.Helper()
		on(func(*player.Player) { m.Teleport(stood.Add(mgl32.Vec3{1.5, 0, 0})) })
	}
	horse := spawn(entityname.Horse)
	rides := func() bool {
		for _, pk := range alpha.Received(packet.IDSetActorLink) {
			l := pk.(*packet.SetActorLink).EntityLink
			if l.RiddenEntityUniqueID == horse.Entity().UniqueID() && l.RiderEntityUniqueID == self && l.Type == protocol.EntityLinkRider {
				return true
			}
		}
		return false
	}
	mounts := len(rp.of("mount"))
	rp.set("mount", true)
	near(horse)
	use(horse.Entity().RuntimeID())
	eventually(t, "the horse's mount heard", heardMore("mount", mounts))
	if h := rp.of("mount")[mounts]; h.vehicle != any(horse) {
		t.Errorf("the horse's mount heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if rides() {
		t.Error("refused, alpha got on the horse")
	}
	rp.set("mount", false)
	near(horse)
	use(horse.Entity().RuntimeID())
	eventually(t, "alpha on the horse", rides)
	leave(horse.Entity().RuntimeID())
	on(func(*player.Player) { horse.Remove() })

	// A cow tied with a lead: refused, the lead stays in hand and the cow free; then tied, and
	// the lead's taking off refused, then let through.
	cow := spawn(entityname.Cow)
	slots := len(alpha.Received(packet.IDInventorySlot))
	on(func(p *player.Player) { p.Inventory().SetItem(0, player.ItemStack{Name: itemname.Lead, Count: 1}) })
	eventually(t, "the lead shown", func() bool { return len(alpha.Received(packet.IDInventorySlot)) > slots })
	slots = len(alpha.Received(packet.IDInventorySlot))
	rp.set("leash", true)
	near(cow)
	use(cow.Entity().RuntimeID())
	eventually(t, "the leash heard", heardMore("leash", 0))
	if h := rp.of("leash")[0]; h.player != "alpha" || h.mob != cow {
		t.Errorf("the leash heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if it := held(); it.Name != itemname.Lead || it.Count != 1 {
		t.Errorf("refused, alpha holds %+v", it)
	}
	eventually(t, "alpha's hand sent again", func() bool { return len(alpha.Received(packet.IDInventorySlot)) > slots })
	rp.set("leash", false)
	near(cow)
	use(cow.Entity().RuntimeID())
	eventually(t, "the lead used", func() bool { return held().Empty() })
	if n := len(rp.of("unleash")); n != 0 {
		t.Errorf("%d unleashes heard", n)
	}
	rp.set("unleash", true)
	near(cow)
	use(cow.Entity().RuntimeID())
	eventually(t, "the unleash heard", heardMore("unleash", 0))
	if h := rp.of("unleash")[0]; h.player != "alpha" || h.mob != cow {
		t.Errorf("the unleash heard as %+v", h)
	}
	// Still tied: the next use takes the lead off again.
	rp.set("unleash", false)
	near(cow)
	use(cow.Entity().RuntimeID())
	eventually(t, "the second unleash heard", heardMore("unleash", 1))
	// Free: a use with nothing in hand does nothing.
	time.Sleep(300 * time.Millisecond)
	near(cow)
	use(cow.Entity().RuntimeID())
	time.Sleep(500 * time.Millisecond)
	if n := len(rp.of("unleash")); n != 2 {
		t.Errorf("%d unleashes heard, want 2", n)
	}
}
