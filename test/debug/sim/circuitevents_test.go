package sim_test

import (
	"context"
	"slices"
	"sync"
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
	"github.com/helix-bedrock/helix-data/statename"
)

// circuitPlugin hears pistons and note blocks, refusing each kind while told to, and plays
// notes on the instrument it is told to.
type circuitPlugin struct {
	helix.Plugin
	mu     sync.Mutex
	heard  []circuitHeard
	refuse sync.Map
	banjo  bool
}

// circuitHeard is one event heard.
type circuitHeard struct {
	kind           string
	pos            cube.Pos
	facing         cube.Face
	sticky         bool
	blocks, breaks []cube.Pos
	instrument     player.Instrument
	note           uint8
	dropper        bool
	slot           int
	item           player.ItemStack
}

func (*circuitPlugin) Info() helix.Info {
	return helix.Info{Name: "Circuits", Description: "Hears pistons and note blocks."}
}

// hear keeps h and reports whether its kind is refused.
func (cp *circuitPlugin) hear(h circuitHeard) bool {
	cp.mu.Lock()
	cp.heard = append(cp.heard, h)
	cp.mu.Unlock()
	_, no := cp.refuse.Load(h.kind)
	return no
}

// set refuses kind, or lets it through.
func (cp *circuitPlugin) set(kind string, refuse bool) {
	if refuse {
		cp.refuse.Store(kind, true)
	} else {
		cp.refuse.Delete(kind)
	}
}

// of is what was heard of kind.
func (cp *circuitPlugin) of(kind string) []circuitHeard {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	var out []circuitHeard
	for _, h := range cp.heard {
		if h.kind == kind {
			out = append(out, h)
		}
	}
	return out
}

func (cp *circuitPlugin) Setup(s *helix.Setup) error {
	if err := player.OnPistonExtend(s.Player, func(e *player.PistonExtendEvent) {
		if cp.hear(circuitHeard{kind: "extend", pos: e.Pos, facing: e.Facing, sticky: e.Sticky, blocks: e.Blocks, breaks: e.Breaks}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnPistonRetract(s.Player, func(e *player.PistonRetractEvent) {
		if cp.hear(circuitHeard{kind: "retract", pos: e.Pos, facing: e.Facing, sticky: e.Sticky, blocks: e.Blocks, breaks: e.Breaks}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnBlockDispense(s.Player, func(e *player.BlockDispenseEvent) {
		if cp.hear(circuitHeard{kind: "dispense", pos: e.Pos, facing: e.Facing, dropper: e.Dropper, slot: e.Slot, item: e.Item}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	return player.OnNotePlay(s.Player, func(e *player.NotePlayEvent) {
		if cp.hear(circuitHeard{kind: "note", pos: e.Pos, instrument: e.Instrument, note: e.Note}) {
			e.Cancel()
		}
		cp.mu.Lock()
		if cp.banjo {
			e.Instrument, e.Note = player.InstrumentBanjo, 20
		}
		cp.mu.Unlock()
	}, player.Normal)
}

// A plugin hears, refuses and lets through a piston pushing out and pulling in, a sticky
// piston pulling a block back, a note block played by a player (it changes the note), and a
// dispenser and a dropper firing.
func TestCircuitEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cp := &circuitPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{cp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDBlockEvent)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	blocks := w.Server.Registry().Blocks
	var stood mgl32.Vec3
	on(func(p *player.Player) { stood = p.Position() })
	alpha.MoveTo(stood)
	feet := world.BlockAt(stood.Add(mgl32.Vec3{0, 0.5, 0}))
	state := func(name string, states map[string]any) uint32 {
		t.Helper()
		id, ok := blocks.Block(name)
		if !ok {
			t.Fatalf("no %s", name)
		}
		all := map[string]any{}
		for k, v := range blocks.States(id) {
			all[k] = v
		}
		for k, v := range states {
			all[k] = v
		}
		if id, ok = blocks.StateID(name, all); !ok {
			t.Fatalf("no %s with %v", name, states)
		}
		return id
	}
	// place sets each block, then tells its neighbours.
	place := func(b uint32, at ...cube.Pos) {
		t.Helper()
		on(func(p *player.Player) {
			r := p.Entity().Region()
			for _, pos := range at {
				if r.SetBlock(pos, 0, b) {
					r.UpdateNeighbours(pos)
				}
			}
		})
	}
	name := func(pos cube.Pos) string {
		t.Helper()
		var b uint32
		on(func(p *player.Player) { b, _ = p.Entity().Region().Block(pos, 0) })
		return blocks.Name(b)
	}
	heardMore := func(kind string, than int) func() bool {
		return func() bool { return len(cp.of(kind)) > than }
	}
	air, stone, power := blocks.Air(), state(blockname.Stone, nil), state(blockname.RedstoneBlock, nil)
	north := map[string]any{statename.FacingDirection: int32(3)}

	// A piston pushing a stone: refused it stays in, then pushes; pulling in: refused its arm
	// stays out, then goes in.
	at := feet.Add(cube.Pos{4, 0, 0})
	first, moved, wire := at.Side(cube.FaceNorth), at.Side(cube.FaceNorth).Side(cube.FaceNorth), at.Side(cube.FaceSouth)
	cp.set("extend", true)
	place(air, moved)
	place(stone, first)
	place(state(blockname.Piston, north), at)
	place(power, wire)
	eventually(t, "the push heard", heardMore("extend", 0))
	if h := cp.of("extend")[0]; h.pos != at || h.facing != cube.FaceNorth || h.sticky || !slices.Equal(h.blocks, []cube.Pos{first}) || len(h.breaks) != 0 {
		t.Errorf("the push heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if n := name(first); n != blockname.Stone {
		t.Errorf("refused, the piston pushed: %s", n)
	}
	cp.set("extend", false)
	eventually(t, "the push", func() bool {
		return name(moved) == blockname.Stone && name(first) == blockname.PistonArmCollision
	})
	cp.set("retract", true)
	place(air, wire)
	eventually(t, "the pull heard", heardMore("retract", 0))
	if h := cp.of("retract")[0]; h.pos != at || h.facing != cube.FaceNorth || h.sticky || len(h.blocks) != 0 {
		t.Errorf("the pull heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if n := name(first); n != blockname.PistonArmCollision {
		t.Errorf("refused, the arm went in: %s", n)
	}
	cp.set("retract", false)
	eventually(t, "the arm in", func() bool { return name(first) == blockname.Air })

	// A sticky piston pulling its stone back: refused, both stay out; then it comes back.
	sat := feet.Add(cube.Pos{-4, 0, 0})
	sfirst, smoved, swire := sat.Side(cube.FaceNorth), sat.Side(cube.FaceNorth).Side(cube.FaceNorth), sat.Side(cube.FaceSouth)
	place(air, smoved)
	place(stone, sfirst)
	place(state(blockname.StickyPiston, north), sat)
	place(power, swire)
	eventually(t, "the sticky push", func() bool { return name(smoved) == blockname.Stone })
	pulls := len(cp.of("retract"))
	cp.set("retract", true)
	place(air, swire)
	eventually(t, "the sticky pull heard", heardMore("retract", pulls))
	if h := cp.of("retract")[pulls]; h.pos != sat || !h.sticky || !slices.Equal(h.blocks, []cube.Pos{smoved}) {
		t.Errorf("the sticky pull heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if n := name(smoved); n != blockname.Stone {
		t.Errorf("refused, the stone was pulled: %s", n)
	}
	cp.set("retract", false)
	eventually(t, "the stone pulled", func() bool { return name(sfirst) == blockname.Stone && name(smoved) == blockname.Air })

	// A note block on stone used by the player: refused, it is tuned but silent; then played
	// as the plugin says.
	nat := feet.Add(cube.Pos{0, 0, 3})
	place(stone, nat.Side(cube.FaceDown))
	place(air, nat.Side(cube.FaceUp))
	place(state(blockname.Noteblock, nil), nat)
	use := func() {
		t.Helper()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			BlockPosition: protocol.BlockPos{int32(nat[0]), int32(nat[1]), int32(nat[2])}, BlockFace: int32(cube.FaceUp),
			Position: alpha.Pos, ClickedPosition: mgl32.Vec3{0.5, 1, 0.5},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	playedAt := func() []*packet.BlockEvent {
		var out []*packet.BlockEvent
		for _, pk := range alpha.Received(packet.IDBlockEvent) {
			if e := pk.(*packet.BlockEvent); e.Position == (protocol.BlockPos{int32(nat[0]), int32(nat[1]), int32(nat[2])}) {
				out = append(out, e)
			}
		}
		return out
	}
	cp.set("note", true)
	use()
	eventually(t, "the note heard", heardMore("note", 0))
	if h := cp.of("note")[0]; h.pos != nat || h.instrument != player.InstrumentBassDrum || h.note != 1 {
		t.Errorf("the note heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if p := playedAt(); len(p) != 0 {
		t.Errorf("refused, the note was played: %+v", p[0])
	}
	cp.set("note", false)
	cp.mu.Lock()
	cp.banjo = true
	cp.mu.Unlock()
	use()
	eventually(t, "the note played", func() bool { return len(playedAt()) > 0 })
	if h := cp.of("note")[1]; h.note != 2 {
		t.Errorf("the refused use did not tune it: %+v", h)
	}
	if p := playedAt()[0]; p.EventType != int32(player.InstrumentBanjo) || p.EventData != 20 {
		t.Errorf("played instrument %d note %d, want the banjo's 20", p.EventType, p.EventData)
	}

	// A dispenser's arrows and a dropper's stone: refused, they keep them; then one goes.
	east := map[string]any{statename.FacingDirection: int32(5)}
	dispenser, dropper := state(blockname.Dispenser, east), state(blockname.Dropper, east)
	disp, drop := feet.Add(cube.Pos{3, 0, -3}), feet.Add(cube.Pos{-3, 0, -3})
	place(air, disp.Side(cube.FaceEast), drop.Side(cube.FaceEast))
	on(func(p *player.Player) {
		r := p.Entity().Region()
		r.SetBlock(disp, 0, dispenser)
		r.SetBlock(drop, 0, dropper)
		p.Host().ChestAt(r, disp).Inventory(r).SetItem(0, player.ItemStack{Name: "minecraft:arrow", Count: 2})
		p.Host().ChestAt(r, drop).Inventory(r).SetItem(0, player.ItemStack{Name: blockname.Stone, Count: 2})
	})
	// fire fires the block at at, and says how many it holds after.
	fire := func(at cube.Pos) uint8 {
		t.Helper()
		var n uint8
		on(func(p *player.Player) {
			r := p.Entity().Region()
			b, _ := r.Block(at, 0)
			p.Host().Dispense(r, at, b)
			n = p.Host().ChestAt(r, at).Inventory(r).Item(0).Count
		})
		return n
	}
	cp.set("dispense", true)
	if n := fire(disp); n != 2 {
		t.Errorf("refused, the dispenser holds %d arrows", n)
	}
	if n := fire(drop); n != 2 {
		t.Errorf("refused, the dropper holds %d stone", n)
	}
	h := cp.of("dispense")
	if len(h) != 2 || h[0].pos != disp || h[0].dropper || h[0].facing != cube.FaceEast || h[0].slot != 0 || h[0].item.Name != "minecraft:arrow" || h[0].item.Count != 2 {
		t.Errorf("the dispenser heard as %+v", h)
	}
	if len(h) == 2 && (h[1].pos != drop || !h[1].dropper || h[1].item.Name != blockname.Stone) {
		t.Errorf("the dropper heard as %+v", h[1])
	}
	cp.set("dispense", false)
	if n := fire(disp); n != 1 {
		t.Errorf("let through, the dispenser holds %d arrows", n)
	}
	if n := fire(drop); n != 1 {
		t.Errorf("let through, the dropper holds %d stone", n)
	}
}
