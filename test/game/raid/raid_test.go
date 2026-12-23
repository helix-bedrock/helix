// Package raid_test holds the tests of package raid.
package raid_test

import (
	"testing"

	files "github.com/helix-bedrock/helix-data/data/files"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/protocol/nbt"
)

// scene ticks a raid with raiders the test holds.
type scene struct {
	// r is the raid and now its world tick.
	r   *raid.Raid
	now int64
	// alive are the raiders that still belong, and lost whether the village is.
	alive map[int64]bool
	lost  bool
	// gone counts the raiders told to have left.
	gone int
}

// tick is one tick of the raid.
func (s *scene) tick() raid.Action {
	s.now++
	return s.r.Tick(s.now, func(id int64) bool { return s.alive[id] }, func() bool { return s.lost }, func(int64) { s.gone++ })
}

// until ticks until the raid asks for want, and returns how many ticks that took.
func (s *scene) until(t *testing.T, want raid.Action) int {
	t.Helper()
	for n := 1; n < 60000; n++ {
		if s.tick() == want {
			return n
		}
	}
	t.Fatalf("no action %d in state %d", want, s.r.State())
	return 0
}

// wave brings the next wave in with two raiders.
func (s *scene) wave(t *testing.T) {
	t.Helper()
	s.until(t, raid.FindPlace)
	s.r.Placed(raid.Pos{X: 1, Y: 64, Z: 2}, true)
	s.until(t, raid.SpawnWave)
	s.alive = map[int64]bool{7: true, 8: true}
	s.r.Spawned([]int64{7, 8}, 40)
}

// TestRaidIsWon runs every wave of an easy raid to its end.
func TestRaidIsWon(t *testing.T) {
	s := &scene{r: raid.New(1)}
	if got := s.until(t, raid.FindPlace); got != raid.PrepareTicks+1 {
		t.Errorf("looked for a place after %d ticks", got)
	}
	s.r.Placed(raid.Pos{}, true)
	s.until(t, raid.SpawnWave)
	s.alive = map[int64]bool{7: true}
	s.r.Spawned([]int64{7}, 20)
	if got := s.until(t, raid.SoundHelp); got != 600 {
		t.Errorf("the horn told of a raider after %d ticks, want 600", got)
	}
	clear(s.alive)
	for w := uint8(1); w < 3; w++ {
		s.wave(t)
		if s.r.Wave() != w {
			t.Fatalf("wave %d, want %d", s.r.Wave(), w)
		}
		clear(s.alive)
	}
	if got := s.until(t, raid.Win); got != 42 {
		t.Errorf("won after %d ticks, want 42", got)
	}
	if s.gone != 5 || s.r.Status() != raid.Won {
		t.Errorf("%d raiders gone, status %d", s.gone, s.r.Status())
	}
	if got := s.until(t, raid.Drop); got != 601 {
		t.Errorf("dropped after %d ticks, want 601", got)
	}
}

// TestRaidIsLost checks a village without beds or villagers loses during a fight only.
func TestRaidIsLost(t *testing.T) {
	s := &scene{r: raid.New(3), lost: true}
	s.wave(t)
	if s.tick() != raid.Lose || s.r.Status() != raid.Lost || s.r.State() != raid.Over {
		t.Errorf("state %d status %d", s.r.State(), s.r.Status())
	}
}

// TestRaidGivesUp checks the raid ends when there is no place, no mob, or no end of a fight.
func TestRaidGivesUp(t *testing.T) {
	s := &scene{r: raid.New(2)}
	for want := range raid.Attempts {
		s.until(t, raid.FindPlace)
		if s.r.Attempt() != want || !s.r.Placed(raid.Pos{}, false) {
			t.Fatalf("attempt %d, want %d", s.r.Attempt(), want)
		}
	}
	s.until(t, raid.FindPlace)
	if s.r.Placed(raid.Pos{}, false) || s.tick() != raid.Drop {
		t.Error("a raid without a place goes on")
	}
	s = &scene{r: raid.New(2)}
	for n := range 6 {
		s.until(t, raid.FindPlace)
		s.r.Placed(raid.Pos{}, true)
		s.until(t, raid.SpawnWave)
		s.r.Spawned(nil, 0)
		if (s.r.State() == raid.Finished) != (n == 5) {
			t.Fatalf("state %d after %d failures", s.r.State(), n+1)
		}
	}
	s = &scene{r: raid.New(2)}
	s.wave(t)
	if got := s.until(t, raid.Expire); got != 48002 {
		t.Errorf("gave up after %d ticks", got)
	}
}

// TestRaidSaves checks a raid in the middle of a wave is the same after a restart.
func TestRaidSaves(t *testing.T) {
	s := &scene{r: raid.New(3)}
	s.wave(t)
	s.tick()
	raw, err := nbt.MarshalEncoding(s.r.Save(), nbt.LittleEndian)
	if err != nil {
		t.Fatal(err)
	}
	var tag map[string]any
	if err := nbt.UnmarshalEncoding(raw, &tag, nbt.LittleEndian); err != nil {
		t.Fatal(err)
	}
	r := raid.Load(tag)
	if r == nil {
		t.Fatal("not loaded")
	}
	half := func() float32 { return 20 }
	if r.State() != raid.Fight || r.Waves() != 7 || !r.Fighting(7) || !r.Fighting(8) || r.Bar(half) != 0.5 || r.Place() != s.r.Place() {
		t.Errorf("loaded %+v", r)
	}
	if raid.Load(map[string]any{}) != nil || raid.Load(map[string]any{"Raid": map[string]any{"State": int32(6)}}) != nil {
		t.Error("a raid out of nothing")
	}
}

// TestWavesInData checks the data has the mobs of every wave of the longest raid.
func TestWavesInData(t *testing.T) {
	g, err := raid.LoadGroups(files.Files())
	if err != nil {
		t.Fatal(err)
	}
	if raid.New(0) != nil {
		t.Error("a raid on peaceful")
	}
	want := []int32{4, 5, 4, 6, 7, 8, 11}
	if len(g) != int(raid.Waves(3)) || len(g) != len(want) {
		t.Fatalf("%d waves in the data", len(g))
	}
	for w, n := range want {
		var sum int32
		for _, h := range g.Wave(uint8(w)) { //nolint:gosec // seven waves
			sum += h.Min
		}
		if sum != n {
			t.Errorf("wave %d has %d mobs, want %d", w, sum, n)
		}
	}
}
