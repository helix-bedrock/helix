package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/protocol/packet"
)

// The creeper: BDS 1.26.60 writes it as its own class. Its tick
// runs before the mob's own: while alive, the swell direction follows the
// ignited flag (+1 lit, -1 not), the swell moves by it and stays in 0..30, and a lit creeper
// whose swell was 0 hisses (LevelSoundEvent 51, fuse) at its head (attach point 3). The
// explosion itself is minecraft:explode, the definition's component.
const (
	creeperSwell = 30
)

// creeperTick is the creeper's own tick. Runs: think.
func (m *Mob) creeperTick() {
	old := m.swell
	m.swellDir = -1
	if m.flags.Has(behavior.FlagIgnited) {
		m.swellDir = 1
	}
	m.swell = min(max(m.swell+m.swellDir, 0), creeperSwell)
	if m.swellDir > 0 && old == 0 {
		m.do(op{kind: opSound, n: int32(soundFuse), at: m.Eyes()})
	}
}

// The level sound events played here, by number.
var (
	// soundFuse is the fuse sound.
	soundFuse = soundNumber(packet.SoundEventFuse)
)
