package player

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"testing"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/helix/world/generator"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestExplorerMapMatchesBDS makes explorer maps from block 0, 0 and checks their centre,
// marker and pixels against those of a BDS world with the same seed.
func TestExplorerMapMatchesBDS(t *testing.T) {
	t.Parallel()
	p := testPlayer(t)
	g, err := generator.NewVanilla(p.s.reg, 3584570025660704405, nil)
	if err != nil {
		t.Fatal(err)
	}
	db, err := mcdb.Config{Blocks: p.s.reg.Blocks, Upgrader: regtest.Upgrader(t)}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, p.s.reg.Blocks, p.s.reg.Biomes, g
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	kinds, err := data.ReadExplorerMaps()
	if err != nil {
		t.Fatal(err)
	}
	p.s.maps, p.s.overworld, p.s.game = newMapStore(db), d, &gameplay{explorers: kinds}
	for _, want := range []struct {
		destination string
		meta        int16
		x, z        int32
		block       protocol.BlockPos
		pixels      string
	}{
		{"minecraft:abandoned_camp_bamboo_jungle", 15, 5312, 704, protocol.BlockPos{5549, 68, 804}, "9427d7540ac6dd1e"},
		{"abandoned_camp_birch_forest", 16, 2240, -1856, protocol.BlockPos{2195, 63, -1628}, "57807b2c33b011af"},
		{"buriedtreasure", 5, 192, 192, protocol.BlockPos{-56, 64, 264}, "3084efbf60a9a55d"},
	} {
		st := p.s.explorerMapItem(ItemStack{Name: itemname.FilledMap, Count: 1}, want.destination)
		if st.Meta != want.meta || !mapFlag(st, mapTagRegenerate) || !mapFlag(st, mapTagPlayers) {
			t.Fatalf("%s: item %+v", want.destination, st)
		}
		st = p.s.makeExplorerMap(st, cube.Pos{})
		p.s.wg.Wait()
		m := p.s.mapByID(mapID(st))
		if m == nil || mapFlag(st, mapTagRegenerate) {
			t.Fatalf("%s: not made: %+v", want.destination, st)
		}
		raw, err := m.encode()
		if err != nil {
			t.Fatal(err)
		}
		// What is saved must load again with its marker.
		if m, err = decodeMap(m.id, raw); err != nil {
			t.Fatal(err)
		}
		if m.x != want.x || m.z != want.z || m.scale != explorerMapScale || !m.unlimited {
			t.Errorf("%s: centre %d %d scale %d", want.destination, m.x, m.z, m.scale)
		}
		if len(m.marks) != 1 || m.marks[0].block != want.block || m.marks[0].decoration.Type != explorerMarker(p.s, want.meta) {
			t.Errorf("%s: markers %+v, want one on %v", want.destination, m.marks, want.block)
		}
		h := sha256.New()
		_ = binary.Write(h, binary.LittleEndian, m.pixels[:])
		if got := hex.EncodeToString(h.Sum(nil)[:8]); got != want.pixels {
			t.Errorf("%s: pixels %s, want %s", want.destination, got, want.pixels)
		}
	}
}

// explorerMarker is the marker of an aux value's destination.
func explorerMarker(s *Host, meta int16) byte {
	e, _ := s.explorerMapByMeta(meta)
	return e.Marker
}
