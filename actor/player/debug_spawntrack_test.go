package player

import (
	"testing"

	"github.com/helix-bedrock/entity/spawn"
)

// TestSpawnLog checks the ring keeps the newest attempts in order, wraps without growing,
// and the per-second counts split spawns by pool and refusals by reason.
func TestSpawnLog(t *testing.T) {
	l := &spawnLog{}
	l.at(100)
	for i := range spawnLogSize + 10 {
		o := spawn.FailBright
		if i%2 == 0 {
			o = spawn.Spawned
		}
		l.Track(int32(i), 64, 0, "minecraft:zombie", spawn.PoolMonster, o)
	}
	if l.n != spawnLogSize+10 {
		t.Fatalf("n = %d, want %d", l.n, spawnLogSize+10)
	}
	newest := l.recs[(l.n-1)%spawnLogSize]
	if newest.x != spawnLogSize+9 || newest.tick != 100 {
		t.Errorf("newest = %+v, want x %d at tick 100", newest, spawnLogSize+9)
	}
	oldest := l.recs[l.n%spawnLogSize]
	if oldest.x != 10 {
		t.Errorf("oldest kept x = %d, want 10", oldest.x)
	}
	b := l.seconds[(100/20)%spawnStatSeconds]
	if half := int32(spawnLogSize+10) / 2; b.spawned[spawn.PoolMonster] != half || b.fails[spawn.FailBright] != half {
		t.Errorf("counts: spawned %d, too bright %d, want %d each", b.spawned[spawn.PoolMonster], b.fails[spawn.FailBright], half)
	}
	// A new second clears its bucket the first time it is reached.
	l.at(100 + 20*spawnStatSeconds)
	if b := l.seconds[(100/20)%spawnStatSeconds]; b.spawned[spawn.PoolMonster] != 0 {
		t.Errorf("reused second kept %d spawns", b.spawned[spawn.PoolMonster])
	}
	if n := testing.AllocsPerRun(100, func() { l.Track(1, 2, 3, "minecraft:cow", spawn.PoolAnimal, spawn.Spawned) }); n != 0 {
		t.Errorf("Track allocates %v times", n)
	}
	if got := spawnMobName("minecraft:pillager<minecraft:spawn_as_patrol_follower>"); got != "pillager" {
		t.Errorf("spawnMobName = %q, want pillager", got)
	}
}
