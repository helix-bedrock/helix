package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// playerDebug is a player's debug views: the manager, and the views that read mobs and the
// spawner.
type playerDebug struct {
	*debugViews
	hitboxes hitboxView
	paths    pathView
	mobInfo  mobInfoView
	spawns   spawnView
}

// debugManager is the player's debug views, made on first use.
func (p *Player) debugManager() *playerDebug {
	if p.debug == nil {
		d := &playerDebug{}
		d.hitboxes.base = debugShapeBase(debugShapesHitboxes)
		d.paths.base = debugShapeBase(debugShapesPaths)
		d.mobInfo.base, d.mobInfo.p = debugShapeBase(debugShapesMobInfo), p
		d.spawns.base, d.spawns.s = debugShapeBase(debugShapesSpawns), p.s
		d.debugViews = newDebugViews(debugMobViews{hitboxes: &d.hitboxes, paths: &d.paths, mobInfo: &d.mobInfo, spawns: &d.spawns},
			func(shapes []protocol.PrimitiveShape) { p.send(&packet.PrimitiveShapes{Shapes: shapes}) })
		p.debug = d
	}
	return p.debug
}

// shownViews is the player's manager, nil when no view was ever turned on.
func (p *Player) shownViews() *debugViews {
	if p.debug == nil {
		return nil
	}
	return p.debug.debugViews
}

// debugEyes is where the views' labels are drawn from: the player's eyes, zero before it is
// in the world.
func (p *Player) debugEyes() mgl32.Vec3 {
	if p.entity == nil {
		return mgl32.Vec3{}
	}
	return p.entity.Position()
}

// debugTick refreshes the debug views that are due and sends what changed. Runs: the
// player's region, each tick, after its mobs have thought.
func (p *Player) debugTick() {
	if p.debug == nil || p.debug.on == 0 || p.entity == nil {
		return
	}
	p.debug.step(p.debugViewer())
}

// SetDebugView turns the named debug view on within radius blocks (clamped to its
// MaxRange; 0 or less is its DefaultRange), and reports the range set, or false for an
// unknown view. Runs: the player's region.
func (p *Player) SetDebugView(name string, radius float32) (float32, bool) {
	return p.debugManager().turnOn(name, radius)
}

// StopDebugView turns the named debug view off and takes its shapes away; false for an
// unknown view. Runs: the player's region.
func (p *Player) StopDebugView(name string) bool {
	if p.debug == nil {
		return slices.ContainsFunc(DebugViews(), func(info DebugViewInfo) bool { return info.Name == name })
	}
	return p.debug.turnOff(name, p.debugEyes())
}

// StopDebugViews turns every debug view off and takes their shapes away. Runs: the player's
// region.
func (p *Player) StopDebugViews() {
	if p.debug != nil {
		p.debug.turnAllOff(p.debugEyes())
	}
}

// DebugViewRange is the named debug view's range in blocks, 0 when it is off or unknown.
// Runs: the player's region.
func (p *Player) DebugViewRange(name string) float32 {
	if p.debug == nil {
		return 0
	}
	return p.debug.rangeOf(name)
}

// SetLightMode sets what the light view's numbers show, one of LightModes, and refreshes
// the view at once; false for an unknown mode. Runs: the player's region.
func (p *Player) SetLightMode(mode string) bool { return p.debugManager().setLightMode(mode) }

// LightMode is what the light view's numbers show, one of LightModes; "block" until set.
// Runs: the player's region.
func (p *Player) LightMode() string { return p.shownViews().lightMode() }

// SetRedstoneColour sets the colour the redstone links panel shows a role in for this
// player, by names (RedstoneRoles, RedstoneColours), for the session; false for an unknown
// role or colour. The view shows it on its next refresh. Runs: the player's region.
func (p *Player) SetRedstoneColour(role, colour string) bool {
	return p.debugManager().setRedstoneColour(role, colour)
}

// RedstoneColour is the name of the colour the redstone links panel shows the role in for
// this player (RedstoneRoles, RedstoneColours), "" for an unknown role. Runs: the player's
// region.
func (p *Player) RedstoneColour(role string) string { return p.shownViews().redstoneColour(role) }

// PinRedstone pins the circuit part the player looks at: its panel, paths and boxes stay
// drawn while it is within the redstone view's range, also looking elsewhere, until it is
// unpinned, the view turns off or the player leaves. Up to redstonePinMax (8) pins. It
// returns the part's position; an error when the view is off, no part is looked at or the
// pins are full. Pinning a pinned part changes nothing. Runs: the player's region.
func (p *Player) PinRedstone() (cube.Pos, error) {
	if p.debug == nil || p.entity == nil {
		return cube.Pos{}, ErrRedstoneViewOff
	}
	who := p.debugViewer()
	return p.debug.pinLooked(&who)
}

// UnpinRedstone unpins the circuit part the player looks at if it is pinned, else the
// nearest pin, and returns its position; ErrRedstoneNotPinned when there is none. Runs: the
// player's region.
func (p *Player) UnpinRedstone() (cube.Pos, error) {
	if p.debug == nil || p.entity == nil {
		return cube.Pos{}, ErrRedstoneNotPinned
	}
	who := p.debugViewer()
	return p.debug.unpinLooked(&who)
}

// UnpinAllRedstone unpins every pinned circuit part and returns how many there were. Runs:
// the player's region.
func (p *Player) UnpinAllRedstone() int {
	if p.debug == nil {
		return 0
	}
	return p.debug.unpinAll()
}

// RedstonePins lists the positions of the pinned circuit parts, in the order they were
// pinned. Runs: the player's region.
func (p *Player) RedstonePins() []cube.Pos {
	if p.debug == nil {
		return nil
	}
	return p.debug.pinned()
}

// RedstonePinClick is the pinning gesture: a sneaking click (use, never attack) with a stick
// on a circuit part while the redstone view is on toggles its pin. handled says the click
// was the gesture, so the caller cancels it: nothing is placed, used or broken. msg is what
// to tell the player, "" for nothing (a held click repeats, and the repeats within
// redstonePinRepeat ticks of the last click on the same part are ignored). Runs: the
// player's region.
func (p *Player) RedstonePinClick(pos cube.Pos, block uint32) (handled bool, msg string) {
	if p.debug == nil || p.entity == nil || !p.Sneaking() || p.Held().Name != itemname.Stick {
		return false, ""
	}
	who := p.debugViewer()
	return p.debug.pinClick(&who, pos, block)
}
