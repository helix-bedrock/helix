package sim_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// rulesPlugin watches what players do and refuses what the test tells it to.
type rulesPlugin struct {
	helix.Plugin

	mu       sync.Mutex
	logins   []player.LoginEvent
	slots    [][2]int
	attacks  []int64
	uses     []int64
	beds     []player.BedResult
	leaves   []player.BedLeaveEvent
	commands []string

	refuseSlot5, refusePickup, refuseAttack, refuseUse, refuseSwing, refuseBed, forceBed atomic.Bool
	kicks, pickups, swings                                                               atomic.Int64
}

func (*rulesPlugin) Info() helix.Info {
	return helix.Info{Name: "Rules", Description: "Watches and refuses what players do."}
}

func (r *rulesPlugin) Setup(s *helix.Setup) error {
	ps := s.Player
	return firstErr(
		player.OnLogin(ps, func(e *player.LoginEvent) {
			r.mu.Lock()
			r.logins = append(r.logins, *e)
			r.mu.Unlock()
			if e.Name == "mallory" {
				e.Cancel()
				e.Message = "You are banned."
			}
		}, player.Normal),
		player.OnCommand(ps, func(e *player.CommandEvent) {
			r.mu.Lock()
			r.commands = append(r.commands, e.Line)
			r.mu.Unlock()
			switch {
			case strings.HasPrefix(e.Line, "/difficulty"):
				e.Cancel()
			case e.Line == "/survivalplease":
				e.Line = "/gamemode s"
			}
		}, player.Normal),
		player.OnKick(ps, func(e *player.KickEvent) {
			if r.kicks.Add(1) == 1 {
				e.Cancel()
				return
			}
			e.Message = "bye, " + e.Player.Name()
		}, player.Normal),
		player.OnHeldSlot(ps, func(e *player.HeldSlotEvent) {
			r.mu.Lock()
			r.slots = append(r.slots, [2]int{e.From, e.To})
			r.mu.Unlock()
			if e.To == 5 && r.refuseSlot5.Load() {
				e.Cancel()
			}
		}, player.Normal),
		player.OnItemPickup(ps, func(e *player.ItemPickupEvent) {
			r.pickups.Add(1)
			if r.refusePickup.Load() {
				e.Cancel()
			}
		}, player.Normal),
		player.OnAttack(ps, func(e *player.AttackEvent) {
			r.mu.Lock()
			r.attacks = append(r.attacks, e.Target.UniqueID())
			r.mu.Unlock()
			if r.refuseAttack.Load() {
				e.Cancel()
			}
		}, player.Normal),
		player.OnEntityInteract(ps, func(e *player.EntityInteractEvent) {
			r.mu.Lock()
			r.uses = append(r.uses, e.Entity.UniqueID())
			r.mu.Unlock()
			if r.refuseUse.Load() {
				e.Cancel()
			}
		}, player.Normal),
		player.OnSwing(ps, func(e *player.SwingEvent) {
			r.swings.Add(1)
			if r.refuseSwing.Load() {
				e.Cancel()
			}
		}, player.Normal),
		player.OnBedEnter(ps, func(e *player.BedEnterEvent) {
			r.mu.Lock()
			r.beds = append(r.beds, e.Result)
			r.mu.Unlock()
			switch {
			case r.refuseBed.Load():
				e.Cancel()
			case r.forceBed.Load():
				e.Result = player.BedOK
			}
		}, player.Normal),
		player.OnBedLeave(ps, func(e *player.BedLeaveEvent) {
			r.mu.Lock()
			r.leaves = append(r.leaves, *e)
			r.mu.Unlock()
		}, player.Normal),
	)
}

// firstErr is the first error that is not nil.
func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// locked runs fn under the plugin's lock.
func (r *rulesPlugin) locked(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn()
}

// A plugin refuses a login with its own message, cancels and rewrites commands, keeps
// players up or lets them sleep by day, refuses attacks, entity uses, arm swings, pickups and
// a hotbar slot, and keeps a player kicked or changes the kick's message.
func TestActionEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	rp := &rulesPlugin{}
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
	join := func(name string, record ...uint32) *sim.Bot {
		t.Helper()
		b, err := sim.NewBot(ctx, w.Memory, name, 1, &lat, record...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	alpha := join("alpha", packet.IDCommandOutput, packet.IDPlayerHotBar, packet.IDTakeItemActor)
	bravo := join("bravo", packet.IDAnimate, packet.IDDisconnect)
	on := func(b *sim.Bot, fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, b, fn) }
	wait := func() { time.Sleep(300 * time.Millisecond) }

	// Logins: what a client says of itself, and a refusal with the plugin's message.
	if _, err := sim.NewBot(ctx, w.Memory, "mallory", 1, &lat); err == nil || !strings.Contains(err.Error(), "You are banned.") {
		t.Errorf("mallory joined or was refused with %v", err)
	}
	rp.locked(func() {
		if len(rp.logins) != 3 {
			t.Fatalf("%d logins, want alpha's, bravo's and mallory's", len(rp.logins))
		}
		a := rp.logins[0]
		if a.Name != "alpha" || a.UUID.String() == "00000000-0000-0000-0000-000000000000" || a.Address == nil || a.Authenticated ||
			a.Locale != "en_US" || a.ClientVersion != protocol.CurrentVersion || a.Protocol != protocol.CurrentProtocol || a.DeviceOS != 7 {
			t.Errorf("alpha's login %+v", a)
		}
	})

	// Commands: one cancelled says nothing, one rewritten runs as the other.
	on(alpha, func(p *player.Player) { p.SetPermission(player.PermissionOperator) })
	for _, line := range []string{"/difficulty easy", "/survivalplease"} {
		time.Sleep(500 * time.Millisecond)
		if err := alpha.Send(&packet.CommandRequest{CommandLine: line}); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "the rewritten command", func() bool {
		return answered(alpha, true, "commands.gamemode.success.self", "%createWorldScreen.gameMode.survival")
	})
	if n := len(alpha.Received(packet.IDCommandOutput)); n != 1 {
		t.Errorf("%d command outputs, want only /gamemode's", n)
	}
	rp.locked(func() {
		if !slices.Equal(rp.commands, []string{"/difficulty easy", "/survivalplease"}) {
			t.Errorf("commands heard %q", rp.commands)
		}
	})

	// Beds: a bed two blocks east, its head south of its foot.
	feet := world.BlockAt(alpha.Feet())
	foot := feet.Add(cube.Pos{2, 0, 0})
	head := foot.Side(cube.FaceSouth)
	on(alpha, func(p *player.Player) {
		blocks := w.Server.Registry().Blocks
		bed, ok := blocks.Block(blockname.Bed)
		if !ok {
			t.Fatal("no bed")
		}
		bed = blockuse.BedWithFacing(blocks, bed, 0)
		r := p.Entity().Region()
		r.SetBlock(foot, 0, bed)
		r.SetBlock(head, 0, blockuse.BedSet(blocks, bed, blockuse.BedHead, true))
	})
	useBed := func() {
		t.Helper()
		before := len(rp.bedsSeen())
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			BlockPosition: protocol.BlockPos{int32(head[0]), int32(head[1]), int32(head[2])}, BlockFace: int32(cube.FaceUp),
			Position: alpha.Pos, ClickedPosition: mgl32.Vec3{0.5, 0.5625, 0.5},
		}}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the bed's event", func() bool { return len(rp.bedsSeen()) > before })
		wait()
	}
	sleeping := func() (asleep bool) {
		on(alpha, func(p *player.Player) { asleep = p.Sleeping() })
		return asleep
	}
	getUp := func(morning bool) {
		t.Helper()
		before := len(rp.leavesSeen())
		on(alpha, func(p *player.Player) { p.StopSleeping() })
		leaves := rp.leavesSeen()
		if len(leaves) != before+1 || leaves[before].Bed != head || leaves[before].Morning != morning || leaves[before].Player == nil {
			t.Errorf("getting up heard as %+v", leaves[before:])
		}
	}
	w.Server.SetTime(18000)
	rp.refuseBed.Store(true)
	useBed()
	if sleeping() {
		t.Error("a player went to bed when the plugin refused")
	}
	rp.refuseBed.Store(false)
	useBed()
	if !sleeping() {
		t.Error("a player did not go to bed at night")
	}
	getUp(false)
	w.Server.SetTime(6000)
	useBed()
	if sleeping() || len(textsOf(alpha, "tile.bed.noSleep")) != 1 {
		t.Errorf("by day: asleep %v, told %d times", sleeping(), len(textsOf(alpha, "tile.bed.noSleep")))
	}
	rp.forceBed.Store(true)
	useBed()
	if !sleeping() {
		t.Error("the plugin's bed by day was refused")
	}
	getUp(false)
	rp.forceBed.Store(false)
	if got := rp.bedsSeen(); !slices.Equal(got, []player.BedResult{player.BedOK, player.BedOK, player.BedNotNow, player.BedNotNow}) {
		t.Errorf("bed results %v", got)
	}
	if n := len(textsOf(alpha, "tile.bed.noSleep")); n != 1 {
		t.Errorf("told %d times it is day, want once: a bed the plugin allows says nothing", n)
	}

	// Attacks: bravo in survival where alpha stands (up beside the bed), hit only when the
	// plugin allows.
	var stood mgl32.Vec3
	on(alpha, func(p *player.Player) { stood = p.Position() })
	alpha.MoveTo(stood)
	var bravoID int64
	on(bravo, func(p *player.Player) {
		bravoID = p.Entity().UniqueID()
		p.SetGameMode(player.GameModeSurvival)
		p.Teleport(p.Dimension(), alpha.Feet(), world.Rotation{})
	})
	health := func() (h float32) {
		on(bravo, func(p *player.Player) { h = p.Health() })
		return h
	}
	attack := func() {
		t.Helper()
		before := len(rp.attacksSeen())
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
			TargetEntityRuntimeID: bravo.RuntimeID, ActionType: protocol.UseItemOnEntityActionAttack, Position: alpha.Pos,
		}}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the attack's event", func() bool { return len(rp.attacksSeen()) > before })
		wait()
	}
	rp.refuseAttack.Store(true)
	attack()
	if h := health(); h != 20 {
		t.Errorf("bravo at %v health after a refused attack", h)
	}
	rp.refuseAttack.Store(false)
	attack()
	if h := health(); h >= 20 {
		t.Errorf("bravo at %v health after an attack", h)
	}
	if got := rp.attacksSeen(); len(got) != 2 || got[0] != bravoID || got[1] != bravoID {
		t.Errorf("attacks heard on %v, want bravo's %d twice", got, bravoID)
	}
	// Bravo steps away, out of reach of what alpha picks up.
	on(bravo, func(p *player.Player) { p.Teleport(p.Dimension(), stood.Add(mgl32.Vec3{6, 0, 0}), world.Rotation{}) })

	// Swings: shown to bravo only when the plugin allows.
	swungAt := func() int {
		n := 0
		for _, pk := range bravo.Received(packet.IDAnimate) {
			if a, ok := pk.(*packet.Animate); ok && a.EntityRuntimeID == alpha.RuntimeID && a.ActionType == packet.AnimateActionSwingArm {
				n++
			}
		}
		return n
	}
	swing := func() {
		t.Helper()
		before := rp.swings.Load()
		if err := alpha.Send(&packet.Animate{ActionType: packet.AnimateActionSwingArm, EntityRuntimeID: alpha.RuntimeID}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the swing's event", func() bool { return rp.swings.Load() > before })
		wait()
	}
	rp.refuseSwing.Store(true)
	swing()
	if n := swungAt(); n != 0 {
		t.Errorf("bravo saw %d refused swings", n)
	}
	rp.refuseSwing.Store(false)
	swing()
	eventually(t, "bravo to see the swing", func() bool { return swungAt() == 1 })

	// Entity uses: a boat beside alpha, boarded only when the plugin allows.
	var boat *player.Boat
	var boatID uint64
	var boatUnique int64
	on(alpha, func(p *player.Player) {
		boat = p.Host().SpawnBoat(p.Dimension(), 0, false, alpha.Feet().Add(mgl32.Vec3{0, 0, -1.5}), 0)
		boatID, boatUnique = boat.Entity().RuntimeID(), boat.Entity().UniqueID()
	})
	driver := func() (d *player.Player) {
		on(alpha, func(*player.Player) { d = boat.Driver() })
		return d
	}
	board := func() {
		t.Helper()
		before := len(rp.usesSeen())
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
			TargetEntityRuntimeID: boatID, ActionType: protocol.UseItemOnEntityActionInteract, Position: alpha.Pos,
			ClickedPosition: mgl32.Vec3{0, 0.3, 0},
		}}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the use's event", func() bool { return len(rp.usesSeen()) > before })
		wait()
	}
	rp.refuseUse.Store(true)
	board()
	if d := driver(); d != nil {
		t.Errorf("%s boarded a boat the plugin refused", d.Name())
	}
	rp.refuseUse.Store(false)
	board()
	if d := driver(); d == nil || d.Name() != "alpha" {
		t.Errorf("driver %v, want alpha", d)
	}
	if got := rp.usesSeen(); len(got) != 2 || got[0] != boatUnique || got[1] != boatUnique {
		t.Errorf("uses heard on %v, want the boat's %d twice", got, boatUnique)
	}
	on(alpha, func(p *player.Player) { boat.Break(p.Entity().Region(), false) })

	// Pickups: an item at alpha's feet stays while the plugin refuses, every tick it is
	// touched, then is taken.
	rp.refusePickup.Store(true)
	var off mgl32.Vec3
	on(alpha, func(p *player.Player) {
		// Where the boat let alpha off.
		off = p.Position()
		p.Host().SpawnItem(p.Dimension(), player.ItemStack{Name: itemname.Stick, Count: 3}, off.Add(mgl32.Vec3{0, 0.2, 0}), mgl32.Vec3{})
	})
	alpha.MoveTo(off)
	eventually(t, "pickups refused", func() bool { return rp.pickups.Load() >= 3 })
	if n := len(alpha.Received(packet.IDTakeItemActor)); n != 0 {
		t.Errorf("%d items taken while refused", n)
	}
	rp.refusePickup.Store(false)
	eventually(t, "the stick taken", func() bool { return len(alpha.Received(packet.IDTakeItemActor)) == 1 })
	if tk, _ := last(alpha, packet.IDTakeItemActor).(*packet.TakeItemActor); tk.TakerEntityRuntimeID != alpha.RuntimeID {
		t.Errorf("the stick taken by %d, not alpha", tk.TakerEntityRuntimeID)
	}
	on(alpha, func(p *player.Player) {
		if n := p.Inventory().RemoveItem(itemname.Stick, 64); n != 3 {
			t.Errorf("%d sticks picked up, want 3", n)
		}
	})

	// The held slot: chosen by the client, refused by the plugin, set by the plugin.
	hold := func(slot byte) {
		t.Helper()
		before := len(rp.slotsSeen())
		if err := alpha.Send(&packet.MobEquipment{EntityRuntimeID: alpha.RuntimeID, HotBarSlot: slot, InventorySlot: slot, WindowID: protocol.WindowIDInventory}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the slot's event", func() bool { return len(rp.slotsSeen()) > before })
		wait()
	}
	heldNow := func() (slot int) {
		on(alpha, func(p *player.Player) { slot = p.HeldSlot() })
		return slot
	}
	hotbars := len(alpha.Received(packet.IDPlayerHotBar))
	hold(3)
	if s := heldNow(); s != 3 {
		t.Errorf("holding slot %d, want 3", s)
	}
	if n := len(alpha.Received(packet.IDPlayerHotBar)); n != hotbars {
		t.Errorf("%d hotbar packets for a slot the client chose", n-hotbars)
	}
	rp.refuseSlot5.Store(true)
	hold(5)
	if s := heldNow(); s != 3 {
		t.Errorf("holding slot %d after a refused change, want 3", s)
	}
	eventually(t, "the client told its slot", func() bool {
		hb, ok := last(alpha, packet.IDPlayerHotBar).(*packet.PlayerHotBar)
		return ok && hb.SelectedHotBarSlot == 3 && hb.SelectHotBarSlot
	})
	on(alpha, func(p *player.Player) {
		if !p.SetHeldSlot(7) || p.SetHeldSlot(9) || p.SetHeldSlot(-1) || p.HeldSlot() != 7 {
			t.Errorf("SetHeldSlot: holding %d", p.HeldSlot())
		}
	})
	eventually(t, "the set slot sent", func() bool {
		hb, ok := last(alpha, packet.IDPlayerHotBar).(*packet.PlayerHotBar)
		return ok && hb.SelectedHotBarSlot == 7
	})
	if got := rp.slotsSeen(); !slices.Equal(got, [][2]int{{0, 3}, {3, 5}}) {
		t.Errorf("slot changes heard %v: SetHeldSlot fires none", got)
	}

	// Kicks: the first kept, the second with the plugin's message.
	on(bravo, func(p *player.Player) { p.Kick("go away") })
	eventually(t, "the first kick heard", func() bool { return rp.kicks.Load() == 1 })
	time.Sleep(500 * time.Millisecond)
	if _, ok := w.Host.FindName("bravo"); !ok {
		t.Fatal("bravo was kicked when the plugin kept it")
	}
	on(bravo, func(p *player.Player) { p.Kick("go away") })
	eventually(t, "bravo kicked", func() bool { _, ok := w.Host.FindName("bravo"); return !ok })
	if d, ok := last(bravo, packet.IDDisconnect).(*packet.Disconnect); !ok || d.Message != "bye, bravo" {
		t.Errorf("bravo kicked with %+v", last(bravo, packet.IDDisconnect))
	}
}

func (r *rulesPlugin) bedsSeen() (out []player.BedResult) {
	r.locked(func() { out = slices.Clone(r.beds) })
	return out
}

func (r *rulesPlugin) leavesSeen() (out []player.BedLeaveEvent) {
	r.locked(func() { out = slices.Clone(r.leaves) })
	return out
}

func (r *rulesPlugin) attacksSeen() (out []int64) {
	r.locked(func() { out = slices.Clone(r.attacks) })
	return out
}

func (r *rulesPlugin) usesSeen() (out []int64) {
	r.locked(func() { out = slices.Clone(r.uses) })
	return out
}

func (r *rulesPlugin) slotsSeen() (out [][2]int) {
	r.locked(func() { out = slices.Clone(r.slots) })
	return out
}
