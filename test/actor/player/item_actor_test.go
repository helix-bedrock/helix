package player_test

import (
	"maps"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// TestItemSlidesPerBlock slides an item along a row of each block and checks the share of
// its horizontal speed one tick keeps, as BDS gives it: friction * 0.98 of the block under
// its feet, times 0.4 on slime or honey it stands on. Honey is a full block high, so an
// item lying on it only touches its cell and is not inside it: no second 0.4. Soul sand
// slows only mobs.
func TestItemSlidesPerBlock(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		keep float64
	}{
		{blockname.Stone, 0.6 * 0.98},
		{blockname.Ice, 0.98 * 0.98},
		{blockname.PackedIce, 0.98 * 0.98},
		{blockname.BlueIce, 0.989 * 0.98},
		{blockname.Slime, 0.8 * 0.98 * 0.4},
		{blockname.HoneyBlock, 0.8 * 0.98 * 0.4},
		{blockname.SoulSand, 0.6 * 0.98},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, y := playertest.OpenLine(t, c.name, nil)
			it := w.Drop(player.ItemStack{Name: itemname.Emerald, Count: 1}, mgl32.Vec3{10.5, float32(y) + 1 + player.ItemHalfSize, 3.5}, mgl32.Vec3{})
			w.Wait(t, func(*world.Region) bool { return playertest.Item(it).Resting() })
			const speed = 0.5
			var got float32
			w.Run(func(*world.Region) {
				it.SetVelocity(mgl32.Vec3{0, 0, speed})
				playertest.Item(it).Step()
				got = it.Velocity()[2] / speed
			})
			if math.Abs(float64(got)-c.keep) > 1e-4 {
				t.Fatalf("one tick keeps %v of the speed, want %v", got, c.keep)
			}
		})
	}
}

// TestItemTellsWhereFrom checks an item's packet names who dropped it and says that a rod caught it,
// and that an item from neither says nothing.
func TestItemTellsWhereFrom(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	at := mgl32.Vec3{10.5, float32(y) + 1, 5.5}
	w.Run(func(*world.Region) {
		for _, c := range []struct {
			thrower behavior.ID
			fished  bool
		}{{behavior.NoID, false}, {77, false}, {behavior.NoID, true}} {
			i := w.Host.SpawnItem(w.Dim, player.ItemStack{Name: itemname.Diamond, Count: 1}, at, mgl32.Vec3{})
			in := playertest.Item(i)
			*in.Thrower, *in.Fished = c.thrower, c.fished
			pk, ok := in.Shown()
			if !ok {
				t.Error("no packet")
				return
			}
			owner, has := pk.EntityMetadata[protocol.EntityDataKeyOwner]
			if has != (c.thrower != behavior.NoID) || has && owner != int64(c.thrower) || pk.FromFishing != c.fished {
				t.Errorf("thrower %d fished %v: owner %v, from fishing %v", c.thrower, c.fished, owner, pk.FromFishing)
			}
		}
	})
}

// ownerKey is where an item saves who dropped it.
const ownerKey = "OwnerID"

// TestItemKeepsThrower checks a dropped item is still its thrower's after a save, that an item from nobody has no owner
// then, and that clients are told, whose achievements ask for it.
func TestItemKeepsThrower(t *testing.T) {
	t.Parallel()
	const thrower = int64(-77)
	w := playertest.Open(t, player.Start{Machines: true})
	w.Freeze()
	it := w.Host.SpawnItem(w.Dim, player.ItemStack{Name: itemname.Diamond, Count: 1}, mgl32.Vec3{8, 90, 8}, mgl32.Vec3{})
	w.Run(func(r *world.Region) {
		saved, ok := playertest.Item(it).Save()
		if !ok || saved.Data[ownerKey] != int64(behavior.NoID) {
			t.Fatalf("saved owner %v, want nobody (%d)", saved.Data[ownerKey], behavior.NoID)
		}
		without := maps.Clone(saved.Data)
		delete(without, ownerKey)
		owned := maps.Clone(saved.Data)
		owned[ownerKey] = thrower
		for name, c := range map[string]struct {
			data map[string]any
			want any
		}{"nobody": {saved.Data, nil}, "no field": {without, nil}, "player": {owned, thrower}} {
			id := it.Entity().UniqueID() + 100
			if !w.HostIn.LoadEntity(r, mcdb.ChunkPos{}, chunk.Entity{ID: id, Data: c.data}) {
				t.Fatalf("%s: not loaded", name)
			}
			var back *player.ItemActor
			for _, e := range r.AppendEntities(nil) {
				if i, ok := e.Owner().(*player.ItemActor); ok && i != it {
					back = i
				}
			}
			if back == nil {
				t.Fatalf("%s: not in the world", name)
			}
			in := playertest.Item(back)
			pk, ok := in.Shown()
			if !ok {
				t.Fatalf("%s: no packet", name)
			}
			again, _ := in.Save()
			wantSaved := int64(behavior.NoID)
			if c.want != nil {
				wantSaved = thrower
			}
			if got := pk.EntityMetadata[protocol.EntityDataKeyOwner]; got != c.want || again.Data[ownerKey] != wantSaved {
				t.Errorf("%s: shown owner %v, want %v; saved again %v", name, got, c.want, again.Data[ownerKey])
			}
			back.Remove()
		}
	})
}
