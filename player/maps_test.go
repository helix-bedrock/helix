package player

import "testing"

// TestMapForgetsGonePlayers checks that a map stops following a player who left with pixels
// still unsent, so its tracking list does not grow with every player who ever passed by.
func TestMapForgetsGonePlayers(t *testing.T) {
	g := &global{}
	g.list.Store(&[]*Player{})
	s := &Host{global: g}
	d := &mapData{tracked: map[int64]*mapTracked{7: {changed: true}}, carried: map[int64]int64{}}
	s.trackPlayers(d, 100)
	if len(d.tracked) != 0 {
		t.Fatalf("tracked %d players after they left, want 0", len(d.tracked))
	}
}
