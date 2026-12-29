package player

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"sync"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/conn"
	"github.com/helix-bedrock/protocol/packet"
)

// removeWait is how long a leaving player waits for its region to take the
// entity out before it is saved anyway from the last known state.
const removeWait = 5 * time.Second

// play runs the player's whole stay: it joins, enters the world, reads its
// packets until it leaves, and is saved.
func (p *Player) play() {
	spawn, worldSpawn, rot, err := p.spawnPoint()
	if err != nil {
		// Helix's own rule: a player whose data cannot be read does not play on without it, as
		// saving that would overwrite what is there.
		p.s.log.Error("load player", "name", p.name, "err", err)
		p.s.refuse(p.conn, packet.DisconnectReasonUnrecoverableError)
		return
	}
	p.announce()
	if !p.sendJoin(spawn, worldSpawn, rot) {
		return
	}
	done := make(chan struct{})
	defer close(done)
	p.startFlusher(done)
	p.enterWorld(spawn, rot)
	defer p.leaveWorld(lastPlace{spawn, rot})
	p.readLoop(done)
}

// spawnPoint is where the player appears: where it was saved, else the
// world spawn. It fails when the saved data cannot be read.
func (p *Player) spawnPoint() (spawn mgl32.Vec3, worldSpawn protocol.BlockPos, rot world.Rotation, err error) {
	spawn, worldSpawn = p.worldSpawn()
	p.dim = p.s.overworld
	pos, r, ok, err := p.load()
	if err != nil {
		return spawn, worldSpawn, rot, err
	}
	if ok {
		spawn, rot = pos, r
	}
	// As BDS, a player gets a new unique ID only after its saved data, which keeps its own.
	if p.uniqueID == 0 {
		p.uniqueID = p.s.newUniqueID()
	}
	p.joinPermission()
	p.abilities.SetGameMode(p.gameMode, p.s.level.GameMode)
	return spawn, worldSpawn, rot, nil
}

// worldSpawn is the world's spawn: the eye position there and its block.
func (p *Player) worldSpawn() (mgl32.Vec3, protocol.BlockPos) {
	lv := p.s.level
	at := protocol.BlockPos(p.s.worldSpawnBlock())
	if r := p.s.overworld.Range(); int(at[1]) < r[0] || int(at[1]) > r[1] {
		// BDS stores a height out of range ("find the surface") until it
		// has placed the spawn. Flat worlds know their surface; anywhere
		// else the player starts high up until spawning is built.
		at[1] = 100
		if lv.Surface != 0 {
			at[1] = lv.Surface
		}
	}
	return positionIn(toCube(at)), at
}

// announce tells everyone else of the player before it gets StartGame,
// as BDS broadcasts PlayerList.
func (p *Player) announce() {
	g := p.s.global
	g.call(func() { g.join(p) })
}

// sendJoin sends the join packets in the order BDS 1.26.60 sends them
// (SyncActorProperty and PlayerFog between them are not sent yet). False if the connection failed.
func (p *Player) sendJoin(spawn mgl32.Vec3, worldSpawn protocol.BlockPos, rot world.Rotation) bool {
	s := p.s
	p.sendShared(s.reg.JigsawStructures, s.reg.VoxelShapes)
	p.send(p.startGame(spawn, worldSpawn, rot))
	p.sendShared(s.reg.Items.RegistryPacket())
	p.send(s.propertySync...)
	p.sendWorldState()
	p.sendSessionData()
	p.joinScoreboard()
	p.sendOwnItems()
	p.sendEffects()
	p.sendShared(p.recipesPacket())
	p.send(p.commandsPacket())
	p.sendJoinActorData()
	return p.sendNow()
}

// baseGameVersion is the world's base game version in StartGame: "*", any version, as a BDS
// world's level.dat has by default. The client reads behaviour from it: a version of 1.21.5 or
// later swaps a lingering cloud's even disc of particles for the newer emitter
// (AreaEffectCloud's tick), so sending the protocol version looked unlike BDS.
const baseGameVersion = "*"

// startGame is the player's StartGame: who and where it is, and the world it joins.
func (p *Player) startGame(spawn mgl32.Vec3, worldSpawn protocol.BlockPos, rot world.Rotation) *packet.StartGame {
	s, lv := p.s, p.s.level
	var dayTime int64
	if s.clock != nil {
		dayTime = int64(s.clock.Time())
	}
	return &packet.StartGame{
		Time:           dayTime,
		EntityUniqueID: p.uniqueID, EntityRuntimeID: p.runtimeID, PlayerGameMode: p.gameMode, PlayerPosition: spawn, Dimension: s.dimensionID(p.dim),
		Pitch: rot.Pitch, Yaw: rot.Yaw,
		EnchantmentSeed: p.EnchantSeed(),
		WorldSeed:       lv.Seed, Generator: lv.Generator, WorldGameMode: lv.GameMode, Difficulty: s.Difficulty(), WorldSpawn: worldSpawn,
		AchievementsDisabled: !s.achievementsOn(), MultiPlayerGame: true, LANBroadcastEnabled: true, CommandsEnabled: s.Cheats(),
		PlayerPermissions: p.abilities.Permission, BaseGameVersion: baseGameVersion,
		WorldName: lv.Name, PlayerMovementSettings: protocol.PlayerMovementSettings{RewindHistorySize: 40, ServerAuthoritativeBlockBreaking: true},
		MultiPlayerCorrelationID: uuid.NewString(), ServerAuthoritativeInventory: true, GameVersion: protocol.CurrentVersion,
		UseBlockNetworkIDHashes: true, ChatRestrictionLevel: 0, Blocks: s.reg.Blocks.Definitions(),
		RainLevel: s.Rain(nil), LightningLevel: s.Thunder(nil), ServerChunkTickRadius: p.dim.SimulationDistance(),
	}
}

// sendWorldState sends the joining player its respawn point, the time, weather and
// difficulty.
func (p *Player) sendWorldState() {
	s := p.s
	// BDS sends the player's own respawn point here, not the world's spawn, which StartGame
	// carries.
	p.sendSpawnPoint(false)
	if s.clock != nil {
		p.send(s.clockRegistry(p))
	}
	p.sendWeather()
	p.send(&packet.SetDifficulty{Difficulty: uint32(s.Difficulty())}, //nolint:gosec // difficulties are small
		&packet.SetCommandsEnabled{Enabled: s.Cheats()})
}

// sendSessionData sends the joining player its abilities, the game rules, the player
// list, the registries and its attributes. The adventure settings and abilities are
// broadcast, so the player gets its abilities twice, as from BDS.
func (p *Player) sendSessionData() {
	s := p.s
	// BDS's level adventure settings start with name tags shown; without it the client
	// shows a name only while it is looked at.
	adventure := &packet.UpdateAdventureSettings{AutoJump: true, ShowNameTags: true}
	abilities := &packet.UpdateAbilities{AbilityData: p.abilities.Data(p.uniqueID)}
	p.broadcast(adventure, abilities)
	p.send(adventure, abilities, &packet.GameRulesChanged{GameRules: s.rules().Packet()})
	p.sendList()
	p.send(abilities)
	p.sendShared(s.reg.Biomes.DefinitionPacket(), s.reg.EntityTypes.IdentifiersPacket())
	p.sendShared(s.reg.CameraPresets, s.reg.CameraAimAssist, s.reg.CameraSplines)
	p.send(&packet.UpdateAttributes{EntityRuntimeID: p.runtimeID, Attributes: p.attributes.list()})
	p.sendShared(s.reg.Creative.Packet(), s.reg.Trims.Packet())
}

// sendList sends the joining player the player list. What is sent together arrives as one piece, and
// a client takes only so much in one, so each packet of the list goes by itself.
func (p *Player) sendList() {
	if p.conn == nil {
		return
	}
	p.sendNow()
	for _, pk := range p.s.global.listPackets(p.conn.Skins().Limits.Bytes()) {
		p.sendNow(pk)
	}
}

// sendJoinActorData sends the player its own synched data, as BDS does on its first
// tick, then the breathing flag BDS sends the next tick once it finds air.
func (p *Player) sendJoinActorData() {
	p.send(actorData(p.runtimeID, p.ownMetadata()),
		actorData(p.runtimeID, protocol.EntityMetadata{
			protocol.EntityDataKeyFlags: int64(ownFlags | 1<<protocol.EntityDataFlagBreathing),
		}))
}

// startFlusher starts the goroutine that sends what regions queued for
// the player: region ticks must never wait on the network. It stops when
// done closes.
func (p *Player) startFlusher(done <-chan struct{}) {
	kick := make(chan struct{}, 1)
	go func() {
		defer p.guard()
		for {
			select {
			case <-done:
				return
			case <-kick:
				p.sendNow()
			}
		}
	}()
	p.flush = func() {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
}

// enterWorld adds the player's viewer and entity to the dimension it was saved in.
// leaveWorld takes them out again.
func (p *Player) enterWorld(spawn mgl32.Vec3, rot world.Rotation) {
	p.zone.pos = spawn
	p.viewer = p.addViewer(p.dim)
	p.removed = make(chan lastPlace, 1)
	// Until its first tick, others see where it spawns.
	p.seen.store(PlayerState{Position: feetOf(spawn), Rotation: rot, GameMode: p.gameMode, Level: p.Level(), EyeHeight: posHeight})
	// The entity is kept before its region is told of it: no tick of its region can
	// read what the player has not set yet.
	p.entity = p.dim.NewEntity(p.entityConfig(spawn, rot))
	p.entity.SetTags(world.LoadTags(p.saved))
	p.dim.Add(p.entity)
}

// leaveWorld takes the player's entity and viewer out of the world and saves the player
// where its region last had it, or at fallback if the region does not answer in time.
func (p *Player) leaveWorld(fallback lastPlace) {
	at := fallback
	p.zone.mu.Lock()
	p.leaving = true
	e := p.entity
	p.zone.mu.Unlock()
	e.Remove()
	select {
	case at = <-p.removed:
	case <-time.After(removeWait):
		p.s.log.Warn("player entity not removed in time; saving the last position read", "name", p.name)
		// Not where it joined, which may be in another dimension than it is in now.
		p.zone.mu.Lock()
		at.pos = p.zone.pos
		p.zone.mu.Unlock()
	}
	// The region no longer ticks the player, so its spawn hold is ours to let go.
	p.releaseSpawnHold()
	p.save(at.pos, at.rot)
	p.currentViewer().Close()
}

// isLeaving reports whether the player is leaving the server or has left it: once its entity is in no
// region then, it comes into no other. Runs: anywhere.
func (p *Player) isLeaving() bool {
	p.zone.mu.Lock()
	defer p.zone.mu.Unlock()
	return p.leaving
}

// lastPlace is where the player's entity was when its region took it out.
type lastPlace struct {
	pos mgl32.Vec3
	rot world.Rotation
}

// entityConfig is the player's entity at pos. Its removal either finishes a move to
// another dimension or, when the player leaves, hands back where it was.
func (p *Player) entityConfig(pos mgl32.Vec3, rot world.Rotation) world.EntityConfig {
	return world.EntityConfig{
		UniqueID: p.uniqueID, RuntimeID: p.runtimeID, Pos: pos, Rot: rot, Viewer: p.viewer, Owner: p, Target: targetKind(p), Actor: true,
		Spawn: p.spawnPackets, Move: p.movePacket, Think: p.think, Input: p.handleInput, Late: p.burnDown,
		Removed: p.entityRemoved, SavePlayer: p.savedWith,
	}
}

// entityRemoved runs on the region when it takes the player's entity out: it lets go of
// what the player held there, then finishes a move to another dimension or, when the
// player leaves, hands back where it was.
func (p *Player) entityRemoved(e *world.Entity) {
	if p.isLeaving() {
		p.runLast()
	}
	p.leaveEntity(e)
	if mv := p.moving; mv != nil {
		p.moving = nil
		if p.arrive(mv) {
			return
		}
		if mv.respawn {
			// It is alive again: not where it died, but where it was respawning.
			p.dim = mv.to
			p.removed <- lastPlace{mv.eyes, mv.rot}
			return
		}
	}
	p.removed <- lastPlace{e.Position(), e.Rotation()}
}

// leaveEntity lets go of what the player held where its entity was. A player whose state broke must
// still leave, so a panic here ends nothing else.
func (p *Player) leaveEntity(e *world.Entity) {
	defer p.guard()
	p.StopSleeping()
	p.leaveChest(nil, false)
	p.leaveAimAssist()
	p.dropLeashes(e.Region())
	p.dropShoulderRiders()
	p.dropDeathXP(e.Region())
	p.mobDebugStop(e.Region())
	// Helix's own rule, beyond BDS: a player leaving or changing dimension leaves no crack.
	p.stopCrack(e.Region())
	// Items it moved go to disk with where they went, before it is saved elsewhere.
	if r := e.Region(); r != nil {
		r.SaveTied(e)
	}
}

// currentViewer is the player's viewer; it changes when the player changes
// dimension. Runs: anywhere.
func (p *Player) currentViewer() *world.Viewer {
	p.zone.mu.Lock()
	defer p.zone.mu.Unlock()
	return p.viewer
}

// readLoop reads the player's packets until the connection closes. Packets
// with a world handler are queued for the region; the session's own are
// answered here, on the network goroutine.
func (p *Player) readLoop(done <-chan struct{}) {
	s := p.s
	spawned := false
	var lastRadius time.Time
	for {
		pk, err := p.conn.ReadPacket()
		if err != nil {
			p.readFailed(err)
			return
		}
		if pk.ID() == packet.IDPlayerAuthInput {
			p.clientTicks.add(time.Now())
		}
		p.traceIn(pk)
		if s.handlers.handler(pk.ID()) != nil {
			if tap := s.inputTap.Load(); tap != nil && (*tap)(p, pk) {
				continue
			}
			if !p.input.push(pk) {
				s.log.Debug("input queue full, packet dropped", "name", p.name, "packet", fmt.Sprintf("%T", pk))
			}
			continue
		}
		s.log.Debug("packet from player", "name", p.name, "packet", fmt.Sprintf("%T", pk))
		switch pk := pk.(type) {
		case *packet.Disconnect:
			s.log.Info("Player left", "name", p.name, "reason", pk.Reason, "message", pk.Message)
		case *packet.RequestChunkRadius:
			// Radius budget: Helix's own rule, beyond BDS. Each request re-plans the player's
			// chunks; crash clients send hundreds a second. After the first, one a second is
			// answered and the rest are dropped.
			now := time.Now()
			if spawned && now.Sub(lastRadius) < radiusEvery {
				continue
			}
			lastRadius = now
			radius := max(min(pk.ChunkRadius, s.server.viewDistance), 1)
			p.send(&packet.ChunkRadiusUpdated{ChunkRadius: radius})
			p.setRadius(radius)
			if !spawned {
				spawned = true
				go p.spawnWhenReady(done)
			}
		case *packet.SubChunkRequest:
			if !p.currentViewer().SubChunks(pk) {
				s.log.Debug("Sub chunk request ignored", "name", p.name, "offsets", len(pk.Offsets))
			}
		case *packet.PlayerSkin:
			p.changeSkin(pk)
		case *packet.SetLocalPlayerAsInitialised:
			p.initialised.Store(true)
			s.log.Info("Player spawned", "name", p.name)
			p.arrivedIn()
			if p.skinRefused != nil {
				p.tellSkinRefused(p.skinRefused)
				p.skinRefused = nil
			}
		}
	}
}

// spawnWhenReady sends PlayStatus PlayerSpawn once the chunks around the
// player are sent, as BDS lets the client in.
func (p *Player) spawnWhenReady(done <-chan struct{}) {
	defer p.guard()
	select {
	case <-p.currentViewer().Ready():
		p.send(&packet.PlayStatus{Status: packet.PlayStatusPlayerSpawn})
		p.flush()
	case <-done:
	}
}

// unreadableDump is the most bytes of a packet that cannot be decoded that are logged.
const unreadableDump = 4096

// readFailed logs why the player's connection could not be read. A packet that does not decode
// is logged with its bytes, so a malformed packet can be told from a decoder that reads a
// vanilla one wrong, and the player is disconnected as BDS does for a bad packet. Runs: the
// player's network goroutine.
func (p *Player) readFailed(err error) {
	if isClosed(err) {
		return
	}
	if errors.Is(err, network.ErrFlood) {
		p.s.log.Info("packet flood, disconnected", "name", p.name)
		if err := p.conn.Disconnect(packet.DisconnectReasonBadPacket, ""); err != nil && !isClosed(err) {
			p.s.log.Debug("disconnect after packet flood", "name", p.name, "err", err)
		}
		return
	}
	var bad *conn.DecodeError
	if !errors.As(err, &bad) {
		p.s.log.Info("read failed", "name", p.name, "err", err)
		return
	}
	raw := bad.Payload[:min(len(bad.Payload), unreadableDump)]
	p.s.log.Info("packet unreadable, disconnected", "name", p.name, "packet", bad.PacketID,
		"size", len(bad.Payload), "err", bad.Err, "bytes", hex.EncodeToString(raw))
	if err := p.conn.Disconnect(packet.DisconnectReasonBadPacket, ""); err != nil && !isClosed(err) {
		p.s.log.Debug("disconnect after unreadable packet", "name", p.name, "err", err)
	}
}

// Player indexes, as BDS 1.26.60 hands them out when a player is added to the level:
// the lowest index no user on the list holds, counting the joining player's
// own unset index 0, so the first player gets 1. The index is synched actor data 27;
// clients colour the player on maps and the locator bar by it.

// freeIndex is the lowest index from 1 that no other player on the list holds. Global
// owner only.
func (g *global) freeIndex(p *Player) int32 {
	for i := int32(1); ; i++ {
		taken := false
		for _, o := range g.order {
			if o != p && o.index == i {
				taken = true
				break
			}
		}
		if !taken {
			return i
		}
	}
}

// playerColours is BDS's 13 player colours, as its float colours turn into
// bytes (mce:: truncates).
var playerColours = [13]color.RGBA{
	{237, 237, 237, 255}, {84, 255, 255, 255}, {255, 169, 0, 255}, {189, 236, 159, 255},
	{253, 253, 174, 255}, {255, 84, 255, 255}, {169, 169, 169, 255}, {166, 195, 255, 255},
	{84, 255, 84, 255}, {230, 123, 120, 255}, {129, 165, 255, 255}, {255, 255, 84, 255},
	{25, 189, 159, 255},
}

// playerColour is the colour BDS gives a player index (Level): index-1 taken
// as an unsigned number, modulo 13, so index 0 gives the third colour.
func playerColour(index int32) color.RGBA {
	return playerColours[(uint64(int64(index))-1)%uint64(len(playerColours))]
}

// playerDefinition is the player's vanilla entity definition as JSON. Finding it decodes the
// definitions of every entity, and several parts of a server's setup read it, so it is looked
// up once and kept; callers only read it. Runs: anywhere.
var playerDefinition = sync.OnceValues(func() (json.RawMessage, error) {
	defs, err := data.Entities()
	if err != nil {
		return nil, err
	}
	def, ok := defs[entityname.Player]
	if !ok {
		return nil, fmt.Errorf("player: no definition of %s", entityname.Player)
	}
	// A copy, so the other definitions are not kept in memory with it.
	return bytes.Clone(def), nil
})
