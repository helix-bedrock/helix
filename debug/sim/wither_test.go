package sim

import (
	"context"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/player"
	"github.com/helix-bedrock/protocol/packet"
)

// TestWitherBarComesBack checks that the wither's boss bar is shown once, as BDS does, to who
// saw it spawn and to who joins later, and that its health follows as it fills.
func TestWitherBarComesBack(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	w, err := Start(ctx, Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat latencies
	first, err := newBot(ctx, w.memory, "first", 1, &lat, packet.IDBossEvent)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()
	onPlayer(ctx, t, w, first, func(p *player.Player) {
		p.SetGameMode(player.GameModeCreative)
		if _, ok := p.Host().SpawnMob(p.Dimension(), entityname.Wither, p.Position().Add(mgl32.Vec3{0, 4, 10}), 0); !ok {
			t.Error("no wither")
		}
	})
	shown := func(b *Bot) (n int) {
		for _, pk := range b.Received(packet.IDBossEvent) {
			if e, ok := pk.(*packet.BossEvent); ok && e.EventType != packet.BossEventHealthPercentage {
				if e.EventType != packet.BossEventShow || e.BossBarTitle != "entity.wither.name" {
					t.Errorf("boss event %+v", e)
				}
				n++
			}
		}
		return n
	}
	health := func(b *Bot) (n int) {
		for _, pk := range b.Received(packet.IDBossEvent) {
			if e, ok := pk.(*packet.BossEvent); ok && e.EventType == packet.BossEventHealthPercentage {
				n++
			}
		}
		return n
	}
	eventually(t, "the bar shown", func() bool { return shown(first) == 1 && health(first) >= 3 })
	later, err := newBot(ctx, w.memory, "later", 2, &lat, packet.IDBossEvent, packet.IDAddActor)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = later.Close() }()
	eventually(t, "the bar shown to who joined later", func() bool { return shown(later) == 1 })
	time.Sleep(3 * time.Second)
	if n, m := shown(first), shown(later); n != 1 || m != 1 {
		t.Errorf("bar shown %d and %d times, want once each", n, m)
	}
	for _, pk := range later.Received(packet.IDAddActor) {
		if a, ok := pk.(*packet.AddActor); ok && a.EntityType == entityname.Wither {
			t.Logf("AddActor attrs %+v meta %v", a.Attributes, a.EntityMetadata)
		}
	}
}
