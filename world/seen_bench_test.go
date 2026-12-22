package world

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// BenchmarkPublishSeen is what a tick spends on writing 1000 entities down for other regions:
// nothing in a world of one region.
func BenchmarkPublishSeen(b *testing.B) {
	for name, regions := range map[string]int32{"alone": 1, "two": 2} {
		b.Run(name, func(b *testing.B) {
			s := &Scheduler{}
			s.regions.Store(regions)
			d := &Dimension{sched: s}
			d.SetEntityLook(func(e *Entity, s *Seen, _ bool) { s.Lo, s.Hi, _ = e.ActorBox() })
			r := &Region{d: d}
			for i := range 1000 {
				r.entities = append(r.entities, &Entity{d: d, conf: EntityConfig{RuntimeID: uint64(i)}, pos: mgl32.Vec3{float32(i)}})
			}
			r.publishSeen()
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				r.ticks++
				r.publishSeen()
			}
		})
	}
}
