package sim_test

import (
	"context"
	"maps"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/world/nbtkey"
)

// selfPlugin hears and steers what happens to a player itself.
type selfPlugin struct {
	helix.Plugin
	mu      sync.Mutex
	foods   []player.FoodEvent
	portals []player.PortalEvent
	dims    []player.DimensionChangeEvent
	skins   []string
	spawns  []player.SpawnSetEvent
	books   []player.BookEditEvent

	keepHunger, refusePortal, refuseSpawn, refuseBook atomic.Bool
}

func (*selfPlugin) Info() helix.Info {
	return helix.Info{Name: "Self", Description: "Hears what happens to players themselves."}
}

func (sp *selfPlugin) Setup(s *helix.Setup) error {
	ps := s.Player
	return firstErr(
		player.OnFood(ps, func(e *player.FoodEvent) {
			switch {
			case e.Reason == player.FoodBurnt && sp.keepHunger.Load():
				e.Cancel()
			case e.Reason == player.FoodEaten:
				e.Hunger = e.Was + 5
			}
			sp.locked(func() { sp.foods = append(sp.foods, *e) })
		}, player.Normal),
		player.OnPortal(ps, func(e *player.PortalEvent) {
			if sp.refusePortal.Load() {
				e.Cancel()
			}
			sp.locked(func() { sp.portals = append(sp.portals, *e) })
		}, player.Normal),
		player.OnDimensionChange(ps, func(e *player.DimensionChangeEvent) {
			sp.locked(func() { sp.dims = append(sp.dims, *e) })
		}, player.Normal),
		player.OnSkinChange(ps, func(e *player.SkinChangeEvent) {
			sp.locked(func() { sp.skins = append(sp.skins, e.Skin.SkinID) })
			switch e.Skin.SkinID {
			case "nope":
				e.Cancel()
			case "swap":
				e.Skin.SkinID = "swapped"
			}
		}, player.Normal),
		player.OnSpawnSet(ps, func(e *player.SpawnSetEvent) {
			if sp.refuseSpawn.Load() {
				e.Cancel()
			}
			sp.locked(func() { sp.spawns = append(sp.spawns, *e) })
		}, player.Normal),
		player.OnBookEdit(ps, func(e *player.BookEditEvent) {
			if sp.refuseBook.Load() {
				e.Cancel()
			}
			if e.Signed {
				tag := maps.Clone(e.Book.Tag)
				tag["title"] = "Better Tales"
				e.Book.Tag = tag
			}
			sp.locked(func() { sp.books = append(sp.books, *e) })
		}, player.Normal),
	)
}

func (sp *selfPlugin) locked(fn func()) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	fn()
}

// heard is a copy of one of the plugin's lists.
func heard[E any](sp *selfPlugin, list *[]E) []E {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return append([]E(nil), *list...)
}

// A plugin hears a player's hunger burn, come back on peaceful and fill from cake, and keeps or
// changes it; refuses a portal and hears one taken and the dimensions changed; refuses and
// changes skins, and sets one; reads, sets and clears the respawn point and refuses a bed's and
// an anchor's; and refuses an edit of a book.
func TestSelfEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	sp := &selfPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{sp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	join := func(name string, record ...uint32) *sim.Bot {
		t.Helper()
		b, err := sim.NewBot(ctx, w.Memory, name, 1, &lat, record...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	alpha := join("alpha", packet.IDPlayerSkin, packet.IDSetSpawnPosition, packet.IDChangeDimension, packet.IDInventorySlot)
	bravo := join("bravo", packet.IDPlayerSkin)
	on := func(b *sim.Bot, fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, b, fn) }
	blocks := w.Server.Registry().Blocks
	var stood mgl32.Vec3
	on(alpha, func(p *player.Player) { stood = p.Position() })
	alpha.MoveTo(stood)
	feet := world.BlockAt(stood)
	// Bravo joined on the same spot: out of alpha's portals.
	on(bravo, func(p *player.Player) { p.Teleport(p.Dimension(), stood.Add(mgl32.Vec3{8, 0, 0}), world.Rotation{}) })

	// Hunger: exhaustion burns a point, then the plugin keeps it; SetFood fires nothing.
	on(alpha, func(p *player.Player) {
		p.Host().SetDifficulty(2)
		p.SetGameMode(player.GameModeSurvival)
		p.SetFood(player.Food{Hunger: 10})
		p.Exhaust(4)
		if f := p.Food(); f.Hunger != 9 || f.Exhaustion != 0 {
			t.Errorf("food %+v after a burn", f)
		}
		sp.keepHunger.Store(true)
		p.Exhaust(4)
		if f := p.Food(); f.Hunger != 9 || f.Exhaustion != 0 {
			t.Errorf("food %+v after a burn the plugin refused", f)
		}
		sp.keepHunger.Store(false)
		p.SetFood(player.Food{Hunger: 15})
	})
	foods := heard(sp, &sp.foods)
	if len(foods) != 2 || foods[0].Was != 10 || foods[0].Hunger != 9 || foods[0].Reason != player.FoodBurnt || foods[0].Cancelled() ||
		foods[1].Was != 9 || foods[1].Hunger != 8 || !foods[1].Cancelled() || foods[0].Player == nil {
		t.Errorf("burns heard as %+v", foods)
	}
	// Peaceful gives hunger back.
	on(alpha, func(p *player.Player) { p.Host().SetDifficulty(0) })
	eventually(t, "hunger back on peaceful", func() bool { return len(heard(sp, &sp.foods)) > 2 })
	on(alpha, func(p *player.Player) { p.Host().SetDifficulty(2) })
	if f := heard(sp, &sp.foods)[2]; f.Reason != player.FoodPeaceful || f.Was != 15 || f.Hunger != 16 {
		t.Errorf("peaceful heard as %+v", f)
	}
	// Full on peaceful: nothing changes, nothing is heard.
	on(alpha, func(p *player.Player) {
		p.SetFood(player.Food{Hunger: 20})
		p.Host().SetDifficulty(0)
	})
	full := len(heard(sp, &sp.foods))
	time.Sleep(time.Second)
	on(alpha, func(p *player.Player) { p.Host().SetDifficulty(2) })
	if foods := heard(sp, &sp.foods); len(foods) != full {
		t.Errorf("heard %+v when hunger did not change", foods[full:])
	}
	// A slice of cake: the plugin makes it fill 5, not 2.
	cakeAt := feet.Add(cube.Pos{-2, 0, 0})
	on(alpha, func(p *player.Player) {
		p.SetFood(player.Food{Hunger: 10})
		cake, ok := blocks.Block(blockname.Cake)
		if !ok {
			t.Fatal("no cake")
		}
		p.Entity().Region().SetBlock(cakeAt, 0, cake)
	})
	before := len(heard(sp, &sp.foods))
	click := func(at cube.Pos) {
		t.Helper()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			BlockPosition: protocol.BlockPos{int32(at[0]), int32(at[1]), int32(at[2])}, BlockFace: int32(cube.FaceUp),
			Position: alpha.Pos, ClickedPosition: mgl32.Vec3{0.5, 0.5, 0.5},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	click(cakeAt)
	eventually(t, "a slice eaten", func() bool { return len(heard(sp, &sp.foods)) > before })
	if f := heard(sp, &sp.foods)[before]; f.Reason != player.FoodEaten || f.Was != 10 || f.Hunger != 15 {
		t.Errorf("the slice heard as %+v", f)
	}
	on(alpha, func(p *player.Player) {
		if f := p.Food(); f.Hunger != 15 {
			t.Errorf("hunger %v after the plugin's slice", f.Hunger)
		}
		p.SetFood(player.Food{Hunger: 18})
	})
	// Another: the plugin's 23 is kept to the most a player holds.
	before = len(heard(sp, &sp.foods))
	click(cakeAt)
	eventually(t, "a second slice eaten", func() bool { return len(heard(sp, &sp.foods)) > before })
	on(alpha, func(p *player.Player) {
		if f := p.Food(); f.Hunger != 20 {
			t.Errorf("hunger %v after the plugin's slice past full", f.Hunger)
		}
	})

	// The respawn point: none, set, cleared; a bed's refused, then kept.
	on(alpha, func(p *player.Player) {
		if _, ok := p.SpawnPoint(); ok {
			t.Error("a respawn point before any was set")
		}
		p.SetSpawnPoint(player.SpawnPoint{Block: cube.Pos{1, 2, 3}, Stand: cube.Pos{1, 3, 3}})
		if s, ok := p.SpawnPoint(); !ok || s.Block != (cube.Pos{1, 2, 3}) || s.Stand != (cube.Pos{1, 3, 3}) || s.Dimension == w.Host.Nether() {
			t.Errorf("respawn point %+v, %v", s, ok)
		}
	})
	eventually(t, "the respawn point sent", func() bool {
		s, ok := last(alpha, packet.IDSetSpawnPosition).(*packet.SetSpawnPosition)
		return ok && s.SpawnType == packet.SpawnTypePlayer && s.SpawnPosition == (protocol.BlockPos{1, 2, 3}) && s.Position == (protocol.BlockPos{1, 3, 3}) && s.Dimension == 0
	})
	on(alpha, func(p *player.Player) {
		p.SetSpawnPoint(player.SpawnPoint{Block: cube.Pos{4, 5, 6}, Stand: cube.Pos{4, 6, 6}, Dimension: w.Host.Nether()})
		if s, ok := p.SpawnPoint(); !ok || s.Dimension != w.Host.Nether() || s.Block != (cube.Pos{4, 5, 6}) {
			t.Errorf("respawn point %+v, %v in the Nether", s, ok)
		}
	})
	eventually(t, "the Nether's respawn point sent", func() bool {
		s, ok := last(alpha, packet.IDSetSpawnPosition).(*packet.SetSpawnPosition)
		return ok && s.SpawnPosition == (protocol.BlockPos{4, 5, 6}) && s.Dimension == 1
	})
	on(alpha, func(p *player.Player) {
		p.ClearSpawnPoint()
		if _, ok := p.SpawnPoint(); ok {
			t.Error("a respawn point after it was cleared")
		}
	})
	foot := feet.Add(cube.Pos{2, 0, 0})
	head := foot.Side(cube.FaceSouth)
	on(alpha, func(p *player.Player) {
		bed, ok := blocks.Block(blockname.Bed)
		if !ok {
			t.Fatal("no bed")
		}
		bed = blockuse.BedWithFacing(blocks, bed, 0)
		r := p.Entity().Region()
		r.SetBlock(foot, 0, bed)
		r.SetBlock(head, 0, blockuse.BedSet(blocks, bed, blockuse.BedHead, true))
	})
	w.Server.SetTime(18000)
	useBed := func() {
		t.Helper()
		before := len(heard(sp, &sp.spawns))
		click(head)
		eventually(t, "the respawn point's event", func() bool { return len(heard(sp, &sp.spawns)) > before })
		on(alpha, func(p *player.Player) { p.StopSleeping() })
	}
	sp.refuseSpawn.Store(true)
	useBed()
	sp.refuseSpawn.Store(false)
	on(alpha, func(p *player.Player) {
		if _, ok := p.SpawnPoint(); ok {
			t.Error("a bed the plugin refused became the respawn point")
		}
	})
	if n := len(textsOf(alpha, "tile.bed.respawnSet")); n != 0 {
		t.Errorf("told %d times of a refused respawn point", n)
	}
	useBed()
	eventually(t, "told of the respawn point", func() bool { return len(textsOf(alpha, "tile.bed.respawnSet")) == 1 })
	on(alpha, func(p *player.Player) {
		if s, ok := p.SpawnPoint(); !ok || s.Block != head || s.Dimension == w.Host.Nether() {
			t.Errorf("respawn point %+v, %v after the bed", s, ok)
		}
	})
	if spawns := heard(sp, &sp.spawns); len(spawns) != 2 || spawns[0].Spawn.Block != head || !spawns[0].Cancelled() || spawns[1].Spawn.Block != head || spawns[1].Cancelled() || spawns[1].Spawn.Dimension == w.Host.Nether() {
		t.Errorf("respawn points heard as %+v", spawns)
	}
	// The same bed again is already the respawn point: nothing heard, nothing told.
	click(head)
	eventually(t, "alpha in the same bed", func() bool {
		asleep := false
		on(alpha, func(p *player.Player) { asleep = p.Sleeping() })
		return asleep
	})
	on(alpha, func(p *player.Player) { p.StopSleeping() })
	if n := len(heard(sp, &sp.spawns)); n != 2 {
		t.Errorf("%d respawn points heard after the same bed", n)
	}
	w.Server.SetTime(1000)
	if n := len(textsOf(alpha, "tile.bed.respawnSet")); n != 1 {
		t.Errorf("told of %d bed respawn points, want 1", n)
	}

	// Skins: one shown, one refused (alpha is shown its own again), one changed by the plugin,
	// and one set by the plugin, which fires nothing.
	var skin protocol.Skin
	var id uuid.UUID
	on(alpha, func(p *player.Player) { skin, id = p.Skin(), p.UUID() })
	change := func(name string) {
		t.Helper()
		s := skin
		s.SkinID = name
		if err := alpha.Send(&packet.PlayerSkin{UUID: id, Skin: s}); err != nil {
			t.Fatal(err)
		}
	}
	skinOf := func(b *sim.Bot) string {
		if ps, ok := last(b, packet.IDPlayerSkin).(*packet.PlayerSkin); ok && ps.UUID == id {
			return ps.Skin.SkinID
		}
		return ""
	}
	change("fresh")
	// Alpha too: its own copy, coming later, would pass for the one it gets with the refusal.
	eventually(t, "both shown the fresh skin", func() bool { return skinOf(alpha) == "fresh" && skinOf(bravo) == "fresh" })
	shown := len(alpha.Received(packet.IDPlayerSkin))
	change("nope")
	eventually(t, "alpha shown its kept skin", func() bool {
		return len(alpha.Received(packet.IDPlayerSkin)) > shown && skinOf(alpha) == "fresh"
	})
	change("swap")
	eventually(t, "bravo shown the plugin's skin", func() bool { return skinOf(bravo) == "swapped" })
	on(alpha, func(p *player.Player) {
		if got := p.Skin().SkinID; got != "swapped" {
			t.Errorf("skin %q, want the plugin's", got)
		}
		s := p.Skin()
		s.SkinID = "set"
		if err := p.SetSkin(s); err != nil {
			t.Error(err)
		}
	})
	eventually(t, "both shown the set skin", func() bool { return skinOf(alpha) == "set" && skinOf(bravo) == "set" })
	if got := heard(sp, &sp.skins); len(got) != 3 || got[0] != "fresh" || got[1] != "nope" || got[2] != "swap" {
		t.Errorf("skins heard %q", got)
	}
	for _, pk := range bravo.Received(packet.IDPlayerSkin) {
		if pk.(*packet.PlayerSkin).Skin.SkinID == "nope" {
			t.Error("bravo shown a refused skin")
		}
	}

	// A book: a page written, an edit refused, then signed.
	const bookSlot = 5
	on(alpha, func(p *player.Player) {
		p.Inventory().SetItem(bookSlot, player.ItemStack{Name: itemname.WritableBook, Count: 1})
	})
	edit := func(pk *packet.BookEdit) {
		t.Helper()
		before := len(heard(sp, &sp.books))
		pk.InventorySlot = bookSlot
		if err := alpha.Send(pk); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the book's event", func() bool { return len(heard(sp, &sp.books)) > before })
	}
	page := func() (text, name string) {
		on(alpha, func(p *player.Player) {
			b := p.Inventory().Item(bookSlot)
			name = b.Name
			if pages, _ := b.Tag[nbtkey.Pages].([]any); len(pages) > 0 {
				first, _ := pages[0].(map[string]any)
				text, _ = first["text"].(string)
			}
		})
		return text, name
	}
	edit(&packet.BookEdit{ActionType: packet.BookActionReplacePage, Text: "hello"})
	if text, _ := page(); text != "hello" {
		t.Errorf("page says %q", text)
	}
	slotSent := func() int {
		n := 0
		for _, pk := range alpha.Received(packet.IDInventorySlot) {
			if is := pk.(*packet.InventorySlot); is.WindowID == protocol.WindowIDInventory && is.Slot == bookSlot {
				n++
			}
		}
		return n
	}
	sent := slotSent()
	sp.refuseBook.Store(true)
	edit(&packet.BookEdit{ActionType: packet.BookActionReplacePage, Text: "nope"})
	sp.refuseBook.Store(false)
	eventually(t, "the refused book sent back", func() bool { return slotSent() > sent })
	if text, _ := page(); text != "hello" {
		t.Errorf("page says %q after a refused edit", text)
	}
	edit(&packet.BookEdit{ActionType: packet.BookActionSign, Title: "Tales", Author: "alpha"})
	if _, name := page(); name != itemname.WrittenBook {
		t.Errorf("signed book is %s", name)
	}
	on(alpha, func(p *player.Player) {
		if title, _ := p.Inventory().Item(bookSlot).Tag["title"].(string); title != "Better Tales" {
			t.Errorf("signed book titled %q, not the plugin's", title)
		}
	})
	books := heard(sp, &sp.books)
	if len(books) != 3 || books[0].Slot != bookSlot || books[0].Signed || books[0].Was.Name != itemname.WritableBook || books[0].Was.Tag[nbtkey.Pages] != nil ||
		!books[1].Cancelled() || !books[2].Signed || books[2].Book.Name != itemname.WrittenBook {
		t.Errorf("book edits heard as %+v", books)
	}

	// Portals: the End's refused, the Nether's taken; back by a teleport. Alpha got up from the
	// bed beside it: back on its spot first.
	on(alpha, func(p *player.Player) { p.Teleport(p.Dimension(), stood, world.Rotation{}) })
	alpha.MoveTo(stood)
	var overworld, nether, end *world.Dimension
	on(alpha, func(p *player.Player) {
		h := p.Host()
		overworld, nether, end = h.Dimension(mcdb.Overworld), h.Dimension(mcdb.Nether), h.Dimension(mcdb.End)
		if overworld != h.Overworld() || nether == nil || end == nil || nether == end {
			t.Fatal("dimensions not open")
		}
		p.SetGameMode(player.GameModeCreative)
	})
	sp.refusePortal.Store(true)
	endPortal, _ := blocks.Block(blockname.EndPortal)
	on(alpha, func(p *player.Player) { p.Entity().Region().SetBlock(feet, 0, endPortal) })
	eventually(t, "the end portal's event", func() bool { return len(heard(sp, &sp.portals)) > 0 })
	on(alpha, func(p *player.Player) { p.Entity().Region().SetBlock(feet, 0, blocks.Air()) })
	sp.refusePortal.Store(false)
	if e := heard(sp, &sp.portals)[0]; e.Portal != player.PortalEnd || e.To != end || !e.Cancelled() || e.Player == nil {
		t.Errorf("end portal heard as %+v", e)
	}
	on(alpha, func(p *player.Player) {
		if p.Dimension() != overworld {
			t.Error("alpha went through a refused portal")
		}
	})
	// The portal's cooldown runs out in ten of alpha's ticks outside it, and never in one: each of
	// these waits for a tick, however slow they are.
	for range 20 {
		on(alpha, func(*player.Player) {})
	}
	n := len(heard(sp, &sp.portals))
	portal, _ := blocks.Block(blockname.Portal)
	on(alpha, func(p *player.Player) {
		r := p.Entity().Region()
		r.SetBlock(feet, 0, portal)
		r.SetBlock(feet.Add(cube.Pos{0, 1, 0}), 0, portal)
	})
	eventually(t, "alpha in the Nether", func() bool { return len(heard(sp, &sp.dims)) == 1 })
	if ps := heard(sp, &sp.portals); len(ps) != n+1 || ps[n].Portal != player.PortalNether || ps[n].To != nether || ps[n].Cancelled() {
		t.Errorf("nether portal heard as %+v", ps[n:])
	}
	if d := heard(sp, &sp.dims)[0]; d.From != overworld || d.To != nether || d.Player == nil {
		t.Errorf("the trip heard as %+v", d)
	}
	// A charged anchor in the Nether, under alpha's feet: refused, then the respawn point.
	charged, ok := blocks.StateID(blockname.RespawnAnchor, map[string]any{statename.RespawnAnchorCharge: int32(1)})
	if !ok {
		t.Fatal("no charged anchor")
	}
	var there mgl32.Vec3
	var anchorAt cube.Pos
	// The trip is told of before the chunk alpha comes out in is there, which takes long on a slow machine.
	eventually(t, "an anchor under alpha", func() (set bool) {
		on(alpha, func(p *player.Player) {
			there = p.Position()
			// The feet come back a hair under the block's top (eyes less eye height in float32).
			anchorAt = world.BlockAt(there.Add(mgl32.Vec3{0, 0.5, 0})).Add(cube.Pos{0, -1, 0})
			set = p.Entity().Region().SetBlock(anchorAt, 0, charged)
		})
		return set
	})
	alpha.MoveTo(there)
	useAnchor := func() {
		t.Helper()
		before := len(heard(sp, &sp.spawns))
		click(anchorAt)
		eventually(t, "the anchor's event", func() bool { return len(heard(sp, &sp.spawns)) > before })
	}
	sp.refuseSpawn.Store(true)
	useAnchor()
	sp.refuseSpawn.Store(false)
	on(alpha, func(p *player.Player) {
		if s, ok := p.SpawnPoint(); !ok || s.Dimension == w.Host.Nether() || s.Block != head {
			t.Errorf("respawn point %+v, %v after a refused anchor", s, ok)
		}
	})
	useAnchor()
	eventually(t, "told of the anchor", func() bool { return len(textsOf(alpha, "tile.respawn_anchor.respawnSet")) > 0 })
	on(alpha, func(p *player.Player) {
		if s, ok := p.SpawnPoint(); !ok || s.Dimension != w.Host.Nether() || s.Block != anchorAt {
			t.Errorf("respawn point %+v, %v after the anchor", s, ok)
		}
	})
	if spawns := heard(sp, &sp.spawns); len(spawns) != 4 || !spawns[2].Cancelled() || spawns[2].Spawn.Dimension != w.Host.Nether() || spawns[3].Cancelled() || spawns[3].Spawn.Block != anchorAt {
		t.Errorf("anchors heard as %+v", spawns[2:])
	}
	on(alpha, func(p *player.Player) {
		if !p.Teleport(overworld, stood, world.Rotation{}) {
			t.Error("teleport home refused")
		}
	})
	eventually(t, "alpha home", func() bool { return len(heard(sp, &sp.dims)) == 2 })
	if d := heard(sp, &sp.dims)[1]; d.From != nether || d.To != overworld {
		t.Errorf("the way home heard as %+v", d)
	}
	// Out of the End by its portal: refused too.
	on(alpha, func(p *player.Player) {
		if !p.Teleport(end, mgl32.Vec3{100.5, 70, 0.5}, world.Rotation{}) {
			t.Error("teleport to the End refused")
		}
	})
	eventually(t, "alpha in the End", func() bool { return len(heard(sp, &sp.dims)) == 3 })
	var inEnd mgl32.Vec3
	on(alpha, func(p *player.Player) { inEnd = p.Position() })
	alpha.MoveTo(inEnd)
	endFeet := world.BlockAt(inEnd.Add(mgl32.Vec3{0, 0.5, 0}))
	m := len(heard(sp, &sp.portals))
	sp.refusePortal.Store(true)
	eventually(t, "the End's portal set", func() bool {
		set := false
		on(alpha, func(p *player.Player) { set = p.Entity().Region().SetBlock(endFeet, 0, endPortal) })
		return set
	})
	eventually(t, "the way out's event", func() bool { return len(heard(sp, &sp.portals)) > m })
	on(alpha, func(p *player.Player) { p.Entity().Region().SetBlock(endFeet, 0, blocks.Air()) })
	sp.refusePortal.Store(false)
	if e := heard(sp, &sp.portals)[m]; e.Portal != player.PortalEnd || e.To != overworld || !e.Cancelled() {
		t.Errorf("the way out heard as %+v", e)
	}
	on(alpha, func(p *player.Player) {
		if p.Dimension() != end {
			t.Error("alpha left the End by a refused portal")
		}
		if !p.Teleport(overworld, stood, world.Rotation{}) {
			t.Error("teleport home from the End refused")
		}
	})
	eventually(t, "alpha home from the End", func() bool { return len(heard(sp, &sp.dims)) == 4 })
	if d := heard(sp, &sp.dims)[2]; d.From != overworld || d.To != end {
		t.Errorf("the trip to the End heard as %+v", d)
	}
	// The plugin hears the arrival on the server; the bot may read its packet later.
	eventually(t, "4 dimension changes sent", func() bool { return len(alpha.Received(packet.IDChangeDimension)) == 4 })
	if n := len(textsOf(alpha, "tile.respawn_anchor.respawnSet")); n != 1 {
		t.Errorf("told of %d anchor respawn points, want 1", n)
	}
}
