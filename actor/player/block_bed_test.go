package player

import (
	"testing"

	"github.com/helix-bedrock/protocol"
)

// Whoever comes into view of a sleeper is told it lies in its bed with its tiny box.
func TestSleeperData(t *testing.T) {
	p := testPlayer(t)
	for _, c := range []struct {
		asleep bool
		flags  byte
		height float32
	}{{true, 1 << playerFlagSleep, sleepSize}, {false, 0, playerHeight}} {
		p.sleep.asleep = c.asleep
		meta := protocol.EntityMetadata{}
		p.sleepData(meta)
		if meta[protocol.EntityDataKeyPlayerFlags] != c.flags || meta[protocol.EntityDataKeyHeight] != c.height {
			t.Errorf("asleep %v: flags %v height %v", c.asleep, meta[protocol.EntityDataKeyPlayerFlags], meta[protocol.EntityDataKeyHeight])
		}
	}
}
