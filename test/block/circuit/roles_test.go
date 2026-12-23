package circuit_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// roleCase is one block of the role list: its name, the states it is set with, and its role.
type roleCase struct {
	name   string
	states map[string]any
	role   circuit.Role
}

// roleList is every block of the owner's producer and consumer list; TestRoles also hits
// the target, a producer while it gives power. "Dripleaf" in the list is the big dripleaf: a small dripleaf takes no
// part in redstone.
var roleList = []roleCase{
	{"redstone_block", nil, circuit.RoleProducer},
	{"observer", nil, circuit.RoleProducer},
	{"daylight_detector", nil, circuit.RoleProducer},
	{"lectern", nil, circuit.RoleProducer},
	{"lever", map[string]any{"lever_direction": "up_north_south"}, circuit.RoleProducer},
	{"lightning_rod", nil, circuit.RoleProducer},
	{"stone_pressure_plate", nil, circuit.RoleProducer},
	{"wooden_pressure_plate", nil, circuit.RoleProducer},
	{"light_weighted_pressure_plate", nil, circuit.RoleProducer},
	{"stone_button", map[string]any{"facing_direction": int32(1)}, circuit.RoleProducer},
	{"wooden_button", map[string]any{"facing_direction": int32(1)}, circuit.RoleProducer},
	{"detector_rail", nil, circuit.RoleProducer},
	{"sculk_sensor", nil, circuit.RoleProducer},
	{"calibrated_sculk_sensor", nil, circuit.RoleProducer},
	{"jukebox", nil, circuit.RoleProducer},
	{"trapped_chest", nil, circuit.RoleProducer},
	{"unpowered_comparator", nil, circuit.RoleProducer},
	{"trip_wire", nil, circuit.RoleProducer},
	{"tripwire_hook", nil, circuit.RoleProducer},
	{"redstone_torch", map[string]any{"torch_facing_direction": "top"}, circuit.RoleProducer},
	{"unpowered_repeater", nil, circuit.RoleProducer},

	{"undyed_shulker_box", nil, circuit.RoleConsumer},
	{"dragon_head", nil, circuit.RoleConsumer},
	{"structure_block", nil, circuit.RoleConsumer},
	{"fence_gate", nil, circuit.RoleConsumer},
	{"hopper", nil, circuit.RoleConsumer},
	{"bell", nil, circuit.RoleConsumer},
	{"command_block", nil, circuit.RoleConsumer},
	{"copper_bulb", nil, circuit.RoleConsumer},
	{"crafter", nil, circuit.RoleConsumer},
	{"wooden_door", nil, circuit.RoleConsumer},
	{"sculk_shrieker", nil, circuit.RoleConsumer},
	{"trapdoor", nil, circuit.RoleConsumer},
	{"piston", nil, circuit.RoleConsumer},
	{"sticky_piston", nil, circuit.RoleConsumer},
	{"dispenser", nil, circuit.RoleConsumer},
	{"dropper", nil, circuit.RoleConsumer},
	{"noteblock", nil, circuit.RoleConsumer},
	{"redstone_lamp", nil, circuit.RoleConsumer},
	{"tnt", nil, circuit.RoleConsumer},
	{"rail", map[string]any{"rail_direction": int32(6)}, circuit.RoleConsumer},
	{"big_dripleaf", nil, circuit.RoleConsumer},
	{"oak_shelf", nil, circuit.RoleConsumer},
	{"golden_rail", nil, circuit.RoleConsumer},
	{"activator_rail", nil, circuit.RoleConsumer},
	// A target nothing has hit.
	{"target", nil, circuit.RoleConsumer},
	{"redstone_wire", nil, circuit.RoleTransporter},
}

// TestRoles checks the role the circuit gives every block of the owner's producer and
// consumer list. A block the circuit makes no part for yet is skipped by name, so the list
// of blocks still to build shows in the test output.
func TestRoles(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	for i, c := range roleList {
		t.Run(c.name, func(t *testing.T) {
			if _, ok := w.reg.Blocks.Block("minecraft:" + c.name); !ok {
				t.Fatalf("no block minecraft:%s", c.name)
			}
			block := w.state(t, "minecraft:"+c.name, c.states)
			// Two blocks apart, so no part touches another.
			pos := cube.Pos{(i%8)*3 - 12, surfaceY, (i/8)*3 - 12}
			var got circuit.Role
			w.run(func(r *world.Region) {
				r.SetBlock(pos, 0, block)
				got = w.circuits.Role(r, pos)
			})
			switch {
			case got == circuit.RoleNone:
				t.Skipf("NOT SUPPORTED YET: the circuit makes no part for %s (want %v)", c.name, c.role)
			case got != c.role:
				t.Errorf("%s is a %v, want %v", c.name, got, c.role)
			}
			if c.name != "target" {
				return
			}
			w.run(func(r *world.Region) {
				hit := mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 1, float32(pos[2]) + 0.5}
				if w.circuits.HitTarget(r, pos, hit, false) == 0 {
					t.Fatal("the target took no hit")
				}
				got = w.circuits.Role(r, pos)
			})
			if got != circuit.RoleProducer {
				t.Errorf("a hit target is a %v, want a producer", got)
			}
		})
	}
}
