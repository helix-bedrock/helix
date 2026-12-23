package player

import (
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// tripWorld is a player with an entity of its own in one world and a second, empty world to move
// to, as its Nether.
func tripWorld(t *testing.T) (p *Player, over, nether *world.Dimension) {
	t.Helper()
	p, over = apiWorld(t, func(*Setup) {})
	p.entity.Remove()
	db, err := mcdb.Config{Blocks: p.s.reg.Blocks, Upgrader: regtest.Upgrader(t)}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	conf := world.DefaultConfig()
	conf.Store = db
	conf.Blocks, conf.Biomes, conf.Dim = p.s.reg.Blocks, p.s.reg.Biomes, mcdb.Nether
	nether, err = world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = nether.Close() })
	p.s.log = slog.New(slog.NewTextHandler(os.Stderr, nil))
	p.s.overworld, p.s.nether, p.dim = over, nether, over
	p.uniqueID, p.runtimeID, p.flush, p.saved = 7, 7, func() {}, map[string]any{}
	p.s.playerStore = world.NewPlayerSaves(db, p.s.log)
	p.ids.MsaID = "7"
	p.enterWorld(mgl32.Vec3{4.5, 2.5, 5.5}, world.Rotation{})
	p.setRadius(2)
	until(t, "the player is in the world", func() bool { return hasPlayer(t, over, p) })
	return p, over, nether
}

// hasPlayer reports whether p has an entity around the origin of d.
func hasPlayer(t *testing.T, d *world.Dimension, p *Player) (found bool) {
	t.Helper()
	runIn(t, d, func(r *world.Region) {
		for _, e := range r.AppendEntitiesIn(nil, -16, -16, 16, 16) {
			found = found || e.Owner() == any(p)
		}
	})
	return found
}

// savedAt checks the dimension and place p was last saved with.
func savedAt(t *testing.T, p *Player, dim mcdb.Dimension, x float32) {
	t.Helper()
	pos, _ := p.saved["Pos"].([]float32)
	if p.saved["DimensionId"] != int32(dim) || len(pos) != 3 || pos[0] != x {
		t.Errorf("saved in dimension %v at %v, want %d at x %v", p.saved["DimensionId"], pos, dim, x)
	}
}

// TestLeaveDuringDimensionChange has the player leave the server in the tick it goes through a
// portal: nothing of it may stay in either dimension, and it is saved where it was, or where
// it was respawning.
func TestLeaveDuringDimensionChange(t *testing.T) {
	for _, respawn := range []bool{false, true} {
		p, over, nether := tripWorld(t)
		held := nether.KeepLoaded(world.Chunks(mcdb.ChunkPos{}), true)
		left := make(chan struct{})
		runIn(t, over, func(*world.Region) {
			p.changeDimension(&dimMove{to: nether, eyes: mgl32.Vec3{1.5, 40, 1.5}, respawn: respawn, arrive: func(*world.Region) bool { return true }})
			go func() {
				defer close(left)
				p.leaveWorld(lastPlace{})
			}()
			time.Sleep(100 * time.Millisecond) // the tick goes on once the player is leaving
		})
		<-left
		for range 5 {
			if hasPlayer(t, over, p) || hasPlayer(t, nether, p) {
				t.Fatalf("respawn %v: the player left, its body stayed", respawn)
			}
		}
		if respawn {
			savedAt(t, p, mcdb.Nether, 1.5)
		} else {
			savedAt(t, p, mcdb.Overworld, 4.5)
		}
		held.Release()
	}
}

// TestLeaveOnLoadingScreen has the player leave before it is placed in the new dimension: it is
// saved where it set out, not at a place nothing made safe yet.
func TestLeaveOnLoadingScreen(t *testing.T) {
	p, over, nether := tripWorld(t)
	defer nether.KeepLoaded(world.Chunks(mcdb.ChunkPos{}), true).Release()
	runIn(t, over, func(*world.Region) {
		p.changeDimension(&dimMove{to: nether, eyes: mgl32.Vec3{1.5, 40, 1.5}, arrive: func(*world.Region) bool { return false }})
	})
	until(t, "the player is in the other dimension", func() bool { return hasPlayer(t, nether, p) })
	p.leaveWorld(lastPlace{})
	savedAt(t, p, mcdb.Overworld, 4.5)
}
