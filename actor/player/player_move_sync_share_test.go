package player

import (
	"bytes"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// moveShareSeers is how many players a move goes to in the share test and benchmark, a crowd.
const moveShareSeers = 200

// moveShareCase is one move to many players: the move's fields and, per player, its Ticks and
// whether it missed moves.
type moveShareCase struct {
	pk    packet.MoveActorDelta
	pos   mgl32.Vec3
	rot   world.Rotation
	ticks []int64
	full  []bool
}

// randomMoveCase draws a move with any of its fields set and players at random distances.
func randomMoveCase(rng *rand.Rand) moveShareCase {
	c := moveShareCase{
		pk:  packet.MoveActorDelta{EntityRuntimeID: rng.Uint64(), OnGround: rng.IntN(2) == 0},
		pos: mgl32.Vec3{rng.Float32() * 100, rng.Float32() * 100, rng.Float32() * 100},
		rot: world.Rotation{Pitch: rng.Float32() * 90, Yaw: rng.Float32() * 360, HeadYaw: rng.Float32() * 360},
	}
	if rng.IntN(2) == 0 {
		c.pk.PositionX = protocol.Option(c.pos[0])
	}
	if rng.IntN(2) == 0 {
		c.pk.PositionY = protocol.Option(c.pos[1])
	}
	if rng.IntN(2) == 0 {
		c.pk.RotationY = protocol.Option(c.rot.Yaw)
	}
	for range moveShareSeers {
		c.ticks = append(c.ticks, moveTicks(actorMoveDropped, actorMoveFar, rng.Float32()*actorMoveFar*2))
		c.full = append(c.full, rng.IntN(4) == 0)
	}
	return c
}

// oldMovePacket is the packet a player got before moves were shared: its own copy of the move,
// with every field set when it missed moves, and Ticks set.
func oldMovePacket(head bool, pk *packet.MoveActorDelta, ticks int64, full bool, pos mgl32.Vec3, rot world.Rotation) *packet.MoveActorDelta {
	out := *pk
	if full {
		out.PositionX, out.PositionY, out.PositionZ = protocol.Option(pos[0]), protocol.Option(pos[1]), protocol.Option(pos[2])
		out.RotationX, out.RotationY = protocol.Option(rot.Pitch), protocol.Option(rot.Yaw)
		if head {
			out.RotationYHead = protocol.Option(rot.HeadYaw)
		}
	}
	out.Ticks = uint64(ticks) //nolint:gosec // never negative
	return &out
}

// encodedMove is a move's bytes on the wire.
func encodedMove(pk *packet.MoveActorDelta) []byte {
	var buf bytes.Buffer
	pk.Marshal(protocol.NewWriter(&buf, 0))
	return buf.Bytes()
}

// TestSharedMovesSameBytes checks every player gets the same bytes from the shared moves as from
// its own copy, for many moves, mobs and other actors.
func TestSharedMovesSameBytes(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a test's dice
	diffs := 0
	for i := range 2000 {
		c := randomMoveCase(rng)
		m := &actorMoves{head: i%2 == 0}
		for s := range c.ticks {
			got := encodedMove(m.packetFor(&c.pk, c.ticks[s], c.full[s], c.pos, c.rot))
			want := encodedMove(oldMovePacket(m.head, &c.pk, c.ticks[s], c.full[s], c.pos, c.rot))
			if !bytes.Equal(got, want) {
				diffs++
			}
		}
		m.forgetBuilt()
		if len(m.built) != 0 {
			t.Fatal("the scratch kept moves")
		}
	}
	if diffs != 0 {
		t.Errorf("%d moves differ", diffs)
	}
}

// BenchmarkMovePackets is one move to a crowd: shared, then one copy per player as before.
func BenchmarkMovePackets(b *testing.B) {
	c := randomMoveCase(rand.New(rand.NewPCG(3, 4))) //nolint:gosec // a benchmark's dice
	b.Run("shared", func(b *testing.B) {
		m := &actorMoves{head: true}
		b.ReportAllocs()
		for b.Loop() {
			for s := range c.ticks {
				_ = m.packetFor(&c.pk, c.ticks[s], c.full[s], c.pos, c.rot)
			}
			m.forgetBuilt()
		}
	})
	b.Run("copies", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for s := range c.ticks {
				_ = oldMovePacket(true, &c.pk, c.ticks[s], c.full[s], c.pos, c.rot)
			}
		}
	})
}
