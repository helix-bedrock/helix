package world

import "testing"

// BenchmarkEntityRegion is many thinking entities asking for their region at once, as items
// and mobs do in a region's parallel think: through the dimension's lock (locked), as
// Region did, and as Region does now. Must report 0 allocs/op.
func BenchmarkEntityRegion(b *testing.B) {
	d := &Dimension{}
	r := &Region{}
	e := &Entity{d: d}
	e.setRegion(r)
	b.Run("locked", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				d.mu.Lock()
				got := e.region
				d.mu.Unlock()
				if got != r {
					b.Fatal("wrong region")
				}
			}
		})
	})
	b.Run("now", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				if e.Region() != r {
					b.Fatal("wrong region")
				}
			}
		})
	})
}
