package player

import (
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// Light view (the "light" debug view, debug_view.go, on a debug shape set): every surface a
// mob could stand on near the player (a block whose collision has a full-footprint box and
// a top no higher than 1, under a block with no collision that is not a liquid) gets a
// number laid flat on its top (debug_flattext.go), turned one fixed way (lightTextYaw) so it never
// turns or is resent as the player turns. The number is the light of the block above the
// surface, read from the region's own light data (world.Region.Light), the numbers the game
// uses:
//   - block (the default): block light;
//   - sky: sky light as stored, before night and weather take anything off;
//   - max: the brighter of the two, as stored;
//   - spawn: the brightness the natural spawner reads now: the brighter of block light and
//     sky light less the sky darkening (10 in a thunderstorm, as the spawner's weather
//     adjustment does).
//
// Colours: red 0, gold 1-7, yellow 8-14, green 15; in spawn mode red where every hostile
// may spawn by light, yellow where only some may, green where none may (lightSpawnClass).
//
// Only the box of blocks within range is read; the view refreshes every 10 ticks and at once
// after a block change in the region changed light (world.Region.LightEdits).

// Light view modes (LightModes): what number the light view shows.
const (
	// lightModeBlock shows block light.
	lightModeBlock uint8 = iota
	// lightModeSky shows sky light before night and weather darken it.
	lightModeSky
	// lightModeMax shows the brighter of block and sky light, before darkening.
	lightModeMax
	// lightModeSpawn shows the natural spawner's brightness now, coloured by whether hostile
	// mobs may spawn.
	lightModeSpawn
	// lightModeCount is how many modes there are.
	lightModeCount
)

// lightModeNames are the modes' names as /debug light mode takes them, in mode order.
var lightModeNames = [lightModeCount]string{"block", "sky", "max", "spawn"}

// lightModeTitles are the modes' names on the view's page, in mode order.
var lightModeTitles = [lightModeCount]string{"Block light", "Sky light (before night)", "Brightest of both", "Hostile spawning (now)"}

const (
	// lightName is the light view's name in DebugViews.
	lightName = "light"
	// lightTextYaw is the fixed yaw of the light numbers, in degrees: they read upright for
	// a player facing north and never turn with the player.
	lightTextYaw = yawNorth
	// lightTagLabel is the shape tag of a surface's number (debugKey.tag).
	lightTagLabel uint8 = 1
	// lightStormDarken is the sky darkening the spawner's weather adjustment uses in a
	// thunderstorm (rain times thunder over 0.9), instead of the night's.
	lightStormDarken = 10
	// lightStormy is the rain times thunder level over which the spawner counts a storm.
	lightStormy = 0.9
	// lightMonsterDark is the brightness below which a monster passes its own darkness
	// check (with no block light at all).
	lightMonsterDark = 8
	// lightSomeHostile is the highest brightness any hostile spawn rule accepts: zombified
	// piglins' brightness filter (0 to 11) in vanilla's spawn rules.
	lightSomeHostile = 11
)

// Light label colours (lightColour, lightSpawnClass): indexes into lightLabels.
const (
	// lightRed is red: 0, or every hostile may spawn.
	lightRed uint8 = iota
	// lightGold is gold: 1 to 7.
	lightGold
	// lightYellow is yellow: 8 to 14, or only some hostiles may spawn.
	lightYellow
	// lightGreen is green: 15, or no hostile may spawn by light.
	lightGreen
	// lightColours is how many colours there are.
	lightColours
)

// lightLabels are every label text, by colour and light level, built once so a refresh
// makes no strings. Never changed after start.
var lightLabels = func() (t [lightColours][world.MaxLight + 1]string) {
	codes := [lightColours]string{"§c", "§6", "§e", "§a"}
	for c := range t {
		for v := range t[c] {
			t[c][v] = codes[c] + strconv.Itoa(v)
		}
	}
	return t
}()

// lightColour is the colour of a light level outside spawn mode: red at 0, gold 1-7, yellow
// 8-14, green 15.
func lightColour(v uint8) uint8 {
	switch {
	case v == 0:
		return lightRed
	case v < 8:
		return lightGold
	case v < world.MaxLight:
		return lightYellow
	}
	return lightGreen
}

// lightSpawnClass is the spawn mode colour of a spot from its block light and its
// brightness as the spawner reads it now (lightSpawnValue), by BDS's rules as Helix's
// spawner follows them (the entity library's spawn package):
//   - red: block light 0 and brightness under 8: every hostile passes the monster darkness
//     check (any block light fails it; else the brightness must be under 8) and the 0-7
//     brightness filter of vanilla's hostile spawn rules;
//   - yellow: brightness up to 11 but some block light or 8 or more: only the hostiles that
//     skip the monster darkness check may spawn (piglins, blazes, ghasts, pillagers and
//     guardians within their 0-7 filters, zombified piglins up to 11);
//   - green: brightness over 11, which no hostile spawn rule accepts.
func lightSpawnClass(block, brightness uint8) uint8 {
	switch {
	case block == 0 && brightness < lightMonsterDark:
		return lightRed
	case brightness <= lightSomeHostile:
		return lightYellow
	}
	return lightGreen
}

// lightSpawnValue is the brightness the natural spawner reads at a spot from its stored sky
// and block light: the brighter of block light and sky light less darken.
func lightSpawnValue(sky, block, darken uint8) uint8 {
	if sky > darken {
		sky -= darken
	} else {
		sky = 0
	}
	return max(sky, block)
}

// lightLabel is the label of a spot in mode from its stored sky and block light, with the
// sky darkening spawn mode takes off.
func lightLabel(mode, sky, block, darken uint8) string {
	sky, block = min(sky, world.MaxLight), min(block, world.MaxLight)
	switch mode {
	case lightModeSky:
		return lightLabels[lightColour(sky)][sky]
	case lightModeMax:
		v := max(sky, block)
		return lightLabels[lightColour(v)][v]
	case lightModeSpawn:
		v := lightSpawnValue(sky, block, darken)
		return lightLabels[lightSpawnClass(block, v)][v]
	}
	return lightLabels[lightColour(block)][block]
}

// lightView is the light debug view of one player.
type lightView struct {
	debugShapeSet
	// mode is what the numbers show, a lightMode constant; kept for the session.
	mode uint8
	// top is, per block state, the height of its surface in blocks plus one (so 0 is a
	// state no mob stands on), and free marks the states with no collision that are not a
	// liquid; both built from the registry the first time the view gathers.
	top  []float32
	free []bool
	// r and at are the refresh's region and player position, darken the sky darkening it
	// reads spawn brightness with.
	r      *world.Region
	at     mgl32.Vec3
	darken uint8
	// things is the gather's list being filled by found.
	things []debugThing
	// pending is a surface found last whose block above is not known yet, pendingTop its
	// height and hasPending whether there is one.
	pending    cube.Pos
	pendingTop float32
	hasPending bool
	// edits is the region's LightEdits at the last gather.
	edits uint64
}

// eager reports a light change in the region since the view last gathered, so it refreshes
// at once.
func (v *lightView) eager(r *world.Region) bool { return r.LightEdits() != v.edits }

// gather wants a number on each surface within radius blocks.
func (v *lightView) gather(m *debugViews, r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing {
	v.reset()
	s := m.p.s
	if v.top == nil {
		v.buildTables(s)
	}
	v.edits = r.LightEdits()
	feet := world.BlockAt(m.p.feet())
	n := int(radius)
	lo, hi := cube.Pos{feet[0] - n, feet[1] - n, feet[2] - n}, cube.Pos{feet[0] + n, feet[1] + n, feet[2] + n}
	v.r, v.at, v.things, v.hasPending = r, at, dst, false
	v.darken = 0
	if v.mode == lightModeSpawn {
		if s.Rain(r)*s.Thunder(r) > lightStormy {
			v.darken = lightStormDarken
		} else {
			v.darken = uint8(min(max(s.SkyDarken(r), 0), world.MaxLight)) //nolint:gosec // clamped
		}
	}
	r.FindBlocksIn(lo, hi, v.wanted, v.found)
	v.flushPending()
	dst, v.things, v.r = v.things, nil, nil
	return dst
}

// buildTables fills top and free from the registry's collision data.
func (v *lightView) buildTables(s *Host) {
	blocks := s.reg.Blocks
	n := blocks.Count()
	v.top, v.free = make([]float32, n), make([]bool, n)
	for id := range n {
		p := blocks.Properties(uint32(id)) //nolint:gosec // a state count
		v.free[id] = len(p.Collision) == 0 && p.Material != materialWaterType && p.Material != materialLavaType
		var top float32
		full := false
		for _, b := range p.Collision {
			top = max(top, b[4])
			if b[0] <= 0 && b[2] <= 0 && b[3] >= 1 && b[5] >= 1 {
				full = true
			}
		}
		if full && top > 0 && top <= 1 {
			v.top[id] = top + 1
		}
	}
}

// materialWaterType and materialLavaType are BDS's material types of water and lava
// (registry.Properties.Material).
const (
	materialWaterType = 5
	materialLavaType  = 6
)

// wanted reports whether a mob could stand on the block.
func (v *lightView) wanted(block uint32) bool { return int(block) < len(v.top) && v.top[block] > 0 }

// found takes one block a mob could stand on. The scan walks each column upwards, so the
// block above a surface is usually the next block found: such a surface is not one (the
// block above has collision), and only the others read the block above.
func (v *lightView) found(pos cube.Pos, block uint32) {
	if v.hasPending && pos[0] == v.pending[0] && pos[2] == v.pending[2] && pos[1] == v.pending[1]+1 {
		v.hasPending = false
	} else {
		v.flushPending()
	}
	v.pending, v.pendingTop, v.hasPending = pos, v.top[block]-1, true
}

// flushPending labels the pending surface if the block above it is free.
func (v *lightView) flushPending() {
	if !v.hasPending {
		return
	}
	v.hasPending = false
	pos := v.pending
	up := cube.Pos{pos[0], pos[1] + 1, pos[2]}
	b, ok := v.r.Block(up, 0)
	if !ok || int(b) >= len(v.free) || !v.free[b] {
		return
	}
	sky, block, ok := v.r.Light(up)
	if !ok {
		return
	}
	text := lightLabel(v.mode, sky, block, v.darken)
	key := debugKey{tag: lightTagLabel, x: int32(pos[0]), y: int32(pos[1]), z: int32(pos[2])} //nolint:gosec // block coordinates fit int32
	at := flatFloorAt(pos, v.pendingTop, lightTextYaw)
	v.things = v.add(key, debugShape{kind: protocol.PrimitiveShapeText, at: at, colour: hitboxColour, text: text, flat: true, rot: mgl32.Vec3{90, lightTextYaw, 0}}, v.at, v.things)
	// Nearest first counts height too, so a cave far below is not taken as near.
	dy := at[1] - v.at[1]
	v.things[len(v.things)-1].dist += dy * dy
}

// LightModes are the light view's modes, as /debug light mode takes them: block, sky, max
// and spawn. Runs: anywhere.
func LightModes() []string { return lightModeNames[:] }

// LightModeTitles are the light view's modes as its page names them, in LightModes' order.
// Runs: anywhere.
func LightModeTitles() []string { return lightModeTitles[:] }

// SetLightMode sets what the light view's numbers show, one of LightModes, and refreshes
// the view at once; false for an unknown mode. Runs: the player's region.
func (p *Player) SetLightMode(mode string) bool {
	for i, name := range lightModeNames {
		if name == mode {
			m := p.debugManager()
			m.light.mode = uint8(i) //nolint:gosec // a mode index
			if s := m.slot(lightName); s != nil {
				s.due = 0
			}
			return true
		}
	}
	return false
}

// LightMode is what the light view's numbers show, one of LightModes; "block" until set.
// Runs: the player's region.
func (p *Player) LightMode() string {
	if p.debug == nil {
		return lightModeNames[lightModeBlock]
	}
	return lightModeNames[p.debug.light.mode]
}
