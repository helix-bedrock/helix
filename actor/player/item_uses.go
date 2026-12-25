package player

import (
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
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
		itemname.Potion:        {onBlock: (*Player).pourBottle, inAir: starts((*Player).startPotion)},
		nameSplashPotion:       {onBlock: (*Player).pourBottle},
		nameLingeringPotion:    {onBlock: (*Player).pourBottle},
		itemname.OminousBottle: {inAir: starts((*Player).startOminousBottle)},
	}
	for name := range bucketLiquids {
		uses[name] = itemUse{onBlock: func(p *Player, u *itemUseOn) bool { return p.pourBucket(u.clicked, u.face, u.held) }}
	}
	return uses
}

// Axes stripping logs, as BDS 1.26.60's log block use. Every log, wood, stem, hyphae and the bamboo block is registered with the stripped
// block it turns into (the block's); BDS's string table names one stripped_ block for
// each, so Helix finds the pair by name: "minecraft:X" strips when "minecraft:stripped_X"
// exists. Clicked with an item tagged minecraft:is_axe, the block becomes the
// stripped block's default state with the same pillar_axis (update flag 3), the axe's
// on_tool_used plays ItemUseOn with the stripped block at the block's centre and
// wears the axe 1 (hurtAndBreak, none in creative), the held item is set back and the
// block_change game event is posted. Sneaking players use the item, not the block, so they
// do not strip (lets only hoes through).
const (
	strippedPrefix = "stripped_"
	// axeWear is the damage on_tool_used gives the axe.
	axeWear = 1
)

// strippedName is the block name strips into, "" for a block that does not strip.
func (s *Host) strippedName(name string) string {
	base := identifier.Short(name)
	if !identifier.Vanilla(name) || strings.HasPrefix(base, strippedPrefix) {
		return ""
	}
	stripped := identifier.Prefix + strippedPrefix + base
	if _, ok := s.reg.Blocks.Block(stripped); !ok {
		return ""
	}
	return stripped
}

// stripWithAxe is a log's use with an axe. False if the block does not strip or no axe is
// held, so the click goes on.
func (p *Player) stripWithAxe(r *world.Region, u *BlockUse) bool {
	if !p.holdsAxe() {
		return false
	}
	blocks := p.s.reg.Blocks
	name := p.s.strippedName(blocks.Name(u.Block))
	if name == "" {
		return false
	}
	next, ok := blocks.Block(name)
	if !ok {
		return false
	}
	if axis, has := blocks.States(u.Block)[statename.PillarAxis]; has {
		states := map[string]any{}
		for k, v := range blocks.States(next) {
			states[k] = v
		}
		states[statename.PillarAxis] = axis
		if id, ok := blocks.StateID(name, states); ok {
			next = id
		}
	}
	if !r.SetBlock(u.Pos, 0, next) {
		return false
	}
	r.UpdateNeighbours(u.Pos)
	playSound(r, u.Pos, p.s.blockSound(packet.SoundEventItemUseOn, blockCenter(u.Pos), next), nil)
	if !p.creative() {
		p.hurtHeld(axeWear)
	}
	p.s.postBlockGameEvent(r, gameevent.BlockChange, u.Pos, p, 0, false)
	p.flush()
	return true
}

// Goat horns as BDS 1.26.60 runs them. The research note is
// private.
const (
	// goatHornCategory and goatHornCooldown are its cooldown, in ticks.
	goatHornCategory = "goat_horn"
	goatHornCooldown = 140
)

// goatHornSounds are the horn calls by the horn's aux value; BDS clamps the value into them.
var goatHornSounds = [...]string{
	packet.SoundEventGoatCall0, packet.SoundEventGoatCall1, packet.SoundEventGoatCall2, packet.SoundEventGoatCall3,
	packet.SoundEventGoatCall4, packet.SoundEventGoatCall5, packet.SoundEventGoatCall6, packet.SoundEventGoatCall7,
}

// Cooldown returns the ticks left of the cooldown of category, 0 if none. Runs: owner of the
// player's region.
func (p *Player) Cooldown(category string) int64 {
	r := p.entity.Region()
	end, ok := p.cooldowns[category]
	if r == nil || !ok {
		return 0
	}
	return max(end-r.CurrentTick(), 0)
}

// StartCooldown starts a cooldown of category for ticks and tells the client, as BDS's
// startItemCooldown with its PlayerStartItemCooldownPacket. Runs: owner of the player's region.
func (p *Player) StartCooldown(category string, ticks int32) {
	r := p.entity.Region()
	if r == nil {
		return
	}
	if p.cooldowns == nil {
		p.cooldowns = map[string]int64{}
	}
	p.cooldowns[category] = r.CurrentTick() + int64(ticks)
	p.send(&packet.ClientStartItemCooldown{Category: category, Duration: ticks})
	p.flush()
}

// useGoatHorn plays the horn's call where the player is, to everyone near, and starts its
// cooldown. Refused while the cooldown runs.
func (p *Player) useGoatHorn(held ItemStack) bool {
	r := p.entity.Region()
	if r == nil || p.Cooldown(goatHornCategory) > 0 {
		return false
	}
	call := min(max(int(held.Meta), 0), len(goatHornSounds)-1)
	pos := p.entity.Position()
	playSound(r, p.eyeBlock(), soundEvent{name: goatHornSounds[call], pos: pos, extra: -1}, nil)
	p.StartCooldown(goatHornCategory, goatHornCooldown)
	return true
}
