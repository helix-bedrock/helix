package worldmap

import (
	"image/color"
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// How often a held map is redrawn.
const (
	// renderTicks is how many inventory ticks a held map waits between redraws, after
	// starting again at a random 0 to renderJitter-1.
	renderTicks  = 20
	renderJitter = 6
)

// The decoration types BDS uses for players: on the map, at its edge, far away.
const (
	decorationPlayer = 0
	decorationOffMap = 6
	decorationFar    = 13
)

// offMapLimit is how far off the map (in map pixels) a player still shows at the edge.
const offMapLimit = 320

// holdRadius is how far, in blocks, the chunks around a player a map follows are kept loaded
// in X and Z, as BDS keeps them: a square of 17 by 17 chunks, loaded but not ticked. The hold
// moves only when the map updates, so a map put away leaves it where the player last was, until
// a holder updates the map again or the server stops. A map holds at most one such square for
// each online player in its dimension.
const holdRadius = 128

// tracked is a player a map follows: its marker and the pixels it has not been sent.
type tracked struct {
	decoration protocol.MapDecoration
	// shown is if the marker is on the map now.
	shown bool
	// changed is set with the rectangle of pixels the player has not been sent.
	changed        bool
	x0, z0, x1, z1 int32
	// ticks counts the updates without new pixels, round is the last turn that saw the player.
	ticks int32
	round uint64
	// hold keeps the chunks around where the map last saw the player loaded, as BDS does for
	// each one a map follows.
	hold *world.AreaHold
}

// holdAround moves the map's hold for this player to pos in d, making it on the first call or
// after the player changed dimension. Allocates only when the held chunks change. Runs: under
// the map's mu.
func (t *tracked) holdAround(d *world.Dimension, pos mgl32.Vec3) {
	if t.hold != nil && t.hold.Dimension() != d {
		t.releaseHold()
	}
	if t.hold == nil {
		t.hold = d.NewAreaHold(world.HolderMap)
	}
	x := int32(math.Floor(float64(pos[0])))
	z := int32(math.Floor(float64(pos[2])))
	t.hold.MoveAround(x, z, holdRadius)
}

// releaseHold lets the chunks the map held for this player go. Runs: under the map's mu.
func (t *tracked) releaseHold() {
	if t.hold != nil {
		t.hold.Release()
		t.hold = nil
	}
}

// Seen is a player as a map sees it.
type Seen struct {
	// ID is its unique ID.
	ID int64
	// Dimension and Position are where it is, Yaw where it looks.
	Dimension *world.Dimension
	Position  mgl32.Vec3
	Yaw       float32
	// Colour is its marker's in the Overworld while it does not carry the map.
	Colour color.RGBA
}

// Turn is one carrier's turn with a map on a tick, which holds the map's lock from Carry to
// Done: Follow every player there, Forget, then Draw and Update when the map is in a hand.
type Turn struct {
	d *Map
	// id is the carrier's unique ID, now the world tick.
	id, now int64
}

// Carry starts the turn of the player with the unique ID id, who carries the map at a tick.
func (d *Map) Carry(id, now int64) Turn {
	d.mu.Lock()
	if d.carried == nil {
		d.carried = map[int64]int64{}
	}
	d.carried[id] = now
	d.trackRound++
	return Turn{d: d, id: id, now: now}
}

// Done ends the turn; it must not be used after.
func (c Turn) Done() { c.d.mu.Unlock() }

// Locked reports whether the map is locked: nothing draws on it any more.
func (c Turn) Locked() bool { return c.d.locked }

// Dimension is the dimension the map shows.
func (c Turn) Dimension() mcdb.Dimension { return c.d.dim }

// Draw redraws the map around pos every renderTicks or so turns, when the holder is in
// the map's dimension dim and the map is not locked.
func (c Turn) Draw(p *Palette, r *world.Region, dim mcdb.Dimension, pos mgl32.Vec3) {
	d := c.d
	if d.dim != dim || d.locked {
		return
	}
	d.renderTick++
	if d.renderTick-1 == renderTicks {
		d.renderTick = rand.Int32N(renderJitter) //nolint:gosec // a redraw time
		p.render(r, d, int32(math.Floor(float64(pos[0]))), int32(math.Floor(float64(pos[2]))))
	}
}

// Update is what the carrier, holding the map, is sent this tick; nil for nothing.
func (c Turn) Update() *packet.ClientBoundMapItemData { return c.d.updatePacket(c.id) }

// Follow has the map follow a player in its dimension and works out its marker, BDS's
// tickByActor.
func (c Turn) Follow(o Seen) {
	d := c.d
	scale := float32(int32(1) << d.scale)
	t := d.tracked[o.ID]
	if t == nil {
		t = &tracked{changed: true, x0: 0, z0: 0, x1: Size - 1, z1: Size - 1}
		d.tracked[o.ID] = t
	}
	t.round = d.trackRound
	t.holdAround(o.Dimension, o.Position)
	dx := int32(math.Round(float64((o.Position[0] - float32(d.x)) / scale)))
	dz := int32(math.Round(float64((o.Position[2] - float32(d.z)) / scale)))
	kind := byte(decorationPlayer)
	if dx < -half || dx >= half || dz < -half || dz >= half {
		switch {
		case abs(dx) < offMapLimit && abs(dz) < offMapLimit:
			kind = decorationOffMap
		case d.unlimited:
			kind = decorationFar
		default:
			t.shown = false
			return
		}
	}
	last := int16(-1)
	if t.shown {
		last = int16(t.decoration.Rotation)
	}
	t.decoration = protocol.MapDecoration{
		Type: kind, Rotation: MarkerRotation(d.dim, o.Yaw, last, markerCoin),
		X: markerOffset(dx), Y: markerOffset(dz), Colour: d.markerColour(o, c.now),
	}
	t.shown = true
}

// Forget lets go of every player the turn did not follow, and of those who no longer carry
// the map.
func (c Turn) Forget() {
	d, now := c.d, c.now
	for id, at := range d.carried {
		if at < now-1 {
			delete(d.carried, id)
		}
	}
	for id, t := range d.tracked {
		if t.round != d.trackRound {
			t.shown = false
			// A holder not followed this pass (a spectator) is still sent its unsent pixels
			// once; anyone else, gone or never holding it, is forgotten, else the entry of a
			// player who left with pixels unsent would stay for good. A new entry starts with
			// the whole map unsent, so nothing is lost.
			if _, holds := d.carried[id]; t.changed && holds {
				continue
			}
			t.releaseHold()
			delete(d.tracked, id)
		}
	}
}

// Marker colours BDS gives by the player's dimension: white in the
// Overworld for a player carrying the map, red in the Nether, blue in the End.
var (
	markerWhite  = color.RGBA{R: 255, G: 255, B: 255, A: 255}
	markerNether = color.RGBA{R: 255, A: 255}
	markerEnd    = color.RGBA{B: 255, A: 255}
)

// markerColour is a player's marker colour, BDS's tickByActor: by dimension outside the
// Overworld; in it, white for a player who carries the map (carried this tick or the
// last, as regions tick in turn), else the player's own. Runs: under d.mu.
func (d *Map) markerColour(o Seen, now int64) color.RGBA {
	switch d.dim {
	case mcdb.Nether:
		return markerNether
	case mcdb.End:
		return markerEnd
	}
	if at, ok := d.carried[o.ID]; ok && at >= now-1 {
		return markerWhite
	}
	return o.Colour
}

// markerCoin decides at random whether a marker in the Nether turns this tick.
func markerCoin() bool { return rand.IntN(2) == 0 } //nolint:gosec // gameplay randomness

// MarkerRotation is the rotation of a player's marker in sixteenths of a turn: where the
// player faces, but in the Nether, where maps do not work, the marker spins: from its last
// rotation (-1 for a new marker, which starts where the player faces) it turns one step on in
// every tick coin says so, at random.
func MarkerRotation(dim mcdb.Dimension, yaw float32, last int16, coin func() bool) byte {
	off := float32(8)
	if yaw < 0 {
		off = -8
	}
	rot := byte(int8(int32((yaw + off) * 16 / 360))) //nolint:gosec // the byte clients are sent
	if dim != mcdb.Nether {
		return rot
	}
	if last >= 0 {
		rot = byte(last)
	}
	if coin() {
		rot++
	}
	return rot
}

func abs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// markerOffset is a marker's byte position, BDS's twice the pixel clamped to the edge.
func markerOffset(v int32) byte {
	switch {
	case v >= 63:
		return 127
	case v < -62:
		return 0x80
	}
	return byte(int8(2 * v)) //nolint:gosec // within -124 to 124
}
