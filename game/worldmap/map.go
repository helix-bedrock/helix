package worldmap

import (
	"math"
	"sync"

	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// TagID is the item tag with the ID of a map's data.
const TagID = "map_uuid"

// TagNameIndex is the item tag that numbers a map among its maker's.
const TagNameIndex = "map_name_index"

// TagScale is an empty map's item tag for the scale of the map it makes.
const TagScale = "map_scale"

// TagPlayers is set on the item of a locator map: it shows players.
const TagPlayers = "map_display_players"

// TagSettled is set on the item once the map was made larger or locked: its centre stays.
const TagSettled = "map_is_init"

// TagUnmade marks an explorer map to be made when a player first carries it.
const TagUnmade = "map_regenerate"

// MetaLocator is an empty map that makes locator maps.
const MetaLocator = 2

// MetaLocked is a locked map's aux value.
const MetaLocked = 6

// Size is a map's width and height in pixels.
const Size = 128

// Pixels is how many pixels a map has.
const Pixels = Size * Size

// half is a map's middle in pixels.
const half = Size / 2

// MaxScale is the largest scale a map has.
const MaxScale = 4

// Map is one map's saved data, BDS's MapItemSavedData. Runs: under mu, from any region.
type Map struct {
	mu sync.Mutex
	// id is the map's ID, parent the one of the next larger map, -1 for none.
	id, parent int64
	// dim is the dimension it shows, x and z the block in its middle, scale how often its size doubles.
	dim   mcdb.Dimension
	x, z  int32
	scale uint8
	// locked maps no longer change, unlimited ones show players however far off they are, and
	// explored ones have every pixel drawn.
	locked, unlimited, explored bool
	// pixels is each pixel as BDS keeps it: red, green, blue and alpha bytes, red lowest.
	pixels [Pixels]uint32
	// kept is the saved decorations, written back as they were; marks the ones among them
	// that sit on a block (an explorer map's target), sent to the holders.
	kept  []any
	marks []mark
	// tracked is the players the map follows, by unique ID.
	tracked map[int64]*tracked
	// trackRound counts the tracking passes; a player missed by one is no longer followed.
	trackRound uint64
	// carried is the world tick each player last carried the map at, by unique ID.
	carried map[int64]int64
	// renderTick counts the holders' ticks to the next redraw.
	renderTick int32
	// dirty is set while the map has changes that are not saved.
	dirty bool
}

// New is a map nothing is drawn on, with no larger map.
func New(id int64, dim mcdb.Dimension) *Map {
	return &Map{id: id, parent: -1, dim: dim, tracked: map[int64]*tracked{}}
}

// Info is what a map says about itself but for its pixels.
type Info struct {
	// ID is its ID, Parent the one of the next larger map, -1 for none.
	ID, Parent int64
	// Dimension is the dimension it shows, X and Z the block in its middle.
	Dimension mcdb.Dimension
	X, Z      int32
	// Scale is how often its size doubles: 0 for one block a pixel, up to MaxScale.
	Scale uint8
	// Locked maps no longer change; Unlimited ones show players however far they are.
	Locked, Unlimited bool
}

// Info is what the map says about itself now.
func (d *Map) Info() Info {
	d.mu.Lock()
	defer d.mu.Unlock()
	return Info{ID: d.id, Parent: d.parent, Dimension: d.dim, X: d.x, Z: d.z, Scale: d.scale, Locked: d.locked, Unlimited: d.unlimited}
}

// ID is the ID a map's item names it by.
func (d *Map) ID() int64 { return d.id }

// Recentre centres the map for a scale at a block.
func (d *Map) Recentre(scale uint8, x, z int32) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.setOrigin(scale, x, z)
}

// SetUnlimited has the map show players however far off it they are.
func (d *Map) SetUnlimited() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.unlimited = true
}

// setOrigin centres the map for a scale at a block, BDS's setOrigin for an endless world:
// the grid of maps of that scale, offset by 64.
func (d *Map) setOrigin(scale uint8, x, z int32) {
	size := int32(Size) << scale
	half := size >> 1
	d.scale = scale
	d.x = int32(math.Floor(float64(x+64)/float64(size)))*size + half - 64
	d.z = int32(math.Floor(float64(z+64)/float64(size)))*size + half - 64
	d.dirty = true
}

// LockedCopy is a locked copy of the map under the ID to (BDS's copyAndLockMap), not yet among the world's maps.
func (d *Map) LockedCopy(to int64) *Map {
	d.mu.Lock()
	defer d.mu.Unlock()
	return &Map{
		id: to, parent: d.parent, dim: d.dim, x: d.x, z: d.z, scale: d.scale,
		unlimited: d.unlimited, explored: d.explored, pixels: d.pixels, locked: true,
		tracked: map[int64]*tracked{}, dirty: true,
	}
}

// Tile is the block in the map's middle and how many blocks it shows on each side, with ok clear
// while any of it is unexplored. Once it was found explored that is kept, as BDS.
func (d *Map) Tile() (x, z, size int32, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.explored {
		for _, v := range d.pixels {
			if v == 0 {
				return 0, 0, 0, false
			}
		}
		d.explored, d.dirty = true, true
	}
	return d.x, d.z, Size << d.scale, true
}

// ItemID is the ID a map item names, -1 without one.
func ItemID(st item.Stack) int64 {
	if v, ok := st.Tag[TagID].(int64); ok {
		return v
	}
	return -1
}

// ItemFlag is a byte tag of a map item.
func ItemFlag(st item.Stack, key string) bool {
	v, _ := st.Tag[key].(uint8)
	return v != 0
}

// saved is a map as BDS saves it, in its order.
type saved struct {
	MapID             int64            `nbt:"mapId"`
	ParentMapID       int64            `nbt:"parentMapId"`
	Dimension         uint8            `nbt:"dimension"`
	XCenter           int32            `nbt:"xCenter"`
	ZCenter           int32            `nbt:"zCenter"`
	Scale             uint8            `nbt:"scale"`
	Width             int16            `nbt:"width"`
	Height            int16            `nbt:"height"`
	UnlimitedTracking uint8            `nbt:"unlimitedTracking"`
	Colors            [Pixels * 4]byte `nbt:"colors"`
	FullyExplored     uint8            `nbt:"fullyExplored"`
	Decorations       []any            `nbt:"decorations"`
	MapLocked         uint8            `nbt:"mapLocked"`
}

// encode is the map's saved value. Runs: under mu.
func (d *Map) encode() ([]byte, error) {
	v := saved{
		MapID: d.id, ParentMapID: d.parent, Dimension: uint8(d.dim), XCenter: d.x, ZCenter: d.z, //nolint:gosec // dimensions are 0 to 2
		Scale: d.scale, Width: Size, Height: Size, UnlimitedTracking: nbtnum.Bool(d.unlimited),
		FullyExplored: nbtnum.Bool(d.explored), Decorations: d.kept, MapLocked: nbtnum.Bool(d.locked),
	}
	if v.Decorations == nil {
		v.Decorations = []any{}
	}
	for i, p := range d.pixels {
		v.Colors[4*i], v.Colors[4*i+1], v.Colors[4*i+2], v.Colors[4*i+3] = byte(p), byte(p>>8), byte(p>>16), byte(p>>24)
	}
	return nbt.MarshalEncoding(v, nbt.LittleEndian)
}

// decode reads a saved map.
func decode(id int64, raw []byte) (*Map, error) {
	var m map[string]any
	if err := nbt.UnmarshalEncoding(raw, &m, nbt.LittleEndian); err != nil {
		return nil, err
	}
	d := New(id, mcdb.Overworld)
	if v, ok := m[nbtkey.MapParentID].(int64); ok {
		d.parent = v
	}
	if v, ok := m[nbtkey.MapDimension].(uint8); ok {
		d.dim = mcdb.Dimension(v)
	}
	d.x, _ = m[nbtkey.MapCentreX].(int32)
	d.z, _ = m[nbtkey.MapCentreZ].(int32)
	d.scale, _ = m[nbtkey.MapScale].(uint8)
	d.scale = min(d.scale, MaxScale)
	b, _ := m[nbtkey.MapUnlimitedTracking].(uint8)
	d.unlimited = b != 0
	b, _ = m[nbtkey.MapFullyExplored].(uint8)
	d.explored = b != 0
	b, _ = m[nbtkey.MapLocked].(uint8)
	d.locked = b != 0
	d.kept, _ = m[nbtkey.MapDecorations].([]any)
	d.marks = readMarks(d.kept)
	if c, ok := m[nbtkey.MapColors].([Pixels * 4]byte); ok {
		for i := range d.pixels {
			d.pixels[i] = uint32(c[4*i]) | uint32(c[4*i+1])<<8 | uint32(c[4*i+2])<<16 | uint32(c[4*i+3])<<24
		}
	}
	return d, nil
}
