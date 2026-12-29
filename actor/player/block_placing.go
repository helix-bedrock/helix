package player

import (
	"slices"

	"github.com/helix-bedrock/helix/game/item"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/block/place"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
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

// vanillaPlaceState is the state a block is placed in: a block behaviour's rule first, else the rules
// of block/place.
func vanillaPlaceState(pl *Placement) (uint32, bool) {
	p := pl.Player
	name := p.s.reg.Blocks.Name(pl.Block)
	r := p.entity.Region()
	if f := p.s.farm; f != nil && r != nil && pl.Item.Name == blockname.Bamboo {
		if sapling, ok := f.BambooPlacement(r, pl.Pos); ok {
			return sapling, true
		}
	}
	if s, ok := p.s.game.blocks.Get()[name].(PlacementStater); ok {
		return s.PlacementState(pl)
	}
	if k, ok := pileOf(name); ok && !k.lands {
		return k.place(pl)
	}
	if isDripstone(name) {
		return dripstoneState(pl, name)
	}
	if r == nil {
		return pl.Block, true
	}
	by := place.Placer{Pos: p.entity.Position(), Feet: p.feet()[1], Height: playerHeight, Yaw: p.entity.Rotation().Yaw}
	return p.s.place.State(r, by, place.Click{Pos: pl.Pos, Face: cube.Face(pl.Face), Point: pl.ClickPos}, pl.Block), true
}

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
		if held := p.inventory.Held(); first && (throwable(held.Name) != "" || p.s.game.itemUses[held.Name].drawn) {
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

// mayUseBlockItem is BDS's check before an item is used on a block, for the block items
// some players may not place: a command or structure block only by an operator who
// builds instantly and may run commands, a world builder's block only by an operator in
// creative, who is told otherwise.
func (p *Player) mayUseBlockItem(held ItemStack) bool {
	block, ok := p.itemBlock(held)
	if !ok {
		return true
	}
	blocks := p.s.reg.Blocks
	a := &p.abilities
	if attach.Operator.Of(blocks, block) && (!a.Flag(AbilityInstantBuild) || a.CommandPermission == CommandPermissionAny || !a.Flag(AbilityOperatorCommands)) {
		return false
	}
	if attach.WorldBuilder.Of(blocks, block) && !p.worldBuilder() {
		p.MessageTranslated(messagekey.ItemWorldbuilderBlockFailed)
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
	if snapping.Of(blocks, block) {
		return true
	}
	name := blocks.Name(block)
	return blockfamily.GlassPane.Has(name) || blockfamily.Bars.Has(name)
}

// snapping are the families of blocks a held click keeps placing along; panes and bars do too,
// but have no family of their own.
const snapping = attach.Stairs | attach.Slab | attach.Button | attach.FenceOrWall | attach.WorldBuilder

// usesBlockSneaking reports whether held still uses the clicked block while the player
// sneaks, as BDS has it: an item tagged as an axe, a hoe or a shovel, shears and honeycomb.
// So a sneaking player still strips a log, tills dirt, makes a path, shears a hive and
// waxes copper.
func (p *Player) usesBlockSneaking(held ItemStack) bool {
	return p.s.game.itemUses[held.Name].sneaking || p.s.axe(held.Name) || p.holdsHoe(held) || p.holdsTagged(held, tagShovel)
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

// useSpecialOn runs the use on a block of an item that is not simply placed: the item's own
// (vanillaItemUses), or its family's: spawn eggs, entities placed as items, signs and beds. ok is false
// if held has no such use; used is whether it did something.
func (p *Player) useSpecialOn(r *world.Region, clicked cube.Pos, face int32, click mgl32.Vec3, held ItemStack) (used, ok bool) {
	if use := p.s.game.itemUses[held.Name].onBlock; use != nil {
		return use(p, &itemUseOn{r: r, clicked: clicked, face: face, click: click, held: held}), true
	}
	if spawnEggMob(held.Name) != "" {
		return p.useSpawnEgg(r, clicked, face, held), true
	}
	if b, ok := mobBucketItem(held.Name); ok {
		return p.pourMobBucket(clicked, face, held, b), true
	}
	if isCushionItem(held.Name) {
		return p.placeCushion(r, clicked, face, click, held), true
	}
	if isBedItem(held.Name) {
		return p.placeBed(r, clicked, face, held), true
	}
	if blockfamily.HangingSign.Has(held.Name) {
		return p.placeHangingSign(r, clicked, face, held), true
	}
	if _, ok := p.s.game.signs.placed[held.Name]; ok {
		return p.placeSign(r, clicked, face, held), true
	}
	if IsCartItem(held.Name) {
		return p.placeCart(r, clicked, held.Name), true
	}
	if IsBoatItem(held.Name) {
		return p.placeBoat(r, clicked, face, click, held), true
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
	if name, ok := item.PlantedBlocks[s.Name]; ok {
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
	k, stacks := pileOf(name)
	if stacks && !g.replaceables[name] {
		return blocks.Name(block) == name && k.room(blocks, b)
	}
	if !g.replaceables[name] || g.notReplacedBy[name][blocks.Name(block)] {
		return false
	}
	if !stacks || !k.lands {
		return true
	}
	// Snow, matching BDS 1.26.60: unless more of it is placed, a block in its second layer (a
	// plant it covers) decides; otherwise only snow below its full height (8 layers, which looks
	// like a snow block) is built over.
	if blocks.Name(block) != name && r != nil {
		if covered, ok := r.Block(pos, 1); ok && blocks.Name(covered) != blockname.Air {
			return g.replaceableIn(s, r, pos, covered, block)
		}
	}
	return k.room(blocks, b)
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

// inside reports whether the player's box overlaps the collision boxes block
// would have at pos.
func (p *Player) inside(pos cube.Pos, block uint32) bool {
	lo, hi := p.bodyBox()
	bx, by, bz := float32(pos[0]), float32(pos[1]), float32(pos[2])
	props := p.s.reg.Blocks.Properties(block)
	for _, b := range props.CollisionAt(pos[0], pos[2]) {
		if hi[0] > bx+b[0] && lo[0] < bx+b[3] && hi[1] > by+b[1] && lo[1] < by+b[4] && hi[2] > bz+b[2] && lo[2] < bz+b[5] {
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
	// As measured on BDS the sound names the item's own block, not the way it was turned.
	sounding := pl.Block
	if own, ok := p.itemBlock(pl.Item); ok && blocks.Name(own) == blocks.Name(pl.Block) {
		sounding = own
	}
	playSound(r, pl.Pos, p.s.blockSound(packet.SoundEventPlace, blockCenter(pl.Pos), sounding), nil)
	p.s.postBlockGameEvent(r, gameevent.BlockPlace, pl.Pos, p, pl.Block, true)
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
