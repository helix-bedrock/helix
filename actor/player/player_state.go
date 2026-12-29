package player

import (
	"math"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/nbtkey"
)

// PlayerState is what anything may read about a player from any region: where it is and
// which way it looks, its game mode and level, as of the end of its last tick.
type PlayerState struct {
	// Position is the player's feet.
	Position mgl32.Vec3
	Rotation world.Rotation
	GameMode int32
	Level    int32
	// Region is the region the player was in; compare it with your own to know whether
	// the player's live fields are yours to read.
	Region *world.Region
	// EyeHeight is how far above its feet the player's eyes were in its pose
	// (Player.EyeHeight).
	EyeHeight float32
	// width and height are the player's box in its pose, which a selector's dx, dy and dz
	// are held against.
	width, height float32
}

// seenState is a PlayerState kept for other regions: a sequence lock over atomic words,
// so writing allocates nothing and readers never see half an update.
type seenState struct {
	seq                       atomic.Uint32
	x, y, z, yaw, pitch, head atomic.Uint32
	width, height, eye        atomic.Uint32
	gameMode, level           atomic.Int32
	region                    atomic.Pointer[world.Region]
}

// store publishes s. Only the player's owner writes.
func (st *seenState) store(s PlayerState) {
	st.seq.Add(1)
	st.x.Store(math.Float32bits(s.Position[0]))
	st.y.Store(math.Float32bits(s.Position[1]))
	st.z.Store(math.Float32bits(s.Position[2]))
	st.yaw.Store(math.Float32bits(s.Rotation.Yaw))
	st.pitch.Store(math.Float32bits(s.Rotation.Pitch))
	st.head.Store(math.Float32bits(s.Rotation.HeadYaw))
	st.gameMode.Store(s.GameMode)
	st.level.Store(s.Level)
	st.region.Store(s.Region)
	st.width.Store(math.Float32bits(s.width))
	st.height.Store(math.Float32bits(s.height))
	st.eye.Store(math.Float32bits(s.EyeHeight))
	st.seq.Add(1)
}

// load reads a whole update, trying again while one is being written.
func (st *seenState) load() PlayerState {
	for {
		before := st.seq.Load()
		if before%2 != 0 {
			continue
		}
		s := PlayerState{
			Position: mgl32.Vec3{math.Float32frombits(st.x.Load()), math.Float32frombits(st.y.Load()), math.Float32frombits(st.z.Load())},
			Rotation: world.Rotation{Yaw: math.Float32frombits(st.yaw.Load()), Pitch: math.Float32frombits(st.pitch.Load()), HeadYaw: math.Float32frombits(st.head.Load())},
			GameMode: st.gameMode.Load(), Level: st.level.Load(), Region: st.region.Load(),
			width: math.Float32frombits(st.width.Load()), height: math.Float32frombits(st.height.Load()),
			EyeHeight: math.Float32frombits(st.eye.Load()),
		}
		if st.seq.Load() == before {
			return s
		}
	}
}

// State is what the player was at the end of its last tick. Unlike the player's other
// getters it may be called from any region, so commands, selectors and plugins can look
// at every player online. Runs: anywhere.
func (p *Player) State() PlayerState { return p.seen.load() }

// publishState updates State. Runs: the player's region, at the end of its tick.
func (p *Player) publishState() {
	if p.entity == nil {
		return
	}
	p.seenItems.publish(&p.inventory)
	p.publishKillGear()
	p.tickRecipeUnlocking(p.seenItems.takeChanged())
	width, height := p.bodySize()
	p.seen.store(PlayerState{
		Position: p.feet(), Rotation: p.entity.Rotation(),
		GameMode: p.gameMode, Level: p.Level(), Region: p.entity.Region(),
		width: width, height: height, EyeHeight: p.EyeHeight(),
	})
}

// maxQueuedRuns is how many Run calls may wait for one player's tick; more are refused,
// so a loop cannot grow the queue without end.
const maxQueuedRuns = 4096

// runQueue holds what other regions asked a player's owner to run.
type runQueue struct {
	mu  sync.Mutex
	in  []func(*Player)
	run []func(*Player)
	// closed is set when the player leaves the server: what was queued has run, and later calls are refused.
	closed bool
}

// Run runs fn with the player on the player's own region, at its next tick, where fn may
// read and change everything about it: inventory, health, effects, game mode, position.
// It is how code on one region reaches a player on another; fn should hand any answer
// back the same way (Run on another player) rather than wait. It reports false if the
// queue is full or the player has left. What was queued before the player left runs as
// it leaves, before it is saved. Runs: anywhere.
func (p *Player) Run(fn func(p *Player)) bool {
	if fn == nil {
		return false
	}
	q := &p.runs
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || len(q.in) >= maxQueuedRuns {
		return false
	}
	q.in = append(q.in, fn)
	return true
}

// inRegion reports whether the player is in r, whose tick may then read and change it. What a player shot, lit or
// threw may act in a region the player has left, an arrow that lands after its shooter was teleported: it may touch
// the player only through this, runFrom, placeFrom and modeFrom. False for nil. Runs: r's tick.
func (p *Player) inRegion(r *world.Region) bool {
	return p != nil && p.entity != nil && r != nil && p.entity.Region() == r
}

// killGear is what a player brings to the drops of a mob it kills. One that was published is never changed.
type killGear struct {
	// held is the item in its hand: its Looting counts, and tables may ask for the item.
	held ItemStack
	// luck is its luck attribute.
	luck float32
}

// same reports whether o brings the same as g. A stack's tag is never changed in place, so one kept in the same map
// is the same tag.
func (g *killGear) same(o *killGear) bool {
	return g.luck == o.luck && g.held.Name == o.held.Name && g.held.Meta == o.held.Meta && g.held.Count == o.held.Count &&
		reflect.ValueOf(g.held.Tag).Pointer() == reflect.ValueOf(o.held.Tag).Pointer()
}

// killGearNow is what the player brings now. Runs: the player's region.
func (p *Player) killGearNow() killGear {
	return killGear{held: p.Held(), luck: p.attributes.get(attrLuck)}
}

// publishKillGear shows other regions what the player brings, when that changed. Runs: the player's region.
func (p *Player) publishKillGear() {
	now := p.killGearNow()
	if last := p.killGear.Load(); last == nil || !last.same(&now) {
		p.killGear.Store(new(now))
	}
}

// killGearFrom is what the player brings, for the tick of r: in another region, as it was at the end of its last
// tick. Nothing for nil.
func (p *Player) killGearFrom(r *world.Region) killGear {
	if p == nil {
		return killGear{}
	}
	if p.inRegion(r) {
		return p.killGearNow()
	}
	if g := p.killGear.Load(); g != nil {
		return *g
	}
	return killGear{}
}

// runFrom runs fn with the player on its own region: at once if that is r, whose tick runs, else at the player's
// next tick.
func (p *Player) runFrom(r *world.Region, fn func(p *Player)) {
	if p.inRegion(r) {
		fn(p)
		return
	}
	p.Run(fn)
}

// placeFrom is where the player's feet are and where it looks, for the tick of r: in another region, as they were at
// the end of its last tick.
func (p *Player) placeFrom(r *world.Region) (feet mgl32.Vec3, rot world.Rotation) {
	if p.inRegion(r) {
		return p.feet(), p.entity.Rotation()
	}
	s := p.State()
	return s.Position, s.Rotation
}

// modeFrom is the player's game mode, for the tick of r: in another region, as it was at the end of its last tick.
func (p *Player) modeFrom(r *world.Region) int32 {
	if p.inRegion(r) {
		return p.GameMode()
	}
	if mode := p.State().GameMode; mode != GameModeDefault {
		return mode
	}
	return p.s.level.GameMode
}

// Left reports whether the player left the server, after which Run runs nothing. Runs:
// anywhere.
func (p *Player) Left() bool { return p.left.Load() }

// runQueued runs what Run queued. Runs: the player's region tick.
func (p *Player) runQueued() {
	q := &p.runs
	q.mu.Lock()
	q.run, q.in = q.in, q.run[:0]
	q.mu.Unlock()
	for i, fn := range q.run {
		p.s.game.safeRun(p, fn)
		q.run[i] = nil
	}
}

// runLast runs what Run queued and refuses every later Run: the player is leaving the server, and what was
// asked of it before, a /give, must reach its save. Runs: the region tick that takes its entity out.
func (p *Player) runLast() {
	q := &p.runs
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	p.runQueued()
}

// safeRun runs a queued call, keeping the server up if it panics.
func (g *gameplay) safeRun(p *Player, fn func(*Player)) {
	defer func() {
		if r := recover(); r != nil {
			p.s.log.Error("Player.Run panicked", "player", p.name, "panic", r)
		}
	}()
	fn(p)
}

// LevelName is the name of the world. Runs: anywhere.
func (h *Host) LevelName() string { return h.level.Name }

// FindName is the player online in the world with a name, any case. Runs: anywhere.
func (h *Host) FindName(name string) (*Player, bool) { return namedPlayer(h.Online(), name) }

// namedPlayer is the player of list with a name, any case.
func namedPlayer(list []*Player, name string) (*Player, bool) {
	return playerWhere(list, func(p *Player) bool { return strings.EqualFold(p.name, name) })
}

// FindXUID is the player online in the world with an Xbox user ID. Runs: anywhere.
func (h *Host) FindXUID(xuid string) (*Player, bool) {
	return playerWhere(h.Online(), func(p *Player) bool { return p.xuid == xuid })
}

// NewItem is a stack of an item by name ("apple" or "minecraft:apple"), made as BDS makes
// it (item.New), with a block item's block filled in; a tool's meta is its damage. It reports false for a name no item has, and for the
// block-only entries BDS lists without an item (double slabs, wall signs). Runs: anywhere.
func (s *Host) NewItem(name string, count int, meta int16) (ItemStack, bool) {
	name = identifier.Full(name)
	t, ok := s.reg.Items.ByName(name)
	if !ok || t.MaxStack == 0 {
		return ItemStack{}, false
	}
	it := item.New(name, uint8(min(max(count, 0), 255)), meta) //nolint:gosec // clamped
	// A block item carries its block as the creative inventory BDS sends has it; items
	// named like a block that are not block items (doors, say) carry none.
	for _, c := range s.reg.Creative.Packet().Items {
		if c.Item.NetworkID != int32(t.ID) || c.Item.BlockRuntimeID == 0 {
			continue
		}
		if id, ok := s.reg.Blocks.HashToRuntimeID(uint32(c.Item.BlockRuntimeID)); ok { //nolint:gosec // hashes are sent as int32
			it.Block = map[string]any{nbtkey.BlockName: s.reg.Blocks.Name(id), nbtkey.States: s.reg.Blocks.States(id), nbtkey.Version: s.reg.Blocks.Version(id)}
		}
		break
	}
	// Block items that are not in the creative inventory, such as command blocks.
	if it.Block == nil {
		it.Block = item.Block(name)
	}
	it.WearFromAux()
	return it, true
}

// BlockExists reports whether the registry has a block called name. Runs: anywhere.
func (s *Host) BlockExists(name string) bool {
	_, ok := s.reg.Blocks.Block(name)
	return ok
}

// MaxStack is how many of an item fit in one slot, 0 for an unknown item. Runs: anywhere.
func (s *Host) MaxStack(name string) int { return int(ItemStack{Name: name}.MaxStack(s.reg)) }

// Drop throws a stack out of the player as dropping it would, or gives it back if it
// cannot be dropped, so nothing is lost. Runs: the player's region.
func (p *Player) Drop(s ItemStack) { p.dropOrGiveBack(s, DropLooking) }

// Message shows the player a line of chat text. Runs: the player's region.
func (p *Player) Message(text string) {
	p.send(&packet.Text{TextType: packet.TextTypeRaw, Message: text})
	p.flush()
}

// MessageTranslated shows the player a line in the game's words, a translation key such
// as "commands.give.successRecipient" with its parameters. Runs: the player's region.
func (p *Player) MessageTranslated(key string, params ...string) {
	p.send(&packet.Text{TextType: packet.TextTypeTranslation, NeedsTranslation: true, Message: key, Parameters: params})
	p.flush()
}
