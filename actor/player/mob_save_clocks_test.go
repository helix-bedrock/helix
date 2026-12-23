package player

import (
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestClocksOverReload has mobs unloaded and loaded again: what their components count goes on where it was. A
// wandering trader brings its llamas once, not again with every load.
func TestClocksOverReload(t *testing.T) {
	p, d := machineWorld(t)
	p.s.setUpMobs()
	at := mgl32.Vec3{8.5, 0, 8.5}
	count := func(typ string) (n int) {
		runIn(t, d, func(r *world.Region) {
			for _, e := range r.AppendEntities(nil) {
				if o, ok := e.Owner().(*Mob); ok && o.Type() == typ {
					n++
				}
			}
		})
		return n
	}
	for _, c := range []struct {
		typ string
		// want is what the save says before the mob is loaded and after it lived some ticks again.
		want map[string]any
	}{
		{entityname.WanderingTrader, map[string]any{mobKeySpawns: []any{map[string]any{mobKeySpawnWait: int32(0), mobKeySpawnDone: uint8(1)}}}},
		{entityname.CopperGolem, map[string]any{mobKeyTimerDue: int64(1 << 40), mobKeyTimerFired: uint8(0)}},
		{entityname.Horse, map[string]any{mobKeyTemper: int32(55)}},
	} {
		var o *Mob
		runIn(t, d, func(r *world.Region) {
			var ok bool
			if o, ok = p.s.newMob(c.typ, at, 0, definition.InitSpawned, ""); !ok || !o.spawn(r, SpawnCommand) {
				t.Errorf("no %s", c.typ)
			}
		})
		regiontest.WaitTicks(t, d, mcdb.ChunkPos{}, 5)
		runIn(t, d, func(r *world.Region) {
			saved, ok := o.saveEntity(o.entity)
			if !ok {
				t.Errorf("%s not saved", c.typ)
				return
			}
			o.entity.Remove()
			for key, v := range c.want {
				if saved.Data[key] == nil {
					t.Errorf("%s saved no %s", c.typ, key)
				}
				saved.Data[key] = v
			}
			p.s.loadMob(r, mcdb.ChunkPos{}, saved, c.typ)
			o = nil
			for _, e := range r.AppendEntities(nil) {
				if m, ok := e.Owner().(*Mob); ok && e.UniqueID() == saved.ID && !m.gone {
					o = m
				}
			}
		})
		regiontest.WaitTicks(t, d, mcdb.ChunkPos{}, 5)
		runIn(t, d, func(*world.Region) {
			if o == nil {
				t.Errorf("%s did not load", c.typ)
				return
			}
			saved, _ := o.saveEntity(o.entity)
			for key, want := range c.want {
				if got := saved.Data[key]; !reflect.DeepEqual(got, want) {
					t.Errorf("%s: %s is %v after it was loaded, want %v", c.typ, key, got, want)
				}
			}
		})
	}
	if n := count(entityname.TraderLlama); n != 2 {
		t.Errorf("%d trader llamas, want 2", n)
	}
}
