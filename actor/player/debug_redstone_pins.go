package player

import (
	"errors"
	"slices"
	"strconv"

	"github.com/helix-bedrock/world/cube"
)

// How often a pin's click may repeat.
const (
	// redstonePinRepeat is how many ticks after a pinning click on a part another click on it
	// is taken as the same click held (a held click repeats), in ticks.
	redstonePinRepeat = 10
)

// pinned reports whether pos is pinned.
func (v *redstoneView) pinned(pos cube.Pos) bool {
	return slices.Contains(v.pins[:v.npins], pos)
}

// dropPins drops, in place, the pins whose block is no longer a circuit part; a block that
// cannot be read (outside the region) keeps its pin.
func (v *redstoneView) dropPins() {
	isPart := v.s.Circuits().IsComponent
	if isPart == nil {
		return
	}
	n := 0
	for _, pin := range v.pins[:v.npins] {
		if b, ok := v.r.Block(pin, 0); ok && !isPart(b) {
			continue
		}
		v.pins[n] = pin
		n++
	}
	v.npins = n
}

// unpin removes pos from the pins, reporting whether it was one.
func (v *redstoneView) unpin(pos cube.Pos) bool {
	i := slices.Index(v.pins[:v.npins], pos)
	if i < 0 {
		return false
	}
	copy(v.pins[i:v.npins], v.pins[i+1:v.npins])
	v.npins--
	return true
}

// Errors of the redstone pins.
var (
	// ErrRedstoneViewOff is a pin asked for while the redstone debug view is off.
	ErrRedstoneViewOff = errors.New("the redstone view is off; turn it on with /debug redstone")
	// ErrNoRedstonePart is a pin asked for with no circuit part looked at.
	ErrNoRedstonePart = errors.New("look at a redstone part within " + strconv.Itoa(redstoneReach) + " blocks")
	// ErrRedstonePinsFull is a pin asked for with redstonePinMax pins already.
	ErrRedstonePinsFull = errors.New("you have " + strconv.Itoa(redstonePinMax) + " pins already; unpin one first")
	// ErrRedstoneNotPinned is an unpin asked for with nothing pinned to unpin.
	ErrRedstoneNotPinned = errors.New("nothing pinned to unpin")
)

// pinLooked pins the circuit part who looks at.
func (m *debugViews) pinLooked(who *debugViewer) (cube.Pos, error) {
	v, r := m.redstoneOn(who)
	if v == nil {
		return cube.Pos{}, ErrRedstoneViewOff
	}
	pos, ok := lookedAt(who, r)
	if !ok {
		return cube.Pos{}, ErrNoRedstonePart
	}
	return pos, m.pin(pos)
}

// pin adds pos to the redstone view's pins.
func (m *debugViews) pin(pos cube.Pos) error {
	v := &m.redstone
	if v.pinned(pos) {
		return nil
	}
	if v.npins == redstonePinMax {
		return ErrRedstonePinsFull
	}
	v.pins[v.npins] = pos
	v.npins++
	m.refreshSoon(redstoneName)
	return nil
}

// unpinLooked unpins the part who looks at if it is pinned, else the nearest pin.
func (m *debugViews) unpinLooked(who *debugViewer) (cube.Pos, error) {
	v := &m.redstone
	if v.npins == 0 {
		return cube.Pos{}, ErrRedstoneNotPinned
	}
	if pos, ok := lookedAt(who, who.entity.Region()); ok && v.unpin(pos) {
		m.refreshSoon(redstoneName)
		return pos, nil
	}
	at := who.entity.Position()
	best, bestDist := cube.Pos{}, float32(-1)
	for _, pin := range v.pins[:v.npins] {
		if d := blockCentre(pin).Sub(at).Len(); bestDist < 0 || d < bestDist {
			best, bestDist = pin, d
		}
	}
	v.unpin(best)
	m.refreshSoon(redstoneName)
	return best, nil
}

// unpinAll unpins every part and returns how many there were.
func (m *debugViews) unpinAll() int {
	n := m.redstone.npins
	m.redstone.npins = 0
	if n > 0 {
		m.refreshSoon(redstoneName)
	}
	return n
}

// pinned lists the pinned parts, in the order they were pinned.
func (m *debugViews) pinned() []cube.Pos {
	return slices.Clone(m.redstone.pins[:m.redstone.npins])
}

// pinClick toggles the pin of the block at pos for a pinning click, as RedstonePinClick says.
func (m *debugViews) pinClick(who *debugViewer, pos cube.Pos, block uint32) (handled bool, msg string) {
	v, r := m.redstoneOn(who)
	if v == nil || r == nil {
		return false, ""
	}
	if isPart := who.server.Circuits().IsComponent; isPart == nil || !isPart(block) {
		return false, ""
	}
	now := r.CurrentTick()
	repeat := v.pinClick == pos && now-v.pinClickTick <= redstonePinRepeat
	v.pinClick, v.pinClickTick = pos, now
	if repeat {
		return true, ""
	}
	if v.unpin(pos) {
		m.refreshSoon(redstoneName)
		return true, "Unpinned " + v.partNameIn(who.server, r, pos) + " at " + posText(pos) + "."
	}
	if err := m.pin(pos); err != nil {
		return true, "Could not pin: " + err.Error() + "."
	}
	return true, "Pinned " + v.partNameIn(who.server, r, pos) + " at " + posText(pos) + "; sneak and use with a stick again to unpin."
}
