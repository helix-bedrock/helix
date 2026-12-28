package world_test

import (
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// addingTicker runs add in a block's queued tick.
type addingTicker struct {
	regiontest.TickLog
	add func(r *world.Region)
}

func (a *addingTicker) RandomTicks(uint32, uint8) bool { return false }

func (a *addingTicker) QueuedTick(r *world.Region, _ cube.Pos, _ uint32) { a.add(r) }

// TestAddedEntityFirstTick adds entities from every part of a tick. As measured on BDS 1.26.70,
// one added before the chunks tick or by a block's tick ticks in that same tick (a summoned mob, a
// falling block, what a dispenser throws), one an entity adds in the next (a mob's drops). A
// player near by is shown each before it ticks, but a block's after.
func TestAddedEntityFirstTick(t *testing.T) {
	reg := regtest.Vanilla(t)
	ticker := &addingTicker{}
	d := regiontest.OpenFlat(t, reg, func(c *world.Config) { c.Ticker = ticker })
	hold := d.KeepLoaded(world.Chunks(mcdb.ChunkPos{}), true)
	defer hold.Release()

	var log []string // on the region only
	v := d.AddViewer(func(pk packet.Packet) {
		if a, ok := pk.(*packet.AddActor); ok {
			log = append(log, "shown "+a.EntityType)
			// The first tick takes each a block up.
			want := mgl32.Vec3{5, 60, 5}
			if a.EntityType == "block" {
				want[1]++
			}
			if a.Position != want {
				t.Errorf("%s shown at %v, want %v", a.EntityType, a.Position, want)
			}
		}
	}, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 4)
	<-v.Ready()
	d.AddEntity(world.EntityConfig{UniqueID: 1, RuntimeID: 1, Viewer: v, Pos: mgl32.Vec3{8, 60, 8}})

	first, added := map[string]int64{}, map[string]int64{}
	// done is told once every entity ticked: no asking meanwhile, which queues work at the chunk
	// too, at any moment of its tick.
	done := make(chan struct{})
	id := int64(1)
	add := func(r *world.Region, name string, then func(r *world.Region)) {
		id++
		added[name] = r.CurrentTick()
		d.AddEntity(world.EntityConfig{
			UniqueID: id, RuntimeID: uint64(id), Pos: mgl32.Vec3{5, 60, 5}, //nolint:gosec // a small count
			Added: func(*world.Entity) { log = append(log, "added "+name) },
			Spawn: func(e *world.Entity) []packet.Packet {
				return []packet.Packet{&packet.AddActor{EntityType: name, Position: e.Position()}}
			},
			Input: func(e *world.Entity) {
				if _, ok := first[name]; ok {
					return
				}
				first[name] = e.Region().CurrentTick()
				log = append(log, "ticks "+name)
				e.Apply(world.Movement{Pos: e.Position().Add(mgl32.Vec3{0, 1, 0})})
				if then != nil {
					then(e.Region())
				}
				if len(first) == 3 {
					close(done)
				}
			},
		})
	}
	// Work something else queued at the chunk before its blocks tick does not hold their entity up.
	var other func(r *world.Region)
	other = func(*world.Region) {
		if len(first) < 3 {
			d.RunAt(mcdb.ChunkPos{}, other)
		}
	}
	ticker.add = func(r *world.Region) { add(r, "block", nil) }
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		if len(r.AppendPlayers(nil)) != 1 {
			t.Error("the player is not here")
		}
		add(r, "queued", func(r *world.Region) { add(r, "entity", nil) })
		d.RunAt(mcdb.ChunkPos{}, other)
		b, _ := r.Block(cube.Pos{1, -64, 1}, 0)
		r.ScheduleTick(cube.Pos{1, -64, 1}, b, 3, 0)
	})
	select {
	case <-done:
	case <-time.After(testwait.Limit):
		t.Fatal("the entities never ticked")
	}
	regiontest.Run(d, mcdb.ChunkPos{}, func(*world.Region) {
		for name, late := range map[string]int64{"queued": 0, "block": 0, "entity": 1} {
			if got := first[name] - added[name]; got != late {
				t.Errorf("%s: first ticks %d after it is added, want %d", name, got, late)
			}
			i, j, k := slices.Index(log, "added "+name), slices.Index(log, "shown "+name), slices.Index(log, "ticks "+name)
			if name == "block" {
				j, k = k, j
			}
			if i < 0 || j < i || k < j {
				t.Errorf("%s: order %v", name, log)
			}
		}
	})
}
