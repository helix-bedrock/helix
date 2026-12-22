package circuit_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// guardLog keeps what the guard was asked and refuses the kinds it is told to.
type guardLog struct {
	mu     sync.Mutex
	asked  []circuit.Change
	refuse map[circuit.ChangeKind]bool
	// tune, when set, is the instrument and pitch a note is changed to.
	tune *[2]uint8
}

func (g *guardLog) guard(_ *world.Region, c *circuit.Change) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	kept := *c
	kept.Moves, kept.Breaks = slices.Clone(c.Moves), slices.Clone(c.Breaks)
	g.asked = append(g.asked, kept)
	if c.Kind == circuit.Note && g.tune != nil {
		c.Instrument, c.Pitch = g.tune[0], g.tune[1]
	}
	return !g.refuse[c.Kind]
}

func (g *guardLog) set(kind circuit.ChangeKind, refuse bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refuse[kind] = refuse
}

// of is what the guard was asked of kind.
func (g *guardLog) of(kind circuit.ChangeKind) []circuit.Change {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []circuit.Change
	for _, c := range g.asked {
		if c.Kind == kind {
			out = append(out, c)
		}
	}
	return out
}

// A piston asks before it pushes, with what moves and what breaks: refused it stays in and
// asks again while it has power; let through it pushes. It asks before it pulls back:
// refused its arm stays out, let through it goes in.
func TestPistonAsksTheGuard(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	g := &guardLog{refuse: map[circuit.ChangeKind]bool{circuit.Extend: true}}
	w.circuits.SetGuard(g.guard)
	piston := w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(3)})
	stone := w.state(t, "minecraft:stone", nil)
	torch := w.state(t, "minecraft:torch", nil)
	block := w.state(t, "minecraft:redstone_block", nil)
	at := cube.Pos{1, surfaceY, 8}
	first := cube.Pos{1, surfaceY, 7}
	moved := cube.Pos{1, surfaceY, 6}
	power := cube.Pos{1, surfaceY, 9}
	w.run(func(r *world.Region) {
		place(r, at, piston)
		place(r, first, stone)
		r.SetBlock(moved, 0, torch)
		place(r, power, block)
	})
	w.wait(t, func(*world.Region) bool { return len(g.of(circuit.Extend)) >= 2 })
	c := g.of(circuit.Extend)[0]
	if c.Pos != at || c.Facing != cube.FaceNorth || c.Sticky || !slices.Equal(c.Moves, []cube.Pos{first}) || !slices.Equal(c.Breaks, []cube.Pos{moved}) {
		t.Errorf("asked %+v", c)
	}
	w.run(func(r *world.Region) {
		if w.name(r, first) != "minecraft:stone" || w.name(r, moved) != "minecraft:torch" {
			t.Errorf("refused, the piston moved: %s, %s", w.name(r, first), w.name(r, moved))
		}
	})
	g.set(circuit.Extend, false)
	w.wait(t, func(r *world.Region) bool {
		return w.name(r, first) == "minecraft:piston_arm_collision" && w.name(r, moved) == "minecraft:stone"
	})
	select {
	case pos := <-w.fell:
		if pos != moved {
			t.Errorf("broke %v", pos)
		}
	case <-time.After(10 * time.Second):
		t.Error("the torch never broke")
	}

	g.set(circuit.Retract, true)
	w.run(func(r *world.Region) { place(r, power, w.reg.Blocks.Air()) })
	w.wait(t, func(*world.Region) bool { return len(g.of(circuit.Retract)) >= 2 })
	if c := g.of(circuit.Retract)[0]; c.Pos != at || c.Facing != cube.FaceNorth || c.Sticky || len(c.Moves) != 0 || len(c.Breaks) != 0 {
		t.Errorf("asked %+v", c)
	}
	w.run(func(r *world.Region) {
		if n := w.name(r, first); n != "minecraft:piston_arm_collision" {
			t.Errorf("refused, the arm went in: %s", n)
		}
	})
	// Power back on while it waits: it stops asking to go in.
	w.run(func(r *world.Region) { place(r, power, block) })
	time.Sleep(200 * time.Millisecond)
	asked := len(g.of(circuit.Retract))
	time.Sleep(300 * time.Millisecond)
	if n := len(g.of(circuit.Retract)); n != asked {
		t.Errorf("powered, it asked to go in %d more times", n-asked)
	}
	g.set(circuit.Retract, false)
	w.run(func(r *world.Region) { place(r, power, w.reg.Blocks.Air()) })
	w.wait(t, func(r *world.Region) bool {
		return w.name(r, first) == "minecraft:air" && w.name(r, moved) == "minecraft:stone"
	})
}

// A sticky piston asks before it pulls, with what it pulls: refused, the block and the arm
// stay out; let through, the block comes back.
func TestStickyPistonAsksTheGuard(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	g := &guardLog{refuse: map[circuit.ChangeKind]bool{}}
	w.circuits.SetGuard(g.guard)
	piston := w.state(t, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(3)})
	stone := w.state(t, "minecraft:stone", nil)
	block := w.state(t, "minecraft:redstone_block", nil)
	at := cube.Pos{1, surfaceY, 8}
	first := cube.Pos{1, surfaceY, 7}
	moved := cube.Pos{1, surfaceY, 6}
	power := cube.Pos{1, surfaceY, 9}
	w.run(func(r *world.Region) {
		place(r, at, piston)
		place(r, first, stone)
		place(r, power, block)
	})
	w.wait(t, func(r *world.Region) bool {
		return w.name(r, first) == "minecraft:sticky_piston_arm_collision" && w.name(r, moved) == "minecraft:stone"
	})
	if c := g.of(circuit.Extend); len(c) != 1 || !c[0].Sticky || !slices.Equal(c[0].Moves, []cube.Pos{first}) {
		t.Errorf("asked %+v", c)
	}
	g.set(circuit.Retract, true)
	w.run(func(r *world.Region) { place(r, power, w.reg.Blocks.Air()) })
	w.wait(t, func(*world.Region) bool { return len(g.of(circuit.Retract)) >= 2 })
	if c := g.of(circuit.Retract)[0]; c.Pos != at || !c.Sticky || !slices.Equal(c.Moves, []cube.Pos{moved}) || len(c.Breaks) != 0 {
		t.Errorf("asked %+v", c)
	}
	w.run(func(r *world.Region) {
		if w.name(r, first) != "minecraft:sticky_piston_arm_collision" || w.name(r, moved) != "minecraft:stone" {
			t.Errorf("refused, the piston pulled: %s, %s", w.name(r, first), w.name(r, moved))
		}
		// Out and still, it carries nothing: a refusal leaves no pull behind in what is saved
		// and what the client draws.
		if be, ok := r.BlockEntity(at); ok {
			if l, list := be.SaveData(at)["AttachedBlocks"].([]any); !list || len(l) != 0 {
				t.Errorf("refused, the piston keeps %v", be.SaveData(at)["AttachedBlocks"])
			}
		} else {
			t.Error("no piston block entity")
		}
	})
	g.set(circuit.Retract, false)
	w.wait(t, func(r *world.Region) bool {
		return w.name(r, first) == "minecraft:stone" && w.name(r, moved) == "minecraft:air"
	})
}

// A sticky piston whose pushed block became obsidian, which cannot move, asks to go in
// pulling nothing, and the obsidian stays. (Obsidian beside a slime block no longer holds it,
// as in BDS: it is left behind and the slime block comes back.)
func TestStickyPistonAsksToPullNothing(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	g := &guardLog{refuse: map[circuit.ChangeKind]bool{}}
	w.circuits.SetGuard(g.guard)
	piston := w.state(t, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(3)})
	slime := w.state(t, "minecraft:slime", nil)
	obsidian := w.state(t, "minecraft:obsidian", nil)
	block := w.state(t, "minecraft:redstone_block", nil)
	// One up, so the slime block has no ground under it to take along.
	at := cube.Pos{1, surfaceY + 1, 8}
	first := cube.Pos{1, surfaceY + 1, 7}
	moved := cube.Pos{1, surfaceY + 1, 6}
	power := cube.Pos{1, surfaceY + 1, 9}
	w.run(func(r *world.Region) {
		place(r, at, piston)
		place(r, first, slime)
		place(r, power, block)
	})
	w.wait(t, func(r *world.Region) bool {
		return w.name(r, first) == "minecraft:sticky_piston_arm_collision" && w.name(r, moved) == "minecraft:slime"
	})
	w.run(func(r *world.Region) {
		place(r, moved, obsidian)
		place(r, power, w.reg.Blocks.Air())
	})
	w.wait(t, func(r *world.Region) bool { return w.name(r, first) == "minecraft:air" })
	if c := g.of(circuit.Retract); len(c) != 1 || len(c[0].Moves) != 0 || len(c[0].Breaks) != 0 {
		t.Errorf("asked %+v", c)
	}
	w.run(func(r *world.Region) {
		if n := w.name(r, moved); n != "minecraft:obsidian" {
			t.Errorf("the obsidian became %s", n)
		}
	})
}

// A note block asks before it plays, used, hit or powered: refused nothing is heard, though a
// use still tunes it; the guard may change the instrument and the note, which is kept to 24.
func TestNoteBlockAsksTheGuard(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	g := &guardLog{refuse: map[circuit.ChangeKind]bool{circuit.Note: true}}
	w.circuits.SetGuard(g.guard)
	var mu sync.Mutex
	var heard []packet.BlockEvent
	v := w.d.AddViewer(func(pk packet.Packet) {
		if e, ok := pk.(*packet.BlockEvent); ok {
			mu.Lock()
			heard = append(heard, *e)
			mu.Unlock()
		}
	}, func() {})
	t.Cleanup(v.Close)
	v.Move(mcdb.ChunkPos{}, 4)
	select {
	case <-v.Ready():
	case <-time.After(time.Minute):
		t.Fatal("zone never loaded")
	}
	played := func() []packet.BlockEvent {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(heard)
	}
	at := cube.Pos{4, surfaceY, 4}
	note := w.state(t, "minecraft:noteblock", nil)
	w.run(func(r *world.Region) {
		place(r, at, note)
		w.circuits.UseBlock(r, at, note)
		w.circuits.AttackBlock(r, at, note)
	})
	if c := g.of(circuit.Note); len(c) != 2 || c[0].Pos != at || c[0].Pitch != 1 || c[1].Pitch != 1 {
		t.Errorf("asked %+v", c)
	}
	// The ground under the flat world's air is grass: no listed block, the harp.
	if c := g.of(circuit.Note); len(c) > 0 && c[0].Instrument != 0 {
		t.Errorf("asked about instrument %d", c[0].Instrument)
	}
	time.Sleep(200 * time.Millisecond)
	if p := played(); len(p) != 0 {
		t.Errorf("refused, heard %+v", p)
	}
	g.set(circuit.Note, false)
	g.mu.Lock()
	g.tune = &[2]uint8{14, 30}
	g.mu.Unlock()
	w.run(func(r *world.Region) { place(r, at.Side(cube.FaceWest), w.state(t, "minecraft:redstone_block", nil)) })
	w.wait(t, func(*world.Region) bool { return len(played()) > 0 })
	if p := played()[0]; p.EventType != 14 || p.EventData != 24 {
		t.Errorf("played instrument %d note %d, want 14 and 24", p.EventType, p.EventData)
	}
	if c := g.of(circuit.Note); len(c) != 3 || c[2].Pitch != 1 {
		t.Errorf("asked %+v", c)
	}
}
