package dragon

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/game/direction"
)

// The dragon's parts it hits with: offsets ahead of the body and sizes.
const (
	headAhead = 6.5
	neckAhead = 5.5
	headSize  = 1
	neckSize  = 3
	wingSide  = 4.5
	wingRise  = 2
	wingW     = 4
	wingH     = 3
	// headSitDrop is the head's height offset while it sits.
	headSitDrop = -1
	// pitchScale turns the height change of the last ticks into the neck's pitch.
	pitchScale = 10
	// The latency records the neck pitch and head height read.
	pitchFrom, pitchTo = 5, 10
	headFrom           = 5
)

// latency is how many past ticks of yaw and height a dragon keeps for its parts.
const latency = 64

// History is the yaw and height of a dragon's last ticks, which its parts trail along. Start it
// with [NewHistory].
type History struct {
	// lat holds the yaw and height of each tick; at is the newest, -1 before the first.
	lat [latency][2]float32
	at  int
}

// NewHistory is a history without a tick.
func NewHistory() History { return History{at: -1} }

// Started reports whether a tick was recorded.
func (h *History) Started() bool { return h.at >= 0 }

// Record adds a tick. The first one fills the whole history.
func (h *History) Record(yaw, height float32) {
	if h.at < 0 {
		for i := range h.lat {
			h.lat[i] = [2]float32{yaw, height}
		}
	}
	h.at = (h.at + 1) & (latency - 1)
	h.lat[h.at] = [2]float32{yaw, height}
}

// back is the yaw and height of n ticks ago.
func (h *History) back(n int) [2]float32 { return h.lat[(h.at-n)&(latency-1)] }

// height is the height of n ticks ago.
func (h *History) height(n int) float32 { return h.back(n)[1] }

// Pose is how a dragon is held at a moment, which its part boxes follow from.
type Pose struct {
	// Pos is its position and Height the height of its own box.
	Pos    behavior.Vec3
	Height float32
	// Yaw is where it looks, in degrees, and YawSpeed its turn of the tick.
	Yaw, YawSpeed float32
	// Sitting is set while it is perched.
	Sitting bool
	// Past is its last ticks.
	Past *History
}

// Head is the head's box.
func (p *Pose) Head() behavior.Box { return p.part(headAhead, headSize) }

// Neck is the neck's box.
func (p *Pose) Neck() behavior.Box { return p.part(neckAhead, neckSize) }

// part is the box of a part ahead of the body (the head or the neck), size wide,
// centred half the dragon's height above the point ahead of it, as BDS places it.
func (p *Pose) part(ahead, size float32) behavior.Box {
	y5 := p.Past.height(pitchFrom)
	y10 := p.Past.height(pitchTo)
	a := float64((y5 - y10) * pitchScale * direction.DegToRad)
	cosA, sinA := float32(math.Cos(a)), float32(math.Sin(a))
	yaw := float64(p.Yaw*direction.DegToRad - p.YawSpeed*0.01)
	sinY, cosY := float32(math.Sin(yaw)), float32(math.Cos(yaw))
	rise := float32(headSitDrop)
	if !p.Sitting {
		yh := p.Past.height(headFrom)
		y0 := p.Past.height(0)
		rise = yh - y0
	}
	at := p.Pos
	cx, cz := at.X+sinY*ahead*cosA, at.Z-cosY*ahead*cosA
	cy := at.Y + rise + p.Height/2 + sinA*ahead
	h := size / 2
	return behavior.Box{
		Min: behavior.Vec3{X: cx - h, Y: cy - h, Z: cz - h},
		Max: behavior.Vec3{X: cx + h, Y: cy + h, Z: cz + h},
	}
}

// Wing is the box of the wing on side (1 or -1), centred wingRise above the
// dragon's middle height.
func (p *Pose) Wing(side float32) behavior.Box {
	yaw := float64(p.Yaw * direction.DegToRad)
	sinY, cosY := float32(math.Sin(yaw)), float32(math.Cos(yaw))
	at := p.Pos
	cx, cz := at.X+cosY*wingSide*side, at.Z+sinY*wingSide*side
	cy := at.Y + wingRise + p.Height/2
	return behavior.Box{
		Min: behavior.Vec3{X: cx - wingW/2, Y: cy - float32(wingH)/2, Z: cz - wingW/2},
		Max: behavior.Vec3{X: cx + wingW/2, Y: cy + float32(wingH)/2, Z: cz + wingW/2},
	}
}

// Centre is the body's centre on x and z.
func (p *Pose) Centre() (x, z float32) {
	yaw := float64(p.Yaw * direction.DegToRad)
	return p.Pos.X + float32(math.Sin(yaw))*0.5, p.Pos.Z - float32(math.Cos(yaw))*0.5
}

// Body is the body part's box: 5 wide and 3 high, centred at the dragon's middle
// height.
func (p *Pose) Body() behavior.Box {
	x, z := p.Centre()
	y := p.Pos.Y + p.Height/2
	return behavior.Box{Min: behavior.Vec3{X: x - 2.5, Y: y - 1.5, Z: z - 2.5}, Max: behavior.Vec3{X: x + 2.5, Y: y + 1.5, Z: z + 2.5}}
}

// Part is a part of an ender dragon, in the order [Pose.Boxes] gives their boxes.
type Part int

// The parts told apart by a hit; the three tail parts and the two wings follow the body.
const (
	PartHead Part = iota
	PartNeck
	PartBody
)

// FirstPart is the part of boxes met first, by enters: how far along something meets a box, and whether
// it does.
func FirstPart(boxes *[PartCount]behavior.Box, enters func(behavior.Box) (float64, bool)) (part Part, at float64, met bool) {
	for i, b := range boxes {
		if a, ok := enters(b); ok && (!met || a < at) {
			part, at, met = Part(i), a, true
		}
	}
	return part, at, met
}

// PartCount is how many part boxes an ender dragon has: head, neck, body, three tail
// parts and two wings.
const PartCount = 8

// The tail parts: how many, their size and how far back each one sits.
const (
	// tails is how many tail parts it has.
	tails = 3
	// tailSize is each tail part's width and height.
	tailSize = 2
	// tailBack is how far behind the body the tail starts.
	tailBack = 1.5
	// tailLatency is the latency record the first tail part follows; each next one
	// follows tailLatencyStep ticks further back.
	tailLatency, tailLatencyStep = 4, 2
)

// Boxes writes the part boxes into dst, in the order head, neck, body, the three tail parts and
// the two wings.
func (p *Pose) Boxes(dst *[PartCount]behavior.Box) {
	dst[PartHead] = p.Head()
	dst[PartNeck] = p.Neck()
	dst[PartBody] = p.Body()
	rest := dst[PartBody+1:]
	for i := range tails {
		rest[i] = p.tail(i)
	}
	rest[tails] = p.Wing(1)
	rest[tails+1] = p.Wing(-1)
}

// tail is the box of tail part i (0 is the one next to the body): it trails the
// body along the yaw and height of earlier ticks.
func (p *Pose) tail(i int) behavior.Box {
	at := p.Past.back(pitchFrom)
	was := p.Past.back(tailLatency + tailLatencyStep*i)
	a := float64((p.Past.height(pitchFrom) - p.Past.height(pitchTo)) * pitchScale * direction.DegToRad)
	cosA, sinA := float32(math.Cos(a)), float32(math.Sin(a))
	yaw := float64(p.Yaw * direction.DegToRad)
	sinY, cosY := float32(math.Sin(yaw)), float32(math.Cos(yaw))
	turn := yaw + float64(direction.WrapTurn(was[0]-at[0])*direction.DegToRad)
	sinT, cosT := float32(math.Sin(turn)), float32(math.Cos(turn))
	c := float32(tailSize * (i + 1))
	cx := p.Pos.X - (c*sinT+sinY*tailBack)*cosA
	cz := p.Pos.Z + (c*cosT+cosY*tailBack)*cosA
	cy := p.Pos.Y + (was[1] - at[1]) - (c+tailBack)*sinA + tailBack
	h := float32(tailSize) / 2
	return behavior.Box{
		Min: behavior.Vec3{X: cx - h, Y: cy - h, Z: cz - h},
		Max: behavior.Vec3{X: cx + h, Y: cy + h, Z: cz + h},
	}
}

// FliesThrough reports a block the dragon flies through as if it was not there.
func FliesThrough(name string) bool { return skips[name] }

// Withstands reports a block the dragon cannot break.
func Withstands(name string) bool { return immune[name] }

// skips are the blocks the dragon flies through as if they were not there.
var skips = map[string]bool{
	blockname.Air: true, blockname.StructureVoid: true, blockname.LightBlock0: true, blockname.LightBlock1: true,
	blockname.LightBlock2: true, blockname.LightBlock3: true, blockname.LightBlock4: true, blockname.LightBlock5: true,
	blockname.LightBlock6: true, blockname.LightBlock7: true, blockname.LightBlock8: true, blockname.LightBlock9: true,
	blockname.LightBlock10: true, blockname.LightBlock11: true, blockname.LightBlock12: true, blockname.LightBlock13: true,
	blockname.LightBlock14: true, blockname.LightBlock15: true, blockname.Fire: true, blockname.SoulFire: true,
}

// immune are the blocks the dragon cannot break.
var immune = map[string]bool{
	blockname.Bedrock: true, blockname.Obsidian: true, blockname.CryingObsidian: true, blockname.RespawnAnchor: true,
	blockname.EndStone: true, blockname.EndPortalFrame: true, blockname.EndPortal: true, blockname.EndGateway: true,
	blockname.IronBars: true, blockname.ReinforcedDeepslate: true, blockname.Barrier: true, blockname.Allow: true,
	blockname.Deny: true, blockname.BorderBlock: true, blockname.CommandBlock: true, blockname.RepeatingCommandBlock: true,
	blockname.ChainCommandBlock: true, blockname.StructureBlock: true, blockname.Jigsaw: true,
}
