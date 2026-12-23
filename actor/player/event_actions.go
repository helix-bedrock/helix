package player

import (
	"net"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// LoginEvent fires when a player logs in, before it joins: who it is was checked (vouched for
// by Xbox Live in online mode), it is not online already and the server has room. Cancelled,
// the player is refused and shown Message, or the game's kicked screen when Message is empty.
// A player logging in is nowhere yet, so scoped listeners never hear it. Runs: the login's own
// goroutine, beside other logins: a listener must be safe to run at once with itself.
type LoginEvent struct {
	Cancellable
	// Name, XUID and UUID are who logs in; XUID is empty when Xbox Live did not vouch for it.
	Name, XUID string
	UUID       uuid.UUID
	// Address is where the player connects from.
	Address net.Addr
	// Authenticated says Xbox Live vouched for who it is.
	Authenticated bool
	// Locale, DeviceModel, ClientVersion, DeviceOS and Protocol are what its client says about
	// itself: its language ("en_US"), its device, the game's version and its protocol number.
	Locale, DeviceModel, ClientVersion string
	DeviceOS                           protocol.DeviceOS
	Protocol                           int32
	// Message is shown to a player refused.
	Message string
}

// OnLogin listens to players logging in.
func OnLogin(s *Setup, fn func(e *LoginEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.loginEv, fn, p, opts...)
}

// Login fires the LoginEvent of a login and reports whether a listener refused it, with the
// message to show. The server calls it as a login step. Runs: anywhere.
func (h *Host) Login(lg *network.Login) (refused bool, message string) {
	ev := &h.game.loginEv
	if !ev.Has() {
		return false, ""
	}
	id, _ := uuid.Parse(lg.Identity.Identity)
	e := LoginEvent{
		Name: lg.Identity.DisplayName, XUID: lg.Identity.XUID, UUID: id, Address: lg.RemoteAddr(), Authenticated: lg.Authenticated,
		Locale: lg.Client.LanguageCode, DeviceModel: lg.Client.DeviceModel, ClientVersion: lg.Client.GameVersion,
		DeviceOS: lg.Client.DeviceOS, Protocol: lg.Protocol,
	}
	ev.fire(&e)
	return e.Cancelled(), e.Message
}

// KickEvent fires when the player is kicked with Kick (by a plugin or a command), before it
// leaves; a server shutting down kicks no one this way. Cancelled, the player stays. Message
// may be changed. Runs: the player's region.
type KickEvent struct {
	Cancellable
	Player  *Player
	Message string
}

// OnKick listens to players being kicked.
func OnKick(s *Setup, fn func(e *KickEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.kickEv, fn, p, opts...)
}

// kick fires the KickEvent and disconnects the player unless a listener kept it. Runs: the
// player's region.
func (p *Player) kick(message string) {
	e := KickEvent{Player: p, Message: message}
	p.s.game.kickEv.fire(&e)
	if !e.Cancelled() {
		p.disconnect(e.Message)
	}
}

// CommandEvent fires when a player sends a command, before it runs. Cancelled, it does not
// run and the player is told nothing; Line may be changed to run another. Runs: the player's
// region.
type CommandEvent struct {
	Cancellable
	Player *Player
	// Line is the command as the player typed it, with its slash.
	Line string
}

// OnCommand listens to players' commands.
func OnCommand(s *Setup, fn func(e *CommandEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.commandEv, fn, p, opts...)
}

// HeldSlotEvent fires when a player picks another hotbar slot to hold. Cancelled, it keeps the
// one it had, and its client is told. SetHeldSlot fires none. Runs: the player's region.
type HeldSlotEvent struct {
	Cancellable
	Player *Player
	// From and To are the hotbar slots, 0 to 8.
	From, To int
}

// OnHeldSlot listens to players changing the hotbar slot they hold.
func OnHeldSlot(s *Setup, fn func(e *HeldSlotEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.heldSlotEv, fn, p, opts...)
}

// HeldSlot is the hotbar slot the player holds, 0 to 8. Runs: the player's region.
func (p *Player) HeldSlot() int { return int(p.inventory.held) }

// SetHeldSlot makes the player hold the hotbar slot slot, 0 to 8, and tells its client and
// those who see it; false for another slot. Runs: the player's region.
func (p *Player) SetHeldSlot(slot int) bool {
	if slot < 0 || slot >= hotbarSize {
		return false
	}
	p.noteHeld(uint8(slot))        //nolint:gosec // checked above
	p.inventory.held = uint8(slot) //nolint:gosec // checked above
	p.sendHotBar()
	p.sendEquipment()
	p.flush()
	return true
}

// sendHotBar tells the client which hotbar slot it holds.
func (p *Player) sendHotBar() {
	p.send(&packet.PlayerHotBar{SelectedHotBarSlot: uint32(p.inventory.held), WindowID: protocol.WindowIDInventory, SelectHotBarSlot: true})
}

// chooseSlot makes the player hold the hotbar slot its client chose, firing the
// HeldSlotEvent; false if a listener kept the old one (or moved it elsewhere), and the client
// was told the slot it holds.
func (p *Player) chooseSlot(slot uint8) bool {
	inv := &p.inventory
	from := inv.held
	if slot == from {
		return true
	}
	if ev := &p.s.game.heldSlotEv; ev.Has() {
		e := HeldSlotEvent{Player: p, From: int(from), To: int(slot)}
		ev.fire(&e)
		if e.Cancelled() || inv.held != from {
			p.sendHotBar()
			return false
		}
	}
	p.noteHeld(slot)
	inv.held = slot
	return true
}

// ItemPickupEvent fires when a player is about to pick up an item it touches and has room
// for. Cancelled, the item stays where it is, and the event fires again the next tick the
// player touches it. Runs: the player's region.
type ItemPickupEvent struct {
	Cancellable
	Player *Player
	Item   *ItemActor
}

// OnItemPickup listens to players picking up items.
func OnItemPickup(s *Setup, fn func(e *ItemPickupEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.pickupEv, fn, p, opts...)
}

// AttackEvent fires when a player attacks an entity it can reach (a player, a mob, a boat...),
// before the hit. Cancelled, nothing is hit. Runs: the player's region.
type AttackEvent struct {
	Cancellable
	Player *Player
	Target *world.Entity
}

// OnAttack listens to players attacking entities.
func OnAttack(s *Setup, fn func(e *AttackEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.attackEv, fn, p, opts...)
}

// EntityInteractEvent fires when a player uses an entity (feeding it, riding it, a name
// tag...), before anything happens. Cancelled, nothing does. Runs: the player's region.
type EntityInteractEvent struct {
	Cancellable
	Player *Player
	Entity *world.Entity
	// At is where on the entity the player clicked, from the entity's position.
	At mgl32.Vec3
}

// OnEntityInteract listens to players using entities.
func OnEntityInteract(s *Setup, fn func(e *EntityInteractEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.interactEv, fn, p, opts...)
}

// useOnEntityAllowed fires the AttackEvent or the EntityInteractEvent of a use on an entity:
// false if a listener cancelled it.
func (p *Player) useOnEntityAllowed(d *protocol.UseItemOnEntityTransactionData) bool {
	g := p.s.game
	switch d.ActionType {
	case protocol.UseItemOnEntityActionAttack:
		if !g.attackEv.Has() {
			return true
		}
		target := p.entityNear(d.TargetEntityRuntimeID)
		if target == nil {
			return true
		}
		e := AttackEvent{Player: p, Target: target}
		g.attackEv.fire(&e)
		return !e.Cancelled()
	case protocol.UseItemOnEntityActionInteract:
		if !g.interactEv.Has() {
			return true
		}
		target := p.entityNear(d.TargetEntityRuntimeID)
		if target == nil {
			return true
		}
		e := EntityInteractEvent{Player: p, Entity: target, At: d.ClickedPosition}
		g.interactEv.fire(&e)
		return !e.Cancelled()
	}
	return true
}

// entityNear finds an entity near the player, in its own region, by its runtime ID.
func (p *Player) entityNear(id uint64) *world.Entity {
	r := p.entity.Region()
	if r == nil {
		return nil
	}
	pos := p.entity.Position()
	p.touching = r.AppendEntitiesIn(p.touching[:0], pos[0]-attackScan, pos[2]-attackScan, pos[0]+attackScan, pos[2]+attackScan)
	for _, e := range p.touching {
		if e.RuntimeID() == id {
			return e
		}
	}
	return nil
}

// SwingEvent fires when a player swings its arm. Cancelled, those who see it are not shown
// the swing (its own client still is). Runs: the player's region.
type SwingEvent struct {
	Cancellable
	Player *Player
}

// OnSwing listens to players swinging their arms.
func OnSwing(s *Setup, fn func(e *SwingEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.swingEv, fn, p, opts...)
}

// BedResult is whether a player may lie down in a bed, and why not.
type BedResult int

// The bed results, as vanilla tells the player.
const (
	// BedOK lets the player lie down.
	BedOK BedResult = iota
	// BedTooFar: the bed is out of reach ("Bed is too far away").
	BedTooFar
	// BedObstructed: there is no room to get up from it ("Bed is obstructed").
	BedObstructed
	// BedNotNow: it is day and clear ("You can only sleep at night or during thunderstorms").
	BedNotNow
	// BedNotSafe: a monster is near ("You may not rest now, there are monsters nearby").
	BedNotSafe
)

// bedResults are the answers of startSleep for each BedResult.
var bedResults = [...]int{BedOK: sleepOK, BedTooFar: sleepTooFar, BedObstructed: sleepObstructed, BedNotNow: sleepNotNow, BedNotSafe: sleepNotSafe}

// BedEnterEvent fires when a player uses a bed to sleep in it, after vanilla's checks, whether
// they pass or not. A player already asleep, dead or in a bed under water without
// water breathing is refused before it. Cancelled, the player stays up and is told nothing.
// Runs: the player's region.
type BedEnterEvent struct {
	Cancellable
	Player *Player
	// Bed is the bed's head.
	Bed cube.Pos
	// Result is what vanilla decided. A listener may change it: BedOK lets the player lie down
	// anyway (in the day, from afar...), another result refuses it with that result's message.
	// A player let in where vanilla refused it for distance or room keeps its spawn point.
	Result BedResult
}

// OnBedEnter listens to players lying down in beds.
func OnBedEnter(s *Setup, fn func(e *BedEnterEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.bedEnterEv, fn, p, opts...)
}

// bedEnter fires the BedEnterEvent of a player trying the bed at head with vanilla's answer
// res; it returns the answer listeners give, sleepOther when one cancelled it.
func (p *Player) bedEnter(head cube.Pos, res int) int {
	ev := &p.s.game.bedEnterEv
	if !ev.Has() {
		return res
	}
	e := BedEnterEvent{Player: p, Bed: head}
	for r, code := range bedResults {
		if code == res {
			e.Result = BedResult(r)
		}
	}
	ev.fire(&e)
	if e.Cancelled() || e.Result < 0 || int(e.Result) >= len(bedResults) {
		return sleepOther
	}
	return bedResults[e.Result]
}

// BedLeaveEvent fires when a player gets up from a bed: woken by the morning, getting up
// itself, or made to (StopSleeping, the bed broken, dying, leaving). Runs: the player's region.
type BedLeaveEvent struct {
	Player *Player
	// Bed is the bed's head.
	Bed cube.Pos
	// Morning says the night was slept through.
	Morning bool
}

// OnBedLeave listens to players getting up from beds.
func OnBedLeave(s *Setup, fn func(e *BedLeaveEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.bedLeaveEv, fn, p, opts...)
}
