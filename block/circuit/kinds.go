package circuit

import (
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/redstone"
)

// fullPower is the strength of something simply on.
const fullPower = 15

// kind is the vanilla block class a block belongs to.
type kind uint8

// classes is the class of every block type that has one to itself or shares it with a few
// others by name. The large families (doors, buttons...) are in familyKinds.
var classes = map[string]kind{
	blockname.RedstoneWire: kindWire, blockname.RedstoneTorch: kindTorch, blockname.UnlitRedstoneTorch: kindTorch,
	blockname.RedstoneBlock: kindBlock, blockname.RedstoneLamp: kindLamp, blockname.LitRedstoneLamp: kindLamp,
	blockname.PoweredRepeater: kindRepeater, blockname.UnpoweredRepeater: kindRepeater,
	blockname.PoweredComparator: kindComparator, blockname.UnpoweredComparator: kindComparator,
	blockname.Lever: kindLever, blockname.Piston: kindPiston, blockname.StickyPiston: kindPiston,
	blockname.Hopper: kindHopper, blockname.Dispenser: kindDispenser, blockname.Dropper: kindDispenser, blockname.Crafter: kindDispenser,
	blockname.Bell: kindBell, blockname.Observer: kindObserver, blockname.Noteblock: kindNote, blockname.Target: kindTarget,
	blockname.TrappedChest: kindTrapped, blockname.BigDripleaf: kindDripleaf,
	blockname.DaylightDetector: kindDaylight, blockname.DaylightDetectorInverted: kindDaylight,
	blockname.TripwireHook: kindHook, blockname.TripWire: kindTripWire, nameTNT: kindTNT, blockname.StructureBlock: kindStructure,
	blockname.CommandBlock: kindCommand, blockname.RepeatingCommandBlock: kindCommand, blockname.ChainCommandBlock: kindCommand,
	blockname.Jukebox: kindJukebox, blockname.SculkSensor: kindSculk, blockname.CalibratedSculkSensor: kindSculk,
	blockname.SculkShrieker: kindShrieker, blockname.SculkCatalyst: kindCatalyst, blockname.Lectern: kindLectern,
	blockname.SkeletonSkull: kindHead, blockname.WitherSkeletonSkull: kindHead, blockname.ZombieHead: kindHead, blockname.PlayerHead: kindHead,
	blockname.CreeperHead: kindHead, blockname.DragonHead: kindHead, blockname.PiglinHead: kindHead,
	blockname.GoldenRail: kindPoweredRail, blockname.ActivatorRail: kindPoweredRail, blockname.Rail: kindPlainRail, blockname.DetectorRail: kindDetectorRail,
}

// familyKinds are the classes the block data's families stand for.
var familyKinds = [...]struct {
	family attach.Family
	kind   kind
}{
	{attach.PressurePlate, kindPlate}, {attach.Button, kindButton}, {attach.Door, kindDoor},
	{attach.Trapdoor, kindTrapdoor}, {attach.FenceGate, kindGate},
}

// IsRepeater reports whether the block called name is a repeater, on or off.
func IsRepeater(name string) bool { return classes[name] == kindRepeater }

// IsComparator reports whether the block called name is a comparator, on or off.
func IsComparator(name string) bool { return classes[name] == kindComparator }

// IsPiston reports whether the block called name is a piston or sticky piston's base.
func IsPiston(name string) bool { return classes[name] == kindPiston }

// IsDaylightDetector reports whether the block called name is a daylight detector, inverted or not.
func IsDaylightDetector(name string) bool { return classes[name] == kindDaylight }

// IsCommandBlock reports whether the block called name is one of the three command blocks.
func IsCommandBlock(name string) bool { return classes[name] == kindCommand }

// IsSculkSensor reports whether the block called name is a sculk sensor, calibrated or not.
func IsSculkSensor(name string) bool { return classes[name] == kindSculk }

// IsRail reports whether the block called name is one of the four rails.
func IsRail(name string) bool { return isRailKind(classes[name]) }

// kindOf returns the class of a block state.
func kindOf(blocks *registry.Blocks, block uint32) kind {
	name := blocks.Name(block)
	if k, ok := classes[name]; ok {
		return k
	}
	for _, f := range familyKinds {
		if f.family.Of(blocks, block) {
			return f.kind
		}
	}
	switch {
	case blockfamily.Shelf.Has(name):
		return kindShelf
	case isRodName(name):
		return kindRod
	case blockfamily.CopperBulb.Has(name):
		return kindBulb
	case blockfamily.ShulkerBox.Has(name):
		return kindShulker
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
