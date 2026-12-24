package item

import (
	"strings"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/internal/nbtnum"
)

// The tags a banner is saved with, and its colours.
const (
	// BannerTypeTag holds what kind of banner it is: BannerNormal or BannerOminous.
	BannerTypeTag = "Type"
	// BannerPatternsTag holds a banner's patterns, a list of compounds, bottom first.
	BannerPatternsTag = "Patterns"
	// BannerPatternTag is the pattern's ID in one entry of the list.
	BannerPatternTag = "Pattern"
	// BannerColorTag is the pattern's colour in one entry of the list, in dye order.
	BannerColorTag = "Color"
	// ColorMask keeps an aux value to a colour.
	ColorMask = 0xf
)

// The banner types BDS saves.
const (
	// BannerNormal is any banner made by players.
	BannerNormal int32 = 0
	// BannerOminous is the illager banner: no loom changes it.
	BannerOminous int32 = 1
)

// BannerLayer is one pattern on a banner: the pattern's ID as banners save it (such as
// "bo" for border) and its colour in dye order (black 0 to white 15).
type BannerLayer struct {
	Pattern string
	Color   uint8
}

// Banner is what a banner shows: its base colour in dye order, its type and its
// patterns, bottom first.
type Banner struct {
	Base     uint8
	Type     int32
	Patterns []BannerLayer
}

// BannerPattern is a pattern looms can draw: its name, the ID banners save, and the
// type of banner pattern item it needs, -1 for one drawn with a dye alone.
type BannerPattern struct {
	Name, ID string
	ItemType int16
	// Shape is where a crafting table takes the dye to draw it, the 3x3 grid row by row with
	// # for a dye; empty for a pattern no shape draws.
	Shape string
	// Ingredient is the item a crafting grid takes with one dye to draw it, empty for none.
	Ingredient string
}

// BannerTable is what banners and looms read: BDS 1.26.60's patterns in its order, how
// many patterns one banner holds, the dyes with their colour and the banner pattern
// items with their type. Change it in Setup through [Setup.EditBanners].
type BannerTable struct {
	MaxPatterns  int
	Patterns     []BannerPattern
	Dyes         map[string]uint8
	PatternItems map[string]int16
	byID         map[string]int
}

// VanillaBanners reads helix-data's banner facts.
func VanillaBanners() (*BannerTable, error) {
	d, err := data.BannerData()
	if err != nil {
		return nil, err
	}
	t := &BannerTable{MaxPatterns: d.MaxPatterns, Dyes: d.Dyes, PatternItems: d.PatternItems}
	for _, p := range d.Patterns {
		t.Patterns = append(t.Patterns, BannerPattern{Name: p.Name, ID: p.ID, ItemType: p.ItemType, Shape: strings.Join(p.Shape, ""), Ingredient: p.Ingredient})
	}
	return t, nil
}

// Index builds the lookup by ID: the first pattern with an ID wins, as BDS searches.
func (t *BannerTable) Index() {
	t.byID = make(map[string]int, len(t.Patterns))
	for i, p := range t.Patterns {
		if _, ok := t.byID[p.ID]; !ok {
			t.byID[p.ID] = i
		}
	}
}

// Pattern finds a pattern by the ID banners save.
func (t *BannerTable) Pattern(id string) (BannerPattern, bool) {
	if t.byID == nil {
		t.Index()
	}
	i, ok := t.byID[id]
	if !ok {
		return BannerPattern{}, false
	}
	return t.Patterns[i], true
}

// PatternList is patterns as BDS saves them.
func PatternList(patterns []BannerLayer) []any {
	l := make([]any, 0, len(patterns))
	for _, p := range patterns {
		l = append(l, map[string]any{BannerPatternTag: p.Pattern, BannerColorTag: int32(p.Color)})
	}
	return l
}

// ReadPatterns is BDS's reading of a Patterns list: at most limit, each a compound with
// both a Pattern and a Color; an unknown pattern becomes the first in the table.
func (t *BannerTable) ReadPatterns(v any, limit int) []BannerLayer {
	var out []BannerLayer
	l, _ := v.([]any)
	for i, x := range l {
		if i >= limit {
			break
		}
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		id, hasID := m[BannerPatternTag].(string)
		color, hasColor := nbtnum.IntAt(m, BannerColorTag)
		if !hasID || !hasColor {
			continue
		}
		if _, known := t.Pattern(id); !known && len(t.Patterns) > 0 {
			id = t.Patterns[0].ID
		}
		out = append(out, BannerLayer{Pattern: id, Color: uint8(color)}) //nolint:gosec // BDS keeps the low byte
	}
	return out
}

// NormalBanner is BDS's isDefaultBanner: a banner whose Type, if it is an int, is 0, so
// an ominous banner takes no pattern.
func (s Stack) NormalBanner() bool {
	if s.Name != itemname.Banner {
		return false
	}
	t, ok := nbtnum.IntAt(s.Tag, BannerTypeTag)
	return !ok || t == BannerNormal
}

// WithPattern is one banner with a pattern on top of those it has. It keeps its data; its
// patterns are rebuilt from their Pattern and Color.
func (s Stack) WithPattern(id string, color uint8) Stack {
	old, _ := s.Tag[BannerPatternsTag].([]any)
	layers := make([]any, 0, len(old)+1)
	for _, x := range old {
		m, isCompound := x.(map[string]any)
		if !isCompound {
			continue
		}
		id, _ := m[BannerPatternTag].(string)
		c, _ := nbtnum.IntAt(m, BannerColorTag)
		layers = append(layers, map[string]any{BannerPatternTag: id, BannerColorTag: c})
	}
	layers = append(layers, map[string]any{BannerPatternTag: id, BannerColorTag: int32(color)})
	s.Count = 1
	return s.WithTag(BannerPatternsTag, layers)
}
