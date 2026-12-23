package world_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// An entity added right after its chunk is kept loaded stays, though nobody owned the section
// yet: both go to one region, in the order asked for. Two regions may tick in any order, and an
// entity that comes first leaves with its chunk before the hold is there.
func TestEntityAfterKeepLoadedStays(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	still, ok := d.Hold() // nothing ticks between the two
	if !ok {
		t.Fatal("no hold")
	}
	hold := d.KeepLoaded(world.Box(0, 0, 15, 15), true)
	defer hold.Release()
	e := d.AddEntity(world.EntityConfig{UniqueID: 1, RuntimeID: 1, Pos: mgl32.Vec3{8, 0, 8}})
	if n := len(d.Regions()); n != 1 {
		t.Errorf("%d regions for one chunk, want 1", n)
	}
	still.Release()
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		if e.Region() != r {
			t.Error("the entity is not in the region of its chunk")
		}
	})
}

// A ticket released before its region ever ticked leaves nothing behind: the sections claimed
// for it have no owner again.
func TestReleasedTicketLeavesNoRegion(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	still, ok := d.Hold()
	if !ok {
		t.Fatal("no hold")
	}
	d.KeepLoaded(world.Box(0, 0, 1000, 15), true).Release()
	still.Release()
	regiontest.Poll(t, "every region to end", func() bool { return len(d.Regions()) == 0 })
}
