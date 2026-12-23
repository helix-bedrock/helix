package player

import (
	"strings"
	"testing"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/server/registry"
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
		sign, ok := p.s.reg.Blocks.Block("minecraft:standing_sign")
		if !ok || !r.SetBlock(at, 0, sign) {
			t.Fatal("no sign")
		}
		e := newSignEntity(false)
		r.SetBlockEntity(at, e)
		for _, tag := range []string{signFilteredTag, signTextTag} {
			e.editor = p
			handleBlockActorData(p, &packet.BlockActorData{
				Position: protocol.BlockPos{3, 0, 3},
				NBTData:  map[string]any{nbtkey.FrontText: map[string]any{signTextTag: "new " + tag, tag: strings.Repeat("x", 40000)}},
			})
			if e.Front.Text != "" || e.editing() {
				t.Errorf("%s: %d bytes kept, still editing %v", tag, len(e.Front.Text), e.editing())
			}
		}
	})
}

// TestSignTable checks that every sign item places a standing and a wall sign that exist and are
// picked as that item again, and that hanging signs are picked as themselves.
func TestSignTable(t *testing.T) {
	signs, err := newSignTable()
	if err != nil {
		t.Fatal(err)
	}
	reg := testPlayer(t).s.reg
	for item, pair := range signs.placed {
		for _, name := range []string{pair.standing, pair.wall} {
			if _, ok := reg.Blocks.Block(name); !ok || signs.items[name] != item {
				t.Errorf("%s places %q, which is picked as %q", item, name, signs.items[name])
			}
		}
	}
	reg.Items.Each(func(i registry.ItemType) {
		_, places := signs.placed[i.Name]
		if want := blockfamily.HangingSign.Has(i.Name); want && signs.items[i.Name] != i.Name {
			t.Errorf("%s is picked as %q", i.Name, signs.items[i.Name])
		} else if places && want {
			t.Errorf("%s places a sign that does not hang", i.Name)
		}
	})
	for item, want := range map[string]signPair{
		itemname.OakSign:     {blockname.StandingSign, blockname.WallSign},
		itemname.DarkOakSign: {blockname.DarkoakStandingSign, blockname.DarkoakWallSign},
	} {
		if signs.placed[item] != want {
			t.Errorf("%s places %+v, want %+v", item, signs.placed[item], want)
		}
	}
}
