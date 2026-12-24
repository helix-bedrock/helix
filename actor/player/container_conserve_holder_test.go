package player

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// holderBlock is a block of TestHoldersConserve that keeps items players click into it.
type holderBlock struct {
	at     cube.Pos
	name   string
	states map[string]any
	// face is the side that takes clicks.
	face cube.Face
}

// holderBlocks are the blocks of TestHoldersConserve: one of each that takes an item from the hand.
var holderBlocks = []holderBlock{
	{at: cube.Pos{2, 1, 2}, name: blockname.Frame, states: map[string]any{statename.FacingDirection: int32(cube.FaceUp)}, face: cube.FaceUp},
	{at: cube.Pos{3, 1, 2}, name: blockname.GlowFrame, states: map[string]any{statename.FacingDirection: int32(cube.FaceUp)}, face: cube.FaceUp},
	{at: cube.Pos{4, 1, 2}, name: blockname.Lectern, face: cube.FaceUp},
	{at: cube.Pos{5, 1, 2}, name: blockname.OakShelf, states: map[string]any{statename.CardinalDirection: "south"}, face: cube.FaceSouth},
	{at: cube.Pos{6, 1, 2}, name: blockname.OakShelf, states: map[string]any{statename.CardinalDirection: "south", statename.PoweredBit: uint8(1)}, face: cube.FaceSouth},
	{at: cube.Pos{2, 1, 5}, name: blockname.ChiseledBookshelf, states: map[string]any{statename.Direction: int32(0)}, face: cube.FaceSouth},
	{at: cube.Pos{3, 1, 7}, name: blockname.DecoratedPot, face: cube.FaceUp},
	{at: cube.Pos{4, 1, 7}, name: blockname.Jukebox, face: cube.FaceUp},
	{at: cube.Pos{5, 1, 7}, name: blockname.Campfire, face: cube.FaceUp},
	{at: cube.Pos{6, 1, 7}, name: blockname.SoulCampfire, face: cube.FaceUp},
}

// holderItems are the items the players of TestHoldersConserve have: what each holder takes, with tags and without.
func holderItems() []ItemStack {
	page := map[string]any{nbtkey.Pages: []any{item.BookPage("one", ""), item.BookPage("two", "")}}
	return []ItemStack{
		{Name: itemname.WritableBook, Count: 1, Tag: page}, {Name: itemname.WrittenBook, Count: 5, Tag: map[string]any{item.BookTitleTag: "t", item.BookAuthorTag: "a", nbtkey.Pages: page[nbtkey.Pages]}},
		{Name: itemname.EnchantedBook, Count: 1}, {Name: itemname.Book, Count: 9}, {Name: itemname.MusicDiscCat, Count: 1},
		{Name: itemname.DiamondSword, Count: 1, Tag: map[string]any{nbtkey.Damage: int32(7)}}, {Name: itemname.DiamondHelmet, Count: 1}, {Name: itemname.IronShovel, Count: 1},
		{Name: itemname.Beef, Count: 20}, {Name: itemname.Emerald, Count: 33}, {Name: itemname.Bow, Count: 1, Tag: map[string]any{nbtkey.Damage: int32(3)}},
	}
}

// holdersScene is two players clicking items into and out of the same blocks and armour stand.
type holdersScene struct {
	players []*Player
	// actor is who did the last step.
	actor   *Player
	rng     *rand.Rand
	stand   *Mob
	dropped map[string]int
	// took is how often each holder took a click with something in hand.
	took map[string]int
}

// key names an item with all it carries, so one that changed is told from one that did not.
func (s *holdersScene) key(it ItemStack) string {
	return fmt.Sprint(it.Name, it.Meta, it.NBT(0, false)[nbtkey.Tag])
}

// add counts it, if it is one of the scene's items and not the holder's own block.
func (s *holdersScene) add(n map[string]int, it ItemStack) {
	for _, k := range holderItems() {
		if it.Name == k.Name && !it.Empty() {
			n[s.key(it)] += int(it.Count)
			return
		}
	}
}

// held are the items a holder's block entity keeps.
func (s *holdersScene) held(be world.BlockEntity) []ItemStack {
	switch be := be.(type) {
	case *ItemFrame:
		return []ItemStack{be.item}
	case *Lectern:
		return []ItemStack{be.book}
	case *Shelf:
		return be.items[:]
	case *Bookshelf:
		return be.items[:]
	case *DecoratedPot:
		return []ItemStack{be.item}
	case *jukeboxEntity:
		return []ItemStack{be.record}
	case *Campfire:
		return be.items[:]
	}
	return nil
}

// total is every item there is.
func (s *holdersScene) total(r *world.Region) map[string]int {
	n := maps.Clone(s.dropped)
	for _, p := range s.players {
		for _, l := range [][]ItemStack{p.inventory.main[:], p.inventory.armor[:], p.inventory.offhand[:], p.inventory.ui[:]} {
			for _, it := range l {
				s.add(n, it)
			}
		}
	}
	for _, b := range holderBlocks {
		if be, ok := r.BlockEntity(b.at); ok {
			for _, it := range s.held(be) {
				s.add(n, it)
			}
		}
	}
	if !s.stand.gone {
		for _, it := range s.stand.items.stacks {
			s.add(n, it)
		}
	}
	return n
}

// wore takes a tool a step wore into the count: the only change of an item a step may make.
func (s *holdersScene) wore(n map[string]int, was, now ItemStack) {
	had, _ := was.Tag[nbtkey.Damage].(int32)
	if has, _ := now.Tag[nbtkey.Damage].(int32); was.Name == now.Name && was.NetID == now.NetID && has > had {
		if n[s.key(was)]--; n[s.key(was)] == 0 {
			delete(n, s.key(was))
		}
		n[s.key(now)]++
	}
}

// build puts back each holder that is gone.
func (s *holdersScene) build(t *testing.T, r *world.Region) {
	t.Helper()
	p := s.players[0]
	for _, b := range holderBlocks {
		if at, _ := r.Block(b.at, 0); p.s.reg.Blocks.Name(at) != b.name {
			setNamed(t, p, r, b.at.Side(cube.FaceDown), blockname.Bedrock, nil)
			setNamed(t, p, r, b.at, b.name, b.states)
		}
	}
	if s.stand == nil || s.stand.gone {
		var ok bool
		if s.stand, ok = p.s.newMob(armorStandID, mgl32.Vec3{4.5, 1, 4.5}, 0, definition.InitSpawned, ""); !ok || !s.stand.spawn(r, SpawnCommand) {
			t.Fatal("no armour stand")
		}
	}
}

// restart saves and loads the holders, the stand and the players, as a stop and start of the server does.
func (s *holdersScene) restart(t *testing.T, r *world.Region) {
	t.Helper()
	p := s.players[0]
	again := func(m map[string]any) map[string]any {
		raw, err := nbt.MarshalEncoding(m, nbt.LittleEndian)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		if err := nbt.UnmarshalEncoding(raw, &out, nbt.LittleEndian); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, b := range holderBlocks {
		be, ok := r.BlockEntity(b.at)
		if !ok {
			t.Fatalf("%s has no block entity", b.name)
		}
		loaded, ok := chestEntities{s: p.s}.Load(b.at, again(be.SaveData(b.at)))
		if !ok || !r.SetBlockEntity(b.at, loaded) {
			t.Fatalf("%s did not load", b.name)
		}
	}
	saved, ok := s.stand.saveEntity(s.stand.entity)
	if !ok {
		t.Fatal("the stand is not saved")
	}
	s.stand.remove(s.stand.entity)
	back, feet, rot, ok := p.s.restoreMob(chunk.Entity{ID: saved.ID, Data: again(saved.Data)}, armorStandID)
	if !ok {
		t.Fatal("the stand did not load")
	}
	back.entity = r.AddLoadedEntity(mcdb.ChunkPos{}, back.config(feet, rot))
	s.stand = back
	for _, p := range s.players {
		data := map[string]any{}
		p.fillSaveData(data, p.entity.Position(), p.entity.Rotation())
		held := p.inventory.held
		p.inventory = playerItems{}
		p.inventory.load(again(data), p.s.nextStackID)
		p.inventory.held = held
	}
}

// click has the player use what it holds on a holder.
func (s *holdersScene) click(p *Player, b holderBlock) string {
	at := mgl32.Vec3{s.rng.Float32(), 0.3 + s.rng.Float32()*0.3, s.rng.Float32()}
	held := p.Held().Name
	if p.useItemOn(b.at, int32(b.face), at, true) && held != "" {
		s.took[b.name]++
	}
	return fmt.Sprintf("click %s with %s", b.name, held)
}

// step does one random thing with one of the players.
func (s *holdersScene) step(t *testing.T, r *world.Region) string {
	s.actor = s.players[s.rng.IntN(len(s.players))]
	p := s.actor
	b := holderBlocks[s.rng.IntN(len(holderBlocks))]
	sys := p.s.game.sys
	switch n := s.rng.IntN(40); {
	case n < 16:
		return s.click(p, b)
	case n < 22:
		p.interactArmorStand(s.stand, &protocol.UseItemOnEntityTransactionData{
			HotBarSlot: int32(p.inventory.held), HeldItem: protocol.ItemInstance{StackNetworkID: p.Held().NetID}, //nolint:gosec // a hotbar slot
			ClickedPosition: mgl32.Vec3{0, s.rng.Float32() * 2, 0},
		})
		return "click stand"
	case n < 25:
		sys.BreakStart(p, b.at, int32(b.face))
		p.stopBreak()
		return "punch " + b.name
	case n < 27:
		p.brk.progress = breakEnd
		return fmt.Sprintf("break %s %v", b.name, sys.BreakFinish(p, b.at))
	case n == 27:
		r.SetBlock(b.at, 0, p.s.reg.Blocks.Air())
		return "clear " + b.name
	case n == 28:
		x := NewExplosion(blockCenter(b.at), 1)
		p.s.Explode(r, x)
		return "explode " + b.name
	case n == 29:
		s.stand.standHurt(p, DamageBlockExplosion)
		return "explode stand"
	case n == 30:
		s.stand.standHurt(p, causeProjectile)
		return "shoot stand"
	case n < 33:
		s.restart(t, r)
		return "restart"
	case n == 33:
		p.gameMode = GameModeCreative + GameModeSurvival - p.gameMode
		return "game mode"
	case n == 34:
		p.hurtHeld(1)
		return "wear"
	case n == 35:
		// Writing in the held book changes that one only.
		s.other(r, p, func() {
			handleBookEdit(p, &packet.BookEdit{InventorySlot: int32(p.inventory.held), ActionType: packet.BookActionReplacePage, Text: fmt.Sprint(s.rng.IntN(9))})
		}, t)
		return "write"
	}
	p.inventory.held = uint8(s.rng.IntN(hotbarSize)) //nolint:gosec // a hotbar slot
	return "select"
}

// other runs fn, which may change what p holds, and checks that nothing else changed.
func (s *holdersScene) other(r *world.Region, p *Player, fn func(), t *testing.T) {
	t.Helper()
	without := func() map[string]int {
		n, held := s.total(r), map[string]int{}
		s.add(held, p.Held())
		for k, v := range held {
			if n[k] -= v; n[k] == 0 {
				delete(n, k)
			}
		}
		return n
	}
	was := without()
	fn()
	if now := without(); !maps.Equal(was, now) {
		t.Errorf("another item changed with the held one: %v, then %v", was, now)
	}
}

// TestHoldersConserve has two players click items into and out of frames, lecterns, shelves, pots, jukeboxes,
// campfires and an armour stand, while those are punched, broken, cleared by a command, blown up and the server
// restarts, and checks that no step makes, loses or changes an item.
func TestHoldersConserve(t *testing.T) {
	var scene *holdersScene
	p, d := machineWorldOf(t, func(s *Setup) {
		_ = OnItemSpawn(s, func(e *ItemSpawnEvent) {
			if scene != nil {
				scene.add(scene.dropped, e.Item.stack)
				e.Cancel()
			}
		}, Normal)
	})
	freeze(d)
	p.s.setUpMobs()
	var err error
	if p.s.discs, err = loadDiscs(); err != nil {
		t.Fatal(err)
	}
	q := &Player{s: p.s, gameMode: GameModeSurvival, abilities: DefaultAbilities(), attributes: DefaultAttributes(), runtimeID: 1 << 30}
	q.entity = d.NewEntity(world.EntityConfig{UniqueID: 1 << 30, RuntimeID: 1 << 30, Pos: mgl32.Vec3{5, 0, 5}})
	d.Add(q.entity)
	waitRegion(t, d, func(r *world.Region) bool { return q.entity.Region() == r })
	players := []*Player{p, q}
	for _, v := range players {
		v.reachScale = 1
		v.flush, v.unsent = func() {}, func(packet.Packet) {}
		v.rng = rand.New(rand.NewPCG(1, 1)) //nolint:gosec // a test's dice
	}
	took := map[string]int{}
	for seed := range conserveSeeds {
		s := &holdersScene{players: players, rng: rand.New(rand.NewPCG(uint64(seed), 13)), dropped: map[string]int{}, took: took} //nolint:gosec // a test's dice
		p.s.game.sys.DropItem = func(_ *Player, it ItemStack, _ bool) bool { s.add(s.dropped, it); return true }
		runIn(t, d, func(r *world.Region) {
			scene = nil
			for _, b := range holderBlocks {
				r.SetBlock(b.at, 0, p.s.reg.Blocks.Air())
			}
			scene = s
			s.build(t, r)
			for _, v := range players {
				v.inventory = playerItems{}
				for i := range inventorySize {
					kinds := holderItems()
					if it := kinds[s.rng.IntN(len(kinds))]; s.rng.IntN(3) > 0 {
						v.inventory.main[i] = p.s.freshStack(it)
					}
				}
			}
			was := s.total(r)
			for i := range conserveSteps / 2 {
				for _, v := range players {
					v.attributes.set(attrHealth, 20)
				}
				before := [...]ItemStack{p.Held(), q.Held()}
				step := s.step(t, r)
				for i, v := range players {
					s.wore(was, before[i], v.Held())
				}
				if step == "write" || s.actor.creative() || step == "clear "+blockname.Lectern || step == "explode "+blockname.Lectern {
					// In creative items are copied, and a lectern blown up or cleared takes its book with it, as
					// measured on BDS: what is counted from here on is what there is.
					was = s.total(r)
				}
				if now := s.total(r); !maps.Equal(was, now) {
					t.Errorf("seed %d step %d: %s", seed, i, step)
					for k := range was {
						if was[k] != now[k] {
							t.Errorf(" %s: was %d, now %d", k, was[k], now[k])
						}
					}
					for k := range now {
						if _, ok := was[k]; !ok {
							t.Errorf(" %s: new, %d", k, now[k])
						}
					}
					return
				}
				s.build(t, r)
			}
			s.stand.remove(s.stand.entity)
		})
		if t.Failed() {
			return
		}
	}
	for _, b := range holderBlocks {
		if took[b.name] < conserveSeeds/8 {
			t.Errorf("%s was used %d times: the test uses it too little", b.name, took[b.name])
		}
	}
}
