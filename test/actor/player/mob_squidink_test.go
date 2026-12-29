package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
)

// TestSquidInk checks that both squids let out ink when an entity hits them, and not for other damage.
func TestSquidInk(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{entityname.Squid, entityname.GlowSquid} {
		for _, attacked := range []bool{true, false} {
			w := playertest.OpenFloor(t)
			squid := w.Settled(t, typ)
			log := &regiontest.PacketLog{}
			v := w.Dim.AddViewer(log.Add, func() {})
			v.Move(world.ChunkPos(8, 8), 2)
			regiontest.WaitZone(t, v)
			// Entities are sent to a viewer that has one of its own.
			w.Dim.AddEntity(world.EntityConfig{UniqueID: 901, RuntimeID: 901, Pos: w.Player.Entity().Position(), Viewer: v})
			w.Wait(t, func(*world.Region) bool { return len(regiontest.Sent[*packet.AddActor](log)) > 0 })
			var by *player.Player
			if attacked {
				by, _ = w.Join(t, w.Player.Entity().Position().Add(mgl32.Vec3{3, 2, 0}), nil)
			}
			w.Run(func(*world.Region) {
				src := player.DamageSource{Cause: player.DamageMagic}
				if attacked {
					src = player.DamageSource{Attacker: by, Cause: player.DamageEntityAttack}
				}
				if !squid.TakeDamage(1, src) {
					t.Errorf("%s attacked=%v: not hurt", typ, attacked)
				}
			})
			w.WaitTicks(t, 2)
			inked := log.Has(func(pk packet.Packet) bool {
				e, ok := pk.(*packet.ActorEvent)
				return ok && e.EventType == packet.ActorEventSquidFleeing
			})
			v.Close()
			if inked != attacked {
				t.Errorf("%s attacked=%v: ink %v", typ, attacked, inked)
			}
		}
	}
}
