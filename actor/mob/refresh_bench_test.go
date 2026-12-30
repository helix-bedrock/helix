package mob

import (
	"io"
	"log/slog"
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/entityname"
)

// refreshBenchTypes are mobs with many components, as the crowd meets them.
var refreshBenchTypes = []string{entityname.Villager, entityname.Wolf, entityname.Zombie, entityname.Cow, entityname.Fox}

// refreshEnv is a world of normal difficulty with mob griefing on; nothing else of it is asked.
type refreshEnv struct{ Env }

// Difficulty implements Env.
func (refreshEnv) Difficulty() int32 { return 2 }

// MobGriefing implements Env.
func (refreshEnv) MobGriefing() bool { return true }

// BenchmarkRefresh is a mob rebuilt from its components, as after a group change.
func BenchmarkRefresh(b *testing.B) {
	rt := NewRuntime(nil, refreshEnv{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	entities, err := data.Entities()
	if err != nil {
		b.Fatal(err)
	}
	mobs := make([]*Mob, 0, len(refreshBenchTypes))
	for _, typ := range refreshBenchTypes {
		if err := rt.Parse(typ, entities[typ]); err != nil {
			b.Fatal(err)
		}
		m, err := rt.New(typ, 1, 1, behavior.Vec3{}, 0, nil, definition.InitSpawned)
		if err != nil {
			b.Fatal(err)
		}
		m.refresh()
		mobs = append(mobs, m)
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, m := range mobs {
			m.refresh()
		}
	}
}
