package item

import (
	"math/rand/v2"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/internal/nbtnum"
)

// The tags of firework stars and rockets, as BDS saves them.
const (
	// StarTag is a star's own compound, its explosion.
	StarTag = "FireworksItem"
	// StarShapeTag holds an explosion's StarShape.
	StarShapeTag = "FireworkType"
	// StarColoursTag holds the explosion's colours, a byte array in dye order.
	StarColoursTag = "FireworkColor"
	// StarFadeTag holds the colours it fades to, a byte array in dye order.
	StarFadeTag = "FireworkFade"
	// StarTrailTag is 1 for an explosion with a trail (made with a diamond).
	StarTrailTag = "FireworkTrail"
	// StarFlickerTag is 1 for an explosion that twinkles (made with glowstone dust).
	StarFlickerTag = "FireworkFlicker"
	// RocketTag is a rocket's own compound, and RocketExplosionsTag the list of explosions in it.
	RocketTag           = "Fireworks"
	RocketExplosionsTag = "Explosions"
	// RocketFlightTag is the rocket's flight level, the gunpowder in it.
	RocketFlightTag = "Flight"
)

// starMaxColours is how many colours, and how many fade colours, a star keeps.
const starMaxColours = 8

// StarShape is the shape of a firework star's explosion, as BDS saves it.
type StarShape uint8

// The shapes: a star without an item for its shape is a small ball.
const (
	// StarSmallBall is a small ball.
	StarSmallBall StarShape = iota
	// StarLargeBall is a large ball, made with a fire charge.
	StarLargeBall
	// StarStar is a star, made with a gold nugget.
	StarStar
	// StarCreeper is a creeper's face, made with any mob head.
	StarCreeper
	// StarBurst is a burst, made with a feather.
	StarBurst
)

// CustomColorTag is the item tag a dyed armour piece keeps its colour in.
const CustomColorTag = "customColor"

// dyeColours is BDS's dye colour table the cauldron mixes with, RGB by
// dye colour (black 0 to white 15). Black is not the sign table's pure black.
var dyeColours = [16]uint32{
	0x1d1d21, 0xb02e26, 0x5e7c16, 0x835432, 0x3c44aa, 0x8932b8, 0x169c9c, 0x9d9d97,
	0x474f52, 0xf38baa, 0x80c71f, 0xfed83d, 0x3ab3da, 0xc74ebd, 0xf9801d, 0xf0f0f0,
}

// DyeColour is a dye's colour as RGB, by its colour in dye order (black 0 to white 15).
func DyeColour(dye uint8) uint32 { return dyeColours[dye&ColorMask] }

// NewRocket is one rocket that flies for flight gunpowder with the explosions of the stars.
func NewRocket(flight uint8, stars ...Stack) Stack {
	explosions := make([]any, 0, len(stars))
	for _, star := range stars {
		if e, isStar := star.Tag[StarTag].(map[string]any); isStar {
			explosions = append(explosions, e)
		}
	}
	return Stack{Name: itemname.FireworkRocket, Count: 1, Tag: map[string]any{
		RocketTag: map[string]any{RocketExplosionsTag: explosions, RocketFlightTag: flight},
	}}
}

// NewStar is a star with its explosion, showing the mix of its colours.
func NewStar(shape StarShape, colours, fade []byte, trail, flicker bool) Stack {
	flag := func(on bool) uint8 {
		if on {
			return 1
		}
		return 0
	}
	colours, fade = colours[:min(len(colours), starMaxColours)], fade[:min(len(fade), starMaxColours)]
	return Stack{Name: itemname.FireworkStar, Meta: int16(colours[0]), Count: 1, Tag: map[string]any{
		StarTag: map[string]any{
			StarShapeTag: uint8(shape), StarColoursTag: nbtnum.Bytes(colours), StarFadeTag: nbtnum.Bytes(fade),
			StarTrailTag: flag(trail), StarFlickerTag: flag(flicker),
		},
		CustomColorTag: int32(mixColours(colours)), //nolint:gosec // ARGB bits
	}}
}

// mixColours is the average of dye colours as ARGB, each channel cut down to a whole step.
func mixColours(dyes []byte) uint32 {
	var sum [3]uint32
	for _, d := range dyes {
		rgb := DyeColour(d)
		sum[0], sum[1], sum[2] = sum[0]+rgb>>16&0xFF, sum[1]+rgb>>8&0xFF, sum[2]+rgb&0xFF
	}
	n := uint32(len(dyes)) //nolint:gosec // at most starMaxColours
	return 0xFF000000 | sum[0]/n<<16 | sum[1]/n<<8 | sum[2]/n
}

// Rocket is the Fireworks compound of an item's tag.
func (s Stack) Rocket() map[string]any {
	m, _ := s.Tag[RocketTag].(map[string]any)
	return m
}

// RocketExplosions counts the explosions in the item's Fireworks compound.
func (s Stack) RocketExplosions() int {
	switch l := s.Rocket()[RocketExplosionsTag].(type) {
	case []any:
		return len(l)
	case []map[string]any:
		return len(l)
	}
	return 0
}

const (
	// rocketLifeBase and the numbers below make up a rocket's lifetime: rocketLifeBase ticks, or rocketLifePerFlight per Flight
	// level plus rocketLifeBase with one, plus nextInt(6) + nextInt(7).
	rocketLifeBase      = 10
	rocketLifePerFlight = 10
	rocketLifeRandA     = 6
	rocketLifeRandB     = 7
)

// RocketLifetime is BDS's lifetime for an item.
func (s Stack) RocketLifetime() int32 {
	life := int32(rocketLifeBase)
	if v, ok := s.Rocket()[RocketFlightTag]; ok {
		life = rocketLifePerFlight*nbtnum.Int(v) + rocketLifeBase
	}
	return life + rand.Int32N(rocketLifeRandA) + rand.Int32N(rocketLifeRandB) //nolint:gosec // a flight, not a secret
}
