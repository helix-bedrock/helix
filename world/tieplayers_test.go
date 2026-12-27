package world

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/world/hxdb"
	"github.com/helix-bedrock/world/mcdb"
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
	for end := time.Now().Add(5 * time.Second); stored() != n; time.Sleep(5 * time.Millisecond) {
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
