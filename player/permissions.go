package player

import (
	"errors"
	"strings"
	"time"

	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix/server/ops"
)

// AbilitySet is a set of the abilities a permission level decides, a bit for each of
// AbilityBuild to AbilityTeleport: what a player of the custom level may do. The zero set
// allows nothing.
type AbilitySet uint8

// permissionAbilities is how many abilities a permission level decides: AbilityBuild to
// AbilityTeleport, the first ones.
const permissionAbilities = AbilityTeleport + 1

// NewAbilitySet is the set of the abilities given. Those a permission level does not decide
// (flying, speeds and so on) are left out. Runs: anywhere.
func NewAbilitySet(abilities ...Ability) AbilitySet {
	var s AbilitySet
	for _, ab := range abilities {
		s = s.With(ab, true)
	}
	return s
}

// Has reports whether the set allows ab. Runs: anywhere.
func (s AbilitySet) Has(ab Ability) bool { return ab < permissionAbilities && s&(1<<ab) != 0 }

// With is the set with ab allowed or not; an ability no permission level decides changes
// nothing. Runs: anywhere.
func (s AbilitySet) With(ab Ability, on bool) AbilitySet {
	switch {
	case ab >= permissionAbilities:
		return s
	case on:
		return s | 1<<ab
	}
	return s &^ (1 << ab)
}

// permissionSet is what the base layer allows of the abilities a permission level decides.
func (a *Abilities) permissionSet() AbilitySet {
	var s AbilitySet
	for ab := range permissionAbilities {
		s = s.With(ab, a.layers[AbilityLayerBase][ab].flag)
	}
	return s
}

// setCustom makes the level custom with the abilities in set, and the command level that
// comes with them.
func (a *Abilities) setCustom(set AbilitySet) {
	a.Permission = PermissionCustom
	for ab := range permissionAbilities {
		a.SetFlag(AbilityLayerBase, ab, set.Has(ab))
	}
	a.CommandPermission = a.commandLevel()
}

// commandLevel is the command level the permission level and abilities give: none without
// AbilityOperatorCommands, else game directors, or the level the player has when it is higher.
func (a *Abilities) commandLevel() uint8 {
	if !a.permissionSet().Has(AbilityOperatorCommands) {
		return CommandPermissionAny
	}
	return max(a.CommandPermission, CommandPermissionGameDirectors)
}

// Permission is the player's permission level: PermissionVisitor, PermissionMember,
// PermissionOperator or PermissionCustom. Runs: the player's region.
func (p *Player) Permission() uint8 { return p.abilities.Permission }

// PermissionAbilities is what the player's permission level lets it do, whichever level it
// has; for PermissionCustom it is the player's own set. Runs: the player's region.
func (p *Player) PermissionAbilities() AbilitySet { return p.abilities.permissionSet() }

// PermissionChangeEvent fires before a player's permission level or custom abilities change:
// a request from the player permission screen, /op, /deop, SetPermission, GivePermission or
// SetCustomAbilities. Cancelled, nothing changes. It does not fire for what the operator list
// decides: a player joining, or a changed permissions.json. Runs: the region of Player.
type PermissionChangeEvent struct {
	Cancellable
	// Player is the player whose permissions change.
	Player *Player
	// By is the player who asked for it in the permission screen, nil for the server, a command
	// or a plugin. It may be on another region: only what runs anywhere may be called on it.
	By *Player
	// Old and New are the levels before and after, equal when only the custom abilities change.
	Old, New uint8
	// Abilities is what the player may do afterwards.
	Abilities AbilitySet
}

// OnPermissionChange listens to players' permissions about to change.
func OnPermissionChange(s *Setup, fn func(e *PermissionChangeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.permissionChangeEv, fn, p, opts...)
}

// SetPermission sets the player's permission level (PermissionVisitor, Member, Operator
// or Custom) and the command level that comes with it, as BDS does, and sends the player
// its new abilities and the commands it may now run. Custom gives back the last custom
// abilities the player had while online, or keeps its abilities when it had none. A player left
// below the operators' command level loses its debug views, which only operators may turn on
// (/debug). Fires PermissionChangeEvent first, and PermissionEvent when the level changed.
// False says a listener refused it or the level does not exist. The level is not written to
// the operator list (GivePermission does that), so an operator or custom player made this way
// is a member again when it rejoins. Runs: the player's region.
func (p *Player) SetPermission(level uint8) bool {
	if level > PermissionCustom {
		return false
	}
	return p.changePermission(permissionRequest{level: level, last: true}, nil)
}

// SetCustomAbilities gives the player the custom permission level with the abilities in set,
// as SetPermission does otherwise. False says a listener refused it. Runs: the player's
// region.
func (p *Player) SetCustomAbilities(set AbilitySet) bool {
	return p.changePermission(permissionRequest{level: PermissionCustom, set: set}, nil)
}

// GivePermission is SetPermission that also keeps the level in the server's operator list
// (permissions.json), so that the player has it when it rejoins; a custom player's abilities
// are in its own saved data. Only a player Xbox Live vouched for is written, and only in
// online mode. Runs: the player's region.
func (p *Player) GivePermission(level uint8) bool {
	if !p.SetPermission(level) {
		return false
	}
	p.keepPermission()
	return true
}

// changePermission does what req, asked for by by, wants of the player, unless a listener
// refuses it, and tells everyone. Runs: the player's region.
func (p *Player) changePermission(req permissionRequest, by *Player) bool {
	next := p.abilities
	req.apply(&next)
	old, set := p.abilities.Permission, next.permissionSet()
	g := p.s.game
	if g != nil && g.permissionChangeEv.Has() && (old != next.Permission || set != p.abilities.permissionSet()) {
		e := PermissionChangeEvent{Player: p, By: by, Old: old, New: next.Permission, Abilities: set}
		if g.permissionChangeEv.fire(&e); e.Cancelled() {
			return false
		}
	}
	p.applyPermission(req)
	return true
}

// applyPermission changes the player's level and abilities by req and tells everyone.
func (p *Player) applyPermission(req permissionRequest) {
	old := p.abilities.Permission
	req.apply(&p.abilities)
	if p.abilities.CommandPermission < CommandPermissionGameDirectors {
		p.StopDebugViews()
	}
	abilities := &packet.UpdateAbilities{AbilityData: p.abilities.Data(p.uniqueID)}
	p.send(abilities, p.commandsPacket())
	p.flush()
	p.broadcast(abilities)
	if g := p.s.game; g != nil && old != req.level && g.permissionEv.Has() {
		e := PermissionEvent{Player: p, Old: old, New: req.level}
		g.permissionEv.fire(&e)
	}
}

// keepPermission writes the player's level to the operator list. A member needs no entry, its
// level is in its saved data, unless new players are operators: then it gets one. Runs: the player's region.
func (p *Player) keepPermission() {
	list := p.s.operators
	if list == nil {
		return
	}
	trusted := list.Trusted() && p.Authenticated() && p.XUID() != ""
	var err error
	if level := p.abilities.Permission; level == PermissionMember && p.s.DefaultPermission() != PermissionOperator {
		if trusted {
			_, err = list.Remove(p.XUID())
		}
		_, byName := list.Remove(p.Name()) // An entry not bound to an XUID yet.
		err = errors.Join(err, byName)
	} else if trusted {
		err = list.Add(ops.Entry{Name: strings.TrimSpace(p.Name()), XUID: p.XUID(), Level: ops.Level(level)})
	}
	if err != nil {
		p.s.log.Error("Cannot save the operator list", "name", p.name, "err", err)
	}
}

// mayChangePermissions reports whether the player may change anybody's permissions, its own
// included: it has the operator commands ability, as BDS asks. Never what a packet claims.
// Runs: the player's region.
func (p *Player) mayChangePermissions() bool { return p.abilities.Flag(AbilityOperatorCommands) }

// permissionRequest is a change of a player's permissions.
type permissionRequest struct {
	// level is the permission level asked for.
	level uint8
	// set is the abilities asked for with the custom level.
	set AbilitySet
	// last asks for the last custom abilities instead of set.
	last bool
}

// readPermissionRequest checks that pk asks for a level that exists. Flags of abilities no
// permission level decides are ignored, as BDS does, so they never give anything.
func readPermissionRequest(pk *packet.RequestPermissions) (permissionRequest, bool) {
	if pk.PermissionLevel < 0 || pk.PermissionLevel > PermissionCustom {
		return permissionRequest{}, false
	}
	set := AbilitySet(pk.RequestedPermissions & (1<<permissionAbilities - 1)) //nolint:gosec // eight bits left
	return permissionRequest{level: uint8(pk.PermissionLevel), set: set}, true
}

// apply changes a by the request.
func (r permissionRequest) apply(a *Abilities) {
	a.SetPermission(r.level)
	if r.level == PermissionCustom && !r.last {
		a.setCustom(r.set)
	}
}

// defaultPermissionsID is the unique ID the permission screen gives instead of a player's to
// change the level of players joining for the first time.
const defaultPermissionsID = -1

// DefaultPermission is the permission level of players joining for the first time:
// PermissionVisitor, PermissionMember or PermissionOperator. Runs: anywhere.
func (h *Host) DefaultPermission() uint8 { return uint8(h.defaultLevel.Load()) } //nolint:gosec // a permission level

// SetDefaultPermission sets the permission level of players joining for the first time until
// the server stops; the server's settings decide it again at the next start. False says it is not
// PermissionVisitor, PermissionMember or PermissionOperator. Players who joined before keep
// their level. Runs: anywhere.
func (h *Host) SetDefaultPermission(level uint8) bool {
	if level > PermissionOperator {
		return false
	}
	h.defaultLevel.Store(uint32(level))
	return true
}

// handleRequestPermissions answers the player permission screen as BDS does: a target that is
// not online is ignored, then the sender's own right is checked, then the target gets the
// level, everyone is told and the operator list keeps it. A request that is refused changes
// nothing, and the sender is shown what the target really has. Each request costs a command
// credit (see commandCreditMax). defaultPermissionsID as the target changes the level of new
// players instead, which the sender gets no answer to, as BDS. Runs: the sender's region.
func handleRequestPermissions(p *Player, pk *packet.RequestPermissions) {
	if !p.spendCommand(time.Now()) {
		return
	}
	def := pk.EntityUniqueID == defaultPermissionsID
	target := p.s.onlineByUniqueID(pk.EntityUniqueID)
	if target == nil && !def {
		return
	}
	req, ok := readPermissionRequest(pk)
	if ok = ok && p.mayChangePermissions(); !ok {
		p.s.log.Debug("Permission request refused", "name", p.name, "target", pk.EntityUniqueID, "level", pk.PermissionLevel, "flags", pk.RequestedPermissions)
	}
	if def {
		if old := p.s.DefaultPermission(); ok && old != req.level && p.s.SetDefaultPermission(req.level) {
			if req.level == PermissionOperator {
				p.s.loseAchievements(p)
			}
			p.s.log.Info("Permission level of new players changed until the server stops", "by", p.name, "level", ops.Level(req.level))
		}
		return
	}
	if target == p {
		p.answerPermissions(p, req, ok)
		return
	}
	target.Run(func(t *Player) { t.answerPermissions(p, req, ok) })
}

// answerPermissions does what by asked for p, when it is allowed, or shows by what p has.
// Runs: p's region.
func (p *Player) answerPermissions(by *Player, req permissionRequest, allowed bool) {
	old := p.abilities
	if allowed && p.changePermission(req, by) {
		if req.level == PermissionOperator && old != p.abilities {
			p.s.loseAchievements(by)
		}
		p.keepPermission()
		return
	}
	by.sendNow(&packet.UpdateAbilities{AbilityData: p.abilities.Data(p.uniqueID)})
}

// onlineByUniqueID is the online player with the unique ID id, nil for none. Runs: anywhere.
func (h *Host) onlineByUniqueID(id int64) *Player {
	for _, p := range h.Online() {
		if p.uniqueID == id {
			return p
		}
	}
	return nil
}
