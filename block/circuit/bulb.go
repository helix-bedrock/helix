package circuit

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Copper bulbs, as BDS 1.26.70: a power change only queues a tick; on that tick
// powered_bit follows the power and lit flips when power arrives, never when it goes.
// Their light by oxidation and lit state comes from helix-data, and a comparator reads 15
// from a lit one (comparator.go).

// bulbDelay is how long after a power change a copper bulb looks at its power, in game
// ticks.
const bulbDelay = 1

// bulbTick is a copper bulb's queued tick: when the circuit strength at it no longer
// matches powered_bit, powered_bit follows it and, on a rising edge only, lit flips with
// the bulb's turn on or turn off sound. The block is set with the circuit locked so the
// change does not rebuild its component. No circuit part at pos changes nothing. Runs:
// owner of the region.
func (t *Ticker) bulbTick(c *regionCircuit, pos cube.Pos, block uint32) {
	strength := c.sys.Strength(toPos(pos))
	if strength < 0 {
		return
	}
	states := t.blocks.States(block)
	on, powered := strength != 0, bitState(states, statename.PoweredBit)
	if on == powered {
		return
	}
	next := t.With(block, statename.PoweredBit, flag(on))
	if on {
		lit := !bitState(states, statename.Lit)
		next = t.With(next, statename.Lit, flag(lit))
		sound := packet.SoundEventCopperBulbTurnOff
		if lit {
			sound = packet.SoundEventCopperBulbTurnOn
		}
		c.r.Broadcast(pos, &packet.LevelSoundEvent{
			SoundType: sound,
			Position:  mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])},
			ExtraData: -1,
		}, nil)
	}
	t.setByCircuit(c, pos, next)
}
