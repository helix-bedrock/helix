package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/game/gameevent"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/particle"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// The events clients are told music by.
const (
	levelEventQueueMusic     = 1900
	levelEventPlayMusic      = 1901
	levelEventStopMusic      = 1902
	levelEventSetMusicVolume = 1903
)

// The fields of the music events.
const (
	musicFadeTag   = "fadeSeconds"
	musicRepeatTag = "repeatMode"
	musicTrackTag  = "trackName"
	musicVolumeTag = "volume"
)

// Music is a track clients play as music, over the game's own.
type Music struct {
	// Track is the track's name in the clients' music definitions, such as "music.game".
	Track string
	// Volume is from 0.01 to 1, FadeSeconds how long the music before it takes to fade out.
	Volume, FadeSeconds float32
	// Loop plays the track again and again.
	Loop bool
}

// PlayMusic plays a track to every player online, now. Runs: anywhere.
func (h *Host) PlayMusic(m Music) { h.sendMusic(levelEventPlayMusic, m.tags()) }

// QueueMusic plays a track to every player online once the one playing ends. Runs: anywhere.
func (h *Host) QueueMusic(m Music) { h.sendMusic(levelEventQueueMusic, m.tags()) }

// StopMusic ends the music PlayMusic and QueueMusic started. Runs: anywhere.
func (h *Host) StopMusic(fadeSeconds float32) {
	h.sendMusic(levelEventStopMusic, map[string]any{musicFadeTag: fadeSeconds})
}

// SetMusicVolume changes how loud the music PlayMusic and QueueMusic started is, 0 to 1. Runs:
// anywhere.
func (h *Host) SetMusicVolume(volume float32) {
	h.sendMusic(levelEventSetMusicVolume, map[string]any{musicVolumeTag: volume})
}

// tags is the track as clients are told it.
func (m Music) tags() map[string]any {
	repeat := uint8(0)
	if m.Loop {
		repeat = 1
	}
	return map[string]any{musicFadeTag: m.FadeSeconds, musicRepeatTag: repeat, musicTrackTag: m.Track, musicVolumeTag: m.Volume}
}

// sendMusic tells every player online a music event.
func (h *Host) sendMusic(event int32, tags map[string]any) {
	if pk := particle.Generic(event, tags); pk != nil {
		h.Broadcast(pk)
	}
}

// PlaySound plays the sound name (a sound event of the resource packs' sound_definitions,
// such as "random.levelup") to the player alone, heard as coming from pos. Volume and pitch
// are 1 for the sound as recorded. Region.PlaySound plays one to everyone near. Runs: the
// player's region.
func (p *Player) PlaySound(name string, pos mgl32.Vec3, volume, pitch float32) {
	p.send(world.SoundPacket(name, pos, volume, pitch))
	p.flush()
}

// StopSound stops the sound name for the player, wherever it plays. Runs: the player's
// region.
func (p *Player) StopSound(name string) {
	p.send(&packet.StopSound{SoundName: name})
	p.flush()
}

// StopAllSounds stops every sound the player hears. Runs: the player's region.
func (p *Player) StopAllSounds() {
	p.send(&packet.StopSound{StopAll: true})
	p.flush()
}

// soundEvent is a sound played in the world, BDS's LevelSoundEvent. It is the one place
// that packet is written, so a protocol change to it is made here.
type soundEvent struct {
	// name is the sound, a packet.SoundEvent constant.
	name string
	pos  mgl32.Vec3
	// extra is the sound's data: a block's network hash for block sounds, -1 for none.
	extra int32
	// entity is the type of the entity making it, "" for none.
	entity string
	// actor is the unique ID of the entity making it, 0 for none. BDS 1.26.60 sets it on
	// every mob sound (packet capture), and the client needs it to play a mob's own sound,
	// such as a horse's mad sound.
	actor int64
	// baby is set for a sound a baby mob makes.
	baby bool
}

// packet is the sound as the client gets it.
func (s soundEvent) packet() *packet.LevelSoundEvent {
	return &packet.LevelSoundEvent{SoundType: s.name, Position: s.pos, ExtraData: s.extra, EntityType: s.entity, EntityUniqueID: s.actor, BabyMob: s.baby}
}

// handleLevelSoundEvent is a sound the client says it made, such as a sweet berry bush
// rustling as the player moves through it. BDS 1.26.60's handler (through
// with no player left out) plays whatever is sent, where it says, to every player
// near it, the sender too; the client waits for that copy instead of playing these itself.
//
// Helix goes past BDS here (lead's decision, 2026-11-10): a client could fake any sound,
// anywhere, as often as it likes, so the packet is only a request. Only sounds the server's
// own state confirms are played, at the player's position, never the client's, with the
// server's own data, at most once a tick each; anything else is dropped. Runs: the player's
// region.
func handleLevelSoundEvent(p *Player, pk *packet.LevelSoundEvent) {
	if p.entity == nil || p.dead() {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	var s soundEvent
	switch pk.SoundType {
	case packet.SoundEventSweetBerryBushHurt:
		// The bush scratching: only while the server finds the player in a grown bush.
		if !p.move.inBerry || p.move.soundTick == p.entity.Tick() {
			return
		}
		s = soundEvent{name: pk.SoundType, pos: p.entity.Position(), extra: -1}
		p.move.soundTick = p.entity.Tick()
	default:
		p.s.log.Debug("client sound dropped", "player", p.name, "sound", pk.SoundType)
		return
	}
	playSound(r, p.eyeBlock(), s, nil)
}

// playSound plays s to every player near at, except the one given. Runs: owner of the
// region.
func playSound(r *world.Region, at cube.Pos, s soundEvent, except *world.Viewer) {
	r.Broadcast(at, s.packet(), except)
}

// blockSound is a sound a block makes, carrying the block as BDS sends it.
func (s *Host) blockSound(name string, pos mgl32.Vec3, block uint32) soundEvent {
	return soundEvent{name: name, pos: pos, extra: int32(s.reg.Blocks.Hash(block))} //nolint:gosec // hashes are sent as int32
}

// blockCenter is the middle of the block at pos, where most block sounds play.
func blockCenter(pos cube.Pos) mgl32.Vec3 { return blockVec(pos).Add(mgl32.Vec3{0.5, 0.5, 0.5}) }

// by is the sound made by an entity of the given type.
func (s soundEvent) by(entity string) soundEvent {
	s.entity = entity
	return s
}

// waterSounds plays the sounds of the player's body meeting water, matching BDS: the splash
// when it first gets in the water, and the underwater enter and exit sounds when its head
// goes under or comes out. Getting the feet out of the water makes no sound, and neither does
// getting into lava, which only posts the splash game event. A spectator, or a player riding anything, makes none.
// All play at the middle of its box to everyone near, the player too. Runs: the player's
// region.
func (p *Player) waterSounds(r *world.Region, was, now mob.Wet) {
	if p.vehicle != nil || p.mode() == GameModeSpectator {
		return
	}
	at := p.bodyCenter()
	if now.Water && !was.Water {
		playSound(r, world.BlockAt(at), soundEvent{name: packet.SoundEventSplash, pos: at, extra: mob.SplashData(p.move.velocity[0], p.move.velocity[1], p.move.velocity[2]), entity: entityname.Player}, nil)
		p.s.postGameEvent(r, gameevent.Splash, at, p, 0, false)
	}
	var name string
	switch mob.MeetLiquid(was, now) {
	case mob.LiquidLavaIn:
		p.s.postGameEvent(r, gameevent.Splash, at, p, 0, false)
		return
	case mob.LiquidHeadIn:
		name = packet.SoundEventAmbientUnderwaterEnter
	case mob.LiquidHeadOut:
		name = packet.SoundEventAmbientUnderwaterExit
	default:
		return
	}
	playSound(r, world.BlockAt(at), soundEvent{name: name, pos: at, extra: -1}.by(entityname.Player), nil)
}

// waterEntry is whether a dropped item, primed TNT, a falling block or a vehicle is in water. Those
// splash as mobs do when they get into it, as measured on BDS 1.26.70, where arrows, snowballs and
// experience orbs do not. Mobs and players keep their own (mob.Wet).
type waterEntry struct {
	// in is whether the last look found it in water, and looked whether there was one: what appears
	// under water, new or loaded, makes no splash.
	in, looked bool
}

// look takes whether e, with its middle at at and moving at vel, is in water now, and makes the splash
// when it has just got in: the sound and the game event. Runs: e's region, after its move.
func (w *waterEntry) look(s *Host, e *world.Entity, now bool, at, vel mgl32.Vec3) {
	quiet := w.in || !w.looked
	w.in, w.looked = now, true
	r := e.Region()
	if quiet || !now || r == nil {
		return
	}
	playSound(r, world.BlockAt(at), soundEvent{name: packet.SoundEventSplash, pos: at, extra: mob.SplashData(vel[0], vel[1], vel[2]), entity: entityTypeID(e.Owner())}, nil)
	s.postGameEvent(r, gameevent.Splash, at, nil, 0, false)
}

// bodyInWater reports whether a body with the box lo to hi counts as in water: the box is made smaller
// first, as a mob's is. A dropped item is in water with its whole box (touchesWater).
func (s *Host) bodyInWater(r *world.Region, lo, hi mgl32.Vec3) bool {
	b := physics.Body{Box: physics.Box{Min: path.Vec3{X: lo[0], Y: lo[1], Z: lo[2]}, Max: path.Vec3{X: hi[0], Y: hi[1], Z: hi[2]}}}
	_, box := b.LiquidBoxes()
	return s.touchesWater(r, mgl32.Vec3{box.Min.X, box.Min.Y, box.Min.Z}, mgl32.Vec3{box.Max.X, box.Max.Y, box.Max.Z})
}

// touchesWater reports whether the box lo to hi reaches into a block with water, however high it stands.
func (s *Host) touchesWater(r *world.Region, lo, hi mgl32.Vec3) bool {
	from, to := world.BlockAt(lo), world.BlockAt(hi)
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				pos := cube.Pos{x, y, z}
				if k, _ := liquid.MaterialAt(s.reg.Blocks, r, pos); k == registry.MaterialWater || s.inWater(r, blockCenter(pos)) {
					return true
				}
			}
		}
	}
	return false
}
