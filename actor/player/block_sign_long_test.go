package player

import (
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/block/sign"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestSignTextTooLong sends a sign's text longer than anyone can type and than a world can save:
// it is not taken, and the sign is free to edit again.
func TestSignTextTooLong(t *testing.T) {
	p, d := apiWorld(t, func(*Setup) {})
	at := cube.Pos{3, 0, 3}
	runIn(t, d, func(r *world.Region) {
		block, ok := p.s.reg.Blocks.Block("minecraft:standing_sign")
		if !ok || !r.SetBlock(at, 0, block) {
			t.Fatal("no sign")
		}
		e := &signEntity{Entity: sign.New(false)}
		r.SetBlockEntity(at, e)
		for _, tag := range []string{sign.FilteredTag, sign.TextTag} {
			e.editor = p
			handleBlockActorData(p, &packet.BlockActorData{
				Position: protocol.BlockPos{3, 0, 3},
				NBTData:  map[string]any{nbtkey.FrontText: map[string]any{sign.TextTag: "new " + tag, tag: strings.Repeat("x", 40000)}},
			})
			if e.Front.Text != "" || e.editing() {
				t.Errorf("%s: %d bytes kept, still editing %v", tag, len(e.Front.Text), e.editing())
			}
		}
	})
}
