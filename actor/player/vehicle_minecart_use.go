package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// use is a player using the cart: sit in it, open it, or light it.
func (m *Minecart) use(p *Player) {
	switch {
	case m.spec.rides:
		mount(m, p)
	case m.chest != nil:
		p.openCart(m)
	case m.spec.tnt:
		// BDS 1.26.70 neither wears the flint and steel nor uses the fire charge up.
		if r := m.entity.Region(); r != nil && lightsCart(p.inventory.Held()) && m.light(cartTNTFuse) {
			pos := world.BlockAt(m.entity.Position())
			playSound(r, pos, soundEvent{name: packet.SoundEventIgnite, pos: blockCenter(pos), extra: -1}, nil)
		}
	}
}

// cartRideRules is the rideable component of entities/minecart.json.
func cartRideRules() *ride.Rules {
	return &ride.Rules{
		SeatCount: 1, CrouchingSkipInteract: true, PullIn: true,
		Seats: []ride.Seat{{Position: mgl32.Vec3{0, cartSeatY, 0}}},
	}
}

// riders, rideEntity, rideFrame and rideMoved make the cart a vehicle.
func (m *Minecart) riders() *ride.Vehicle { return m.seats }

func (m *Minecart) rideEntity() *world.Entity { return m.entity }

func (m *Minecart) rideMoved() mgl32.Vec3 { return m.moved }

func (m *Minecart) rideTop() float32 {
	return m.entity.Position()[1] - vehicle.CartOffset + vehicle.CartHeight
}

// settleRiders lets go of riders who have left, died or gone away.
func (m *Minecart) settleRiders() {
	if m.seats != nil {
		settleRiders(m)
	}
}

// openCart opens the cart's slots for the player, as BDS's container component opens
// its window: refused without the ability, for one who is dead or
// has a window open, and for a cart that is gone. The window names the block the cart is in
// and the cart.
func (p *Player) openCart(m *Minecart) {
	r := p.entity.Region()
	w := &p.window
	if r == nil || w.open || m.gone || m.chest == nil || p.dead() || !p.abilities.Flag(AbilityOpenContainers) || m.entity.Region() != r {
		return
	}
	m.unpackLoot(p)
	o := windowOpening{
		kind: m.chest.Kind(), window: m.spec.opens, pos: world.BlockAt(m.entity.Position()), entity: m.entity.UniqueID(),
		inv: m.chest.Inventory(r), cart: m,
	}
	if !p.mayOpen(r, &o) {
		return
	}
	p.showWindow(r, &o)
	m.chest.addViewer(r, p)
}

// windowChest is the chest the player has open, whatever holds it. Nil if it is gone. A cart
// also counts as gone once it is not in this region, unloaded or handed on: another core owns
// its slots then, and the items in memory may already be saved, so taking them would make
// more.
func (p *Player) windowChest(r *world.Region) *Chest {
	if m := p.window.cart; m != nil {
		if m.gone || m.entity.Region() != r {
			return nil
		}
		return m.chest
	}
	if b := p.window.boat; b != nil {
		if b.gone || b.entity.Region() != r {
			return nil
		}
		return b.chest
	}
	return p.s.chestAt(r, p.window.pos)
}

// dropGoneViewers lets go of those who have the cart open but are in no region with it, who
// cannot do so themselves.
func (m *Minecart) dropGoneViewers(r *world.Region) {
	if m.chest == nil || len(m.chest.viewers) == 0 {
		return
	}
	for _, v := range slices.Clone(m.chest.viewers) {
		if v.entity == nil || v.entity.Region() != r {
			m.chest.removeViewer(r, v)
		}
	}
}

// cartNear finds a minecart near the player by its runtime ID.
func (p *Player) cartNear(id uint64) *Minecart {
	r := p.entity.Region()
	if r == nil {
		return nil
	}
	pos := p.entity.Position()
	p.touching = r.AppendEntitiesIn(p.touching[:0], pos[0]-attackScan, pos[2]-attackScan, pos[0]+attackScan, pos[2]+attackScan)
	for _, e := range p.touching {
		if e.RuntimeID() != id {
			continue
		}
		if m, ok := e.Owner().(*Minecart); ok && !m.gone {
			return m
		}
	}
	return nil
}

// cartInReach finds a minecart close enough for the player to use, by its runtime ID.
func (p *Player) cartInReach(id uint64) *Minecart {
	m := p.cartNear(id)
	if m == nil || p.entity.Position().Sub(m.entity.Position()).Len() > cartReach {
		return nil
	}
	return m
}

// useOnCart is a use on actor transaction aimed at a minecart. False if it was not.
func (p *Player) useOnCart(d *protocol.UseItemOnEntityTransactionData) bool {
	m := p.cartNear(d.TargetEntityRuntimeID)
	if m == nil {
		return false
	}
	pos := p.entity.Position()
	if pos.Sub(m.entity.Position()).Len() > cartReach {
		return true
	}
	if d.ActionType == protocol.UseItemOnEntityActionInteract {
		m.use(p)
		return true
	}
	if d.ActionType == protocol.UseItemOnEntityActionAttack {
		if r := p.entity.Region(); r != nil {
			held := p.inventory.Held()
			damage := p.attributes.get(attrAttackDamage) + p.Tuning(TuneAttackDamage)
			if !held.Empty() {
				damage += float32(p.s.game.combat.damage[held.Name])
			}
			m.Hurt(r, damage, p)
		}
	}
	return true
}

// placeCart matches BDS: on a rail with nothing else in the way, in the
// middle of its block. The use counts either way.
func (p *Player) placeCart(r *world.Region, clicked cube.Pos, id string) bool {
	if !p.s.vehicles().IsRail(r, clicked) || !p.inReach(clicked) {
		return false
	}
	lo := blockVec(clicked)
	hi := lo.Add(mgl32.Vec3{1, 1, 1})
	p.touching = r.AppendEntitiesIn(p.touching[:0], lo[0]-cartScan, lo[2]-cartScan, hi[0]+cartScan, hi[2]+cartScan)
	for _, e := range p.touching {
		if m, ok := e.Owner().(*Minecart); ok && !m.gone {
			mLo, mHi := vehicle.CartBox(e.Position())
			if shape.Overlaps(lo, hi, mLo, mHi) {
				return true
			}
		}
	}
	if p.pendingIn(lo, hi, pendingCartBox) {
		return true
	}
	if m := p.s.SpawnMinecart(r.Dimension(), id, lo.Add(mgl32.Vec3{0.5, 0.5, 0.5})); m != nil {
		p.spawned(m.entity)
	}
	if !p.creative() {
		p.useHeld()
	}
	return true
}

// pendingCartBox is a minecart's box for pendingIn; other entities do not count.
func pendingCartBox(e *world.Entity) (lo, hi mgl32.Vec3, ok bool) {
	if _, ok = e.Owner().(*Minecart); ok {
		lo, hi = vehicle.CartBox(e.Position())
	}
	return lo, hi, ok
}

// dispenseCart matches BDS: a rail in front, or a rail under an empty
// block in front. False throws the item out as any other.
func (s *Host) dispenseCart(r *world.Region, front cube.Pos, dir mgl32.Vec3, id string) bool {
	y := float32(front[1])
	if !s.vehicles().IsRail(r, front) {
		b, ok := r.Block(front, 0)
		if !ok || b != s.reg.Blocks.Air() || !s.vehicles().IsRail(r, front.Side(cube.FaceDown)) {
			return false
		}
		y--
	}
	s.SpawnMinecart(r.Dimension(), id, mgl32.Vec3{
		float32(front[0]) + 0.5 + dir[0]*cartDispenseOut, y + 0.5, float32(front[2]) + 0.5 + dir[2]*cartDispenseOut,
	})
	return true
}

// CartBox says whether an entity is a minecart and what a comparator reads of it, -1 if
// it holds no items. Runs: owner of the entity's region.
func (s *Host) CartBox(e *world.Entity) (int32, bool) {
	m, ok := e.Owner().(*Minecart)
	if !ok || m.gone {
		return 0, false
	}
	if m.chest == nil {
		return -1, true
	}
	r := e.Region()
	if r == nil {
		return -1, true
	}
	return m.chest.ComparatorSignal(r, cube.Pos{}), true
}

// cartsAt calls fn for every cart and boat with slots whose box overlaps the block at pos, as
// BDS's hoppers see containers in the block's space, and stops when fn says so.
func (s *Host) cartsAt(r *world.Region, pos cube.Pos, skip *Chest, fn func(c *Chest) bool) bool {
	return s.cartsIn(r, blockVec(pos), skip, fn)
}

// cartsIn is cartsAt for the space one block wide whose lowest corner is lo.
func (s *Host) cartsIn(r *world.Region, lo mgl32.Vec3, skip *Chest, fn func(c *Chest) bool) bool {
	hi := lo.Add(mgl32.Vec3{1, 1, 1})
	var buf [16]*world.Entity
	for _, e := range r.AppendEntitiesIn(buf[:0], lo[0]-1, lo[2]-1, hi[0]+1, hi[2]+1) {
		if b, ok := e.Owner().(*Boat); ok && b.chest != nil && !b.gone {
			if bLo, bHi := vehicle.BoatBox(e.Position()); shape.Overlaps(lo, hi, bLo, bHi) && fn(b.chest) {
				return true
			}
			continue
		}
		m, ok := e.Owner().(*Minecart)
		if !ok || m.gone || m.chest == nil || m.chest == skip {
			continue
		}
		mLo, mHi := vehicle.CartBox(e.Position())
		if !shape.Overlaps(lo, hi, mLo, mHi) {
			continue
		}
		m.unpackLoot(nil)
		if fn(m.chest) {
			return true
		}
	}
	return false
}
