package player

import (
	"testing"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestBannerRoundTrip saves and loads a banner, and turns it into an item and back.
func TestBannerRoundTrip(t *testing.T) {
	p := testPlayer(t)
	craftGame(t, p, nil)
	b := Banner{Base: 4, Type: BannerNormal, Patterns: []BannerLayer{{"bo", 1}, {"cre", 15}}}
	e := &bannerEntity{Banner: b}
	pos := cube.Pos{1, 2, 3}
	saved := e.SaveData(pos)
	if saved["id"] != nbtkey.BlockEntityBanner || saved[nbtkey.Base] != int32(4) || saved[BannerTypeTag] != int32(0) {
		t.Fatalf("saved %+v", saved)
	}
	back := p.s.loadBanner(saved)
	if back.Base != 4 || len(back.Patterns) != 2 || back.Patterns[1] != (BannerLayer{"cre", 15}) {
		t.Fatalf("loaded %+v", back.Banner)
	}
	item := bannerItemOf(back, pos)
	if item.Meta != 4 || item.Tag[nbtkey.Base] != nil || item.Tag["x"] != nil {
		t.Fatalf("item %+v", item)
	}
	if got := p.s.bannerOf(item); got.Base != 4 || len(got.Patterns) != 2 {
		t.Fatalf("placed %+v", got)
	}
	if empty := (&bannerEntity{}).SaveData(pos); empty[bannerPatternsTag] != nil {
		t.Fatal("an empty banner saved a Patterns list")
	}
	if r := bannerRotation(0); r != 8 {
		t.Fatalf("rotation facing south: %d", r)
	}
}
