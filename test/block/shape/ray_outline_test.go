package shape_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// stateWith is block name's default state with the states in set changed, each to a value of
// the type the default has.
func stateWith(t *testing.T, blocks *registry.Blocks, name string, set map[string]any) uint32 {
	t.Helper()
	id, ok := blocks.Block(name)
	if !ok {
		t.Fatalf("no %s", name)
	}
	all := map[string]any{}
	for k, v := range blocks.States(id) {
		all[k] = v
	}
	for k, v := range set {
		if n, isNum := v.(int); isNum {
			switch all[k].(type) {
			case uint8:
				v = uint8(n) //nolint:gosec // 0 or 1
			case int32:
				v = int32(n) //nolint:gosec // small
			}
		}
		all[k] = v
	}
	if id, ok = blocks.StateID(name, all); !ok {
		t.Fatalf("no state %s %v", name, all)
	}
	return id
}

// Fences and walls clip every ray against one outline box, as BDS 1.26.70: the box around
// their arms, a fence's 1 high and a wall's 0.8125 high, or 0.9999 with a post or a tall arm
// (measured with arrows and snowballs: a snowball over a straight wall lands on its top at
// 0.8125). Glow lichen has no box for a ray: a shot passes it to the stone behind.
func TestRayOutline(t *testing.T) {
	s, _ := servertest.Run(t, servertest.Config(t))
	d := s.Host().Overworld()
	ticket := d.KeepLoaded(world.Radius(8, 8, 16), true)
	defer ticket.Release()
	blocks := s.Registry().Blocks
	none, short, tall := statename.ValueNone, statename.ValueShort, statename.ValueTall
	wall := func(post int, arm string) uint32 {
		return stateWith(t, blocks, blockname.CobblestoneWall, map[string]any{statename.WallPostBit: post,
			statename.WallConnectionTypeNorth: arm, statename.WallConnectionTypeSouth: arm,
			statename.WallConnectionTypeEast: none, statename.WallConnectionTypeWest: none})
	}
	corner := stateWith(t, blocks, blockname.OakFence, map[string]any{statename.ConnectionNorth: 1, statename.ConnectionEast: 1})
	stone, _ := blocks.Block(blockname.Stone)
	lichen := stateWith(t, blocks, blockname.GlowLichen, map[string]any{statename.MultiFaceDirectionBits: 32})
	shapes := shape.Shapes{Blocks: blocks}
	cases := []struct {
		name     string
		block    uint32
		from, to mgl32.Vec3
		hit      bool
		y, x     float32
	}{
		{"short wall, onto the top", wall(0, short), mgl32.Vec3{1.4, 1.5, 0.5}, mgl32.Vec3{1.4, 0.5, 0.5}, true, 0.8125, 1.4},
		{"short wall, side", wall(0, short), mgl32.Vec3{0.5, 0.5, 0.5}, mgl32.Vec3{1.5, 0.5, 0.5}, true, 0.5, 1.3125},
		{"tall wall, over a short one's top", wall(0, tall), mgl32.Vec3{0.5, 0.9, 0.5}, mgl32.Vec3{1.5, 0.9, 0.5}, true, 0.9, 1.3125},
		{"wall post, over a short one's top", wall(1, short), mgl32.Vec3{0.5, 0.9, 0.5}, mgl32.Vec3{1.5, 0.9, 0.5}, true, 0.9, 1.25},
		{"fence corner, the filled corner", corner, mgl32.Vec3{2.5, 0.5, 0.1}, mgl32.Vec3{1.5, 0.5, 0.1}, true, 0.5, 2},
		{"lichen, passed", lichen, mgl32.Vec3{0.5, 0.5, 0.5}, mgl32.Vec3{1.99, 0.5, 0.5}, false, 0, 0},
	}
	servertest.WaitFor(t, "chunks", func() bool {
		loaded := false
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) { loaded = servertest.SquareLoaded(r, 1) })
		return loaded
	})
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		for i, c := range cases {
			base := mgl32.Vec3{0, 100, float32(i * 3)}
			at := cube.Pos{1, 100, i * 3}
			r.SetBlock(at, 0, c.block)
			if c.block == lichen {
				r.SetBlock(at.Side(cube.FaceEast), 0, stone)
			}
			from, to := base.Add(c.from), base.Add(c.to)
			v, block, _, _, hit := shape.Ray(r, from, to, 200, shapes.ForRay, shapes)
			if hit != c.hit {
				t.Errorf("%s: hit %v, want %v", c.name, hit, c.hit)
				continue
			}
			if !hit {
				continue
			}
			p := from.Add(to.Sub(from).Mul(float32(v))).Sub(base)
			if block != at || abs(p[1]-c.y) > 1e-4 || abs(p[0]-c.x) > 1e-4 {
				t.Errorf("%s: hit %v in %v, want x %v y %v in %v", c.name, p, block, c.x, c.y, at)
			}
		}
	})
}

func abs(f float32) float32 { return max(f, -f) }
