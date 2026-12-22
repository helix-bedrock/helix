package world

import (
	"fmt"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/world/mcdb"
)

// BenchmarkEntityTicks is one tick of a region's chunks and of the entities in them: 10 or 200
// in each of 64 chunks, a tenth of them moving to and fro over a chunk border.
func BenchmarkEntityTicks(b *testing.B) {
	for _, each := range []int{10, 200} {
		b.Run(fmt.Sprint(each*64), func(b *testing.B) {
			reg := vanillaRegistry(b)
			d, db := openDimWith(b, reg, b.TempDir(), func(*Config) {})
			defer func() { _ = d.Close(); _ = db.Close() }()
			ticket := d.KeepLoaded(func(yield func(mcdb.ChunkPos) bool) {
				for i := range int32(64) {
					if !yield(mcdb.ChunkPos{i & 7, i >> 3}) {
						return
					}
				}
			}, true)
			defer ticket.Release()
			sum := 0
			for i := range each * 64 {
				at := mgl32.Vec3{float32(i&7)*16 + 8, 0, float32(i>>3&7)*16 + 8}
				crosses := i%10 == 0 && i&7 < 7
				d.AddEntity(EntityConfig{UniqueID: int64(i + 1), RuntimeID: uint64(i + 1), Pos: at, Input: func(e *Entity) {
					sum++
					if crosses {
						to := at
						if e.Position() == at {
							to[0] += 16
						}
						e.Apply(Movement{Pos: to})
					}
				}})
			}
			ready := make(chan struct{})
			var wait func(r *Region)
			wait = func(r *Region) {
				if len(r.entities) == each*64 && len(r.chunks) >= 64 && sum > 0 {
					close(ready)
					return
				}
				d.RunAt(mcdb.ChunkPos{}, wait)
			}
			d.RunAt(mcdb.ChunkPos{}, wait)
			<-ready
			done := make(chan struct{})
			d.RunAt(mcdb.ChunkPos{}, func(r *Region) {
				defer close(done)
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					r.ticks++
					r.listsHeld = true
					r.tickBlocks()
					r.tickActors()
					r.handOff()
				}
				b.StopTimer()
			})
			<-done
		})
	}
}
