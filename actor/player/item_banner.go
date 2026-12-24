package player

import (
	"maps"
	"math"

	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Banners as BDS 1.26.60 runs them (BannerBlockActor, BannerItem, BannerBlock). The research
// note is private.
const (
	// bannerRotations is how many ways a standing banner turns.
	bannerRotations = 16
)

// Banners returns the banner table as it is so far. Runs: Setup only.
func (s *Setup) Banners() (*BannerTable, error) {
	if err := s.h.game.loadBanners(); err != nil {
		return nil, err
	}
	t := plugin.Copy(*s.h.game.banners.Load())
	return &t, nil
}

// EditBanners changes the banner table: fn gets a copy to change. Runs: Setup only.
func (s *Setup) EditBanners(fn func(t *BannerTable)) error {
	if s.h.frozen {
		return registry.ErrFrozen
	}
	if err := s.h.game.loadBanners(); err != nil {
		return err
	}
	s.h.game.banners.Change(s.by(), func(cur *BannerTable) []plugin.Edit[BannerTable] {
		next := plugin.Copy(*cur)
		fn(&next)
		edits := plugin.Diff("banners", cur, &next)
		for i, e := range edits {
			edits[i].Apply = func(t *BannerTable) { e.Apply(t); t.Index() }
		}
		return edits
	})
	return nil
}

// loadBanners reads vanilla's table the first time it is asked for.
func (g *gameState) loadBanners() error {
	if g.banners != nil {
		return nil
	}
	t, err := item.VanillaBanners()
	if err != nil {
		return err
	}
	t.Index()
	g.banners = plugin.Value(*t)
	return nil
}

// bannerEntity is a banner's block entity (type 28 in BDS).
type bannerEntity struct {
	saved map[string]any
	Banner
}

// SaveData is what BDS's banner saves: Base, Type, and Patterns only when there are any.
func (e *bannerEntity) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(e.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityBanner
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[nbtkey.Base] = int32(e.Base)
	m[item.BannerTypeTag] = e.Type
	delete(m, item.BannerPatternsTag)
	if len(e.Patterns) > 0 {
		m[item.BannerPatternsTag] = item.PatternList(e.Patterns)
	}
	return m
}

// NetworkData is the same: BDS sends a banner as it saves it.
func (e *bannerEntity) NetworkData(pos cube.Pos) map[string]any { return e.SaveData(pos) }

// loadBanner brings back a saved banner as BDS loads one.
func (s *Host) loadBanner(saved map[string]any) *bannerEntity {
	t := s.banners()
	e := &bannerEntity{saved: maps.Clone(saved)}
	base, _ := nbtnum.IntAt(saved, nbtkey.Base)
	e.Base = uint8(base) //nolint:gosec // BDS keeps the low byte
	e.Type, _ = nbtnum.IntAt(saved, item.BannerTypeTag)
	e.Patterns = t.ReadPatterns(saved[item.BannerPatternsTag], t.MaxPatterns)
	for _, k := range [...]string{nbtkey.Base, item.BannerTypeTag, item.BannerPatternsTag} {
		delete(e.saved, k)
	}
	return e
}

// bannerOf is what a banner item puts on its block, as BDS's setItemValues: the Base tag
// or else the aux value, at most the table's patterns, and the Type tag.
func (s *Host) bannerOf(held ItemStack) Banner {
	t := s.banners()
	b := Banner{Base: uint8(held.Meta) & item.ColorMask} //nolint:gosec // masked to a colour
	if base, ok := nbtnum.IntAt(held.Tag, nbtkey.Base); ok {
		b.Base = uint8(base) //nolint:gosec // BDS keeps the low byte
	}
	b.Type, _ = nbtnum.IntAt(held.Tag, item.BannerTypeTag)
	b.Patterns = t.ReadPatterns(held.Tag[item.BannerPatternsTag], t.MaxPatterns)
	return b
}

// bannerItemOf is the item a banner block entity gives back, as BDS makes it: one banner
// with the base colour as its aux value, and the saved data without the position, ID,
// isMovable and Base as its tag.
func bannerItemOf(e *bannerEntity, pos cube.Pos) ItemStack {
	tag := e.SaveData(pos)
	for _, k := range [...]string{nbtkey.X, nbtkey.Y, nbtkey.Z, nbtkey.ID, nbtkey.IsMovable, nbtkey.Base} {
		delete(tag, k)
	}
	it := ItemStack{Name: itemname.Banner, Count: 1, Meta: int16(e.Base)}
	if len(tag) > 0 {
		it.Tag = tag
	}
	return it
}

// BannerAt returns the banner at pos. Runs: owner of the region.
func BannerAt(r *world.Region, pos cube.Pos) (Banner, bool) {
	if be, ok := r.BlockEntity(pos); ok {
		if b, isBanner := be.(*bannerEntity); isBanner {
			out := b.Banner
			out.Patterns = append([]BannerLayer(nil), b.Patterns...)
			return out, true
		}
	}
	return Banner{}, false
}

// SetBannerAt changes the banner at pos and shows it to everyone; false if there is
// none. Runs: owner of the region.
func SetBannerAt(r *world.Region, pos cube.Pos, b Banner) bool {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return false
	}
	e, isBanner := be.(*bannerEntity)
	if !isBanner {
		return false
	}
	e.Banner = b
	e.Patterns = append([]BannerLayer(nil), b.Patterns...)
	r.SaveBlockEntity(pos)
	r.SendBlockEntity(pos)
	return true
}

// noBanners stands in for a Host built without its table.
var noBanners = &BannerTable{}

// banners returns the Host's banner table.
func (s *Host) banners() *BannerTable {
	if s.game == nil || s.game.banners == nil {
		return noBanners
	}
	return s.game.banners.Load()
}

// bannerDrops gives a dropped banner what its block entity holds.
func bannerDrops(r *world.Region, pos cube.Pos, items []ItemStack) []ItemStack {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return items
	}
	e, isBanner := be.(*bannerEntity)
	if !isBanner {
		return items
	}
	for i := range items {
		if items[i].Name == itemname.Banner {
			n := items[i].Count
			items[i] = bannerItemOf(e, pos)
			items[i].Count = n
		}
	}
	return items
}

// isBannerBlock reports whether a block is a banner.
func isBannerBlock(name string) bool {
	return name == blockname.StandingBanner || name == blockname.WallBanner
}

// bannerRotation is the way a standing banner placed by someone looking along yaw faces.
func bannerRotation(yaw float32) int32 {
	return int32(math.Floor(float64((yaw+180)*bannerRotations/360+0.5))) & (bannerRotations - 1)
}

// placeBanner is BannerItem's useOn: never on a block's underside, only against a block
// of solid material; standing on top, else hanging on the side clicked.
func (p *Player) placeBanner(r *world.Region, clicked cube.Pos, face int32, held ItemStack) bool {
	f := cube.Face(face)
	if f == cube.FaceDown || !p.inReach(clicked) {
		return false
	}
	c, ok := r.Block(clicked, 0)
	if !ok || !p.s.reg.Blocks.Properties(c).SolidMaterial {
		return false
	}
	blocks := p.s.reg.Blocks
	pos := clicked.Side(f)
	var state uint32
	if f == cube.FaceUp {
		state, ok = blocks.StateID(blockname.StandingBanner, map[string]any{statename.GroundSignDirection: bannerRotation(p.entity.Rotation().Yaw)})
	} else {
		state, ok = blocks.StateID(blockname.WallBanner, map[string]any{statename.FacingDirection: face})
	}
	if !ok {
		return false
	}
	if b, okAt := r.Block(pos, 0); !okAt || !p.s.game.replaceable(p, r, pos, b, state) || !p.s.attach.MayPlace(r, pos, state, f) || p.inside(pos, state) {
		return false
	}
	if g := p.s.game; g.placeEv.Has() {
		e := BlockPlaceEvent{Player: p, Pos: pos, Block: state}
		g.placeEv.fire(&e)
		if e.Cancelled() {
			return false
		}
	}
	if !r.SetBlock(pos, 0, state) {
		return false
	}
	if be, okBE := r.BlockEntity(pos); okBE {
		if e, isBanner := be.(*bannerEntity); isBanner {
			e.Banner = p.s.bannerOf(held)
			r.SaveBlockEntity(pos)
			r.SendBlockEntity(pos)
		}
	}
	r.UpdateNeighbours(pos)
	playSound(r, pos, p.s.blockSound(packet.SoundEventPlace, blockCenter(pos), state), nil)
	if !p.creative() {
		p.useHeld()
	}
	return true
}
