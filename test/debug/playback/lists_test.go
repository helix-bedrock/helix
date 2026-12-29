package playback_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/debug/playback"
	"github.com/helix-bedrock/helix/game/trader"
	"github.com/helix-bedrock/helix/game/worldmap"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/mcdb"
)

// TestRewindLists changes a map, the points of interest, the wandering trader's schedule and the villages while
// recording and has them stored, then goes back: the next save brings the store back to what it had at the start, so a
// restart finds nothing of what came later.
func TestRewindLists(t *testing.T) {
	s := newScene(t)
	in := playertest.Host(s.w.Host)
	s.run("gamerule domobspawning false")
	s.run("setblock 6 -60 6 bell")
	m := in.Maps.Create(s.w.Host.Rand(), mcdb.Overworld, cube.Pos{}, 0)
	stored := func() map[string][]byte {
		t.Helper()
		s.w.Host.Apart(in.SaveLists)
		out := map[string][]byte{}
		for _, prefix := range []string{dbkey.MapPrefix, dbkey.POIPrefix, dbkey.WanderingTraderScheduler, mcdb.LevelPrefixVillageIn(mcdb.Overworld)} {
			if err := in.Maps.Levels().ForEachLevel(prefix, func(key string, value []byte) bool {
				out[key] = bytes.Clone(value)
				return true
			}); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	due := func(keys map[string][]byte) bool {
		t.Helper()
		value, ok := keys[dbkey.WanderingTraderScheduler]
		if !ok {
			return false // a new world's: none was rolled for
		}
		schedule, err := trader.Load(value)
		if err != nil {
			t.Fatal(err)
		}
		return schedule.Due()
	}
	villages := func(keys map[string][]byte) (n int) {
		for key := range keys {
			if strings.HasPrefix(key, mcdb.LevelPrefixVillageIn(mcdb.Overworld)) {
				n++
			}
		}
		return n
	}
	start := stored()
	if due(start) || villages(start) != 0 {
		t.Fatalf("a trader is due or there is a village at the start: %d keys", len(start))
	}
	s.must(s.rec.Do(playback.Record))
	for _, line := range []string{"setblock 6 -60 6 air", "setblock 9 -60 9 bell", `setblock 4 -60 9 bed ["head_piece_bit"=true]`, "summon villager 7 -60 9"} {
		s.run(line)
	}
	m.Recentre(2, 5000, 5000)
	in.Maps.Unsaved()
	in.DueTrader()
	var later map[string][]byte
	s.until("a village is founded and stored", func() bool {
		if st, err := s.rec.Status(); err != nil || st.Ticks > 1000 {
			t.Fatalf("no village is founded: %+v, %v", st, err)
		}
		later = stored()
		return villages(later) > 0
	})
	if !due(later) {
		t.Error("the trader's schedule was not stored")
	}
	for _, prefix := range []string{worldmap.Key(m.ID()), dbkey.POIPrefix} {
		same := true
		for key, value := range start {
			same = same && (!strings.HasPrefix(key, prefix) || bytes.Equal(later[key], value))
		}
		if same {
			t.Errorf("%s: nothing changed", prefix)
		}
	}
	s.w.Dim.Scheduler().Freeze()
	s.must(s.rec.Do(playback.Rewind))
	again := stored()
	if due(again) {
		t.Error("the trader is due still")
	}
	if n := villages(again); n != 0 {
		t.Errorf("%d keys of villages that were never founded", n)
	}
	for key, value := range start {
		if key != dbkey.WanderingTraderScheduler && !bytes.Equal(again[key], value) {
			t.Errorf("%s is not what it was", key)
		}
	}
	s.must(s.rec.Do(playback.Stop))
}
