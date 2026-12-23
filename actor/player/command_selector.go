package player

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// Half a turn and a whole one, in degrees.
const (
	halfTurn = 180
	fullTurn = 360
)

// rightAngle is the steepest pitch, in degrees.
const rightAngle = 90

// selectorFilter is a selector's arguments read once, before looking at every player and
// entity with them.
type selectorFilter struct {
	sel command.Selector
	// at is where distances are measured from and the box starts.
	at mgl32.Vec3
	// dim is the dimension the command runs in; placed is whether an argument about a
	// distance or a box leaves out the targets of every other one.
	dim    *world.Dimension
	placed bool
	// boxed is whether dx, dy or dz is given; lo and hi are the box's corners.
	boxed  bool
	lo, hi mgl32.Vec3
	// turned is whether a rotation argument is given; the others are its bounds in degrees,
	// yawMin above yawMax for a range over the half turn.
	turned                             bool
	pitchMin, pitchMax, yawMin, yawMax float32
}

// newSelectorFilter reads a selector's arguments for a command that runs at from in dim.
func newSelectorFilter(sel command.Selector, dim *world.Dimension, from mgl32.Vec3) selectorFilter {
	f := selectorFilter{
		sel: sel, dim: dim, at: selectorOrigin(from, sel),
		pitchMin: -rightAngle, pitchMax: rightAngle, yawMin: -halfTurn, yawMax: halfTurn,
	}
	f.lo, f.hi = f.at, f.at.Add(mgl32.Vec3{1, 1, 1})
	for _, a := range sel.Args {
		axis := -1
		var bound *float32
		switch a.Key {
		case "r", "rm":
			f.placed = true
		case "dx":
			axis = 0
		case "dy":
			axis = 1
		case "dz":
			axis = 2
		case "rx":
			bound = &f.pitchMax
		case "rxm":
			bound = &f.pitchMin
		case "ry":
			bound = &f.yawMax
		case "rym":
			bound = &f.yawMin
		}
		if axis < 0 && bound == nil {
			continue
		}
		v, err := strconv.ParseFloat(a.Value, 32)
		if err != nil {
			// Only a selector put together by code gets here: it finds nobody.
			v = math.NaN()
		}
		if bound != nil {
			f.turned = true
			*bound = float32(v)
			continue
		}
		f.boxed, f.placed = true, true
		if v < 0 {
			f.lo[axis] += float32(v)
		} else {
			f.hi[axis] += float32(v)
		}
	}
	return f
}

// reachPad is how far past a selector's distance or box the position of an entity it finds may
// be: more than half the widest entity's box.
const reachPad = 16

// reach is the corners of what r or dx, dy and dz leave to look through; false when neither
// bounds it.
func (f *selectorFilter) reach() (lo, hi mgl32.Vec3, ok bool) {
	lo, hi, ok = f.lo, f.hi, f.boxed
	for _, a := range f.sel.Args {
		if a.Key != "r" || a.Negated {
			continue
		}
		if v, err := strconv.ParseFloat(a.Value, 32); err == nil && v >= 0 {
			d := mgl32.Vec3{float32(v), 0, float32(v)}
			lo, hi, ok = f.at.Sub(d), f.at.Add(d), true
		}
	}
	pad := mgl32.Vec3{reachPad, 0, reachPad}
	return lo.Sub(pad), hi.Add(pad), ok
}

// inside reports whether a target's own box, lo to hi, touches the box of dx, dy and dz,
// matching BDS: the block at the origin and as much further as each says, the way its sign
// points. An axis left out is that one block.
func (f *selectorFilter) inside(lo, hi mgl32.Vec3) bool {
	for i := range lo {
		if !(lo[i] <= f.hi[i] && hi[i] >= f.lo[i]) {
			return false
		}
	}
	return true
}

// facing reports whether a rotation is within rx, rxm, ry and rym, matching BDS: both ends
// count, and a yaw range whose least is above its most goes over the half turn. A yaw of
// 180 is -180.
func (f *selectorFilter) facing(r world.Rotation) bool {
	if !(r.Pitch >= f.pitchMin && r.Pitch <= f.pitchMax) {
		return false
	}
	yaw := selectorYaw(r.Yaw)
	if f.yawMin > f.yawMax {
		return yaw >= f.yawMin || yaw <= f.yawMax
	}
	return yaw >= f.yawMin && yaw <= f.yawMax
}

// selectorYaw is a yaw from -180 up to but not including 180.
func selectorYaw(yaw float32) float32 {
	y := float32(math.Mod(float64(yaw)+halfTurn, fullTurn))
	if y < 0 {
		y += fullTurn
	}
	return y - halfTurn
}

// elsewhere reports whether a target in dim is left out for being in another dimension than
// the command, matching BDS: r, rm, dx, dy and dz ask for its own, x, y and z alone do not.
func (f *selectorFilter) elsewhere(dim *world.Dimension) bool { return f.placed && dim != f.dim }

// playerBody is a player's box as of its last tick, from its feet at pos.
func (s PlayerState) playerBody() (lo, hi mgl32.Vec3) {
	return standingBox(s.Position, s.width, s.height)
}

// standingBox is the box w wide and h high standing at pos.
func standingBox(pos mgl32.Vec3, w, h float32) (lo, hi mgl32.Vec3) {
	return pos.Sub(mgl32.Vec3{w / 2, 0, w / 2}), pos.Add(mgl32.Vec3{w / 2, h, w / 2})
}

// bodySize is how wide and high the player's box is in its current pose, matching BDS:
// tiny asleep or dead, low swimming, crawling and gliding.
func (p *Player) bodySize() (width, height float32) {
	switch {
	case p.sleep.asleep, p.dead():
		return sleepSize, sleepSize
	case p.Moving(MoveSwimming), p.Moving(MoveCrawling), p.Gliding():
		return playerWidth, lowHeight
	case p.Moving(MoveSneaking):
		return playerWidth, sneakHeight
	}
	return playerWidth, playerHeight
}

// The height of a player's eyes above its feet in the poses where it is not
// StandEyeHeight, matching BDS 1.26.70.
const (
	// eyeSneakDrop is how much lower the eyes are sneaking: 1.27 above the feet.
	eyeSneakDrop = 0.35
	// eyeLowHeight is the eye height swimming, crawling or gliding.
	eyeLowHeight = 0.2
	// eyeSleepHeight is the eye height asleep in a bed.
	eyeSleepHeight = 0.4
)

// EyeHeight is how far above its feet the player's eyes are in its current pose, as BDS
// works it out each tick: asleep 0.4, then sneaking 1.27 (sneaking wins over the low
// poses), then swimming, crawling or gliding 0.2, otherwise the standing 1.62. The pose
// counts from the tick it starts, with no easing; the position itself stays posHeight
// above the feet in every pose. Runs: the player's region; elsewhere, State().EyeHeight.
func (p *Player) EyeHeight() float32 {
	switch {
	case p.sleep.asleep:
		return eyeSleepHeight
	case p.Moving(MoveSneaking):
		return posHeight - eyeSneakDrop
	case p.Moving(MoveSwimming), p.Moving(MoveCrawling), p.Gliding():
		return eyeLowHeight
	}
	return posHeight
}

// actorShape is what a selector asks of an entity type that is no mob, read from its
// definition at boot.
type actorShape struct {
	// families are its type families.
	families []string
	// width and height are its box, 0 when the definition gives none.
	width, height float32
}

// readActorShape reads an entity definition's families and box. What cannot be read is left
// out: the entity is in no family and as small as a point.
func readActorShape(definition json.RawMessage) actorShape {
	var d struct {
		Entity struct {
			Components struct {
				Family struct {
					Family []string `json:"family"`
				} `json:"minecraft:type_family"`
				Box struct {
					Width  float32 `json:"width"`
					Height float32 `json:"height"`
				} `json:"minecraft:collision_box"`
			} `json:"components"`
		} `json:"minecraft:entity"`
	}
	if len(definition) == 0 || json.Unmarshal(definition, &d) != nil {
		return actorShape{}
	}
	c := d.Entity.Components
	return actorShape{families: c.Family.Family, width: c.Box.Width, height: c.Box.Height}
}

// families are the entity's type families: a mob's as its component groups have them now,
// another entity's from its definition.
func (t EntityTarget) families(h *Host) []string {
	if d := t.detail(); d != nil {
		return d.families
	}
	if m, ok := t.e.Owner().(*Mob); ok {
		return m.m.Families()
	}
	return h.actorShapes[t.entityType()].families
}

// body is the entity's box. Runs: owner.
func (t EntityTarget) body(h *Host) (lo, hi mgl32.Vec3) {
	if t.seen != nil {
		return t.seen.Lo, t.seen.Hi
	}
	pos := t.e.Position()
	half := float32(0)
	switch o := t.e.Owner().(type) {
	case *Mob:
		b := o.m.Box()
		return mglVec(b.Min), mglVec(b.Max)
	case *ItemActor:
		half = itemHalfSize
	case *PrimedTNT:
		half = tntHalfSize
	case *FallingBlock:
		half = fallingHalf
	default:
		s := h.actorShapes[t.entityType()]
		return standingBox(pos, s.width, s.height)
	}
	// These stand at the middle of their box.
	d := mgl32.Vec3{half, half, half}
	return pos.Sub(d), pos.Add(d)
}

// entityType is the identifier the selector's type argument compares with, "" for an entity
// a plugin made its own way.
func (t EntityTarget) entityType() string {
	if d := t.detail(); d != nil {
		return d.typ
	}
	switch o := t.e.Owner().(type) {
	case typedOwner:
		return o.Type()
	case *Player:
		return registry.Player
	case *Boat:
		return o.id()
	case *Minecart:
		return o.spec.id
	case *Projectile:
		return o.spec.ID
	case *ItemActor:
		return itemEntityID
	case *XPOrb:
		return entityname.XpOrb
	case *PrimedTNT:
		return nameTNT
	case *FallingBlock:
		return fallingBlockID
	case *EndCrystal:
		return entityname.EnderCrystal
	case *EnderEye:
		return entityname.EyeOfEnderSignal
	case *EvokerFang:
		return nameEvokerFang
	case *FireworkRocket:
		return entityname.FireworksRocket
	case *FishingHook:
		return entityname.FishingHook
	case *AreaEffectCloud:
		return entityname.AreaEffectCloud
	case *LeashKnot:
		return leashKnotID
	case *LightningBolt:
		return entityname.LightningBolt
	case *Painting:
		return itemname.Painting
	case *OminousItemSpawner:
		return entityname.OminousItemSpawner
	case *Cushion:
		return entityname.Cushion
	}
	return ""
}

// inFamily checks type families against a selector's family argument, letter case included.
func inFamily(families []string, want string) bool { return slices.Contains(families, want) }
