package sim

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

const (
	// strideTicks is how long a wanderer keeps one way, reached how near to its aim it stops.
	strideTicks = 100
	reached     = 1.2
	// workEvery is how many ticks a worker takes for one click or item move.
	workEvery = 8
	// logsTaken and logsBack are how many logs a crafter takes out of its chest and puts back.
	logsTaken = 8
	logsBack  = 4
	// planksMade is how many planks one log makes, stackFull a full stack of them.
	planksMade = 4
	stackFull  = 64
	// mineReach is how far down a miner goes before its tunnel turns level.
	mineBottom = 0
	// patience is how many ticks a miner stays at one block before it gives up on it.
	patience = 200
	// attackEvery is how many ticks pass between two hits, attackReach from how near, huntRange
	// how far a fighter looks for something to fight.
	attackEvery = 10
	attackReach = 2.8
	huntRange   = 32
	// leverEvery is how many ticks pass between two flicks of a lever.
	leverEvery = 40
	// netherStay is how long a traveller stays in each dimension before it goes back.
	netherStay = 30 * 20
	// stayTicks and awayTime are how long a visitor plays and how long it is away.
	stayTicks = 45 * 20
	awayTime  = 3 * time.Second
	// goldenAngle spreads any number of players evenly around the town.
	goldenAngle = 2.399963
	// netherID is the Nether as clients number dimensions.
	netherID = 1
)

// errAway is a player whose role closed its connection and could not come back.
var errAway = errors.New("sim: player is away")

// crowdRole is one way of playing in the crowd.
type crowdRole struct {
	// name is how the mix names it, about says what it does.
	name, about string
	// share is its part of the players, out of all roles' shares, unless the mix says otherwise.
	share int
	// play is one client tick: it sets the player's aim, clicks, and returns the block actions.
	play func(ctx context.Context, c *crowdPlayer, tick int) ([]protocol.PlayerBlockAction, error)
	// kit is what the player gets when it comes and after each death, hotbar first.
	kit []kitItem
	// out is how far from the town the player is put and apart how much further each next one
	// of the role; 0 out leaves it in the town. together is how many share one place.
	out, apart, together int
	// proof is the deed that shows the role was played, least how many of them each of its
	// players does a minute at the very least. A run with less is not valid.
	proof deed
	least float64
}

// kitItem is one stack of a kit.
type kitItem struct {
	name  string
	count int
}

// The roles' names, which a mix and the reports use.
const (
	// roleExplore names the role that walks over new terrain.
	roleExplore = "explore"
	// roleTown names the role that walks about in the town.
	roleTown = "town"
	// roleMine names the role that digs a tunnel.
	roleMine = "mine"
	// roleCraft names the role that crafts.
	roleCraft = "craft"
	// roleFarm names the role that farms.
	roleFarm = "farm"
	// roleFight names the role that hunts mobs.
	roleFight = "fight"
	// roleRedstone names the role that flicks levers.
	roleRedstone = "redstone"
	// roleNether names the role that travels to the Nether.
	roleNether = "nether"
	// roleDie names the role that dies and respawns.
	roleDie = "die"
	// roleVisit names the role that leaves and joins again.
	roleVisit = "visit"
)

// crowdRoles are the roles, a new list each call.
func crowdRoles() []crowdRole {
	food := kitItem{itemname.CookedBeef, 16}
	return []crowdRole{
		{name: roleExplore, about: "walks away from the town over new terrain", share: 20, play: playExplorer, kit: []kitItem{food}, out: 600, apart: 250, together: 1, proof: deedWalk, least: 60},
		{name: roleTown, about: "walks about in the town among the others", share: 20, play: playTownie, kit: []kitItem{food}, proof: deedWalk, least: 60},
		{name: roleMine, about: "digs a tunnel and fills it behind", share: 15, play: playMiner, kit: []kitItem{{itemname.IronPickaxe, 1}, {blockname.Cobblestone, 64}, {itemname.IronPickaxe, 1}, food}, out: 400, apart: 200, together: 1, proof: deedBreak, least: 2},
		{name: roleCraft, about: "moves items through a chest and crafts", share: 10, play: playCrafter, kit: []kitItem{food}, proof: deedCraft, least: 2},
		{name: roleFarm, about: "grows, harvests and sows wheat, feeds the cows", share: 8, play: playFarmer, kit: []kitItem{{itemname.WheatSeeds, 64}, {itemname.BoneMeal, 64}, {blockname.Wheat, 64}, food}, proof: deedPlace, least: 2},
		{name: roleFight, about: "hunts the nearest mob with a sword", share: 12, play: playFighter, kit: []kitItem{{itemname.IronSword, 1}, {itemname.IronSword, 1}, food}, out: 500, apart: 400, together: 4, proof: deedKill, least: 0.2},
		{name: roleRedstone, about: "flicks levers beside the running machines", share: 5, play: playLever, kit: []kitItem{food}, proof: deedUse, least: 5},
		// No traveller ever reaches the Nether in a run yet, so only a mix that names it has any.
		{name: roleNether, about: "goes through the portal and back", share: 0, play: playTraveller, kit: []kitItem{food}, proof: deedPortal, least: 0.5},
		{name: roleDie, about: "walks about, dies and comes back", share: 3, play: playTownie, kit: []kitItem{food}, proof: deedRespawn, least: 0.5},
		{name: roleVisit, about: "leaves the server and joins again", share: 3, play: playVisitor, kit: []kitItem{food}, proof: deedJoin, least: 0.3},
	}
}

// parseMix is the roles with the shares text gives, such as "explore=50,town=50"; a role it does
// not name gets none. An empty text keeps the roles' own shares.
func parseMix(text string) ([]crowdRole, error) {
	roles := crowdRoles()
	if text == "" {
		return roles, nil
	}
	for i := range roles {
		roles[i].share = 0
	}
	total := 0
	for part := range strings.SplitSeq(text, ",") {
		name, share, _ := strings.Cut(strings.TrimSpace(part), "=")
		at := slices.IndexFunc(roles, func(r crowdRole) bool { return r.name == name })
		n, err := strconv.Atoi(share)
		if at < 0 || err != nil || n < 0 {
			return nil, fmt.Errorf("sim: %q is no share of a role", part)
		}
		roles[at].share = n
		total += n
	}
	if total == 0 {
		return nil, errors.New("sim: the mix has no players")
	}
	return roles, nil
}

// seat is who player i is: its role and which of the role's players it is, from 0.
type seat struct{ role, nth int }

// deal gives n players their roles so that any first few of them have about the same mix: each
// next player gets the role furthest behind its share.
func deal(roles []crowdRole, n int) []seat {
	total := 0
	for _, r := range roles {
		total += r.share
	}
	given := make([]int, len(roles))
	out := make([]seat, n)
	for i := range out {
		best, behind := 0, math.Inf(-1)
		for r := range roles {
			if d := float64(roles[r].share*(i+1))/float64(total) - float64(given[r]); d > behind {
				best, behind = r, d
			}
		}
		out[i] = seat{role: best, nth: given[best]}
		given[best]++
	}
	return out
}

// homeOf is where the nth player of a role that plays outside the town starts, from above.
func (r *crowdRole) homeOf(nth int) (x, z int) {
	group := float64(nth / r.together)
	angle, dist := group*goldenAngle, float64(r.out)+group*float64(r.apart)
	return int(math.Cos(angle) * dist), int(math.Sin(angle) * dist)
}

// go to walks towards pos and reports whether the player is there.
func (c *crowdPlayer) goTo(pos mgl32.Vec3) bool {
	if flat(c.body.feet, pos) < reached {
		c.hasAim = false
		return true
	}
	c.aim, c.hasAim = pos, true
	return false
}

// wander walks from one random place within reach of mid to the next.
func (c *crowdPlayer) wander(tick int, mid mgl32.Vec3, reach float32) {
	if c.hasAim && tick < c.until && flat(c.body.feet, c.aim) > reached {
		return
	}
	c.until = tick + strideTicks
	c.aim = mid.Add(mgl32.Vec3{(c.b.Rand.Float32()*2 - 1) * reach, 0, (c.b.Rand.Float32()*2 - 1) * reach})
	c.hasAim = true
}

// playExplorer walks straight away from the town, turning a little where something is in the way.
func playExplorer(_ context.Context, c *crowdPlayer, tick int) ([]protocol.PlayerBlockAction, error) {
	if !c.hasAim {
		c.job = 0
		c.heading = math.Atan2(float64(c.body.feet[2]), float64(c.body.feet[0]))
	}
	if c.body.blocked && !c.body.ground && tick%strideTicks == 0 {
		c.heading += c.b.Rand.Float64()*math.Pi - math.Pi/2
	}
	c.aim = c.body.feet.Add(mgl32.Vec3{float32(math.Cos(c.heading)) * sectionSide, 0, float32(math.Sin(c.heading)) * sectionSide})
	c.hasAim = true
	return nil, nil
}

// playTownie walks about in the town.
func playTownie(_ context.Context, c *crowdPlayer, tick int) ([]protocol.PlayerBlockAction, error) {
	c.wander(tick, c.town.middle(), townSide/2-sectionSide/2)
	return nil, nil
}

// playVisitor walks about in the town, leaves and comes back.
func playVisitor(ctx context.Context, c *crowdPlayer, tick int) ([]protocol.PlayerBlockAction, error) {
	if c.job++; c.job%stayTicks != 0 {
		return playTownie(ctx, c, tick)
	}
	c.leave()
	select {
	case <-ctx.Done():
		return nil, errAway
	case <-time.After(awayTime):
	}
	if err := c.join(ctx); err != nil {
		return nil, err
	}
	return nil, nil
}

// find is the first hotbar slot holding an item, and its network ID.
func (c *crowdPlayer) find(name string) (slot, id int32, ok bool) {
	t, known := c.atlas.items.ByName(name)
	if !known {
		return 0, 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range int32(hotbarSlots) {
		if s := c.items[i].Stack; s.NetworkID == int32(t.ID) && s.Count > 0 {
			return i, s.NetworkID, true
		}
	}
	return 0, 0, false
}

// click uses the item named, or the hand for an empty name, on the top face of a block.
func (c *crowdPlayer) click(pos protocol.BlockPos, item string) error {
	d := &protocol.UseItemTransactionData{
		ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput, BlockPosition: pos,
		BlockFace: int32(cube.FaceUp), Position: c.b.Pos, ClickedPosition: mgl32.Vec3{0.5, 0.5, 0.5},
	}
	d.HotBarSlot = handSlot
	if item != "" {
		slot, id, ok := c.find(item)
		if !ok {
			return nil
		}
		d.HotBarSlot, d.HeldItem.Stack = slot, protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: id}, Count: 1}
	}
	return c.b.Send(&packet.InventoryTransaction{TransactionData: d})
}

// touch hits or uses the item named on an entity.
func (c *crowdPlayer) touch(id uint64, action int32, item string) error {
	d := &protocol.UseItemOnEntityTransactionData{TargetEntityRuntimeID: id, ActionType: action, Position: c.b.Pos}
	if slot, net, ok := c.find(item); ok {
		d.HotBarSlot, d.HeldItem.Stack = slot, protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: net}, Count: 1}
	}
	return c.b.Send(&packet.InventoryTransaction{TransactionData: d})
}

// nearest is the closest entity within reach that ok takes.
func (c *crowdPlayer) nearest(reach float64, ok func(kind string) bool) (id uint64, at mgl32.Vec3, found bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.seen {
		if d := float64(e.pos.Sub(c.body.feet).Len()); d < reach && ok(e.kind) {
			id, at, reach, found = k, e.pos, d, true
		}
	}
	return id, at, found
}

// prey is what a fighter hunts: monsters and the animals players kill for food.
func prey(kind string) bool {
	return slices.Contains([]string{
		entityname.Zombie, entityname.Skeleton, entityname.Spider, entityname.Husk, entityname.Drowned, entityname.ZombieVillagerV2,
		entityname.Cow, entityname.Pig, entityname.Sheep, entityname.Chicken, entityname.Creeper,
	}, kind)
}

// playFighter goes for the nearest mob and hits it.
func playFighter(_ context.Context, c *crowdPlayer, tick int) ([]protocol.PlayerBlockAction, error) {
	id, at, ok := c.nearest(huntRange, prey)
	if !ok {
		if !c.hasHome && c.body.ground {
			c.home, c.hasHome = c.body.feet, true
		}
		c.wander(tick, c.home, huntRange)
		return nil, nil
	}
	c.goTo(at)
	if tick%attackEvery != 0 || float64(at.Sub(c.body.feet).Len()) > attackReach {
		return nil, nil
	}
	return nil, c.touch(id, protocol.UseItemOnEntityActionAttack, itemname.IronSword)
}

// playMiner digs a stair down, then a level tunnel, two blocks high, and puts a cobblestone
// behind itself every few steps.
func playMiner(_ context.Context, c *crowdPlayer, tick int) ([]protocol.PlayerBlockAction, error) {
	if !c.body.ground && !c.digging {
		return nil, nil
	}
	feet := blockAt(c.body.feet)
	way := protocol.BlockPos{1, 0, 0}
	if c.i%2 == 1 {
		way = protocol.BlockPos{0, 0, 1}
	}
	front := protocol.BlockPos{feet[0] + way[0], feet[1], feet[2] + way[2]}
	if c.digging {
		if state, _ := c.atlas.block(c.body.dim, c.target); c.atlas.solid(state) && tick < c.until {
			return []protocol.PlayerBlockAction{{Action: protocol.PlayerActionContinueDestroyBlock, BlockPos: c.target, Face: faceUp}}, nil
		}
		c.digging = false
		return []protocol.PlayerBlockAction{{Action: protocol.PlayerActionAbortBreak, BlockPos: c.target, Face: faceUp}}, nil
	}
	down := int32(0)
	if feet[1] > mineBottom {
		down = 1
	}
	for dy := int32(1); dy >= -down; dy-- {
		pos := protocol.BlockPos{front[0], front[1] + dy, front[2]}
		if state, _ := c.atlas.block(c.body.dim, pos); c.atlas.solid(state) {
			c.hasAim, c.digging, c.target, c.until = false, true, pos, tick+patience
			return []protocol.PlayerBlockAction{{Action: protocol.PlayerActionStartBreak, BlockPos: pos, Face: faceUp}}, nil
		}
	}
	mid := mgl32.Vec3{float32(front[0]) + 0.5, 0, float32(front[2]) + 0.5}
	c.aim, c.hasAim = mid, true
	if c.job++; c.job%strideTicks == 0 {
		behind := protocol.BlockPos{feet[0] - way[0], feet[1] + down - 1, feet[2] - way[2]}
		return nil, c.build(behind, blockname.Cobblestone)
	}
	return nil, nil
}

// build puts a block on top of the one at pos and starts the clock of the server's answer. Where
// something stands already it does nothing: the server would answer only when that changes.
func (c *crowdPlayer) build(pos protocol.BlockPos, item string) error {
	at := protocol.BlockPos{pos[0], pos[1] + 1, pos[2]}
	if state, known := c.atlas.block(c.body.dim, at); !known || state != c.atlas.blocks.Air() {
		return nil
	}
	// Without the item click sends nothing, and a clock started for it would time a later change
	// of the block by someone else.
	if _, _, ok := c.find(item); !ok {
		return nil
	}
	c.mu.Lock()
	c.placed, c.placedAt = at, time.Now()
	c.mu.Unlock()
	return c.click(pos, item)
}

// solid reports whether a state is something to dig: it stops a body and can be broken.
func (a *atlas) solid(state uint32) bool {
	p := a.blocks.Properties(state)
	return len(p.Collision) > 0 && p.DestroyTime >= 0
}

// playFarmer walks along its field: it breaks what is there, sows and gives bone meal, and
// feeds a cow in between.
func playFarmer(_ context.Context, c *crowdPlayer, tick int) ([]protocol.PlayerBlockAction, error) {
	field := c.town.plot(plotFarm, c.nth())
	if !c.goTo(blockMiddle(field.Add(cube.Pos{fieldSide / 2, 0, fieldSide / 2}))) || tick%workEvery != 0 {
		return nil, nil
	}
	c.job++
	k := c.job / 4 % (fieldSide * fieldSide)
	soil := field.Add(cube.Pos{k % fieldSide, -1, k / fieldSide})
	crop := protocol.BlockPos{int32(soil[0]), int32(soil[1]) + 1, int32(soil[2])}
	ground := protocol.BlockPos{crop[0], crop[1] - 1, crop[2]}
	switch c.job % 4 {
	case 0:
		return []protocol.PlayerBlockAction{{Action: protocol.PlayerActionStartBreak, BlockPos: crop, Face: faceUp}}, nil
	case 1:
		return nil, c.build(ground, itemname.WheatSeeds)
	case 2:
		return nil, c.click(crop, itemname.BoneMeal)
	}
	if id, _, ok := c.nearest(attackReach*2, func(kind string) bool { return kind == entityname.Cow }); ok {
		return nil, c.touch(id, protocol.UseItemOnEntityActionInteract, blockname.Wheat)
	}
	return nil, nil
}

// playLever flicks the lever of its machine.
func playLever(_ context.Context, c *crowdPlayer, tick int) ([]protocol.PlayerBlockAction, error) {
	at := c.town.plot(plotMachine, c.nth())
	if !c.goTo(blockMiddle(at.Add(cube.Pos{0, 0, 2}))) || tick%leverEvery != 0 {
		return nil, nil
	}
	return nil, c.click(protocol.BlockPos{int32(at[0]), int32(at[1]), int32(at[2])}, "")
}

// playTraveller goes through the town's portal, looks about in the Nether and comes back.
func playTraveller(_ context.Context, c *crowdPlayer, tick int) ([]protocol.PlayerBlockAction, error) {
	inNether := c.body.dim == netherID
	if inNether && !c.hasHome {
		c.home, c.hasHome, c.job = c.body.feet, true, 0
	}
	if !inNether && c.hasHome {
		c.hasHome, c.job = false, 0
	}
	if c.job++; c.job < netherStay {
		mid := c.town.middle()
		if inNether {
			mid = c.home
		}
		c.wander(tick, mid, sectionSide)
		return nil, nil
	}
	if inNether {
		c.goTo(c.home)
		return nil, nil
	}
	c.goTo(blockMiddle(c.town.plot(plotPortal, c.nth()).Add(cube.Pos{1, 1, 0})))
	return nil, nil
}

// playCrafter opens its chest, takes logs, puts some back and crafts planks at its table.
func playCrafter(_ context.Context, c *crowdPlayer, tick int) ([]protocol.PlayerBlockAction, error) {
	at := c.town.plot(plotCraft, c.nth())
	if !c.goTo(blockMiddle(at.Add(cube.Pos{0, 0, 2}))) || tick%workEvery != 0 || c.busy() {
		return nil, nil
	}
	c.job++
	table := at.Add(cube.Pos{tableAside, 0, 0})
	switch c.job % 8 {
	case 1:
		return nil, c.open(at)
	case 2:
		return nil, c.moveLogs(true, logsTaken)
	case 3:
		return nil, c.moveLogs(false, logsBack)
	case 4, 0:
		return nil, c.shut()
	case 5:
		return nil, c.open(table)
	case 6:
		return nil, c.craftPlanks()
	}
	return nil, c.dropPlanks()
}

// open clicks a block that opens a window and starts the clock of the window's coming.
func (c *crowdPlayer) open(at cube.Pos) error {
	c.mu.Lock()
	c.clicked = time.Now()
	c.mu.Unlock()
	return c.click(protocol.BlockPos{int32(at[0]), int32(at[1]), int32(at[2])}, "")
}

// shut closes the open window.
func (c *crowdPlayer) shut() error {
	c.mu.Lock()
	window := c.window
	c.window, c.box = 0, nil
	c.mu.Unlock()
	return c.b.Send(&packet.ContainerClose{WindowID: window})
}

// nth is which of its role's players this is.
func (c *crowdPlayer) nth() int { return c.seat.nth }

// busy reports whether an answer is still out; one that never comes is given up as refused.
func (c *crowdPlayer) busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range []*time.Time{&c.clicked, &c.asked} {
		if t.IsZero() {
			continue
		}
		if time.Since(*t) < unanswered {
			return true
		}
		*t = time.Time{}
		c.count.refused.Add(1)
	}
	return false
}

// slotWith is a slot of items holding between least and most of an item; with least 0 an empty
// slot does too.
func slotWith(items []protocol.ItemInstance, id int32, least, most int) (int, bool) {
	for i, it := range items {
		n := int(it.Stack.Count)
		if it.Stack.NetworkID == id && n > 0 && n >= least && n <= most {
			return i, true
		}
	}
	if least > 0 {
		return 0, false
	}
	at := slices.IndexFunc(items, func(it protocol.ItemInstance) bool { return it.Stack.Count == 0 || it.Stack.NetworkID == 0 })
	return at, at >= 0
}

// slotInfo names a slot of a container in an item request.
func slotInfo(container byte, slot int, items []protocol.ItemInstance) protocol.StackRequestSlotInfo {
	info := protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: container}, Slot: byte(slot)}
	if slot < len(items) {
		info.StackNetworkID = items[slot].StackNetworkID
	}
	return info
}

// ask sends an item request and starts the clock of its answer. Under c.mu.
func (c *crowdPlayer) ask(actions ...protocol.StackRequestAction) error {
	c.request -= 2 // a client's request numbers are odd and go down
	c.asked = time.Now()
	return c.b.Send(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: c.request, Actions: actions}}})
}

// moveLogs moves n logs out of the open chest, or back into it.
func (c *crowdPlayer) moveLogs(out bool, n int) error {
	log, ok := c.atlas.items.ByName(blockname.OakLog)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !ok || c.window == 0 {
		return nil
	}
	from, to, a, b := c.box, c.items[:], byte(protocol.ContainerLevelEntity), byte(protocol.ContainerCombinedHotBarAndInventory)
	if !out {
		from, to, a, b = to, from, b, a
	}
	src, okS := slotWith(from, int32(log.ID), n, stackFull)
	dst, okD := slotWith(to, int32(log.ID), 0, stackFull-n)
	if !okS || !okD {
		return nil
	}
	take := &protocol.TakeStackRequestAction{}
	take.Count, take.Source, take.Destination = byte(n), slotInfo(a, src, from), slotInfo(b, dst, to)
	id := from[src].Stack.ItemType
	if err := c.ask(take); err != nil {
		return err
	}
	to[dst].Stack.ItemType = id
	return nil
}

// craftPlanks turns one log into planks by the recipe book.
func (c *crowdPlayer) craftPlanks() error {
	log, okL := c.atlas.items.ByName(blockname.OakLog)
	planks, okP := c.atlas.items.ByName(blockname.OakPlanks)
	c.atlas.mu.RLock()
	recipe, known := c.atlas.recipes[blockname.OakPlanks]
	c.atlas.mu.RUnlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	src, okS := slotWith(c.items[:], int32(log.ID), 1, stackFull)
	dst, okD := slotWith(c.items[:], int32(planks.ID), 0, stackFull-planksMade)
	if !okL || !okP || !known || !okS || !okD {
		return nil
	}
	use := &protocol.ConsumeStackRequestAction{}
	use.Count, use.Source = 1, slotInfo(protocol.ContainerCombinedHotBarAndInventory, src, c.items[:])
	take := &protocol.TakeStackRequestAction{}
	take.Count, take.Source = planksMade, slotInfo(protocol.ContainerCreatedOutput, createdSlot, nil)
	take.Destination = slotInfo(protocol.ContainerCombinedHotBarAndInventory, dst, c.items[:])
	c.items[dst].Stack.NetworkID = int32(planks.ID)
	return c.ask(&protocol.AutoCraftRecipeStackRequestAction{RecipeNetworkID: recipe, NumberOfCrafts: 1}, use, take)
}

// dropPlanks throws a stack of planks away once it is half full.
func (c *crowdPlayer) dropPlanks() error {
	planks, ok := c.atlas.items.ByName(blockname.OakPlanks)
	c.mu.Lock()
	defer c.mu.Unlock()
	src, has := slotWith(c.items[:], int32(planks.ID), stackFull/2, stackFull)
	if !ok || !has {
		return nil
	}
	return c.ask(&protocol.DropStackRequestAction{Count: byte(c.items[src].Stack.Count), Source: slotInfo(protocol.ContainerCombinedHotBarAndInventory, src, c.items[:])})
}
