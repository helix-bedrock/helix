package circuit

import (
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/cube"
)

// setup makes the component of block at pos, or brings an existing one up to date
// with the block's state. load says the block came with its chunk rather than
// being placed.
func (t *Ticker) setup(c *regionCircuit, pos cube.Pos, block uint32, load bool) {
	p := toPos(pos)
	name := t.blocks.Name(block)
	states := t.blocks.States(block)
	switch t.kind(block) {
	case kindPoweredRail, kindPlainRail, kindDetectorRail:
		t.railComponent(c, pos, block, load)
	case kindWire:
		// A new component starts at no power, and the block follows it.
		if comp := c.sys.Create(p, redstone.KindWire, redstone.Down); comp != nil {
			// One that goes on keeps its look until its chunk ticks.
			if _, ok := c.restoring[p]; !ok && int32(comp.Strength()) != intState(states, statename.RedstoneSignal) {
				t.setByCircuit(c, pos, t.With(block, statename.RedstoneSignal, int32(comp.Strength())))
			}
		}
	case kindTorch:
		comp := c.sys.Component(p, redstone.KindTorch)
		if comp == nil {
			comp = c.sys.Create(p, redstone.KindTorch, TorchFace(states))
			if comp != nil {
				comp.SetTorchOn(name == blockname.RedstoneTorch)
			}
		}
	case kindBlock:
		if comp := c.sys.Create(p, redstone.KindProducer, redstone.NoFace); comp != nil {
			comp.SetStrength(fullPower)
		}
	case kindLamp:
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetSideInput(true)
			comp.SetFromCapacitor(false)
		}
	case kindRepeater:
		if comp := c.sys.Create(p, redstone.KindRepeater, cardinalFace(states)); comp != nil {
			comp.SetAttach(true)
			comp.SetDelay(intState(states, statename.RepeaterDelay))
			if name == blockname.PoweredRepeater {
				comp.SetStrength(fullPower)
			}
		}
	case kindComparator:
		created := c.sys.Component(p, redstone.KindComparator) == nil
		if comp := c.sys.Create(p, redstone.KindComparator, cardinalFace(states)); comp != nil {
			comp.SetAttach(true)
			comp.SetSubtract(bitState(states, statename.OutputSubtractBit))
			e := t.ensureComparator(c.r, pos)
			if created && load {
				comp.LoadSignal(e.signal)
			}
		}
	case kindLever:
		if comp := c.sys.Create(p, redstone.KindProducer, LeverFace(states)); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.OpenBit)))
			comp.SetAttach(true)
			comp.SetAllowUp(true)
		}
	case kindButton:
		dir := faceFromIndex(intState(states, statename.FacingDirection)).Opposite()
		if comp := c.sys.Create(p, redstone.KindProducer, dir); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.ButtonPressedBit)))
			comp.SetAttach(true)
			comp.SetAllowUp(true)
		}
	case kindDoor:
		// The open state seeds a new consumer only: a player opening the door changes
		// its state too, and taking that as power would make the circuit shut it again.
		created := c.sys.Component(p, redstone.KindConsumer) == nil
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			if created {
				comp.SetStrength(onOff(bitState(states, statename.OpenBit)))
			}
			comp.SetHalfPulse(true)
		}
	case kindTrapdoor:
		created := c.sys.Component(p, redstone.KindConsumer) == nil
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			if created {
				comp.SetStrength(onOff(bitState(states, statename.OpenBit)))
			}
			comp.SetAllowUp(true)
			comp.SetHalfPulse(true)
			comp.SetIgnoreFirst(true)
		}
	case kindGate:
		created := c.sys.Component(p, redstone.KindConsumer) == nil
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			if created {
				comp.SetStrength(onOff(bitState(states, statename.OpenBit)))
			}
			comp.SetAllowUp(true)
		}
	case kindHopper:
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.ToggleBit)))
			comp.SetAllowUp(true)
			// As BDS 1.26.70 (measured): the only block wire may not run down from.
			comp.SetAllowDown(false)
		}
	case kindShelf:
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.PoweredBit)))
			// As BDS 1.26.70 (measured): no power from a capacitor's own side, the rest default.
			comp.SetFromCapacitor(false)
		}
	case kindDispenser:
		// A dispenser, dropper or crafter is solid to the circuit as in BDS: wire does not
		// run up past it, and wire reaching it counts as strong power, which a torch on
		// its side hears and turns off for. Nothing else takes power from it.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.TriggeredBit)))
			comp.SetSideInput(true)
			comp.SetHalfPulse(true)
			comp.SetFromCapacitor(false)
		}
	case kindPiston:
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetAnyDirection(true)
			comp.SetAllowUp(true)
			comp.SetBlockedFace(pistonBlockedFace(block, t))
		}
	case kindObserver:
		if comp := c.sys.Create(p, redstone.KindPulse, observerFace(states)); comp != nil {
			comp.SetAttach(true)
			comp.SetAllowUp(true)
			powered := bitState(states, statename.PoweredBit)
			switch {
			case powered && load:
				comp.SetStrength(fullPower)
			case powered:
				// A new observer starts off, however it came to be set.
				t.setByCircuit(c, pos, t.With(block, statename.PoweredBit, flag(false)))
			}
		}
	case kindPlate:
		if comp := c.sys.Create(p, redstone.KindProducer, redstone.Down); comp != nil {
			comp.SetStrength(t.plateState(block))
			comp.SetAttach(true)
			comp.SetAllowUp(true)
		}
	case kindDaylight:
		if comp := c.sys.Create(p, redstone.KindProducer, redstone.Down); comp != nil {
			comp.SetStrength(intState(states, statename.RedstoneSignal))
			comp.SetAllowUp(true)
		}
		t.ensureDaylight(c.r, pos)
	case kindTarget:
		targetConducts(c, p)
	case kindTrapped, kindJukebox:
		if comp := c.sys.Create(p, redstone.KindProducer, redstone.Down); comp != nil {
			comp.SetAttach(true)
			comp.SetAllowUp(true)
		}
	case kindHook:
		f := hookHolders[hookDirection(states)]
		if comp := c.sys.Create(p, redstone.KindProducer, f); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.PoweredBit)))
			comp.SetAttach(true)
			comp.SetAllowUp(true)
		}
	case kindNote:
		// As in BDS, a note block passes power on like the solid block it is, so dust
		// on top turns off a torch on its side; the lamp has the same setting.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetSideInput(true)
			comp.SetFromCapacitor(false)
		}
	case kindStructure:
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetAllowUp(true)
		}
	case kindBell, kindDripleaf:
		// As BDS 1.26.70 (measured): set as the lamp is.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetSideInput(true)
			comp.SetFromCapacitor(false)
		}
	case kindTNT, kindShrieker:
		// Measured on a running BDS 1.26.70: a consumer that takes no power from a
		// capacitor's own side and keeps every other default. Power does nothing to a
		// shrieker; TNT reacts to it elsewhere.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetFromCapacitor(false)
		}
	case kindShulker:
		shulkerConsumer(c, p)
	case kindCommand:
		// As BDS 1.26.70 (measured): made by the same pass as the lamp's and set as the lamp
		// is, whatever way the block faces; no source of power.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetSideInput(true)
			comp.SetFromCapacitor(false)
		}
	case kindHead:
		// As BDS's skull: a consumer facing down that accepts a half pulse. Its strength is
		// read by the head's block entity each tick; the block itself never changes.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetHalfPulse(true)
		}
	case kindBulb:
		// As BDS's copper bulb: a consumer facing down that passes no power on from its
		// side input and takes none from a capacitor's own side.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetFromCapacitor(false)
		}
	case kindRod:
		t.rodComponent(c, p, states)
	case kindLectern:
		t.lecternComponent(c, p, states)
	case kindSculk:
		t.sculkComponent(c, p, name, states)
	}
}
