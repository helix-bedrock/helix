package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// itemUseOn is one use of the held item on a block.
type itemUseOn struct {
	// r is the region the player is in.
	r *world.Region
	// clicked is the block clicked, face its side (a cube.Face) and click where on it, 0 to 1
	// on each axis.
	clicked cube.Pos
	face    int32
	click   mgl32.Vec3
	// held is the item in the hand.
	held ItemStack
}

// itemUse is what one vanilla item type does when it is used. The zero value is an item with
// no use of its own: a food, a block, a material.
type itemUse struct {
	// onBlock is its use on a block, reporting whether it did something; nil if it has none
	// and is placed if it is a block.
	onBlock func(p *Player, u *itemUseOn) bool
	// inAir is its use in the air, false if the player may not use it now; nil if it has none
	// and is eaten if it is a food.
	inAir func(p *Player, held ItemStack) bool
	// drawn marks what is still drawn or cast when a click on a block did nothing, as every
	// thrown item is still thrown.
	drawn bool
	// sneaking marks what a sneaking player still uses on a block that has a use of its own;
	// axes, hoes and shovels do too, by their tags.
	sneaking bool
}

// starts is an item whose use in the air only begins there, such as drinking or drawing.
func starts(begin func(p *Player, held ItemStack)) func(p *Player, held ItemStack) bool {
	return func(p *Player, held ItemStack) bool {
		begin(p, held)
		return true
	}
}

// vanillaItemUses are the uses of the items that have one to themselves, by name. The
// families of items (spawn eggs, boats, signs...) are asked for in useSpecialOn.
func vanillaItemUses() map[string]itemUse {
	uses := map[string]itemUse{
		itemname.FlintAndSteel: {onBlock: func(p *Player, u *itemUseOn) bool { return p.lightFire(u.r, u.clicked, u.face) }},
		itemname.FireCharge:    {onBlock: func(p *Player, u *itemUseOn) bool { return p.useFireCharge(u.r, u.clicked, u.face) }},
		itemname.FireworkRocket: {inAir: (*Player).useFirework, onBlock: func(p *Player, u *itemUseOn) bool {
			p.useFireworkOn(u.r, u.clicked, u.click, u.held)
			return true
		}},
		itemname.Brush:     {onBlock: func(p *Player, u *itemUseOn) bool { return p.useBrushOn(u.r, u.clicked, u.face) }},
		itemname.Shears:    {sneaking: true, onBlock: func(p *Player, u *itemUseOn) bool { return p.useShearsOn(u.r, u.clicked, u.face) }},
		itemname.Honeycomb: {sneaking: true},
		itemname.EnderEye: {inAir: (*Player).throwEnderEye, onBlock: func(p *Player, u *itemUseOn) bool {
			return p.useEnderEye(u.r, u.clicked)
		}},
		itemname.BoneMeal:         {onBlock: func(p *Player, u *itemUseOn) bool { return p.useBoneMeal(u.r, u.clicked, u.click, u.held) }},
		itemname.Bucket:           {onBlock: func(p *Player, u *itemUseOn) bool { return p.fillBucket(u.clicked) }},
		itemname.GlassBottle:      {onBlock: func(p *Player, u *itemUseOn) bool { return p.fillBottle(u.r, u.clicked, u.click) }},
		itemname.PowderSnowBucket: {onBlock: func(p *Player, u *itemUseOn) bool { return p.pourPowderSnow(u.clicked, u.face) }},
		itemname.EndCrystal:       {onBlock: func(p *Player, u *itemUseOn) bool { return p.placeEndCrystal(u.r, u.clicked) }},
		itemname.Painting:         {onBlock: func(p *Player, u *itemUseOn) bool { return p.placePainting(u.r, u.clicked, u.face) }},
		armorStandID:              {onBlock: func(p *Player, u *itemUseOn) bool { return p.placeArmorStand(u.r, u.clicked, u.face) }},
		itemname.Banner:           {onBlock: func(p *Player, u *itemUseOn) bool { return p.placeBanner(u.r, u.clicked, u.face, u.held) }},
		blockname.Scaffolding: {onBlock: func(p *Player, u *itemUseOn) bool {
			return p.placeScaffolding(u.r, u.clicked, u.face, u.click, u.held)
		}},
		itemname.EmptyMap:   {inAir: (*Player).useEmptyMap},
		itemname.GoatHorn:   {inAir: (*Player).useGoatHorn},
		itemname.FishingRod: {drawn: true, inAir: func(p *Player, _ ItemStack) bool { return p.useFishingRod() }},
		itemname.Bow: {drawn: true, inAir: func(p *Player, held ItemStack) bool {
			if !p.mayDrawBow(held) {
				return false
			}
			p.startDrawing(held)
			return true
		}},
		itemname.Crossbow:      {drawn: true, inAir: (*Player).useCrossbow},
		itemname.Trident:       {inAir: starts((*Player).startTrident)},
		itemname.MilkBucket:    {inAir: starts((*Player).startMilk)},
		itemname.Potion:        {inAir: starts((*Player).startPotion)},
		itemname.OminousBottle: {inAir: starts((*Player).startOminousBottle)},
	}
	for name := range bucketLiquids {
		uses[name] = itemUse{onBlock: func(p *Player, u *itemUseOn) bool { return p.pourBucket(u.clicked, u.face, u.held) }}
	}
	return uses
}
