package mob

import (
	"testing"
	"time"

	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestSlowdownFall checks a slowing block clears the fall distance, and two kinds at once
// slow by the lower of each axis but leave the fall distance.
func TestSlowdownFall(t *testing.T) {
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
	case <-time.After(time.Minute):
		t.Fatal("zone never loaded")
	}
	blocks := NewBlocks(reg.Blocks)
	low := func(a, b physics.Vec3) physics.Vec3 {
		return physics.Vec3{X: min(a.X, b.X), Y: min(a.Y, b.Y), Z: min(a.Z, b.Z)}
	}
	done := make(chan struct{})
	d.RunAt(mcdb.ChunkPos{}, func(r *world.Region) {
		defer close(done)
		for _, c := range []struct {
			feet, head string
			slow       physics.Vec3
			fall       float32
		}{
			{blockname.Air, blockname.Air, physics.Vec3{}, 3},
			{blockname.Web, blockname.Air, slowWeb, 0},
			{blockname.Web, blockname.Web, slowWeb, 0},
			{blockname.Web, blockname.PowderSnow, low(slowWeb, slowPowderSnow), 3},
		} {
			for i, name := range []string{c.feet, c.head} {
				id, ok := reg.Blocks.Block(name)
				if !ok {
					t.Errorf("no block %s", name)
				}
				r.SetBlock(cube.Pos{8, 100 + i, 8}, 0, id)
			}
			m := &Mob{rt: &Runtime{Blocks: blocks}}
			m.v = view{r: r, blocks: blocks, m: m}
			m.body.Box = path.Box{Min: path.Vec3{X: 8.2, Y: 100, Z: 8.2}, Max: path.Vec3{X: 8.8, Y: 101.8, Z: 8.8}}
			m.body.FallDistance = 3
			m.blockSlowdown()
			if m.body.Slowdown != c.slow || m.body.FallDistance != c.fall {
				t.Errorf("%s under %s: slowed %v with fall %v, want %v and %v", c.feet, c.head, m.body.Slowdown, m.body.FallDistance, c.slow, c.fall)
			}
		}
	})
	<-done
}
