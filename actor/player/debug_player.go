package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/debug/view"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// playerDebug is a player's debug views: the manager, and the views that read mobs and the
// spawner.
type playerDebug struct {
	*view.Manager
	hitboxes hitboxView
	paths    pathView
	mobInfo  mobInfoView
	spawns   spawnView
}

// debugManager is the player's debug views, made on first use.
func (p *Player) debugManager() *playerDebug {
	if p.debug == nil {
		d := &playerDebug{}
		d.hitboxes.base = view.ShapeBase(view.ShapesHitboxes)
		d.paths.base = view.ShapeBase(view.ShapesPaths)
		d.mobInfo.Base, d.mobInfo.p = view.ShapeBase(view.ShapesMobInfo), p
		d.spawns.Base, d.spawns.s = view.ShapeBase(view.ShapesSpawns), p.s
		d.Manager = view.New(view.MobViews{Hitboxes: &d.hitboxes, Paths: &d.paths, MobInfo: &d.mobInfo, Spawns: &d.spawns},
			func(shapes []protocol.PrimitiveShape) { p.send(&packet.PrimitiveShapes{Shapes: shapes}) })
		p.debug = d
	}
	return p.debug
}

// shownViews is the player's manager, nil when no view was ever turned on.
func (p *Player) shownViews() *view.Manager {
	if p.debug == nil {
		return nil
	}
	return p.debug.Manager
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
	if p.debug == nil || !p.debug.AnyOn() || p.entity == nil {
		return
	}
	p.debug.Step(p.debugViewer())
}

// SetDebugView turns the named debug view on within radius blocks (clamped to its
// MaxRange; 0 or less is its DefaultRange), and reports the range set, or false for an
// unknown view. Runs: the player's region.
func (p *Player) SetDebugView(name string, radius float32) (float32, bool) {
	return p.debugManager().TurnOn(name, radius)
}

// StopDebugView turns the named debug view off and takes its shapes away; false for an
// unknown view. Runs: the player's region.
func (p *Player) StopDebugView(name string) bool {
	if p.debug == nil {
		return slices.ContainsFunc(view.Views(), func(info DebugViewInfo) bool { return info.Name == name })
	}
	return p.debug.TurnOff(name, p.debugEyes())
}

// StopDebugViews turns every debug view off and takes their shapes away. Runs: the player's
// region.
func (p *Player) StopDebugViews() {
	if p.debug != nil {
		p.debug.TurnAllOff(p.debugEyes())
	}
}

// DebugViewRange is the named debug view's range in blocks, 0 when it is off or unknown.
// Runs: the player's region.
func (p *Player) DebugViewRange(name string) float32 {
	if p.debug == nil {
		return 0
	}
	return p.debug.RangeOf(name)
}

// SetLightMode sets what the light view's numbers show, one of LightModes, and refreshes
// the view at once; false for an unknown mode. Runs: the player's region.
func (p *Player) SetLightMode(mode string) bool { return p.debugManager().SetLightMode(mode) }

// LightMode is what the light view's numbers show, one of LightModes; "block" until set.
// Runs: the player's region.
func (p *Player) LightMode() string { return p.shownViews().LightMode() }

// SetRedstoneColour sets the colour the redstone links panel shows a role in for this
// player, by names (RedstoneRoles, RedstoneColours), for the session; false for an unknown
// role or colour. The view shows it on its next refresh. Runs: the player's region.
func (p *Player) SetRedstoneColour(role, colour string) bool {
	return p.debugManager().SetRedstoneColour(role, colour)
}

// RedstoneColour is the name of the colour the redstone links panel shows the role in for
// this player (RedstoneRoles, RedstoneColours), "" for an unknown role. Runs: the player's
// region.
func (p *Player) RedstoneColour(role string) string { return p.shownViews().RedstoneColour(role) }

// PinRedstone pins the circuit part the player looks at: its panel, paths and boxes stay
// drawn while it is within the redstone view's range, also looking elsewhere, until it is
// unpinned, the view turns off or the player leaves. Up to view.redstonePinMax (8) pins. It
// returns the part's position; an error when the view is off, no part is looked at or the
// pins are full. Pinning a pinned part changes nothing. Runs: the player's region.
func (p *Player) PinRedstone() (cube.Pos, error) {
	if p.debug == nil || p.entity == nil {
		return cube.Pos{}, view.ErrRedstoneViewOff
	}
	who := p.debugViewer()
	return p.debug.PinLooked(&who)
}

// UnpinRedstone unpins the circuit part the player looks at if it is pinned, else the
// nearest pin, and returns its position; ErrRedstoneNotPinned when there is none. Runs: the
// player's region.
func (p *Player) UnpinRedstone() (cube.Pos, error) {
	if p.debug == nil || p.entity == nil {
		return cube.Pos{}, view.ErrRedstoneNotPinned
	}
	who := p.debugViewer()
	return p.debug.UnpinLooked(&who)
}

// UnpinAllRedstone unpins every pinned circuit part and returns how many there were. Runs:
// the player's region.
func (p *Player) UnpinAllRedstone() int {
	if p.debug == nil {
		return 0
	}
	return p.debug.UnpinAll()
}

// RedstonePins lists the positions of the pinned circuit parts, in the order they were
// pinned. Runs: the player's region.
func (p *Player) RedstonePins() []cube.Pos {
	if p.debug == nil {
		return nil
	}
	return p.debug.Pinned()
}

// RedstonePinClick is the pinning gesture: a sneaking click (use, never attack) with a stick
// on a circuit part while the redstone view is on toggles its pin. handled says the click
// was the gesture, so the caller cancels it: nothing is placed, used or broken. msg is what
// to tell the player, "" for nothing (a held click repeats, and the repeats within
// view.redstonePinRepeat ticks of the last click on the same part are ignored). Runs: the
// player's region.
func (p *Player) RedstonePinClick(pos cube.Pos, block uint32) (handled bool, msg string) {
	if p.debug == nil || p.entity == nil || !p.Sneaking() || p.Held().Name != itemname.Stick {
		return false, ""
	}
	who := p.debugViewer()
	return p.debug.PinClick(&who, pos, block)
}

// DebugTextTest lays flat test labels around the player for some seconds: which way flat text
// turns, and how large it is. Runs: the player's region.
func (p *Player) DebugTextTest() {
	if p.entity == nil {
		return
	}
	who := p.debugViewer()
	p.send(&packet.PrimitiveShapes{Shapes: view.TextTest(&who)})
}

// The names of the debug views from before they moved to debug/view. They stay for plugins.

// DebugViewInfo describes one debug view, [view.Info].
type DebugViewInfo = view.Info

// The groups of views in the debug menu (DebugViewInfo.Category), and what a view's range counts
// (DebugViewInfo.Unit).
const (
	// DebugCategoryEntities is the views of mobs and other entities.
	DebugCategoryEntities = view.CategoryEntities
	// DebugCategoryWorld is the views of chunks, regions, light and blocks.
	DebugCategoryWorld = view.CategoryWorld
	// DebugCategoryRedstone is the views of circuits.
	DebugCategoryRedstone = view.CategoryRedstone
	// DebugUnitBlocks is a range in blocks.
	DebugUnitBlocks = view.UnitBlocks
	// DebugUnitChunks is a range in chunks.
	DebugUnitChunks = view.UnitChunks
)

// What pinning a circuit part can fail with.
var (
	// ErrRedstoneViewOff: the redstone view is off.
	ErrRedstoneViewOff = view.ErrRedstoneViewOff
	// ErrNoRedstonePart: no circuit part is looked at.
	ErrNoRedstonePart = view.ErrNoRedstonePart
	// ErrRedstonePinsFull: as many parts are pinned as can be.
	ErrRedstonePinsFull = view.ErrRedstonePinsFull
	// ErrRedstoneNotPinned: nothing is pinned.
	ErrRedstoneNotPinned = view.ErrRedstoneNotPinned
)

// DebugViews lists every debug view, [view.Views]. Runs: anywhere.
func DebugViews() []DebugViewInfo { return view.Views() }

// LightModes lists the light view's modes, [view.LightModes]. Runs: anywhere.
func LightModes() []string { return view.LightModes() }

// LightModeTitles lists their names in the debug menu, [view.LightModeTitles]. Runs: anywhere.
func LightModeTitles() []string { return view.LightModeTitles() }

// RedstoneRoles lists the roles with a colour, [view.RedstoneRoles]. Runs: anywhere.
func RedstoneRoles() []string { return view.RedstoneRoles() }

// RedstoneColours lists the colours to pick, [view.RedstoneColours]. Runs: anywhere.
func RedstoneColours() []string { return view.RedstoneColours() }

// RedstoneColourTitles lists their names in the debug menu, [view.RedstoneColourTitles]. Runs:
// anywhere.
func RedstoneColourTitles() []string { return view.RedstoneColourTitles() }

// hostViews is the view.Server of a host.
type hostViews struct{ *Host }

// Blocks implements view.Server.
func (h hostViews) Blocks() *registry.Blocks { return h.reg.Blocks }

// Shapes implements view.Server.
func (h hostViews) Shapes() shape.Shapes { return h.shapes() }

// Circuits implements view.Server.
func (h hostViews) Circuits() view.Circuits {
	c := &h.circuits
	return view.Circuits{IsComponent: c.IsComponent, Signal: c.Signal, Links: c.Links, Changes: c.Changes}
}

// LookBlock implements view.Server.
func (h hostViews) LookBlock(r *world.Region, from, dir mgl32.Vec3, reach float32) (cube.Pos, uint32, float32, bool) {
	return h.lookBlock(r, from, dir, reach)
}

// MeanTPS implements view.Server: the mean over every region of every open dimension, the
// scheduler's rate with none. Runs: anywhere.
func (h hostViews) MeanTPS() float64 {
	sum, n := 0.0, 0
	for _, d := range [...]*world.Dimension{h.overworld, h.nether, h.end} {
		if d == nil {
			continue
		}
		ds, dn := d.SumTPS()
		sum, n = sum+ds, n+dn
	}
	if n == 0 {
		return world.MaxTPS
	}
	return sum / float64(n)
}

// view.Viewer is the player as the debug views see it. Runs: the player's region.
func (p *Player) debugViewer() view.Viewer {
	return view.Viewer{Server: hostViews{p.s}, Entity: p.entity, Viewer: p.viewer, Feet: p.feet()}
}
