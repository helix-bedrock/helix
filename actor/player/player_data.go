package player

import (
	"math"
	"net"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/login"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// What a plugin reads and changes about a player, by the names plugins know from other
// servers. The live state (place, movement, abilities, numbers) belongs to the player's
// region: read it there, or read State from anywhere. What the client said at login is
// fixed and may be read anywhere. Methods fire no events, so a listener may call them.

// Position is where the player's feet are, (0, 0, 0) while it is not in the world. Runs:
// the player's region; elsewhere, State().Position.
func (p *Player) Position() mgl32.Vec3 {
	if p.entity == nil {
		return mgl32.Vec3{}
	}
	return p.feet()
}

// Rotation is the way the player faces. Runs: the player's region; elsewhere,
// State().Rotation.
func (p *Player) Rotation() world.Rotation {
	if p.entity == nil {
		return world.Rotation{}
	}
	return p.entity.Rotation()
}

// Location is the player's dimension, feet and rotation. Runs: the player's region;
// elsewhere, State().Location().
func (p *Player) Location() world.Location {
	return world.Location{Dimension: p.dim, Position: p.Position(), Rotation: p.Rotation()}
}

// EyeLocation is Location at the player's eyes. Runs: the player's region.
func (p *Player) EyeLocation() world.Location {
	return world.Location{Dimension: p.dim, Position: p.EyePosition(), Rotation: p.Rotation()}
}

// BlockPos is the block the player's feet are in. Runs: the player's region.
func (p *Player) BlockPos() cube.Pos { return world.BlockAt(p.Position()) }

// Direction is the unit vector the player looks along. Runs: the player's region.
func (p *Player) Direction() mgl32.Vec3 { return p.Rotation().Direction() }

// Facing is the horizontal direction the player faces, as blocks it places take it. Runs:
// the player's region.
func (p *Player) Facing() direction.Cardinal { return direction.FromYaw(p.Rotation().Yaw) }

// Location is the dimension, feet and rotation the state was taken at; no dimension before
// the player was in the world. Runs: anywhere.
func (s PlayerState) Location() world.Location {
	l := world.Location{Position: s.Position, Rotation: s.Rotation}
	if s.Region != nil {
		l.Dimension = s.Region.Dimension()
	}
	return l
}

// GameMode is the game mode the player plays in: GameModeSurvival, GameModeCreative,
// GameModeAdventure or GameModeSpectator. A player set to GameModeDefault plays in the
// world's game mode, which is what this returns for it. Runs: the player's region;
// elsewhere, State().GameMode (as set, GameModeDefault included).
func (p *Player) GameMode() int32 {
	if p.gameMode == GameModeDefault {
		return p.s.level.GameMode
	}
	return p.gameMode
}

// OnGround reports whether the server found the player standing on something at its last
// movement. Runs: the player's region.
func (p *Player) OnGround() bool { return p.move.onGround }

// InWater reports whether the server found the player in water at its last movement. Rain
// does not count; Wet counts it. Runs: the player's region.
func (p *Player) InWater() bool { return p.move.inWater }

// Climbing reports whether the server found the player on a ladder, vine or other
// climbable block at its last movement. Runs: the player's region.
func (p *Player) Climbing() bool { return p.move.climbing }

// Sneaking reports whether the player sneaks. Runs: the player's region.
func (p *Player) Sneaking() bool { return p.Moving(MoveSneaking) }

// Sprinting reports whether the player sprints. Runs: the player's region.
func (p *Player) Sprinting() bool { return p.Moving(MoveSprinting) }

// Swimming reports whether the player swims. Runs: the player's region.
func (p *Player) Swimming() bool { return p.Moving(MoveSwimming) }

// Crawling reports whether the player crawls. Runs: the player's region.
func (p *Player) Crawling() bool { return p.Moving(MoveCrawling) }

// SetRotation turns the player to rot where it stands: the client gets a teleport to its
// own place, which stops its motion; its fall distance is kept, and no TeleportEvent fires.
// It reports false while the player is not in the world or is changing dimension. Runs: the
// player's region.
func (p *Player) SetRotation(rot world.Rotation) bool {
	if p.entity == nil || p.moving != nil {
		return false
	}
	fall := p.move.fall
	p.teleportFeet(p.feet(), rot)
	p.move.fall = fall
	return true
}

// LookAt turns the player's eyes to pos where it stands, as SetRotation does. Runs: the
// player's region.
func (p *Player) LookAt(pos mgl32.Vec3) bool {
	if p.entity == nil {
		return false
	}
	return p.SetRotation(lookRotation(p.entity.Position(), pos))
}

// lookRotation is the rotation that looks from from to to, its head turned the same way.
func lookRotation(from, to mgl32.Vec3) world.Rotation {
	d := to.Sub(from)
	flat := mgl32.Vec2{d[0], d[2]}.Len()
	yaw := mgl32.RadToDeg(float32(math.Atan2(float64(-d[0]), float64(d[2]))))
	pitch := mgl32.RadToDeg(float32(math.Atan2(float64(-d[1]), float64(flat))))
	return world.Rotation{Pitch: pitch, Yaw: yaw, HeadYaw: yaw}
}

// radians is an angle in degrees turned to radians.
func radians(deg float64) float64 { return direction.Radians(deg) }

// degrees is an angle in radians turned to degrees.
func degrees(rad float64) float64 { return direction.Degrees(rad) }

// bearing is the yaw in degrees (0 south, 90 west) that looks along dx, dz, from -270 to 90.
func bearing(dx, dz float64) float32 { return float32(degrees(math.Atan2(dz, dx))) - 90 }

// AllowFlight reports whether the player may fly. Runs: the player's region.
func (p *Player) AllowFlight() bool { return p.abilities.Flag(AbilityMayFly) }

// SetAllowFlight lets the player fly or not, as creative does; a player that may no longer
// fly stops flying. A game mode change sets it again from the mode. Runs: the player's
// region.
func (p *Player) SetAllowFlight(on bool) {
	p.abilities.SetFlag(AbilityLayerBase, AbilityMayFly, on)
	if !on {
		p.abilities.SetFlag(AbilityLayerBase, AbilityFlying, false)
	}
	p.sendAbilities()
}

// SetFlying starts or stops the player flying. A player that may not fly (AllowFlight) is
// not started, and false is returned. Runs: the player's region.
func (p *Player) SetFlying(on bool) bool {
	if on && !p.AllowFlight() {
		return false
	}
	p.abilities.SetFlag(AbilityLayerBase, AbilityFlying, on)
	p.sendAbilities()
	return true
}

// FlySpeed is how fast the player flies, 0.05 by default. Runs: the player's region.
func (p *Player) FlySpeed() float32 { return p.abilities.Speed(AbilityFlySpeed) }

// SetFlySpeed sets how fast the player flies (0.05 is the default; at least 0). Runs: the
// player's region.
func (p *Player) SetFlySpeed(v float32) {
	p.abilities.SetSpeed(AbilityLayerBase, AbilityFlySpeed, max(v, 0))
	p.sendAbilities()
}

// sendAbilities tells the player and those who see it the player's abilities.
func (p *Player) sendAbilities() {
	abilities := &packet.UpdateAbilities{AbilityData: p.abilities.Data(p.uniqueID)}
	p.send(abilities)
	p.flush()
	p.broadcast(abilities)
}

// MovementSpeed is the player's movement speed attribute, 0.1 by default, with what
// effects such as Speed and Slowness make of it. Runs: the player's region.
func (p *Player) MovementSpeed() float32 { return p.attributes.get(attrMovement) }

// SetMovementSpeed sets the player's base movement speed (0.1 by default; at least 0),
// which effects still change; it is saved with the player. Runs: the player's region.
func (p *Player) SetMovementSpeed(v float32) {
	v = max(v, 0)
	if p.attributes[attrMovement].SetBase(v) && p.entity != nil {
		p.send(&packet.UpdateAttributes{EntityRuntimeID: p.runtimeID, Attributes: []protocol.Attribute{p.attributes.entry(attrMovement)}, Tick: p.entity.Tick()})
	}
}

// MaxHealth is the most health the player can have: TuneMaxHealth (20 by default) and what
// Health Boost adds. Runs: the player's region.
func (p *Player) MaxHealth() float32 { return p.attributes.maximum(attrHealth) }

// SetMaxHealth sets the most health the player can have before effects (at least 1), as
// its own TuneMaxHealth, until the player leaves; health above it is taken away. Runs: the
// player's region.
func (p *Player) SetMaxHealth(v float32) {
	if !p.SetTuning(TuneMaxHealth, max(v, 1)) {
		return
	}
	if p.entity != nil {
		p.tickMaxes()
	}
}

// Absorption is the player's absorption health, taken before its health. Runs: the
// player's region.
func (p *Player) Absorption() float32 { return p.attributes.get(attrAbsorption) }

// SetAbsorption sets the player's absorption health (0 to 16). Runs: the player's region.
func (p *Player) SetAbsorption(v float32) { p.setAttributes(attrAbsorption, v) }

// TotalExperience is all the experience the player's level and progress stand for, by the
// experience each level asks, at most math.MaxInt32: the levels past about 21,800 stand for
// more than an int32 holds. Runs: the player's region.
func (p *Player) TotalExperience() int32 {
	level := p.Level()
	var total int64
	for l := range level {
		total += int64(xpForLevel(l))
	}
	// Rounded: progress is a float32 share of the level, so 9 of 21 reads back as 8.99999.
	total += int64(math.Round(float64(p.ExperienceProgress() * float32(xpForLevel(level)))))
	return int32(min(total, math.MaxInt32))
}

// SetTotalExperience sets the player's level and progress to stand for total experience
// (at least 0). Runs: the player's region.
func (p *Player) SetTotalExperience(total int32) {
	total = max(total, 0)
	var level int32
	for total >= xpForLevel(level) && level < maxLevel {
		total -= xpForLevel(level)
		level++
	}
	p.SetLevel(level, float32(total)/float32(xpForLevel(level)))
}

// maxLevel is the most the level attribute holds.
const maxLevel = 24791

// client is what the player's client said at login, the zero value without a connection.
func (p *Player) client() login.ClientData {
	if p.conn == nil {
		return login.ClientData{}
	}
	return p.conn.Client()
}

// Ping is the connection's measured round trip, 0 if it measures none. Runs: anywhere.
func (p *Player) Ping() time.Duration {
	if p.conn == nil {
		return 0
	}
	return p.conn.Latency()
}

// Locale is the language the player's game is set to, such as "en_US". Runs: anywhere.
func (p *Player) Locale() string { return p.client().LanguageCode }

// DeviceOS is the kind of device the player plays on. Runs: anywhere.
func (p *Player) DeviceOS() protocol.DeviceOS { return p.client().DeviceOS }

// DeviceModel is the device model the client reports, empty on some devices. Runs:
// anywhere.
func (p *Player) DeviceModel() string { return p.client().DeviceModel }

// ClientVersion is the game version the client reports, such as "1.26.60". Runs: anywhere.
func (p *Player) ClientVersion() string { return p.client().GameVersion }

// Protocol is the protocol version the client joined with. Runs: anywhere.
func (p *Player) Protocol() int32 {
	if p.conn == nil {
		return 0
	}
	return p.conn.Protocol()
}

// Address is the address the player's connection comes from, nil without one. Runs:
// anywhere.
func (p *Player) Address() net.Addr {
	if p.conn == nil {
		return nil
	}
	return p.conn.RemoteAddr()
}

// Kick disconnects the player, showing it message (BDS's kicked screen when empty). The
// player leaves as any player whose connection closes: it is saved and the others are told.
// With KickEvent listeners, the kick waits for the player's next tick, where they hear it.
// Runs: anywhere.
func (p *Player) Kick(message string) {
	if p.conn == nil {
		return
	}
	if p.s.game.kickEv.Has() && p.Run(func(p *Player) { p.kick(message) }) {
		return
	}
	p.disconnect(message)
}

// disconnect closes the player's connection, showing it message.
func (p *Player) disconnect(message string) {
	if err := p.conn.Disconnect(packet.DisconnectReasonKicked, message); err != nil && !isClosed(err) {
		p.s.log.Debug("kick player", "name", p.name, "err", err)
	}
}

// Transfer sends the player to another server at address (a host name or IP) and port; its
// client leaves this one and joins that. Runs: anywhere.
func (p *Player) Transfer(address string, port uint16) bool {
	return p.sendNow(&packet.Transfer{Address: address, Port: port})
}

// SpawnParticle shows the particle effect name (a particle package name, or a resource
// pack's) at pos to this player alone. Runs: anywhere.
func (p *Player) SpawnParticle(name string, pos mgl32.Vec3) {
	p.send(world.ParticlePacket(p.particleDim(), name, pos))
}

// SpawnParticles shows this player alone count of the particle effect name around pos, each
// moved by up to spread on every axis, either way, by chance. Runs: anywhere.
func (p *Player) SpawnParticles(name string, pos mgl32.Vec3, count int, spread mgl32.Vec3) {
	d := p.particleDim()
	for range count {
		p.send(world.ParticlePacket(d, name, pos.Add(world.SpreadOffset(spread))))
	}
}

// particleDim is the dimension the player was in at the end of its last tick.
func (p *Player) particleDim() *world.Dimension {
	if r := p.State().Region; r != nil {
		return r.Dimension()
	}
	return nil
}
