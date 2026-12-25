package sim_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

const (
	// crashPlayerTick makes the server run ten times as fast, so that chunks and players are saved many times
	// before it is killed.
	crashPlayerTick = world.TickDuration / 10
	// gridSlots are the slots of the inventory's crafting grid, from gridFirst.
	gridFirst, gridSlots = 28, 4
	// chestSize is how many slots a chest has.
	chestSize = 27
)

// crashChests are the chests the player moves items between: on both sides of chunk and region borders, and one in
// the Nether.
var crashChests = []cube.Pos{{-1, 100, 4}, {1, 100, 4}, {15, 100, 8}, {17, 100, 8}, {4, 100, 15}, {4, 100, 17}}

// crashBed is the head of the bed the player sleeps in.
var crashBed = cube.Pos{8, 100, 5}

// crashPlayerScene fills the chests; a hopper under one passes items on to another over the border.
func crashPlayerScene() (lines []string, want map[string]int) {
	want = map[string]int{}
	items := [...]string{"diamond", "emerald", "gold_ingot", "iron_ingot", "coal", "redstone"}
	floor := [...]string{
		"gamerule domobspawning false", "gamerule naturalregeneration false", "fill -16 99 0 31 99 31 bedrock", "setworldspawn 8 100 8",
		"setblock -1 99 4 hopper [\"facing_direction\"=5]", "setblock 0 99 4 hopper [\"facing_direction\"=5]", "setblock 1 98 4 chest",
		"gamerule dodaylightcycle false", "time set midnight", fmt.Sprintf("setblock %d %d %d bed [\"head_piece_bit\"=true,\"direction\"=0]", crashBed[0], crashBed[1], crashBed[2]),
		fmt.Sprintf("setblock %d %d %d bed [\"direction\"=0]", crashBed[0], crashBed[1], crashBed[2]-1),
	}
	lines = append(make([]string, 0, len(floor)+len(crashChests)*(1+len(items))), floor[:]...)
	for i, at := range crashChests {
		lines = append(lines, fmt.Sprintf("setblock %d %d %d chest", at[0], at[1], at[2]))
		for slot, item := range items {
			lines = append(lines, fmt.Sprintf("replaceitem block %d %d %d slot.container %d %s %d", at[0], at[1], at[2], slot+i, item, 40+i))
			want["minecraft:"+item] += 40 + i
		}
	}
	return lines, want
}

// handler moves the items of a player by hand, at random.
type handler struct {
	s   *stepper
	rng *rand.Rand
	// at is the chest it stands at.
	at cube.Pos
	// grid are the stack IDs the server gave what lies in the crafting grid.
	grid    [gridSlots]int32
	request int32
}

// handSlot is a place for items, with what lies there now.
type handSlot struct {
	info protocol.StackRequestSlotInfo
	n    byte
}

// slots lists every place the player reaches: its inventory, cursor, grid and the open chest.
func (h *handler) slots(p *player.Player, in *player.Inside) (all []handSlot) {
	add := func(container byte, slot int, id int32, n byte) {
		all = append(all, handSlot{protocol.StackRequestSlotInfo{
			Container: protocol.FullContainerName{ContainerID: container}, Slot: byte(slot), StackNetworkID: id, //nolint:gosec // small
		}, n})
	}
	stack := func(container byte, slot int, st player.ItemStack) {
		add(container, slot, playertest.StackID(st), st.Count)
	}
	for i, st := range p.Inventory().Items() {
		stack(protocol.ContainerCombinedHotBarAndInventory, i, st)
	}
	for range 6 { // as likely as the rest
		stack(protocol.ContainerCursor, 0, in.Cursor())
		for i, id := range h.grid {
			n := byte(0)
			if id != 0 {
				n = 1
			}
			add(protocol.ContainerCraftingInput, gridFirst+i, id, n)
		}
	}
	if _, _, inv, ok := p.Window(); ok && inv != nil && inv.Size() == chestSize {
		for i, st := range inv.Items() {
			stack(protocol.ContainerLevelEntity, i, st)
		}
	}
	return all
}

// move has the player move items once, or throw some.
func (h *handler) move(p *player.Player) {
	in := player.InsideOf(inside.Open(), p)
	all := h.slots(p, in)
	pick := func(filled bool) handSlot {
		for range 200 {
			if s := all[h.rng.IntN(len(all))]; s.n > 0 == filled {
				return s
			}
		}
		return all[h.rng.IntN(len(all))]
	}
	from := pick(true)
	count := byte(1 + h.rng.IntN(int(max(from.n, 1)))) //nolint:gosec // small
	var a protocol.StackRequestAction
	switch h.rng.IntN(6) {
	case 0:
		d := &protocol.DropStackRequestAction{}
		d.Count, d.Source = count, from.info
		a = d
	case 1:
		s := &protocol.SwapStackRequestAction{}
		s.Source, s.Destination = from.info, pick(true).info
		a = s
	default:
		m := &protocol.PlaceStackRequestAction{}
		m.Count, m.Source, m.Destination = count, from.info, pick(false).info
		a = m
	}
	h.request -= 2
	resp := in.StackRequest(protocol.ItemStackRequest{RequestID: h.request, Actions: []protocol.StackRequestAction{a}})
	if resp.Status != protocol.ItemStackResponseStatusOK {
		h.grid = [gridSlots]int32{}
		return
	}
	for _, c := range resp.ContainerInfo {
		for _, s := range c.SlotInfo {
			if i := int(s.Slot) - gridFirst; c.Container.ContainerID == protocol.ContainerCraftingInput && i >= 0 && i < gridSlots {
				h.grid[i] = s.StackNetworkID
			}
		}
	}
}

// act has the player do one thing: mostly move items, else walk, open or close a chest, die, sleep or travel.
func (h *handler) act(ctx context.Context, t *testing.T) {
	switch n := h.rng.IntN(152); {
	case n < 110:
		onPlayer(ctx, t, h.s.w, h.s.bot, func(p *player.Player) {
			for range 4 {
				h.move(p)
			}
		})
	case n < 125:
		onPlayer(ctx, t, h.s.w, h.s.bot, func(p *player.Player) {
			if p.CloseWindow(); p.Dimension() != h.s.w.Host.Overworld() {
				return
			}
			if c := h.s.w.Host.ChestAt(p.Entity().Region(), h.at); c != nil {
				p.OpenContainer(p.Entity().Region(), c)
				player.InsideOf(inside.Open(), p).OpenedAWhile()
			}
		})
	case n < 146:
		h.at = crashChests[h.rng.IntN(len(crashChests))]
		h.walk(ctx, t, h.s.w.Host.Overworld())
	case n < 148:
		h.walk(ctx, t, h.s.w.Host.Nether())
	case n < 150:
		h.at = crashBed
		h.walk(ctx, t, h.s.w.Host.Overworld())
		onPlayer(ctx, t, h.s.w, h.s.bot, func(p *player.Player) {
			player.InsideOf(inside.Open(), p).Sleep(p.Entity().Region(), crashBed, true)
		})
	default:
		dieAndRespawn(ctx, t, h.s.w, h.s.bot)
		// One that is still dead cannot die again.
		eventually(t, "the player alive", func() (alive bool) {
			onPlayer(ctx, t, h.s.w, h.s.bot, func(p *player.Player) { alive = p.Health() > 0 })
			return alive
		})
	}
}

// walk puts the player beside its chest, or at the same place in another dimension.
func (h *handler) walk(ctx context.Context, t *testing.T, dim *world.Dimension) {
	feet := blockVecOf(h.at).Add(mgl32.Vec3{h.rng.Float32()*4 - 2, 0, h.rng.Float32()*4 - 2})
	onPlayer(ctx, t, h.s.w, h.s.bot, func(p *player.Player) {
		p.CloseWindow()
		p.Teleport(dim, feet, p.Entity().Rotation())
	})
	h.s.bot.MoveTo(feet)
	_ = h.s.bot.Send(&packet.PlayerAction{ActionType: protocol.PlayerActionDimensionChangeDone, EntityRuntimeID: h.s.bot.RuntimeID})
}

// TestCrashPlayerServer is the server that TestKilledPlayer kills; alone it does nothing.
func TestCrashPlayerServer(t *testing.T) {
	dir := os.Getenv(crashDirEnv)
	if dir == "" {
		t.Skip("run by TestKilledPlayer")
	}
	s := startSteps(t.Context(), t, dir)
	onPlayer(t.Context(), t, s.w, s.bot, func(p *player.Player) { p.SetGameMode(player.GameModeSurvival) }) // else it never dies
	clock := s.w.Dim.Scheduler()
	clock.SetTickLength(crashPlayerTick)
	clock.Unfreeze()
	h := &handler{s: s, rng: rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 0)), at: crashChests[0]} //nolint:gosec // a test
	for !h.carries(t) {
		h.act(t.Context(), t)
	}
	fmt.Println(crashReady)
	for {
		h.act(t.Context(), t)
	}
}

// carries reports whether the player is on disk with something it took.
func (h *handler) carries(t *testing.T) bool {
	t.Helper()
	store, ok := h.s.w.Dim.Store().(mcdb.PlayerStore)
	if !ok {
		t.Fatal("the store keeps no players")
	}
	data, _, err := store.LoadPlayer(mcdb.PlayerIDs{SelfSignedID: stepsPlayer.Identity})
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(item.Compounds(data[nbtkey.PlayerInventory]), func(m map[string]any) bool {
		n, _ := m[nbtkey.Count].(byte)
		return n > 0
	})
}

// savedItems adds up every item a stopped server's save holds: in blocks, on the ground, on players.
func savedItems(t *testing.T, dir string) (counts map[string]int, where map[string][]string) {
	t.Helper()
	counts = map[string]int{}
	saved := savedState(t, dir)
	where = map[string][]string{}
	for way, v := range saved {
		of, ok := strings.CutSuffix(way, "/"+nbtkey.Count)
		if !ok || strings.Contains(way, "/"+nbtkey.Mainhand+"/") { // a second copy of what the player's inventory has
			continue
		}
		_, name, _ := strings.Cut(saved[of+"/"+nbtkey.Name], " ")
		_, text, _ := strings.Cut(v, " ")
		if n, _ := strconv.Atoi(text); n > 0 && name != "" {
			counts[name] += n
			where[name] = append(where[name], fmt.Sprint(n, " ", of, " ", saved[strings.TrimSuffix(of, "/Item")+"/Pos/0"], saved[strings.TrimSuffix(of, "/Item")+"/UniqueID"]))
		}
	}
	return counts, where
}

// TestKilledPlayer kills a server while a player moves items by hand between chests, the cursor, the crafting grid,
// the inventory and the ground, dies and travels: every item is in the save exactly once.
func TestKilledPlayer(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	dir := t.TempDir()
	lines, want := crashPlayerScene()
	run := func(do func(w *sim.World)) {
		w, err := sim.Start(ctx, sim.Config{Dir: dir}, 128)
		if err != nil {
			t.Fatal(err)
		}
		w.Dim.Scheduler().Freeze()
		do(w)
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	run(func(w *sim.World) { runLines(t, w, lines) })
	check := func(when string) {
		got, where := savedItems(t, filepath.Join(dir, "sim"))
		for name, n := range want {
			if got[name] != n {
				t.Errorf("%s: %d %s, want %d: %v", when, got[name], name, n, where[name])
			}
		}
	}
	check("before")
	for i := range 3 {
		runAndKill(ctx, t, "TestCrashPlayerServer", dir, time.Duration(1500+570*(i%5))*time.Millisecond)
		run(func(*sim.World) {})
		check(fmt.Sprint("after kill ", i))
	}
}
