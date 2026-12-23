package circuit

import (
	"strings"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/redstone"
)

// fullPower is the strength of something simply on.
const fullPower = 15

// kind is the vanilla block class a block belongs to.
type kind uint8

// IsRepeater reports whether the block called name is a repeater, on or off.
func IsRepeater(name string) bool {
	return name == blockname.PoweredRepeater || name == blockname.UnpoweredRepeater
}

// IsComparator reports whether the block called name is a comparator, on or off.
func IsComparator(name string) bool {
	return name == blockname.PoweredComparator || name == blockname.UnpoweredComparator
}

// IsPiston reports whether the block called name is a piston or sticky piston's base.
func IsPiston(name string) bool {
	return name == blockname.Piston || name == blockname.StickyPiston
}

// IsDaylightDetector reports whether the block called name is a daylight detector, inverted or not.
func IsDaylightDetector(name string) bool {
	return name == blockname.DaylightDetector || name == blockname.DaylightDetectorInverted
}

// IsCommandBlock reports whether the block called name is one of the three command blocks.
func IsCommandBlock(name string) bool {
	return name == blockname.CommandBlock || name == blockname.RepeatingCommandBlock || name == blockname.ChainCommandBlock
}

// IsSculkSensor reports whether the block called name is a sculk sensor, calibrated or not.
func IsSculkSensor(name string) bool {
	return name == blockname.SculkSensor || name == blockname.CalibratedSculkSensor
}

// kindOf returns the class of the block called name.
func kindOf(name string) kind {
	switch name {
	case blockname.RedstoneWire:
		return kindWire
	case blockname.RedstoneTorch, blockname.UnlitRedstoneTorch:
		return kindTorch
	case blockname.RedstoneBlock:
		return kindBlock
	case blockname.RedstoneLamp, blockname.LitRedstoneLamp:
		return kindLamp
	case blockname.PoweredRepeater, blockname.UnpoweredRepeater:
		return kindRepeater
	case blockname.PoweredComparator, blockname.UnpoweredComparator:
		return kindComparator
	case blockname.Lever:
		return kindLever
	case blockname.Piston, blockname.StickyPiston:
		return kindPiston
	case blockname.Hopper:
		return kindHopper
	case blockname.Dispenser, blockname.Dropper, blockname.Crafter:
		return kindDispenser
	case blockname.Bell:
		return kindBell
	case blockname.Observer:
		return kindObserver
	case blockname.Noteblock:
		return kindNote
	case blockname.Target:
		return kindTarget
	case blockname.TrappedChest:
		return kindTrapped
	case blockname.BigDripleaf:
		return kindDripleaf
	case blockname.DaylightDetector, blockname.DaylightDetectorInverted:
		return kindDaylight
	case blockname.TripwireHook:
		return kindHook
	case blockname.TripWire:
		return kindTripWire
	case nameTNT:
		return kindTNT
	case blockname.StructureBlock:
		return kindStructure
	case blockname.CommandBlock, blockname.RepeatingCommandBlock, blockname.ChainCommandBlock:
		return kindCommand
	case blockname.Jukebox:
		return kindJukebox
	case blockname.SculkSensor, blockname.CalibratedSculkSensor:
		return kindSculk
	case blockname.SculkShrieker:
		return kindShrieker
	case blockname.SculkCatalyst:
		return kindCatalyst
	case blockname.SkeletonSkull, blockname.WitherSkeletonSkull, blockname.ZombieHead, blockname.PlayerHead,
		blockname.CreeperHead, blockname.DragonHead, blockname.PiglinHead:
		return kindHead
	}
	if k, ok := railKind(name); ok {
		return k
	}
	switch {
	case strings.HasSuffix(name, "_pressure_plate"):
		return kindPlate
	case strings.HasSuffix(name, "_button"):
		return kindButton
	case strings.HasSuffix(name, "_door"):
		return kindDoor
	case strings.HasSuffix(name, "trapdoor"):
		return kindTrapdoor
	case strings.HasSuffix(name, "fence_gate"):
		return kindGate
	case isShelf(name):
		return kindShelf
	case isRodName(name):
		return kindRod
	case strings.HasSuffix(name, "copper_bulb"):
		return kindBulb
	case strings.HasSuffix(name, "shulker_box"):
		return kindShulker
	case name == blockname.Lectern:
		return kindLectern
	}
	return kindNone
}

// componentKind is the component a block class makes.
func componentKind(k kind) redstone.Kind {
	switch k {
	case kindWire:
		return redstone.KindWire
	case kindTorch:
		return redstone.KindTorch
	case kindRepeater:
		return redstone.KindRepeater
	case kindComparator:
		return redstone.KindComparator
	case kindTarget:
		// Until a hit makes it a producer for a while.
		return redstone.KindPowered
	case kindBlock, kindLever, kindButton, kindPlate, kindTrapped, kindDaylight, kindHook, kindJukebox,
		kindRod, kindLectern, kindSculk:
		return redstone.KindProducer
	case kindObserver:
		return redstone.KindPulse
	case kindPoweredRail:
		return redstone.KindRail
	case kindDetectorRail:
		return redstone.KindProducer
	}
	return redstone.KindConsumer
}
