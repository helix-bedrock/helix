package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
)

// DeathEvent fires when a player's health reached 0, before it drops its items and its death
// is told. It cannot be cancelled: a HitEvent stops the hurt itself, and a totem saves the
// player before it dies. Runs: the player's region.
type DeathEvent struct {
	Player *Player
	// Source is what killed the player.
	Source DamageSource
	// Message is the death message, BDS's translation key for the cause, and Params its
	// parameters: the player's name, then the killer's. It is shown on the player's death
	// screen and, with the showdeathmessages game rule, to everyone. An empty Message shows
	// none, and the death screen only says the player died.
	Message string
	Params  []string
	// KeepInventory keeps the player's items, as the keepinventory game rule does, which it
	// starts as.
	KeepInventory bool
}

// OnDeath listens to players dying.
func OnDeath(s *Setup, fn func(e *DeathEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.deathEv, fn, p, opts...)
}

// RespawnEvent fires when a dead player presses respawn, before its client is told where it
// comes back to life: vanilla brings it back beside its respawn anchor or its bed, or around
// the world spawn. Set Location to bring it back somewhere else. Runs: the player's region.
type RespawnEvent struct {
	Player *Player
	// Location is where the player comes back, its feet, facing Rotation; in another dimension
	// it goes there once alive, as through a portal. With no Dimension, as it starts, the player
	// comes back where vanilla brings it.
	Location world.Location
}

// OnRespawn listens to players respawning.
func OnRespawn(s *Setup, fn func(e *RespawnEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.respawnEv, fn, p, opts...)
}

// GameModeEvent fires before a player's game mode changes (SetGameMode, /gamemode).
// Cancelled, the game mode stays; Mode may be changed to give another. Runs: the player's
// region.
type GameModeEvent struct {
	Cancellable
	Player *Player
	// Mode is the game mode the player gets: GameModeSurvival, GameModeCreative and so on.
	Mode int32
}

// OnGameMode listens to players' game modes changing.
func OnGameMode(s *Setup, fn func(e *GameModeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.gameModeEv, fn, p, opts...)
}

// deathChoice is what a player's death does, as the DeathEvent left it.
type deathChoice struct {
	// set says the choice was made for this death.
	set     bool
	message string
	params  []string
	keep    bool
}

// decideDeath settles what the player's death does: BDS's message for the cause and the
// keepinventory game rule, then what DeathEvent listeners made of them. The Die system reads
// it (deathChoice).
func (p *Player) decideDeath(src DamageSource) {
	key, params := deathText(p, src)
	d := deathChoice{set: true, message: key, params: params, keep: p.s.rules().KeepInventory}
	if ev := &p.s.game.deathEv; ev.Has() {
		e := DeathEvent{Player: p, Source: src, Message: key, Params: params, KeepInventory: d.keep}
		ev.fire(&e)
		d.message, d.params, d.keep = e.Message, e.Params, e.KeepInventory
	}
	p.dying = d
}

// deathChoice is what the player's death does: what decideDeath settled, or vanilla's for src
// when it was not called. It is taken, so the next death decides again.
func (p *Player) deathChoice(src DamageSource) deathChoice {
	d := p.dying
	p.dying = deathChoice{}
	if !d.set {
		key, params := deathText(p, src)
		d = deathChoice{set: true, message: key, params: params, keep: p.s.rules().KeepInventory}
	}
	return d
}

// deathText is BDS's death message for the player killed by src: its translation key and its
// parameters. A projectile nobody shot, and one its shooter hit itself with, is itself the
// killer.
func deathText(p *Player, src DamageSource) (string, []string) {
	if src.Projectile != "" && (src.Attacker == p || src.Attacker == nil && src.Name == "") {
		src = DamageSource{Cause: src.Cause, Name: actorLocName(src.Projectile)}
	}
	key, params := deathMessage(src, p.move.fall), []string{p.name}
	switch {
	case src.Attacker != nil:
		params = append(params, src.Attacker.name)
	case src.Name != "":
		params = append(params, src.Name)
	}
	if item := deathWeapon(p, src); item != "" {
		key, params = key+".item", append(params, item)
	}
	return key, params
}

// decideRespawn fires the RespawnEvent of a player who pressed respawn and keeps where a
// listener set for setRespawn and respawnSet.
func (p *Player) decideRespawn() {
	p.respawnAt = world.Location{}
	if ev := &p.s.game.respawnEv; ev.Has() {
		e := RespawnEvent{Player: p}
		ev.fire(&e)
		p.respawnAt = e.Location
	}
}

// setRespawn is the eye position the client is told it comes back at, given vanilla's: the place
// a listener set in the player's dimension, or where the player is for one in another, which it
// goes to once alive.
func (p *Player) setRespawn(vanilla mgl32.Vec3) mgl32.Vec3 {
	switch l := p.respawnAt; l.Dimension {
	case nil:
		return vanilla
	case p.dim:
		return positionAt(l.Position)
	}
	return p.entity.Position()
}

// respawnSet brings the player back to life where decideRespawn kept, facing its way: there
// at once in its own dimension, else alive where it is and then across. It reports false when
// no listener set a place, and vanilla's respawn goes on.
func (p *Player) respawnSet() bool {
	l := p.respawnAt
	p.respawnAt = world.Location{}
	if l.Dimension == nil {
		return false
	}
	eyes := positionAt(l.Position)
	if l.Dimension == p.dim {
		p.s.game.sys.Respawn(p, eyes)
		p.teleportFeet(l.Position, l.Rotation)
		return true
	}
	p.s.game.sys.Respawn(p, p.entity.Position())
	p.changeDimension(&dimMove{to: l.Dimension, eyes: eyes, rot: l.Rotation, respawn: true, arrive: func(*world.Region) bool {
		p.teleportFeet(l.Position, l.Rotation)
		return true
	}})
	return true
}
