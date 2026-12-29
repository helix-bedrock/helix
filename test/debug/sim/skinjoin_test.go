package sim_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/server/skin"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// largestSkin is a persona nearly as large as the rules let, of colours that cannot be compressed.
func largestSkin(seed uint64) protocol.Skin {
	const width = 512
	s := skin.Plain()
	limits := skin.DefaultPolicy().Limits
	s.PersonaSkin = true
	s.SkinImageWidth = width
	s.SkinImageHeight = uint32(limits.Bytes()/(width*4)) - 1 //nolint:gosec // a picture's side
	s.SkinData = make([]byte, s.SkinImageWidth*s.SkinImageHeight*4)
	r := rand.New(rand.NewPCG(seed, seed)) //nolint:gosec // only noise
	for i := range s.SkinData {
		s.SkinData[i] = byte(r.Uint32()) //nolint:gosec // the lowest bits
	}
	return s
}

// A player joining a server full of the largest skins gets them in several packets, none with more
// than one such skin's bytes, and knows everybody before it is shown anybody.
func TestJoinManyLargeSkins(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	const large, small = 8, 4
	want := map[uuid.UUID]int{}
	for i := range large + small {
		b, err := sim.NewBot(ctx, w.Memory, fmt.Sprint("bot", i), 1, &lat)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = b.Close() }()
		s := skin.Plain()
		if i < large {
			s = largestSkin(uint64(i)) //nolint:gosec // a small number
		}
		onPlayer(ctx, t, w, b, func(p *player.Player) {
			if err := p.SetSkin(s); err != nil {
				t.Error(err)
			}
			want[p.UUID()] = len(s.SkinData)
		})
	}
	start := time.Now()
	late, err := sim.NewBot(ctx, w.Memory, "late", 1, &lat, packet.IDPlayerList, packet.IDAddPlayer)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = late.Close() }()
	t.Logf("joined in %v", time.Since(start))
	eventually(t, "late is shown a player", func() bool { return len(late.Received(packet.IDAddPlayer)) > 0 })

	limits := skin.DefaultPolicy().Limits
	got := map[uuid.UUID]int{}
	packets := 0
	for _, pk := range late.AllReceived() {
		if add, ok := pk.(*packet.AddPlayer); ok {
			if _, known := got[add.UUID]; !known {
				t.Errorf("%s is shown before it is on the list", add.Username)
			}
			continue
		}
		packets++
		size := 0
		for _, e := range pk.(*packet.PlayerList).Entries {
			size += skin.Size(&e.Skin)
			got[e.UUID] = len(e.Skin.SkinData)
		}
		if size > limits.Bytes() {
			t.Errorf("a player list has %d bytes of skins, at most %d are let", size, limits.Bytes())
		}
	}
	for id, n := range want {
		if got[id] != n {
			t.Errorf("player %v is listed with a picture of %d bytes, want %d", id, got[id], n)
		}
	}
	if packets < large {
		t.Errorf("%d player lists for %d large skins", packets, large)
	}
	if !slices.ContainsFunc(late.Received(packet.IDPlayerList), func(pk packet.Packet) bool { return len(pk.(*packet.PlayerList).Entries) > 1 }) {
		t.Error("no player list has more than one player")
	}
}
