package player

import (
	"slices"
	"strings"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Placement is a player placing a block: where it clicked, where the block
// goes and which state it is placed in.
type Placement struct {
	Player *Player
	// Clicked is the block clicked, Face its side, ClickPos where on it
	// (0 to 1 on each axis).
	Clicked  cube.Pos
	Face     int32
	ClickPos mgl32.Vec3
	// Pos is where the block goes: the clicked block if it can be built
	// over, else its neighbour on Face.
	Pos cube.Pos
	// Item is the item placed from, Block the block state to place.
	Item  ItemStack
	Block uint32
}

// BlockPlaceEvent fires before a player's block is placed. Block may be
// changed; Cancel keeps the world as it was and the client is sent it
// back.
type BlockPlaceEvent struct {
	Cancellable
	Player *Player
	Pos    cube.Pos
	Block  uint32
}

// PlaceStateFunc picks the state placed (BDS's getPlacementBlock); false
// places nothing.
type PlaceStateFunc func(pl *Placement) (uint32, bool)

// PlaceCheckFunc decides whether the block may go at pl.Pos (BDS's
// may-place test).
type PlaceCheckFunc func(pl *Placement) bool

// PlaceFunc places the block: the event, the block set, the sound and the
// item used up. False if nothing was placed.
type PlaceFunc func(pl *Placement) bool

// handleInventoryTransaction handles the legacy drop, item use on a block or in
// the air, using an item on an entity and letting an item go.
func handleInventoryTransaction(p *Player, pk *packet.InventoryTransaction) {
	defer p.keepLegacySlots(pk)
	switch d := pk.TransactionData.(type) {
	case *protocol.NormalTransactionData:
		p.handleNormalTransaction(pk.Actions)
	case *protocol.UseItemOnEntityTransactionData:
		p.handleUseOnEntity(d)
	case *protocol.ReleaseItemTransactionData:
		p.letGo()
	case *protocol.UseItemTransactionData:
		if p.dead() {
			return
		}
		switch d.ActionType {
		case protocol.UseItemActionClickBlock:
			p.handleClickBlock(d)
		case protocol.UseItemActionClickAir:
			p.handleUseAir(d)
		case protocol.UseItemActionUseAsAttack:
			if p.selectUsed(d) {
				p.jab()
			}
		}
	}
}

// handleClickBlock is an item used on a block.
func (p *Player) handleClickBlock(d *protocol.UseItemTransactionData) {
	if !p.selectUsed(d) {
		p.sendHeld()
		p.resendPlace(toCube(d.BlockPosition), d.BlockFace)
		return
	}
	first := d.TriggerType != protocol.TriggerTypeSimulationTick
	pos := toCube(d.BlockPosition)
	var r *world.Region
	if p.entity != nil {
		r = p.entity.Region()
	}
	if r == nil || !p.seesBlock(r, pos, d.ClickedPosition) || !p.useItemOn(pos, d.BlockFace, d.ClickedPosition, first) {
		// The client took what it predicted from its hand; the server kept it, so the slot
		// goes back too or the client shows it gone until the inventory is next sent.
		if held := p.inventory.Held(); held.Count > 0 {
			p.sendHeld()
		}
		p.resendPlace(toCube(d.BlockPosition), d.BlockFace)
		// What is thrown or drawn does not need the air: aimed at a block it still goes.
		if held := p.inventory.Held(); first && (throwable(held.Name) != "" || held.Name == itemname.Bow || held.Name == itemname.Crossbow || held.Name == itemname.FishingRod) {
			p.s.game.sys.UseItem(p, held)
		}
	}
}

// useItemOn is BDS's GameMode useItemOn: the event, the clicked block's use,
// then the held item. first is false for the repeats sent while the button is
// held. BDS runs a repeat like a first click, so a held click flaps a door and
// places a spawn egg's mob again, with two rules for items that place a snapping
// block (snapsWhenHeld): once the first click placed one, repeats place again without
// using the block clicked, and once it used the block, they place nothing. False if
// nothing happened.
func (p *Player) useItemOn(clicked cube.Pos, face int32, click mgl32.Vec3, first bool) bool {
	if face < int32(cube.FaceDown) || face > int32(cube.FaceEast) {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	if first {
		p.lastUse = useNothing
	}
	target, ok := r.Block(clicked, 0)
	// A vanilla client only clicks blocks its aim hits, never air: a click on air is a
	// client placing against nothing (air place, scaffold). Helix's own rule, beyond BDS.
	if !ok || target == p.s.reg.Blocks.Air() || !p.inReach(clicked) {
		return false
	}
	g, held := p.s.game, p.inventory.Held()
	if g.useEv.Has() {
		e := BlockUseEvent{Player: p, Pos: clicked, Block: target}
		g.useEv.fire(&e)
		if e.Cancelled() {
			return false
		}
	}
	snaps := p.snapsWhenHeld(held)
	// A player sneaking with something in hand uses the item, not the block, unless the
	// item is one that works on blocks (usesBlockSneaking). BDS skips the block on a repeat
	// only for an item whose first click placed its snapping block, and only when the block
	// clicked is one with a use; a block without one does nothing here either.
	if (held.Empty() || !p.Moving(MoveSneaking) || p.usesBlockSneaking(held)) && (first || p.lastUse != usePlaced || !snaps) {
		u := &BlockUse{Player: p, Pos: clicked, Block: target, Face: face, ClickPos: click, Item: held}
		if g.sys.UseBlock(u) {
			if p.lastUse == useNothing {
				p.lastUse = useBlock
			}
			return true
		}
	}
	if held.Empty() || !first && snaps && p.lastUse == useBlock {
		return false
	}
	if !p.mayUseBlockItem(held) {
		return false
	}
	if !g.sys.BlockPermission(p, clicked, face, false) {
		return false
	}
	// BDS refuses every item's use on a block while the player's eyes are in powder snow.
	if eyes, ok := r.Block(world.BlockAt(p.entity.Position()), 0); ok && p.s.reg.Blocks.Name(eyes) == blockname.PowderSnow {
		return false
	}
	if !p.useHeldOn(r, clicked, face, click, held) {
		return false
	}
	if snaps && p.lastUse == useNothing {
		p.lastUse = usePlaced
	}
	return true
}

// BlockProperty bits of the blocks only some players may place from their items, BDS's
// numbering: the command and structure blocks, and the world builder's allow, deny,
// border and chalkboard blocks.
const (
	operatorBlockFlag     = 1 << 29
	worldBuilderBlockFlag = 1 << 21
)

// mayUseBlockItem is BDS's check before an item is used on a block, for the block items
// some players may not place: a command or structure block only by an operator who
// builds instantly and may run commands, a world builder's block only by an operator in
// creative, who is told otherwise.
func (p *Player) mayUseBlockItem(held ItemStack) bool {
	block, ok := p.itemBlock(held)
	if !ok {
		return true
	}
	flags := p.s.reg.Blocks.Properties(block).TypeFlags
	a := &p.abilities
	if flags&operatorBlockFlag != 0 && (!a.Flag(AbilityInstantBuild) || a.CommandPermission == CommandPermissionAny || !a.Flag(AbilityOperatorCommands)) {
		return false
	}
	if flags&worldBuilderBlockFlag != 0 && (!a.Flag(AbilityOperatorCommands) || !p.creative()) {
		p.MessageTranslated("item.worldbuilder.block.failed")
		return false
	}
	return true
}

// snapsWhenHeld reports whether held places a block BDS lets a held click keep placing
// along: stairs, slabs, buttons, fences, panes and bars, walls and the world builder's
// allow, deny, border and chalkboard blocks (their block types' flags and kinds).
func (p *Player) snapsWhenHeld(held ItemStack) bool {
	if held.Empty() {
		return false
	}
	block, ok := p.itemBlock(held)
	if !ok {
		return false
	}
	blocks := p.s.reg.Blocks
	if blocks.Properties(block).TypeFlags&snapFlags != 0 {
		return true
	}
	name := blocks.Name(block)
	return strings.HasSuffix(name, "_fence") || strings.HasSuffix(name, "_pane") ||
		strings.HasSuffix(name, "_bars") || strings.HasSuffix(name, "_wall")
}

// snapFlags are BDS's BlockProperty bits of the blocks a held click keeps placing along:
// stairs, half slabs, buttons and the world builder's blocks.
const snapFlags = 1<<0 | 1<<1 | 1<<8 | worldBuilderBlockFlag

// usesBlockSneaking reports whether held still uses the clicked block while the player
// sneaks, as BDS has it: an item tagged as an axe, a hoe or a shovel, shears and honeycomb.
// So a sneaking player still strips a log, tills dirt, makes a path, shears a hive and
// waxes copper.
func (p *Player) usesBlockSneaking(held ItemStack) bool {
	return held.Name == itemname.Shears || held.Name == itemname.Honeycomb || p.s.axe(held.Name) || p.holdsHoe(held) || p.holdsTagged(held, tagShovel)
}

// holdsTagged reports whether s is an item with the tag.
func (p *Player) holdsTagged(s ItemStack, tag string) bool {
	if s.Empty() {
		return false
	}
	t, ok := p.s.reg.Items.ByName(s.Name)
	return ok && slices.Contains(t.Tags, tag)
}

// useHeldOn is the held item's part of useItemOn: an item with a use of its own on
// blocks, else a block item's target, check, state and placing. False if nothing
// was placed.
func (p *Player) useHeldOn(r *world.Region, clicked cube.Pos, face int32, click mgl32.Vec3, held ItemStack) bool {
	if p.placeCredits <= 0 {
		return false
	}
	used, ok := p.useSpecialOn(r, clicked, face, click, held)
	if !ok {
		used = p.placeHeld(r, clicked, face, click, held)
	}
	if used {
		p.placeCredits--
	}
	return used
}

// useSpecialOn runs the use on a block of an item that is not simply placed: fire,
// buckets, spawn eggs, entities placed as items, signs, beds and the like. ok is false
// if held has no such use; used is whether it did something.
func (p *Player) useSpecialOn(r *world.Region, clicked cube.Pos, face int32, click mgl32.Vec3, held ItemStack) (used, ok bool) {
	if held.Name == itemname.FlintAndSteel {
		return p.lightFire(r, clicked, face), true
	}
	if held.Name == itemname.FireCharge {
		return p.useFireCharge(r, clicked, face), true
	}
	if held.Name == itemname.FireworkRocket {
		p.useFireworkOn(r, clicked, click, held)
		return true, true
	}
	if held.Name == itemname.Brush {
		return p.useBrushOn(r, clicked, face), true
	}
	if held.Name == itemname.Shears {
		return p.useShearsOn(r, clicked, face), true
	}
	if spawnEggMob(held.Name) != "" {
		return p.useSpawnEgg(r, clicked, face, held), true
	}
	if held.Name == itemname.EnderEye {
		return p.useEnderEye(r, clicked), true
	}
	if held.Name == itemname.BoneMeal {
		return p.useBoneMeal(r, clicked, click, held), true
	}
	if _, ok := bucketLiquids[held.Name]; ok {
		return p.pourBucket(clicked, face, held), true
	}
	if held.Name == itemname.Bucket {
		return p.fillBucket(clicked), true
	}
	if held.Name == itemname.GlassBottle {
		return p.fillBottle(r, clicked, click), true
	}
	if b, ok := mobBucketItem(held.Name); ok {
		return p.pourMobBucket(clicked, face, held, b), true
	}
	if held.Name == itemname.PowderSnowBucket {
		return p.pourPowderSnow(clicked, face), true
	}
	if held.Name == itemname.EndCrystal {
		return p.placeEndCrystal(r, clicked), true
	}
	if held.Name == itemname.Painting {
		return p.placePainting(r, clicked, face), true
	}
	if held.Name == armorStandID {
		return p.placeArmorStand(r, clicked, face), true
	}
	if isCushionItem(held.Name) {
		return p.placeCushion(r, clicked, face, click, held), true
	}
	if isBedItem(held.Name) {
		return p.placeBed(r, clicked, face, held), true
	}
	if held.Name == itemname.Banner {
		return p.placeBanner(r, clicked, face, held), true
	}
	if isHangingSignName(held.Name) {
		return p.placeHangingSign(r, clicked, face, held), true
	}
	if isSignItem(held.Name) {
		return p.placeSign(r, clicked, face, held), true
	}
	if IsCartItem(held.Name) {
		return p.placeCart(r, clicked, held.Name), true
	}
	if IsBoatItem(held.Name) {
		return p.placeBoat(r, clicked, face, click, held), true
	}
	if held.Name == blockname.Scaffolding {
		return p.placeScaffolding(r, clicked, face, click, held), true
	}
	if used, ok := p.mergeSlab(r, clicked, face, held); ok {
		return used, true
	}
	return false, false
}

// placeHeld places the block item held: the target (the clicked block if it can be built
// over, else the side clicked), the check and the state. False if nothing was placed.
func (p *Player) placeHeld(r *world.Region, clicked cube.Pos, face int32, click mgl32.Vec3, held ItemStack) bool {
	block, ok := p.itemBlock(held)
	if !ok {
		return false
	}
	pl := &Placement{Player: p, Clicked: clicked, Face: face, ClickPos: click, Pos: clicked.Side(cube.Face(face)), Item: held, Block: block}
	if b, ok := r.Block(clicked, 0); ok && p.s.game.replaceable(p, r, clicked, b, block) {
		// BDS builds over the clicked block as if its top were clicked: the check, the
		// state and the event all see the face up, so a button in grass sits on the
		// block below whichever side was clicked.
		pl.Pos, pl.Face = clicked, int32(cube.FaceUp)
	}
	sys := p.s.game.sys
	if !sys.PlaceCheck(pl) {
		return false
	}
	state, ok := sys.PlaceState(pl)
	if !ok {
		return false
	}
	pl.Block = state
	if !sys.Place(pl) {
		return false
	}
	p.s.buildGolem(r, pl.Pos)
	p.placedSkull(r, pl)
	p.s.buildWither(r, pl.Pos)
	p.s.placedHive(r, pl)
	return true
}

// plantedBlocks is the block of each item named differently from what it places.
// Signs are not here: their block depends on the face clicked and their block
// entities are not built. Banners place in item_banner.go.
var plantedBlocks = map[string]string{
	itemname.Redstone:         blockname.RedstoneWire,
	itemname.Repeater:         blockname.UnpoweredRepeater,
	itemname.Comparator:       blockname.UnpoweredComparator,
	itemname.String:           blockname.TripWire,
	itemname.SugarCane:        blockname.Reeds,
	itemname.WheatSeeds:       blockname.Wheat,
	itemname.BeetrootSeeds:    blockname.Beetroot,
	itemname.Carrot:           blockname.Carrots,
	itemname.Potato:           blockname.Potatoes,
	itemname.MelonSeeds:       blockname.MelonStem,
	itemname.PumpkinSeeds:     blockname.PumpkinStem,
	itemname.TorchflowerSeeds: blockname.TorchflowerCrop,
	itemname.PitcherPod:       blockname.PitcherCrop,
	itemname.SweetBerries:     blockname.SweetBerryBush,
	itemname.GlowBerries:      blockname.CaveVines,
	itemname.CocoaBeans:       blockname.Cocoa,
}

// spawned notes an entity the player just placed: the region takes it in only when it runs
// the add, so until then the placing checks look for it with pendingIn.
func (p *Player) spawned(e *world.Entity) {
	if e != nil {
		p.spawnedPending = append(p.spawnedPending, pendingEntity{e: e, at: time.Now()})
	}
}

// pendingEntity is an entity a player placed and when. One left out of every region past
// pendingFor was added and has gone again, or was never added: it no longer counts.
type pendingEntity struct {
	e  *world.Entity
	at time.Time
}

// pendingFor is how long a placed entity may wait for its region before pendingIn drops it;
// the add runs within a tick.
const pendingFor = time.Second

// pendingIn reports an entity the player placed, not yet in its region, whose box
// overlaps lo to hi. box gives an entity's box and false for one the check does not
// count; nil takes EntityBox for every entity. BDS adds a placed entity at once,
// so its next placing check sees it; without this, the repeats a held click sends before
// the region runs the add would each place one more boat or cart on the same spot.
func (p *Player) pendingIn(lo, hi mgl32.Vec3, box func(e *world.Entity) (lo, hi mgl32.Vec3, ok bool)) bool {
	keep, hit, now := p.spawnedPending[:0], false, time.Now()
	for _, pe := range p.spawnedPending {
		e := pe.e
		if now.Sub(pe.at) > pendingFor || e.Region() != nil {
			continue
		}
		keep = append(keep, pe)
		var eLo, eHi mgl32.Vec3
		var ok bool
		if box != nil {
			eLo, eHi, ok = box(e)
		} else {
			eLo, eHi, _, ok = p.s.EntityBox(e)
		}
		if ok && shape.Overlaps(lo, hi, eLo, eHi) {
			hit = true
		}
	}
	clear(p.spawnedPending[len(keep):])
	p.spawnedPending = keep
	return hit
}

// itemBlock returns the block a block item places: its saved block state, else
// the default state of the block it plants or of the block with its name.
func (p *Player) itemBlock(s ItemStack) (uint32, bool) { return p.s.itemBlock(s) }

// itemBlock is Player.itemBlock for any holder of the stack.
func (h *Host) itemBlock(s ItemStack) (uint32, bool) {
	blocks := h.reg.Blocks
	if s.Block != nil {
		name, _ := s.Block[nbtkey.BlockName].(string)
		states, _ := s.Block[nbtkey.States].(map[string]any)
		if id, ok := blocks.StateID(name, states); ok {
			return id, true
		}
	}
	if name, ok := plantedBlocks[s.Name]; ok {
		return blocks.Block(name)
	}
	return blocks.Block(s.Name)
}

// replaceable reports whether placing block on b, at pos, replaces b: what b's
// behaviour says, else BDS's replaceable component (helix-data's list),
// except where BDS's own rule refuses the block placed (light blocks are
// not replaced by light blocks, full snow layers are not built over).
func (g *gameplay) replaceable(p *Player, r *world.Region, pos cube.Pos, b, block uint32) bool {
	return g.replaceableIn(p.s, r, pos, b, block)
}

// replaceableIn is replaceable with no player behind the placing (a mob's death effect).
func (g *gameplay) replaceableIn(s *Host, r *world.Region, pos cube.Pos, b, block uint32) bool {
	blocks := s.reg.Blocks
	name := blocks.Name(b)
	if rb, ok := g.blocks.Get()[name].(Replaceable); ok {
		return rb.Replaceable(b)
	}
	if flowerBeds[name] && !g.replaceables[name] {
		return flowerBedBuiltOver(blocks, b, block)
	}
	if name == blockname.SeaPickle {
		return seaPickleBuiltOver(blocks, b, block)
	}
	if isCandleBlock(name) {
		return candleBuiltOver(blocks, b, block)
	}
	if !g.replaceables[name] || g.notReplacedBy[name][blocks.Name(block)] {
		return false
	}
	if name == blockname.SnowLayer {
		return g.snowReplaceable(s, r, pos, b, block)
	}
	return true
}

// Snow layer states read by snowReplaceable.
const (
	snowHeightFilled = 7
)

// snowReplaceable matches BDS 1.26.60: unless a snow
// layer is placed, a block in the snow's second layer (a plant it covers) decides; otherwise
// only snow below its full height (8 layers, which looks like a snow block) is built over.
func (g *gameplay) snowReplaceable(s *Host, r *world.Region, pos cube.Pos, b, block uint32) bool {
	blocks := s.reg.Blocks
	if blocks.Name(block) != blockname.SnowLayer && r != nil {
		if covered, ok := r.Block(pos, 1); ok && blocks.Name(covered) != blockname.Air {
			return g.replaceableIn(s, r, pos, covered, block)
		}
	}
	h, _ := blocks.States(b)[statename.Height].(int32)
	return h < snowHeightFilled
}

// vanillaPlaceCheck is BDS's mayPlace as far as built: the target is in the
// dimension and loaded, can be built over, is in reach, and the placing
// player is not in the way.
func vanillaPlaceCheck(pl *Placement) bool {
	p := pl.Player
	r := p.entity.Region()
	if r == nil || !p.inReach(pl.Clicked) {
		return false
	}
	b, ok := r.Block(pl.Pos, 0)
	if !ok || !p.s.game.replaceable(p, r, pl.Pos, b, pl.Block) {
		return false
	}
	blocks := p.s.reg.Blocks
	if blockuse.IsDoor(blocks, pl.Block) && !blockuse.DoorFits(blocks, r, pl.Pos, p.s.attach.HoldsDoor, func(above uint32) bool {
		return p.s.game.replaceable(p, r, pl.Pos.Side(cube.FaceUp), above, pl.Block)
	}) {
		return false
	}
	if !p.s.attach.MayPlace(r, pl.Pos, pl.Block, cube.Face(pl.Face)) {
		return false
	}
	// BDS tests the state it would place, not the item's: a vine's sides come from the face
	// clicked, and only a block with a collision box can be in the player's way, so a torch
	// goes where it stands.
	state, ok := p.s.game.sys.PlaceState(pl)
	if !ok {
		return false
	}
	if f := p.s.farm; f != nil && !f.MayPlace(r, pl.Pos, state) {
		return false
	}
	return !p.inside(pl.Pos, state) && !p.s.obstructed(r, pl.Pos, state)
}

// BuildBlocker is an entity owner that keeps blocks from being placed where it is: BDS's
// actor flag that mayPlace reads (Actor), set by falling blocks.
type BuildBlocker interface {
	// BuildBox is its box, false if it does not block now.
	BuildBox() (lo, hi mgl32.Vec3, ok bool)
}

// obstructed reports whether an entity that blocks building is inside a collision box block
// would have at pos, as BDS's mayPlace checks before it places. Runs: owner of the region.
func (s *Host) obstructed(r *world.Region, pos cube.Pos, block uint32) bool {
	return s.obstructedIn(r, pos, block, nil)
}

// obstructedIn is obstructed with buf, when not nil, kept as the scratch list of entities.
func (s *Host) obstructedIn(r *world.Region, pos cube.Pos, block uint32, buf *[]*world.Entity) bool {
	props := s.reg.Blocks.Properties(block)
	boxes := props.CollisionAt(pos[0], pos[2])
	if len(boxes) == 0 {
		return false
	}
	bx, by, bz := float32(pos[0]), float32(pos[1]), float32(pos[2])
	var near []*world.Entity
	if buf != nil {
		near = r.AppendEntitiesIn((*buf)[:0], bx-1, bz-1, bx+2, bz+2)
		*buf = near
	} else {
		near = r.AppendEntitiesIn(nil, bx-1, bz-1, bx+2, bz+2)
	}
	for _, e := range near {
		bb, ok := e.Owner().(BuildBlocker)
		if !ok {
			continue
		}
		lo, hi, ok := bb.BuildBox()
		if !ok {
			continue
		}
		for _, b := range boxes {
			if hi[0] > bx+b[0] && lo[0] < bx+b[3] && hi[1] > by+b[1] && lo[1] < by+b[4] && hi[2] > bz+b[2] && lo[2] < bz+b[5] {
				return true
			}
		}
	}
	return false
}

// Player hitbox, from its position (posHeight above the feet): 0.6 wide, 1.8 tall.
const (
	playerHalfWidth = 0.3
	playerHeight    = 1.8
)

// inside reports whether the player's box overlaps the collision boxes block
// would have at pos.
func (p *Player) inside(pos cube.Pos, block uint32) bool {
	e := p.entity.Position()
	minX, maxX := e[0]-playerHalfWidth, e[0]+playerHalfWidth
	minY := e[1] - posHeight
	maxY := minY + playerHeight
	minZ, maxZ := e[2]-playerHalfWidth, e[2]+playerHalfWidth
	bx, by, bz := float32(pos[0]), float32(pos[1]), float32(pos[2])
	props := p.s.reg.Blocks.Properties(block)
	for _, b := range props.CollisionAt(pos[0], pos[2]) {
		if maxX > bx+b[0] && minX < bx+b[3] && maxY > by+b[1] && minY < by+b[4] && maxZ > bz+b[2] && minZ < bz+b[5] {
			return true
		}
	}
	return false
}

// vanillaPlace is BDS's BlockItem placing after the checks: the BlockPlace
// event, the block set, the place sound (LevelSoundEvent "place" with the
// block, at its centre, to everyone near, the placer too), and one item used
// up outside creative.
func vanillaPlace(pl *Placement) bool {
	p := pl.Player
	r := p.entity.Region()
	if r == nil {
		return false
	}
	pl.Block = p.s.connections.Connected(r, pl.Pos, pl.Block)
	g := p.s.game
	if g.placeEv.Has() {
		e := BlockPlaceEvent{Player: p, Pos: pl.Pos, Block: pl.Block}
		g.placeEv.fire(&e)
		if e.Cancelled() {
			return false
		}
		pl.Block = e.Block
	}
	blocks := p.s.reg.Blocks
	if f := p.s.falling; f != nil && f.Kind(pl.Block) == fall.Snow {
		// As BDS, the same rule landing snow runs:
		// layers add to snow already there up to a full block, the rest goes on top.
		if !f.Land(r, pl.Pos, pl.Block) {
			return false
		}
	} else if blockuse.IsDoor(blocks, pl.Block) {
		if !blockuse.PlaceDoor(blocks, r, pl.Pos, pl.Block) {
			return false
		}
	} else {
		if !r.SetBlock(pl.Pos, 0, pl.Block) {
			return false
		}
		if c := p.s.chestAt(r, pl.Pos); c != nil && c.shulker {
			c.placedFrom(r, pl)
		} else if dp, ok := DecoratedPotAt(r, pl.Pos); ok {
			dp.placedFrom(pl)
		} else {
			p.s.placeBlockData(r, pl)
		}
		r.UpdateNeighbours(pl.Pos)
	}
	playSound(r, pl.Pos, p.s.blockSound(packet.SoundEventPlace, blockCenter(pl.Pos), pl.Block), nil)
	p.s.postBlockGameEvent(r, gameEventBlockPlace, pl.Pos, p, pl.Block, true)
	if p.s.reg.Blocks.Name(pl.Block) == blockname.RespawnAnchor {
		p.anchorPlaced(r, pl.Pos)
	}
	if !p.creative() {
		p.useHeld()
	}
	return true
}

// useHeld takes one item from the held stack and tells the client.
func (p *Player) useHeld() {
	inv := &p.inventory
	s := &inv.main[inv.held]
	if s.Count > 0 {
		s.Count--
	}
	if s.Count == 0 {
		*s = ItemStack{}
	}
	p.sendHeld()
	p.sendEquipment()
	p.flush()
}

// resendPlace sends the clicked block and its neighbour back to the player
// after a placing that did not happen, so its client drops what it
// predicted.
func (p *Player) resendPlace(clicked cube.Pos, face int32) {
	r := p.entity.Region()
	if r == nil {
		return
	}
	for _, at := range [...]cube.Pos{clicked, clicked.Side(cube.Face(face))} {
		p.sendBlock(r, at)
	}
	p.flush()
}

// selectUsed applies item use's slot, as BDS selects the slot the client
// names, and checks the client thinks it holds the item the server has there.
// What is used is the server's stack either way; a client that names another
// item gets its slot back.
func (p *Player) selectUsed(d *protocol.UseItemTransactionData) bool {
	return p.selectSlot(d.HotBarSlot, d.HeldItem.Stack.NetworkID)
}

// selectSlot applies the slot a client names and compares the item it thinks it
// holds with the server's.
func (p *Player) selectSlot(slot, networkID int32) bool {
	if slot < 0 || slot >= hotbarSize {
		return false
	}
	if !p.chooseSlot(uint8(slot)) { //nolint:gosec // checked above
		return false
	}
	p.sendEquipment()
	held := p.inventory.Held()
	if held.Empty() {
		return networkID == 0
	}
	t, ok := p.s.reg.Items.ByName(held.Name)
	return ok && int32(t.ID) == networkID
}
