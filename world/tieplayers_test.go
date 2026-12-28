package world

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/world/hxdb"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/internal/testwait"
)

// TestTiedPlayersWithoutChunks has one player take another's items where no chunk is loaded, with
// the disk refusing at first, and checks that the two are only ever stored together.
func TestTiedPlayersWithoutChunks(t *testing.T) {
	reg := vanillaRegistry(t)
	db, err := hxdb.Config{Blocks: reg.Blocks}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	d, other := openDim(t, reg, t.TempDir())
	defer func() { _ = other.Close() }()
	defer func() { _ = d.Close() }()
	store := &gatedStore{DB: db}
	d.saves = NewPlayerSaves(store, nil)
	n := [2]int32{0, 60}
	var es [2]*Entity
	for i := range es {
		v := d.AddViewer(func(packet.Packet) {}, func() {})
		defer v.Close()
		es[i] = d.NewEntity(EntityConfig{
			UniqueID: int64(i + 1), RuntimeID: uint64(i + 1), Pos: mgl32.Vec3{8, 64, 8}, Viewer: v, //nolint:gosec // small
			Spawn: func(*Entity) []packet.Packet { return nil },
			SavePlayer: func(*Entity) (mcdb.LinkedPlayer, bool) {
				return mcdb.LinkedPlayer{IDs: gemPlayer(i), Data: map[string]any{"diamonds": n[i]}}, true
			},
		})
		if err := d.saves.StorePlayer(gemPlayer(i), map[string]any{"diamonds": n[i]}); err != nil {
			t.Fatal(err)
		}
	}
	stored := func() (at [2]int32) {
		for i := range at {
			data, _, err := db.LoadPlayer(gemPlayer(i))
			if err != nil {
				t.Fatal(err)
			}
			at[i], _ = data["diamonds"].(int32)
		}
		return at
	}
	r := &Region{d: d, chunks: map[mcdb.ChunkPos]*Chunk{}}
	es[0].region, es[1].region = r, r
	store.all(gateRefuses)
	n = [2]int32{60, 0}
	r.source = tieSource{e: es[0]}
	es[1].ItemsMoved()
	r.source = tieSource{}
	if !r.SaveTied(es[0]) || es[1].tied != nil {
		t.Fatal("the two players are not saved together")
	}
	// One's own save meanwhile must not go alone either.
	store.player.Store(gateOpen)
	if err := d.saves.StorePlayer(gemPlayer(0), map[string]any{"diamonds": n[0]}); err != nil {
		t.Fatal(err)
	}
	if got := stored(); got != [2]int32{0, 60} {
		t.Fatalf("stored %v while the disk refuses the two together", got)
	}
	store.all(gateOpen)
	for end := time.Now().Add(testwait.Limit); stored() != n; time.Sleep(5 * time.Millisecond) {
		if err := d.saves.Flush(); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(end) {
			t.Fatalf("stored %v, want %v", stored(), n)
		}
	}
	es[0].region, es[1].region = nil, nil
	if len(d.saves.players) > 0 {
		t.Error("players are still kept")
	}
}

// TestTiedPlayersSavedBeforeSplit has one player take another's items where no chunk is loaded, and the
// region about to split between them: both must be saved by then, as each may be in a region of its own after it.
func TestTiedPlayersSavedBeforeSplit(t *testing.T) {
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	n := [2]int32{0, 60}
	r := &Region{d: d, chunks: map[mcdb.ChunkPos]*Chunk{}, reshaped: true}
	for i := range n {
		v := d.AddViewer(func(packet.Packet) {}, func() {})
		defer v.Close()
		e := d.NewEntity(EntityConfig{
			UniqueID: int64(i + 1), RuntimeID: uint64(i + 1), Viewer: v, //nolint:gosec // small
			Spawn: func(*Entity) []packet.Packet { return nil },
			SavePlayer: func(*Entity) (mcdb.LinkedPlayer, bool) {
				return mcdb.LinkedPlayer{IDs: gemPlayer(i), Data: map[string]any{"diamonds": n[i]}}, true
			},
		})
		e.region = r
		r.players = append(r.players, e)
	}
	n = [2]int32{60, 0}
	r.source = tieSource{e: r.players[0]}
	r.players[1].ItemsMoved()
	r.source = tieSource{}
	r.handOff()
	for i, e := range r.players {
		if e.tied != nil {
			t.Errorf("player %d is still tied when the region splits", i)
		}
		waitFor(t, "the player in the store", func() bool {
			data, ok, err := db.LoadPlayer(gemPlayer(i))
			got, _ := data["diamonds"].(int32)
			return err == nil && ok && got == n[i]
		})
		e.region = nil
	}
}

// TestTiedPlayersNeverSplitApart has a region with two parts far from each other, as after it merged for a chunk it
// holds far away, taken in by one just made beside it: that splits the parts, and two players still tied to each other must not end up in two regions.
func TestTiedPlayersNeverSplitApart(t *testing.T) {
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	here, beside, far := sectionPos{}, sectionPos{d.conf.MergeDistance, 0}, sectionPos{4 * d.conf.MergeDistance, 0}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closing = true // nothing ticks by itself here
	defer func() { d.closing = false }()
	made := func(s sectionPos) *Region {
		r := d.newRegion(time.Now())
		d.claim(r, s)
		return r
	}
	r, o := made(here), made(far)
	r.reshaped, o.reshaped = false, false // both ticked before
	r.sectionHolds[here], r.sectionHolds[far], r.contested = 1, 1, true
	d.maintain(r)
	if len(r.sections) != 2 {
		t.Fatalf("the region has %d sections, want both parts", len(r.sections))
	}
	saved := [2]bool{}
	for i, s := range []sectionPos{here, far} {
		v := &Viewer{d: d, region: r, lastCentre: mcdb.ChunkPos{s[0] << d.conf.SectionShift, 0}}
		r.viewers = append(r.viewers, v)
		e := d.NewEntity(EntityConfig{
			UniqueID: int64(i + 1), RuntimeID: uint64(i + 1), Viewer: v, //nolint:gosec // small
			SavePlayer: func(*Entity) (mcdb.LinkedPlayer, bool) {
				saved[i] = true
				return mcdb.LinkedPlayer{IDs: gemPlayer(i), Data: map[string]any{}}, true
			},
		})
		e.region = r
		r.entities, r.players = append(r.entities, e), append(r.players, e)
	}
	a, b := r.players[0], r.players[1]
	r.source = tieSource{e: a}
	b.ItemsMoved()
	r.source = tieSource{}
	// The new region's first tick ends after r's: it takes r in.
	n := made(beside)
	n.sectionHolds[beside] = 1
	for range 2 {
		d.mu.Unlock()
		n.handOff()
		d.mu.Lock()
		d.maintain(n)
		if a.region != b.region && (a.tied != nil || b.tied != nil) {
			t.Fatal("the region split between two players still tied to each other")
		}
	}
	if a.region == b.region || saved != [2]bool{true, true} {
		t.Errorf("after the next tick: one region %v, saved %v; want two, and both saved", a.region == b.region, saved)
	}
	for _, e := range []*Entity{a, b} {
		if e.region.state != stateDead {
			d.kill(e.region)
		}
	}
}
