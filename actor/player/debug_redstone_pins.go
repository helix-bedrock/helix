package player

import (
	"errors"
	"slices"
	"strconv"

	"github.com/helix-bedrock/helix-data/itemname"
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
	isPart := v.s.circuits.IsComponent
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

// PinRedstone pins the circuit part the player looks at: its panel, paths and boxes stay
// drawn while it is within the redstone view's range, also looking elsewhere, until it is
// unpinned, the view turns off or the player leaves. Up to redstonePinMax (8) pins. It
// returns the part's position; an error when the view is off, no part is looked at or the
// pins are full. Pinning a pinned part changes nothing. Runs: the player's region.
func (p *Player) PinRedstone() (cube.Pos, error) {
	v, r := p.redstoneOn()
	if v == nil {
		return cube.Pos{}, ErrRedstoneViewOff
	}
	pos, ok := lookedAt(p, r)
	if !ok {
		return cube.Pos{}, ErrNoRedstonePart
	}
	return pos, v.pin(p, pos)
}

// pin adds pos to the pins.
func (v *redstoneView) pin(p *Player, pos cube.Pos) error {
	if v.pinned(pos) {
		return nil
	}
	if v.npins == redstonePinMax {
		return ErrRedstonePinsFull
	}
	v.pins[v.npins] = pos
	v.npins++
	p.refreshRedstone()
	return nil
}

// UnpinRedstone unpins the circuit part the player looks at if it is pinned, else the
// nearest pin, and returns its position; ErrRedstoneNotPinned when there is none. Runs: the
// player's region.
func (p *Player) UnpinRedstone() (cube.Pos, error) {
	if p.debug == nil || p.debug.redstone.npins == 0 {
		return cube.Pos{}, ErrRedstoneNotPinned
	}
	v := &p.debug.redstone
	if pos, ok := lookedAt(p, p.entity.Region()); ok && v.unpin(pos) {
		p.refreshRedstone()
		return pos, nil
	}
	feet := p.entity.Position()
	best, bestDist := cube.Pos{}, float32(-1)
	for _, pin := range v.pins[:v.npins] {
		if d := blockCentre(pin).Sub(feet).Len(); bestDist < 0 || d < bestDist {
			best, bestDist = pin, d
		}
	}
	v.unpin(best)
	p.refreshRedstone()
	return best, nil
}

// UnpinAllRedstone unpins every pinned circuit part and returns how many there were. Runs:
// the player's region.
func (p *Player) UnpinAllRedstone() int {
	if p.debug == nil {
		return 0
	}
	n := p.debug.redstone.npins
	p.debug.redstone.npins = 0
	if n > 0 {
		p.refreshRedstone()
	}
	return n
}

// RedstonePins lists the positions of the pinned circuit parts, in the order they were
// pinned. Runs: the player's region.
func (p *Player) RedstonePins() []cube.Pos {
	if p.debug == nil {
		return nil
	}
	return slices.Clone(p.debug.redstone.pins[:p.debug.redstone.npins])
}

// RedstonePinClick is the pinning gesture: a sneaking click (use, never attack) with a stick
// on a circuit part while the redstone view is on toggles its pin. handled says the click
// was the gesture, so the caller cancels it: nothing is placed, used or broken. msg is what
// to tell the player, "" for nothing (a held click repeats, and the repeats within
// redstonePinRepeat ticks of the last click on the same part are ignored). Runs: the
// player's region.
func (p *Player) RedstonePinClick(pos cube.Pos, block uint32) (handled bool, msg string) {
	v, r := p.redstoneOn()
	if v == nil || r == nil || !p.Sneaking() || p.Held().Name != itemname.Stick {
		return false, ""
	}
	if isPart := p.s.circuits.IsComponent; isPart == nil || !isPart(block) {
		return false, ""
	}
	now := r.CurrentTick()
	repeat := v.pinClick == pos && now-v.pinClickTick <= redstonePinRepeat
	v.pinClick, v.pinClickTick = pos, now
	if repeat {
		return true, ""
	}
	if v.unpin(pos) {
		p.refreshRedstone()
		return true, "Unpinned " + v.partNameIn(p, r, pos) + " at " + posText(pos) + "."
	}
	if err := v.pin(p, pos); err != nil {
		return true, "Could not pin: " + err.Error() + "."
	}
	return true, "Pinned " + v.partNameIn(p, r, pos) + " at " + posText(pos) + "; sneak and use with a stick again to unpin."
}
