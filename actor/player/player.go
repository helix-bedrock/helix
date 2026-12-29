// Package player is everything a player is and does on a Helix server: the
// Player (session, entity, saved data), joining and the packets it reads
// and is sent, its inventory, abilities, attributes and effects, and its
// gameplay (block breaking and placing, containers), each step a hook in
// the Setup. The Host runs the players of one server and owns the player
// list.
//
// Files by job: player.go (the Player), host.go (admitting players, the
// Host), player_join.go (joining and the read loop), player_send.go (sending packets),
// player_save.go (saved data), player_view.go (what other players see), player_zones.go (the
// chunks around it), player_tablist.go (the player list), host_setup.go (handlers),
// player_input.go (the input queue), and the gameplay files.
//
// API: stable
package player

import (
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/block/sculk"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// Player is a player online. It is three parts (API_DESIGN.md, "Players and
// entities"): the session (the connection, identity and skin, safe from
// anywhere), the entity in the world (owned by its region) and the profile
// (server-wide facts, owned by the global owner).
type Player struct {
	// breathB and breathW are tickBreath's breather and world, kept here so handing them
	// to the breathable component as interfaces does not allocate each tick; cleared
	// after use. breakScratch is breakRate's BreakInfo, for the same reason. Owner only.
	breathB      breather
	breathW      breathWorld
	breakScratch BreakInfo
	// fogs is the player's /fog stack, oldest first.
	fogs []fogEntry
	// camera is the camera the player was given and its control scheme.
	camera cameraState
	// talk is the dialogue the player was shown.
	talk dialogueState
	// aimAssist is the aim assist the player has.
	aimAssist aimAssistState
	s         *Host
	conn      *network.Conn `image:"-"`

	// recipeMu keeps recipe rule edits and sends in order. recipeRules and
	// recipeCache are this player's recipes. Runs: anywhere.
	recipeMu    sync.Mutex
	recipeRules atomic.Pointer[recipeRules]
	recipeCache atomic.Pointer[recipeView]

	// personalTime is the player's own time of day, nil for the world's (player_clock.go).
	// personalWeather is its own weather as a weather.Kind plus one, 0 for the world's;
	// weatherMu keeps its changes and the world's weather sends to it in order. Runs: anywhere.
	personalTime    atomic.Pointer[personalTime]
	personalWeather atomic.Int32
	weatherMu       sync.Mutex

	// initialised is set once the client says it finished joining
	// (SetLocalPlayerAsInitialised). Portals wait for it: a dimension change
	// in the middle of the join disconnects the client. Runs: anywhere.
	initialised atomic.Bool `image:"-"`
	// traceSends counts down the packets logged at debug level after a
	// dimension change, to see what the client gets around it. Runs: anywhere.
	traceSends atomic.Int32 `image:"-"`
	// traceFlags is the last PlayerAuthInput input flags the packet trace logged.
	traceFlags string `image:"-"`
	// hurts are the mob the player last hurt and the one that last hurt it (combat_health.go).
	hurts hurtRecord

	// Session: fixed once the player joined. Runs: anywhere.
	uuid uuid.UUID
	name string
	xuid string
	// skin is what others see; it changes on the global owner (player_skin.go). pendingSkin is one waiting.
	skin        atomic.Pointer[protocol.Skin] `image:"-"`
	pendingSkin skinChange                    `image:"-"`
	// skinRefused is why the player is not shown in the skin it joined with, until it is told; nil if it
	// is. Its network goroutine only.
	skinRefused error `image:"-"`
	// broken is set once something of the player's panicked: it is being disconnected.
	broken   atomic.Bool `image:"-"`
	ids      mcdb.PlayerIDs
	uniqueID int64
	// index is the player's index (synched actor data 27), set when it goes on the list.
	index int32
	// mapIndex numbers the maps the player makes, BDS's map_name_index. Not saved yet.
	mapIndex int32
	// mapAnswers are the ticks the client was last sent whole maps it asked for, by map ID.
	mapAnswers map[int64]uint64
	runtimeID  uint64
	// sendErrLogged is set by the first failed send, so a dead connection
	// is logged once.
	sendErrLogged atomic.Bool `image:"-"`

	// Entity: the player's body in the world.
	entity *world.Entity
	viewer *world.Viewer
	// visibility are the plugins that made the player see an entity, by unique ID, the other
	// way from its default (player_visibility.go). Owned by the player's region.
	visibility map[int64]*visibilityEntry
	// unlisted are the players this player hid, kept off its player list. Written by its
	// region, read by the global owner when a player joins.
	unlisted atomic.Pointer[map[uuid.UUID]struct{}]
	// mobDebugState is the mobs the player watches with /debug trace (debug_mob.go).
	mobDebugState mobDebug
	// tpsShow is the live tick rate readout of /tps live (player_tps.go).
	tpsShow tpsLive
	// debug is the player's debug view manager (debug/view/view.go), nil until a view is first
	// turned on.
	debug *playerDebug
	// dim is the dimension the player is in; moving is the move to another dimension
	// waiting for the region to take the entity out, and removed hands its last place
	// to leave.
	dim     *world.Dimension
	moving  *dimMove
	removed chan lastPlace
	// leaving is set once the player leaves the server: a move to another dimension that has
	// not begun by then is not made, or nothing would take the entity out there. Guarded by
	// zone.mu, as is changing entity for the one in another dimension.
	leaving bool `image:"-"`
	// input carries world packets from the network goroutine to the
	// region's tick.
	input inputQueue `image:"-"`
	// clientTicks times the client's PlayerAuthInput packets for TPS.
	clientTicks clientTicks `image:"-"`
	// teleportWait holds movement back until the client took a teleport (player_teleport.go).
	teleportWait teleportWait
	// batch is the packets think took for this tick's handleInput; thought is set when it
	// did. locals is the state Local keeps.
	batch   []packet.Packet
	thought bool
	locals  map[any]any
	hook    hookState
	// left says the player is gone: what Run queues never runs.
	left atomic.Bool `image:"-"`
	// announced says the player has its unique ID and join sent its entry to the others.
	announced atomic.Bool `image:"-"`
	// flush sends what was queued for the client. Runs: anywhere.
	flush func()
	// unsent, when set, is given what a player with no client would have been sent (tests).
	unsent func(pk packet.Packet)
	zone   zoneState

	// saved is the player's data as BDS saved it, written back with what
	// Helix changed so nothing Helix does not use yet is lost.
	saved map[string]any

	// Gameplay: owned by the player's region once it joined.
	gameMode   int32
	abilities  Abilities
	attributes Attributes
	inventory  playerItems
	invs       playerInventories
	requests   requestState
	effects    effect.List
	// effectBy is who is behind the instant effect being taken, empty for no one.
	effectBy DamageSource
	// effectTable is the effects the player's were last matched with (effectsRedefined).
	effectTable *map[int32]*Effect
	// effectMods are the modifiers the player's effects put on its attributes, so they come
	// off when the effects go; effectModsScratch is applyEffectModifiers' reused list.
	effectMods, effectModsScratch []placedModifier
	brk                           breakState
	// attackCredits are the attacks the player may still make, one earned per server tick.
	attackCredits int32
	// lastInputTick is the highest input tick the client sent, badInputs how many of its
	// inputs were impossible (player_input.go).
	lastInputTick uint64
	badInputs     int
	// swings is how many arm swings were sent on this server tick (handleAnimate).
	swings int32
	// commandsFull is when every command credit the player spent is earned back (spendCommand).
	commandsFull time.Time
	// placeCredits are the items the player may still use on blocks, one earned per server tick.
	placeCredits int32
	// aim is the player's latest look directions, for the aim check.
	aim aimState
	// anchor is the respawn anchor the player last placed or used (block_respawnanchor.go).
	anchor anchorPace
	// heldAt is the world tick the player last changed its held hotbar slot (block_respawnanchor.go).
	heldAt int64
	// takeCredits pay for taking items out of containers (player_steal.go).
	takeCredits int32
	// pastBuf is reused for a target's earlier positions.
	pastBuf []mgl32.Vec3
	move    moveState
	// steps tracks walking for vibrations, warden the shriekers' warnings (block_sculk.go).
	steps  gameevent.Steps
	warden sculk.WardenTracker
	// raid is the player's omen and the bar of the raid around it.
	raid raidSight
	// death is where the player last died, for the recovery compass (combat_death.go).
	death lastDeath
	// inputLocks are the inputs locked on the client, a set of InputLock.
	inputLocks atomic.Uint32
	// vehicle is what the player sits on, riding whether others see it so.
	vehicle seatOwner
	// rideJump is the jump the player charges on a mob the server moves (mob_ride.go).
	rideJump rideCharge
	// ridePredicted is whether the client last said it predicts the camera mount ridden
	// (ridePredictedOf), for telling the log once.
	ridePredicted int8
	// shoulder is the player as a vehicle: the parrots on its shoulders.
	shoulder shoulders
	riding   bool
	// leftVehicle is the vehicle the player last got off while it still touches it: BDS's
	// previous vehicle, which neither pushes the other until they part.
	leftVehicle *world.Entity
	// sleep is where the player is with sleeping, spawn its own respawn point (a bed).
	sleep sleepState
	spawn spawnPointState
	// spawnHold keeps the chunks around spawn loaded while the player is online; spawnHeld is the
	// spawn point it was placed for (player_spawnpoint.go).
	spawnHold *world.AreaHold
	spawnHeld spawnPointState
	// reseatTicks counts down the ticks a joining player looks for the cushion it left on.
	reseatTicks int32
	window      windowState
	using       usingState
	// cooldowns are the item cooldowns running: the tick each category ends.
	cooldowns map[string]int64
	// charge is the spear charge the player runs (combat_spear.go).
	charge playerCharge
	// pearlReady is the tick the player may throw an ender pearl again.
	pearlReady int64
	// thrownAt is the tick the player last threw something.
	thrownAt int64
	// useRepeat is set while a use in the air sent for a button held down is handled.
	useRepeat bool
	// fishHook is the fishing hook the player has out, BDS's fishing hook ID.
	fishHook *FishingHook
	// storageSent is what the client was last sent of each storage item it holds, by
	// dynamic container ID.
	storageSent map[int32][]ItemStack
	food        foodState
	hurt        hurtState
	glide       glideState
	// portal is the player's time in portals and its cooldown.
	portal portalState
	// burn is the player's on-fire timer.
	burn burnState
	// breath is the player's air supply.
	breath breathState
	freeze freezeState
	// armor is the hidden armour request and flag.
	armor armorVisibility
	// spin is the Riptide spin attack.
	spin   spinState
	shield item.Shield
	// respawn is how far the respawn sequence got (respawnNone when alive).
	respawn int
	// dying is what the death being handled does, as its DeathEvent left it, and respawnAt
	// where a RespawnEvent listener brings the player back (combat_lifeevents.go).
	dying     deathChoice
	respawnAt world.Location
	// anchorAsked asks the Nether about the anchor the dead player would come back at, nil when nothing
	// is asked (combat_respawncross.go).
	anchorAsked *anchorAsk
	// respawnPos is the eye position the respawn sequence found and sent in ReadyToSpawn: as
	// BDS, the respawn action brings the player back exactly there, where the client already
	// put itself. Set while respawn is respawnWaitAction.
	respawnPos mgl32.Vec3
	// sculkTaken is set when a sculk catalyst took the player's last death, so no other
	// catalyst takes it too; cleared as each death's entity_die event is posted.
	sculkTaken bool
	// deathXP is the experience the dead player has yet to drop (combat_deathxp.go).
	deathXP deathXP
	// brushSoundAt is the tick after which a brush may play its sound again
	// (BDS's BrushEffectsCooldownComponent).
	brushSoundAt int64
	// lastUse is what the first click of the held button did, a use constant.
	lastUse int
	// touching is the pick-up scan's buffer; shownHeld and shownSlot are what
	// other players were last told it holds.
	touching []*world.Entity
	// frost is its Frost Walker's last tick (item_frostwalk.go).
	frost frostWalk
	// armorKB is what its armour has put on its knockback resistance (combat_armormods.go).
	armorKB   armorKnockback
	shownHeld ItemStack
	shownSlot uint8
	// shownArmor is the stack IDs of the armour those who see the player were shown.
	shownArmor [armorSize]int32
	// froglights is how many of each froglight its inventory last held (player_achievement.go).
	froglights froglightCounts
	// shownOffhand is the offhand item those who see the player were shown.
	shownOffhand ItemStack
	// breakSpeed multiplies the player's break speed; reachScale its
	// reach. Both 1 by default.
	breakSpeed float32
	// tuned is the numbers the player has of its own; nil when it has none.
	tuned *playerTuning
	// enchants are the player's own copies of enchantments, read before the server's.
	ownEnchants playerEnchants
	// lastLevelSound is the tick of the last level sound.
	lastLevelSound int64
	reachScale     float32
	// enchant is the player's enchanting table state.
	enchant enchantState
	// uiLeftovers means the UI slots held items at load that did not fit the inventory.
	uiLeftovers bool
	// uiReturnIn is the ticks until the UI slots of closed windows are emptied, 0 for never
	// (container_windowleave.go).
	uiReturnIn int32
	// rng is the player's random source (item wear).
	rng *rand.Rand
	// seen is State, for other regions.
	seen seenState
	// seenItems is what the player holds, for selectors on other regions.
	seenItems itemsSeen
	// killGear is what the player brings to the drops of a mob it kills in another region.
	killGear atomic.Pointer[killGear]
	// unlocking is the player's unlocked recipes.
	unlocking recipeUnlocking
	// lastWhisperFrom is the last player who sent a private message to this player (for
	// /reply). Atomic: the sender's command sets it while the receiver may read it.
	lastWhisperFrom atomic.Pointer[Player]
	// forms are the forms sent and not answered, by ID; formID is the last ID given
	// (player_forms.go).
	forms  map[uint32]pendingForm
	formID uint32
	// bossBar is the player's own boss bar (player_hud.go).
	bossBar ownBossBar
	// sidebar says the player is shown its own sidebar.
	sidebar bool
	// scoreboardSent says the player was sent the scoreboard's state on joining, so it is
	// sent each change from then on.
	scoreboardSent atomic.Bool
	// board is the scoreboard a plugin showed the player instead of the world's; nil for
	// the world's (SetScoreboard).
	board atomic.Pointer[scoreboard.Board]
	// nameTag and scoreTag are what a plugin, or the belowname slot, shows over and under
	// the player's head; an empty nameTag shows its name.
	nameTag, scoreTag string
	// belowNameTag says scoreTag is the world scoreboard's belowname line, not a plugin's,
	// so the scoreboard clears it when the slot stops showing the score.
	belowNameTag bool
	// noPickup stops the player picking up items (SetCanPickUp).
	noPickup bool
	// lastEmote is the world tick of the last emote shown to the others, if emoted.
	lastEmote int64
	emoted    bool
	// runs are what Run queued for the player's tick.
	runs runQueue
}

// Send queues packets for the player through their connection.
// Returns true if the packets were queued successfully, false if the connection failed.
func (p *Player) Send(pks ...packet.Packet) bool {
	return p.send(pks...)
}

// LastWhisperFrom returns the last player who sent a private message to this player,
// or an error if no one has yet.
func (p *Player) LastWhisperFrom() (*Player, error) {
	src := p.lastWhisperFrom.Load()
	if src == nil {
		return nil, fmt.Errorf("no last whisper sender")
	}
	return src, nil
}

// SetLastWhisperFrom sets the last player who sent a private message to this player.
func (p *Player) SetLastWhisperFrom(src *Player) {
	p.lastWhisperFrom.Store(src)
}

// newPlayer builds the session of a connection that finished the login.
func (s *Host) newPlayer(c *network.Conn, id uuid.UUID) *Player {
	ident := c.Identity()
	p := &Player{
		s: s, conn: c, uuid: id, name: ident.DisplayName, xuid: ident.XUID,
		ids: playerIDs(ident.Identity, c.Client().SelfSignedID, ident.XUID), runtimeID: s.runtimeIDs.Add(1),
		gameMode: s.level.GameMode, abilities: DefaultAbilities(), attributes: DefaultAttributes(),
		breakSpeed: 1, reachScale: 1, rng: rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())), //nolint:gosec // gameplay randomness
	}
	skin, refused := c.Skin()
	p.skin.Store(&skin)
	p.skinRefused = refused
	return p
}

// Name returns the player's display name. Runs: anywhere.
func (p *Player) Name() string { return p.name }

// Host returns the Host the player is on.
func (p *Player) Host() *Host { return p.s }

// UUID returns the player's identity UUID. Runs: anywhere.
func (p *Player) UUID() uuid.UUID { return p.uuid }

// XUID returns the player's Xbox user ID, empty for offline players. Runs:
// anywhere.
func (p *Player) XUID() string { return p.xuid }

// Conn returns the player's connection, for packets. Runs: anywhere.
func (p *Player) Conn() *network.Conn { return p.conn }

// Entity returns the player's entity in the world. Runs: anywhere; its
// position and rotation are read on its region.
func (p *Player) Entity() *world.Entity { return p.entity }

// SetGameMode changes the player's game mode and the abilities that come
// with it, and tells the player and everyone online, as BDS's
// setPlayerGameType: UpdatePlayerGameType to all (BDS never sends
// SetPlayerGameType itself), then the abilities. A GameModeEvent listener may
// change the mode or refuse it: false says it was refused. Runs: owner of the
// player's entity.
func (p *Player) SetGameMode(mode int32) bool {
	if g := p.s.game; g != nil && g.gameModeEv.Has() {
		e := GameModeEvent{Player: p, Mode: mode}
		g.gameModeEv.fire(&e)
		if e.Cancelled() {
			return false
		}
		mode = e.Mode
	}
	p.gameMode = mode
	// Helix's own rule, beyond BDS: a crack never outlives the game mode it was started in.
	if p.entity != nil {
		p.stopCrack(p.entity.Region())
	}
	p.abilities.SetGameMode(mode, p.s.level.GameMode)
	abilities := &packet.UpdateAbilities{AbilityData: p.abilities.Data(p.uniqueID)}
	update := &packet.UpdatePlayerGameType{GameType: mode, PlayerUniqueID: p.uniqueID}
	if p.entity != nil {
		update.Tick = p.entity.Tick()
	}
	p.send(update, abilities)
	p.flush()
	p.broadcast(update, abilities)
	return true
}

// SetBreakSpeed sets the multiplier on the player's break speed (1 by
// default). Runs: the player's region.
func (p *Player) SetBreakSpeed(m float32) { p.breakSpeed = m }

// SetReachScale sets the multiplier on the player's break and place reach
// (1 by default). Runs: the player's region.
func (p *Player) SetReachScale(m float32) { p.reachScale = m }
