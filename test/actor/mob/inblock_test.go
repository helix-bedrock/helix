package mob_test

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// inRegion runs fn on the region of an empty world's first chunks.
func inRegion(t *testing.T, fn func(reg *registry.Registry, r *world.Region)) {
	t.Helper()
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		t.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes = db, reg.Blocks, reg.Biomes
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-v.Ready():
	case <-time.After(testwait.Limit):
		t.Fatal("zone never loaded")
	}
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		fn(reg, r)
	})
}

// slowdown is a block's slowdown per axis as the physics take it.
func slowdown(v mgl32.Vec3) physics.Vec3 { return physics.Vec3{X: v[0], Y: v[1], Z: v[2]} }

// TestSlowdownFall checks a slowing block clears the fall distance, and two kinds at once
// slow by the lower of each axis but leave the fall distance.
func TestSlowdownFall(t *testing.T) {
	inRegion(t, func(reg *registry.Registry, r *world.Region) {
		blocks := mob.NewBlocks(reg.Blocks)
		low := func(a, b physics.Vec3) physics.Vec3 {
			return physics.Vec3{X: min(a.X, b.X), Y: min(a.Y, b.Y), Z: min(a.Z, b.Z)}
		}
		web, snow := slowdown(shape.SlowWeb), slowdown(shape.SlowPowderSnow)
		for _, c := range []struct {
			feet, head string
			slow       physics.Vec3
			fall       float32
		}{
			{blockname.Air, blockname.Air, physics.Vec3{}, 3},
			{blockname.Web, blockname.Air, web, 0},
			{blockname.Web, blockname.Web, web, 0},
			{blockname.Web, blockname.PowderSnow, low(web, snow), 3},
		} {
			for i, name := range []string{c.feet, c.head} {
				id, ok := reg.Blocks.Block(name)
				if !ok {
					t.Errorf("no block %s", name)
				}
				r.SetBlock(cube.Pos{8, 100 + i, 8}, 0, id)
			}
			_, in := mob.InsideMob(inside.Open(), mob.Bare{Runtime: &mob.Runtime{Blocks: blocks}, Region: r})
			in.Body.Box = path.Box{Min: path.Vec3{X: 8.2, Y: 100, Z: 8.2}, Max: path.Vec3{X: 8.8, Y: 101.8, Z: 8.8}}
			in.Body.FallDistance = 3
			in.SlowInBlocks()
			if in.Body.Slowdown != c.slow || in.Body.FallDistance != c.fall {
				t.Errorf("%s under %s: slowed %v with fall %v, want %v and %v", c.feet, c.head, in.Body.Slowdown, in.Body.FallDistance, c.slow, c.fall)
			}
		}
	})
}

// griefingEnv is an engine where mobs may change blocks.
type griefingEnv struct{ mob.Env }

func (griefingEnv) MobGriefing() bool { return true }

// TestSettingsInLava checks a mob in lava paths as any other: BDS tells its pathfinder of
// water around the mob, never of lava.
func TestSettingsInLava(t *testing.T) {
	inRegion(t, func(reg *registry.Registry, r *world.Region) {
		blocks := mob.NewBlocks(reg.Blocks)
		lava, _ := reg.Blocks.Block(blockname.Lava)
		r.SetBlock(cube.Pos{8, 100, 8}, 0, lava)
		_, in := mob.InsideMob(inside.Open(), mob.Bare{Runtime: &mob.Runtime{Blocks: blocks, Env: griefingEnv{}}, Region: r})
		in.Body.Pos = path.Vec3{X: 8.5, Y: 100, Z: 8.5}
		in.Body.Box = path.Box{Min: path.Vec3{X: 8.2, Y: 100, Z: 8.2}, Max: path.Vec3{X: 8.8, Y: 101.8, Z: 8.8}}
		if !in.TouchesMaterial(in.Body.Box, path.MaterialLava) {
			t.Error("the mob does not stand in lava")
		}
		if in.PathSettings().InLava {
			t.Error("the pathfinder is told of the lava")
		}
	})
}
