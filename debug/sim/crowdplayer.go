package sim

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/conn"
	"github.com/helix-bedrock/protocol/login"
	"github.com/helix-bedrock/protocol/packet"
)

const (
	// healthAttribute is the attribute a client reads its own health from.
	healthAttribute = "minecraft:health"
	// respawnEvery is how many ticks a dead player waits between two presses of the respawn button.
	respawnEvery = 20
	// viewEvery is how many ticks pass between two looks at whether the view is full.
	viewEvery = 20
	// viewRing is how many chunks of the edge of the view do not count: the server sends a circle,
	// and a player who walks always waits for its edge.
	viewRing = 1
	// lateTick is how much later than due a client tick may run before it counts as late: the
	// bots, not the server, are then short of CPU.
	lateTick = world.TickDuration / 2
	// inventorySlots is how many slots a player's own inventory has, hotbar first.
	inventorySlots = 36
	// hotbarSlots is how many of those slots are the hotbar.
	hotbarSlots = 9
	// handSlot is the hotbar slot no kit fills, held for a click with the empty hand.
	handSlot = hotbarSlots - 1
	// createdSlot is the slot a crafted stack is taken from.
	createdSlot = 50
	// walkedUnit is how many parts of a block the way walked is counted in.
	walkedUnit = 100
	// unanswered is how long a player waits for the answer to a click or request before it goes on.
	unanswered = 5 * time.Second
)

// seen is an entity a crowd player was sent.
type seen struct {
	kind string
	pos  mgl32.Vec3
}

// crowdCounts are what the crowd players of a process did and got, all together.
type crowdCounts struct {
	// chunks and bytes are what the server sent; refused the item requests it turned down.
	chunks, bytes, refused atomic.Int64
	// ticks are the client ticks run and late those that ran later than lateTick.
	ticks, late atomic.Int64
	// viewOf and viewHas are how many chunks belong in the players' views and how many are there,
	// summed over every look.
	viewOf, viewHas atomic.Int64
	// answers are the delays of clicks and requests, joins how long players took from dialling to
	// being in the world, views how long from there, or from a teleport, to a full view.
	answers, joins, views Latencies
	// digs are the times from starting on a block to it breaking, which is no answer delay.
	digs Latencies
	// walked is how far the players of each role walked, in walkedUnit parts of a block.
	walked []atomic.Int64
}

// crowdPlayer is one player of the crowd scenario: a client with a body, an inventory and a role.
type crowdPlayer struct {
	i     int
	role  *crowdRole
	seat  seat
	atlas *atlas
	town  town
	count *crowdCounts
	id    login.IdentityData
	self  string
	view  int32
	dial  func() (conn.Transport, error)

	// b is the client, nil while it is away. Only the player's own goroutine uses it and what
	// follows up to mu.
	b    *Bot
	body body
	// heading is where it walks, in radians; aim what it walks to, if hasAim.
	heading float64
	aim     mgl32.Vec3
	hasAim  bool
	// job is the role's own step counter, until the tick it waits for, target the block it works on.
	job, until int
	target     protocol.BlockPos
	digging    bool
	// home is where it first stood after it was put in its place.
	home    mgl32.Vec3
	hasHome bool

	// mu guards the rest, which the reading goroutine fills in.
	mu   sync.Mutex
	runs uint64 // the runtime ID the server gave it
	have map[chunkKey]bool
	seen map[uint64]seen
	byID map[int64]uint64 // runtime IDs by unique ID, which removals name
	// moved is where the server put it, not taken over yet.
	moved *mgl32.Vec3
	dim   int32
	dead  bool
	// arrived says the server ended a dimension change the client must confirm.
	arrived bool
	// full says the view was full since since.
	full  bool
	since time.Time
	// items is its inventory; window the open container's ID (0 none), box what is in it.
	items  [inventorySlots]protocol.ItemInstance
	window byte
	box    []protocol.ItemInstance
	// clicked is when it clicked a container that has not opened, asked when it sent request number
	// request, zero once answered; placed the block it placed, not confirmed yet.
	clicked, asked, placedAt time.Time
	request                  int32
	placed                   protocol.BlockPos
}

// hears are the packets a crowd player reads.
func (c *crowdPlayer) hears() []uint32 {
	return []uint32{
		packet.IDStartGame, packet.IDLevelChunk, packet.IDSubChunk, packet.IDUpdateBlock, packet.IDUpdateSubChunkBlocks, packet.IDMovePlayer,
		packet.IDChangeDimension, packet.IDPlayerAction, packet.IDUpdateAttributes, packet.IDAddActor, packet.IDRemoveActor,
		packet.IDMoveActorDelta, packet.IDInventoryContent, packet.IDInventorySlot, packet.IDItemStackResponse, packet.IDContainerOpen,
		packet.IDContainerClose, packet.IDCraftingData, packet.IDRespawn,
	}
}

// hear takes in one packet, on the goroutine that reads.
func (c *crowdPlayer) hear(pk packet.Packet) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch pk := pk.(type) {
	case *packet.StartGame:
		c.runs, c.dim = pk.EntityRuntimeID, pk.Dimension
		c.since = time.Now()
	case *packet.LevelChunk:
		k := chunkKey{pk.Dimension, pk.Position[0], pk.Position[1]}
		c.count.chunks.Add(1)
		if !c.have[k] {
			c.have[k] = true
			c.atlas.hold(k)
		}
		if n, ok := pk.SubChunkLimit.Value(); ok {
			c.atlas.air(k, dimensionBottom(pk.Dimension)+n)
		}
	case *packet.SubChunk:
		c.hearSections(pk)
	case *packet.UpdateBlock:
		if pk.Layer == 0 {
			c.atlas.set(c.dim, pk.Position, c.atlas.state(pk.NewBlockRuntimeID))
		}
		if pk.Position == c.placed && !c.placedAt.IsZero() && pk.Layer == 0 {
			if c.atlas.state(pk.NewBlockRuntimeID) == c.atlas.blocks.Air() {
				c.count.refused.Add(1)
			} else {
				c.count.answers.add(time.Since(c.placedAt))
			}
			c.placedAt = time.Time{}
		}
	case *packet.UpdateSubChunkBlocks:
		for _, e := range pk.Blocks {
			c.atlas.set(c.dim, e.BlockPos, c.atlas.state(e.BlockRuntimeID))
		}
	case *packet.MovePlayer:
		if pk.EntityRuntimeID == c.runs {
			c.put(pk.Position)
		}
	case *packet.Respawn:
		// Where the player will stand once it presses the respawn button.
		if pk.State == packet.RespawnStateReadyToSpawn {
			c.put(pk.Position)
		}
	case *packet.ChangeDimension:
		c.leaveChunks()
		c.dim = pk.Dimension
		c.put(pk.Position)
	case *packet.PlayerAction:
		c.arrived = c.arrived || pk.ActionType == protocol.PlayerActionDimensionChangeDone
	case *packet.UpdateAttributes:
		for _, a := range pk.Attributes {
			if pk.EntityRuntimeID == c.runs && a.Name == healthAttribute {
				c.dead = a.Value <= 0
			}
		}
	default:
		c.hearThings(pk)
	}
}

// hearThings takes in the packets about entities and items.
func (c *crowdPlayer) hearThings(pk packet.Packet) {
	switch pk := pk.(type) {
	case *packet.AddActor:
		c.seen[pk.EntityRuntimeID] = seen{kind: pk.EntityType, pos: pk.Position}
		c.byID[pk.EntityUniqueID] = pk.EntityRuntimeID
	case *packet.RemoveActor:
		delete(c.seen, c.byID[pk.EntityUniqueID])
		delete(c.byID, pk.EntityUniqueID)
	case *packet.MoveActorDelta:
		if e, ok := c.seen[pk.EntityRuntimeID]; ok {
			for i, v := range []protocol.Optional[float32]{pk.PositionX, pk.PositionY, pk.PositionZ} {
				if at, moved := v.Value(); moved {
					e.pos[i] = at
				}
			}
			c.seen[pk.EntityRuntimeID] = e
		}
	case *packet.InventoryContent:
		if pk.WindowID == protocol.WindowIDInventory {
			copy(c.items[:], pk.Content)
		} else if byte(pk.WindowID) == c.window {
			c.box = pk.Content
		}
	case *packet.InventorySlot:
		if pk.WindowID == protocol.WindowIDInventory && pk.Slot < inventorySlots {
			c.items[pk.Slot] = pk.NewItem
		} else if byte(pk.WindowID) == c.window && int(pk.Slot) < len(c.box) {
			c.box[pk.Slot] = pk.NewItem
		}
	case *packet.ItemStackResponse:
		c.hearAnswers(pk)
	case *packet.ContainerOpen:
		c.window, c.box = pk.WindowID, nil
		if !c.clicked.IsZero() {
			c.count.answers.add(time.Since(c.clicked))
			c.clicked = time.Time{}
		}
	case *packet.ContainerClose:
		c.window, c.box = 0, nil
	case *packet.CraftingData:
		c.atlas.learn(pk)
	}
}

// hearSections keeps the sub chunks the server answered with.
func (c *crowdPlayer) hearSections(pk *packet.SubChunk) {
	for i := range pk.SubChunkEntries {
		e := &pk.SubChunkEntries[i]
		payload, ok := e.RawPayload.Value()
		y := pk.Position[1] + int32(e.Offset[1])
		if e.Result != protocol.SubChunkResultSuccessAllAir && (!ok || e.Result != protocol.SubChunkResultSuccess) {
			continue
		}
		// A sub chunk that cannot be read stays unknown: the bot then stands still there, which
		// the counts of what the roles did show.
		_ = c.atlas.put(sectionKey{pk.Dimension, pk.Position[0] + int32(e.Offset[0]), y, pk.Position[2] + int32(e.Offset[2])}, payload)
	}
}

// hearAnswers takes over what an item request changed.
func (c *crowdPlayer) hearAnswers(pk *packet.ItemStackResponse) {
	for _, r := range pk.Responses {
		if r.RequestID == c.request && !c.asked.IsZero() {
			c.count.answers.add(time.Since(c.asked))
			c.asked = time.Time{}
		}
		if r.Status != protocol.ItemStackResponseStatusOK {
			c.count.refused.Add(1)
			continue
		}
		for _, in := range r.ContainerInfo {
			for _, s := range in.SlotInfo {
				var it *protocol.ItemInstance
				switch {
				case in.Container.ContainerID == protocol.ContainerCombinedHotBarAndInventory && s.Slot < inventorySlots:
					it = &c.items[s.Slot]
				case in.Container.ContainerID == protocol.ContainerLevelEntity && int(s.Slot) < len(c.box):
					it = &c.box[s.Slot]
				default:
					continue
				}
				it.StackNetworkID, it.Stack.Count = s.StackNetworkID, uint16(s.Count)
			}
		}
	}
}

// put has the body taken to pos, the eyes, on its next tick and starts the clock of its view.
func (c *crowdPlayer) put(pos mgl32.Vec3) {
	feet := pos.Sub(mgl32.Vec3{0, posHeight, 0})
	c.moved, c.full, c.since = &feet, false, time.Now()
}

// leaveChunks forgets every chunk, as a client that changes dimension does.
func (c *crowdPlayer) leaveChunks() {
	for k := range c.have {
		c.atlas.release(k, clientSections())
	}
	clear(c.have)
	clear(c.seen)
	clear(c.byID)
}

// learn keeps the recipes' network IDs, once a process.
func (a *atlas) learn(pk *packet.CraftingData) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.recipes) > 0 {
		return
	}
	for i := range pk.ShapedRecipes {
		a.recipes[pk.ShapedRecipes[i].RecipeID] = pk.ShapedRecipes[i].RecipeNetworkID
	}
}

// join logs the player in.
func (c *crowdPlayer) join(ctx context.Context) error {
	c.mu.Lock()
	c.have, c.seen, c.byID = map[chunkKey]bool{}, map[uint64]seen{}, map[int64]uint64{}
	c.moved, c.dead, c.window, c.arrived = nil, false, 0, false
	c.clicked, c.asked, c.placedAt = time.Time{}, time.Time{}, time.Time{}
	c.full = false
	c.mu.Unlock()
	start := time.Now()
	mc, err := c.dial()
	if err != nil {
		return err
	}
	b, err := joinOver(ctx, countingConn{mc, &c.count.bytes}, c.id, c.self, uint64(botSeed+c.i), &c.count.digs, nil, c.view, c)
	if err != nil {
		return err
	}
	c.count.joins.add(time.Since(start))
	c.b, c.body, c.digging = b, body{feet: b.Feet()}, false
	return nil
}

// leave closes the connection and forgets the world.
func (c *crowdPlayer) leave() {
	if c.b != nil {
		_ = c.b.Close()
		c.b = nil
	}
	c.mu.Lock()
	c.leaveChunks()
	c.mu.Unlock()
}

// countingConn counts the bytes a transport reads.
type countingConn struct {
	conn.Transport
	n *atomic.Int64
}

// ReadPacket reads the next batch.
func (c countingConn) ReadPacket() ([]byte, error) {
	b, err := c.Transport.ReadPacket()
	c.n.Add(int64(len(b)))
	return b, err
}

// run plays the player until ctx ends or its connection does.
func (c *crowdPlayer) run(ctx context.Context) error {
	defer c.leave()
	t := time.NewTicker(world.TickDuration)
	defer t.Stop()
	due := time.Now()
	for tick := c.i; ; tick++ {
		c.count.ticks.Add(1)
		if time.Since(due) > lateTick {
			c.count.late.Add(1)
		}
		if err := c.tick(ctx, tick); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case due = <-t.C:
		}
	}
}

// tick is one client tick: take over what the server did to the player, play the role, send the input.
func (c *crowdPlayer) tick(ctx context.Context, tick int) error {
	last := c.b.Pos
	c.mu.Lock()
	moved, dead, arrived := c.moved, c.dead, c.arrived
	c.moved, c.arrived = nil, false
	c.body.dim = c.dim
	c.mu.Unlock()
	if moved != nil {
		c.body.feet, c.body.fall, c.hasAim, c.digging = *moved, 0, false, false
		last = moved.Add(mgl32.Vec3{0, posHeight, 0})
	}
	if arrived {
		if err := c.b.Send(&packet.PlayerAction{EntityRuntimeID: c.b.RuntimeID, ActionType: protocol.PlayerActionDimensionChangeDone}); err != nil {
			return err
		}
	}
	var actions []protocol.PlayerBlockAction
	switch {
	case dead:
		if tick%respawnEvery == 0 {
			if err := c.b.Send(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: c.b.RuntimeID},
				&packet.PlayerAction{EntityRuntimeID: c.b.RuntimeID, ActionType: protocol.PlayerActionRespawn}); err != nil {
				return err
			}
		}
	default:
		var err error
		if actions, err = c.role.play(ctx, c, tick); err != nil {
			return err
		}
		if c.b == nil {
			return errAway
		}
		c.move()
	}
	if tick%viewEvery == 0 {
		c.look()
	}
	c.b.MoveTo(c.body.feet)
	flags := &c.b.NextInput.InputData
	setFlag(flags, packet.InputFlagVerticalCollision, c.body.ground)
	setFlag(flags, packet.InputFlagHorizontalCollision, c.body.blocked)
	setFlag(flags, packet.InputFlagHandledTeleport, moved != nil)
	return c.b.Input(last, actions)
}

// setFlag sets or clears an input flag.
func setFlag(f *protocol.InputFlags, flag int, on bool) {
	if on {
		f.Set(flag)
		return
	}
	f.Unset(flag)
}

// move walks the body on its way, or lets it fall and stand.
func (c *crowdPlayer) move() {
	var dx, dz float32
	if c.hasAim {
		c.heading = math.Atan2(float64(c.aim[2]-c.body.feet[2]), float64(c.aim[0]-c.body.feet[0]))
		dx, dz = float32(math.Cos(c.heading))*walkSpeed, float32(math.Sin(c.heading))*walkSpeed
		c.b.NextInput.Yaw = float32(c.heading*180/math.Pi) - 90
		c.b.NextInput.HeadYaw = c.b.NextInput.Yaw
	}
	from := c.body.feet
	c.body.step(c.atlas, dx, dz)
	c.count.walked[c.seat.role].Add(int64(flat(from, c.body.feet) * walkedUnit))
}

// look counts how much of the view is there, times the first full one, and lets go of the chunks
// far behind.
func (c *crowdPlayer) look() {
	at := blockAt(c.body.feet)
	x, z, r := at[0]>>4, at[2]>>4, c.view-viewRing
	c.mu.Lock()
	defer c.mu.Unlock()
	of, has := int64(0), int64(0)
	for dx := -r; dx <= r; dx++ {
		for dz := -r; dz <= r; dz++ {
			if dx*dx+dz*dz > r*r {
				continue
			}
			of++
			if c.have[chunkKey{c.dim, x + dx, z + dz}] {
				has++
			}
		}
	}
	c.count.viewOf.Add(of)
	c.count.viewHas.Add(has)
	if !c.full && has == of {
		c.full = true
		c.count.views.add(time.Since(c.since))
	}
	far := c.view + 2*viewRing
	for k := range c.have {
		if dx, dz := k.x-x, k.z-z; dx*dx+dz*dz > far*far {
			delete(c.have, k)
			c.atlas.release(k, clientSections())
		}
	}
}
