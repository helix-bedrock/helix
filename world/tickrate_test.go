package world

import (
	"testing"
	"time"

	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// TestTickLength checks that a shorter tick runs the regions and the world's tick count
// faster, and that the normal length brings them back to 20 a second.
func TestTickLength(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 2)
	waitFor(t, "a region", func() bool { return len(d.Regions()) == 1 })

	d.sched.SetTickLength(5 * time.Millisecond)
	defer d.sched.SetTickLength(TickDuration)
	if got := d.TickLength(); got != 5*time.Millisecond {
		t.Fatalf("tick length %v, want 5ms", got)
	}
	start := d.CurrentTick()
	waitFor(t, "200 TPS", func() bool { return d.TPS() > 100 })
	time.Sleep(200 * time.Millisecond)
	if n := d.CurrentTick() - start; n < 30 {
		t.Errorf("world tick advanced %d in over 200ms at 200 TPS", n)
	}

	d.sched.SetTickLength(TickDuration)
	waitFor(t, "20 TPS", func() bool { return d.TPS() <= MaxTPS })
	start = d.CurrentTick()
	time.Sleep(200 * time.Millisecond)
	if n := d.CurrentTick() - start; n > 5 {
		t.Errorf("world tick advanced %d in 200ms at 20 TPS", n)
	}
}
