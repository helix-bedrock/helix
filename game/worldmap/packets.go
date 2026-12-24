package worldmap

import (
	"image/color"
	"math"

	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/nbtkey"
)

// mark is a map marker on a block.
type mark struct {
	block      protocol.BlockPos
	decoration protocol.MapDecoration
}

// markFacing is the rotation of a target's marker: upright.
const markFacing = 8

// addMark puts a marker of a decoration type on a block, and among the saved decorations.
// Runs: under d.mu, or before the map is shared.
func (d *Map) addMark(block protocol.BlockPos, kind byte) {
	scale := float64(int32(1) << d.scale)
	x := markerOffset(int32(math.Round(float64(block[0]-d.x) / scale)))
	y := markerOffset(int32(math.Round(float64(block[2]-d.z) / scale)))
	d.marks = append(d.marks, mark{block, protocol.MapDecoration{
		Type: kind, Rotation: markFacing, X: x, Y: y, Colour: markerWhite,
	}})
	d.kept = append(d.kept, map[string]any{
		nbtkey.MapDecorationData: map[string]any{
			nbtkey.MapMarkRotation: int32(markFacing), nbtkey.MapMarkType: int32(kind), nbtkey.MapMarkX: int32(int8(x)), nbtkey.MapMarkY: int32(int8(y)), //nolint:gosec // the signed byte it is
		},
		nbtkey.MapDecorationKey: map[string]any{
			nbtkey.MapMarkBlockX: block[0], nbtkey.MapMarkBlockY: block[1], nbtkey.MapMarkBlockZ: block[2], nbtkey.MapMarkType: int32(protocol.MapObjectTypeBlock),
		},
	})
}

// Marks are the blocks the map has markers on, with the kind of each.
func (d *Map) Marks() map[protocol.BlockPos]byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make(map[protocol.BlockPos]byte, len(d.marks))
	for _, m := range d.marks {
		out[m.block] = m.decoration.Type
	}
	return out
}

// Drawn is a copy of the map's pixels, row by row.
func (d *Map) Drawn() [Pixels]uint32 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pixels
}

// readMarks are the markers on blocks among a map's saved decorations.
func readMarks(kept []any) []mark {
	var out []mark
	for _, v := range kept {
		m, _ := v.(map[string]any)
		key, _ := m[nbtkey.MapDecorationKey].(map[string]any)
		look, _ := m[nbtkey.MapDecorationData].(map[string]any)
		if t, ok := key[nbtkey.MapMarkType].(int32); !ok || t != protocol.MapObjectTypeBlock || look == nil {
			continue
		}
		num := func(from map[string]any, name string) int32 {
			n, _ := from[name].(int32)
			return n
		}
		out = append(out, mark{
			block: protocol.BlockPos{num(key, nbtkey.MapMarkBlockX), num(key, nbtkey.MapMarkBlockY), num(key, nbtkey.MapMarkBlockZ)},
			decoration: protocol.MapDecoration{
				Type: byte(num(look, nbtkey.MapMarkType)), Rotation: byte(num(look, nbtkey.MapMarkRotation)), //nolint:gosec // bytes, saved wider
				X: byte(num(look, nbtkey.MapMarkX)), Y: byte(num(look, nbtkey.MapMarkY)), Colour: markerWhite, //nolint:gosec // bytes, saved wider
			},
		})
	}
	return out
}

// decorationTicks is how often a holder is sent the decorations when no pixel changed.
const decorationTicks = 5

// decorations are the map's fixed markers with their blocks, then its player markers and the
// players they follow. Runs: under d.mu.
func (d *Map) decorations() ([]protocol.MapDecoration, []protocol.MapTrackedObject) {
	var decs []protocol.MapDecoration
	var objs []protocol.MapTrackedObject
	for _, m := range d.marks {
		objs = append(objs, protocol.MapTrackedObject{Type: protocol.MapObjectTypeBlock, BlockPosition: protocol.Option(m.block)})
		decs = append(decs, m.decoration)
	}
	for id, t := range d.tracked {
		if !t.shown {
			continue
		}
		objs = append(objs, protocol.MapTrackedObject{Type: protocol.MapObjectTypeEntity, EntityUniqueID: protocol.Option(id)})
		decs = append(decs, t.decoration)
	}
	return decs, objs
}

// basePacket is a map packet with no update in it.
func (d *Map) basePacket() *packet.ClientBoundMapItemData {
	return &packet.ClientBoundMapItemData{
		MapID: d.id, Dimension: byte(d.dim), LockedMap: d.locked, //nolint:gosec // dimensions are 0 to 2
		Origin: protocol.BlockPos{d.x, 0, d.z}, Scale: protocol.Option(d.scale),
	}
}

// withPixels adds the pixels of a rectangle and the decorations, BDS's texture update.
func (d *Map) withPixels(pk *packet.ClientBoundMapItemData, x0, z0, w, h int32) {
	decs, objs := d.decorations()
	pk.Decorations, pk.TrackedObjects = protocol.Option(decs), protocol.Option(objs)
	px := make([]color.RGBA, 0, w*h)
	for z := z0; z < z0+h; z++ {
		for x := x0; x < x0+w; x++ {
			px = append(px, wirePixel(d.pixels[x+z*Size]))
		}
	}
	pk.Width, pk.Height, pk.XOffset, pk.YOffset = protocol.Option(w), protocol.Option(h), protocol.Option(x0), protocol.Option(z0)
	pk.Pixels = protocol.Option(px)
}

// wirePixel is a pixel as the protocol writes it: the same four bytes BDS sends.
func wirePixel(v uint32) color.RGBA {
	return color.RGBA{A: byte(v >> 24), R: byte(v >> 16), G: byte(v >> 8), B: byte(v)}
}

// updatePacket is what a player holding the map is sent this tick, BDS's getUpdatePacket:
// the pixels it has not seen with the markers, else the markers every 5 ticks. Runs: under d.mu.
func (d *Map) updatePacket(player int64) *packet.ClientBoundMapItemData {
	t := d.tracked[player]
	if t == nil {
		return nil
	}
	pk := d.basePacket()
	if t.changed {
		t.changed = false
		d.withPixels(pk, t.x0, t.z0, t.x1-t.x0+1, t.z1-t.z0+1)
		return pk
	}
	t.ticks++
	if (t.ticks-1)%decorationTicks != 0 {
		return nil
	}
	decs, objs := d.decorations()
	pk.Decorations, pk.TrackedObjects = protocol.Option(decs), protocol.Option(objs)
	return pk
}

// Full is the packet with every pixel of the map and its markers.
func (d *Map) Full() *packet.ClientBoundMapItemData {
	d.mu.Lock()
	defer d.mu.Unlock()
	pk := d.basePacket()
	d.withPixels(pk, 0, 0, Size, Size)
	return pk
}
