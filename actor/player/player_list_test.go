package player

import "testing"

// TestListPacketSkipsLoading checks that a joining player is not told of one whose save is
// still loading: its unique ID is not known yet, and join sends its entry later.
func TestListPacketSkipsLoading(t *testing.T) {
	g := &global{order: []*Player{{}}}
	g.publish()
	if n := len(g.listPacket().Entries); n != 0 {
		t.Fatalf("%d entries for a player still loading, want 0", n)
	}
}
