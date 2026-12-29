package sim_test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/login"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/convert"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/hx"
	"github.com/helix-bedrock/world/lsm"
	"github.com/helix-bedrock/world/nbtkey"
)

// step is one thing done to a scene: a command, or a click of a player with an item in the hand.
type step struct {
	// line is a command; with none the player clicks.
	line string
	// hold is what the player has in the hand for the click, "" for nothing.
	hold string
	// at, face and spot are the block clicked, its face and where on it.
	at   cube.Pos
	face cube.Face
	spot mgl32.Vec3
	// mob is the name of the entity clicked instead of a block.
	mob string
	// then is what the player sends after the click, nil for nothing.
	then packet.Packet
}

// stepper runs steps on a server with one player in it.
type stepper struct {
	w     *sim.World
	bot   *sim.Bot
	lat   sim.Latencies
	syncs int
}

// stepsPlayer is who the player of the steps is, the same after every start.
var stepsPlayer = login.IdentityData{Identity: "6c1c4b54-6bb5-4a7f-8d53-3b8b0c4ff1a1", DisplayName: "alpha"}

// stepsEnchantSeed is the enchanting seed of that player. A new player draws one by chance, so two worlds can only be
// compared when both give the player the same: it then has to stay through the restarts.
const stepsEnchantSeed = 1234567

// startSteps starts the server in dir and lets the player join.
func startSteps(ctx context.Context, t *testing.T, dir string) *stepper {
	t.Helper()
	w, err := sim.Start(ctx, sim.Config{Dir: dir}, 128)
	if err != nil {
		t.Fatal(err)
	}
	w.Dim.Scheduler().Freeze()
	s := &stepper{w: w}
	if s.bot, err = sim.JoinAs(ctx, w.Memory, stepsPlayer, stepsPlayer.Identity, 1, &s.lat, packet.IDRespawn, packet.IDUpdateTrade); err != nil {
		t.Fatal(err)
	}
	onPlayer(ctx, t, w, s.bot, func(p *player.Player) { p.SetPermission(player.PermissionOperator) })
	return s
}

// close lets the player leave and stops the server.
func (s *stepper) close(t *testing.T) {
	t.Helper()
	_ = s.bot.Close()
	if err := s.w.Close(); err != nil {
		t.Fatal(err)
	}
}

// sync waits until the server has handled everything the player sent: a chat message comes back.
func (s *stepper) sync(t *testing.T) {
	t.Helper()
	s.syncs++
	word := fmt.Sprintf("sync %d", s.syncs)
	if err := s.bot.Send(&packet.Text{TextType: packet.TextTypeChat, SourceName: s.bot.Name, Message: word}); err != nil {
		t.Fatal(err)
	}
	eventually(t, word, func() bool {
		return slices.ContainsFunc(s.bot.Texts(), func(pk packet.Text) bool { return strings.Contains(pk.Message, word) })
	})
}

// do runs one step and waits for it.
func (s *stepper) do(ctx context.Context, t *testing.T, st step) {
	t.Helper()
	if st.line != "" {
		runLines(t, s.w, []string{st.line})
		return
	}
	hold := st.hold
	if hold == "" {
		hold = "air"
	}
	runLines(t, s.w, []string{"replaceitem entity @a slot.weapon.mainhand 0 " + hold})
	// In reach of the block, too far away to pick up what falls out of it.
	stand := blockVecOf(st.at).Add(mgl32.Vec3{0.5, 0, 4.5})
	var target uint64
	if st.mob != "" {
		onPlayer(ctx, t, s.w, s.bot, func(p *player.Player) {
			for _, e := range p.Entity().Region().AppendEntities(nil) {
				if m, ok := e.Owner().(interface{ NameTag() string }); ok && m.NameTag() == st.mob {
					target, stand = e.RuntimeID(), e.Position().Add(mgl32.Vec3{0, 0, 1.5})
				}
			}
		})
		if target == 0 {
			t.Errorf("no %s", st.mob)
			return
		}
	}
	onPlayer(ctx, t, s.w, s.bot, func(p *player.Player) { p.Teleport(p.Dimension(), stand, p.Entity().Rotation()) })
	s.bot.MoveTo(stand)
	var held protocol.ItemInstance
	if st.hold != "" {
		name, _, _ := strings.Cut(st.hold, " ")
		stack, err := s.w.Item(name, 1)
		if err != nil {
			t.Fatal(err)
		}
		it, _ := s.w.Host.Registry().Items.ByName(stack.Name)
		held.Stack.NetworkID, held.Stack.Count = int32(it.ID), 1
	}
	var pks []packet.Packet
	switch {
	case target != 0:
		pks = []packet.Packet{&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
			TargetEntityRuntimeID: target, ActionType: protocol.UseItemOnEntityActionInteract, HeldItem: held, Position: s.bot.Pos,
		}}}
	default:
		pks = []packet.Packet{&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			HeldItem: held, BlockPosition: blockPos(st.at), BlockFace: int32(st.face), Position: s.bot.Pos, ClickedPosition: st.spot,
		}}}
	}
	if st.then != nil {
		pks = append(pks, st.then)
	}
	if err := s.bot.Send(pks...); err != nil {
		t.Fatal(err)
	}
	s.sync(t)
}

// blockVecOf is the corner of the block at p.
func blockVecOf(p cube.Pos) mgl32.Vec3 {
	return mgl32.Vec3{float32(p[0]), float32(p[1]), float32(p[2])}
}

// savedAfter runs the rounds of steps, with a restart between two rounds when restarts is set, and gives everything
// the world's save holds in the end: each value by the way to it.
func savedAfter(t *testing.T, rounds [][]step, restarts bool) map[string]string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	dir := t.TempDir()
	s := startSteps(ctx, t, dir)
	onPlayer(ctx, t, s.w, s.bot, func(p *player.Player) { p.SetEnchantSeed(stepsEnchantSeed) })
	for i, round := range rounds {
		if i > 0 && restarts {
			s.close(t)
			s = startSteps(ctx, t, dir)
		}
		for _, st := range round {
			s.do(ctx, t, st)
		}
		sprint(t, s.w.Dim.Scheduler(), 2)
	}
	s.close(t)
	return savedState(t, filepath.Join(dir, "sim"))
}

// randomKey is the end of a key of the save that is new for each world.
var randomKey = regexp.MustCompile("[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$")

// savedState reads all a stopped server's world holds, but its terrain. A record under a key new for each world is
// named by its Name tag instead, so that the saves of two worlds compare.
func savedState(t *testing.T, dir string) map[string]string {
	t.Helper()
	return readSave(t, dir, false)
}

// savedApart is savedState where a record under a key new for each world that has no Name tag, a player's, keeps
// its key: the records of two players never fold into one.
func savedApart(t *testing.T, dir string) map[string]string {
	t.Helper()
	return readSave(t, dir, true)
}

// readSave is savedState, with apart as savedApart.
func readSave(t *testing.T, dir string, apart bool) map[string]string {
	t.Helper()
	bds := filepath.Join(t.TempDir(), "bds")
	if err := convert.Export(dir, bds, convert.Options{}); err != nil {
		t.Fatal(err)
	}
	db, err := lsm.Open(filepath.Join(bds, "db"), lsm.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	it, err := db.NewIterator(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = it.Close() }()
	out := map[string]string{}
	entities := map[string]int{}
	for ok := it.First(); ok; ok = it.Next() {
		k, v := it.Key(), it.Value()
		actor := bytes.HasPrefix(k, []byte(dbkey.ActorPrefix))
		named := !bytes.ContainsFunc(k, func(r rune) bool { return r < ' ' || r > '~' })
		if !actor && !named && (len(k) < 9 || k[len(k)-1] != hx.TagBlockEntities) {
			continue
		}
		compounds := 0
		for r := bytes.NewReader(v); r.Len() > 0; compounds++ {
			var m map[string]any
			if err := nbt.NewDecoderWithEncoding(r, nbt.LittleEndian).Decode(&m); err != nil {
				break
			}
			name := string(k)
			if at := randomKey.FindStringIndex(name); at != nil {
				if n, ok := m[nbtkey.Name]; ok || !apart {
					name = fmt.Sprint(name[:at[0]], n)
				}
			}
			switch {
			case actor:
				name = fmt.Sprint(m[nbtkey.Identifier], m["CustomName"])
				entities[name]++
				name = fmt.Sprint(name, entities[name])
			case !named:
				name = fmt.Sprint(m[nbtkey.ID], m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z])
			}
			flatten(out, name, m)
		}
		if compounds == 0 {
			out[string(k)] = fmt.Sprintf("%x", v)
		}
	}
	return out
}

// flatten puts every value of v in out by the way to it.
func flatten(out map[string]string, way string, v any) {
	switch v := v.(type) {
	case map[string]any:
		for k, e := range v {
			flatten(out, way+"/"+k, e)
		}
		if len(v) == 0 {
			out[way] = "{}"
		}
	case []any:
		for i, e := range v {
			flatten(out, fmt.Sprintf("%s/%d", way, i), e)
		}
		if len(v) == 0 {
			out[way] = "[]"
		}
	default:
		out[way] = fmt.Sprintf("%T %v", v, v)
	}
}

// runsOn is what goes on by itself between the steps, also while the server starts, or is new for each world.
var runsOn = regexp.MustCompile("Duration|^minecraft:item.*/UniqueID$|/(Pos|Motion|Rotation)/|/(Age|Delay|ItemTime[1-4]|OnGround|ServerId|TargetID|Time|TimeSinceRest)$")

// TestRestartSteps changes everything a world keeps in three rounds, once on one server and once with a restart between
// two rounds, and compares the saves: a change after a restart is saved like one before.
func TestRestartSteps(t *testing.T) {
	t.Parallel()
	rounds := restartSteps()
	want, got := savedAfter(t, rounds, false), savedAfter(t, rounds, true)
	for way, value := range map[string]string{
		"Campfire2 100 4/Item3/Name": itemname.Porkchop, "Jukebox5 100 4/RecordItem/Name": itemname.MusicDiscWait,
		"minecraft:sheepthe_sheep1/Color": "11", "minecraft:pigthe_pig1/Saddled": "1",
		"Sign30 100 9/FrontText/Text": "round 2", "CommandBlock33 100 9/Command": "say 2", "Crafter36 100 9/disabled_slots": "448",
		"minecraft:chest_minecart<nil>1/Items/0/Name": itemname.Emerald,
	} {
		if !strings.HasSuffix(want[way], " "+value) {
			t.Errorf("%s is %q without restarts, want %s: the steps did nothing", way, want[way], value)
		}
	}
	ways := maps.Clone(want)
	maps.Copy(ways, got)
	for _, way := range slices.Sorted(maps.Keys(ways)) {
		if want[way] != got[way] && !runsOn.MatchString(way) {
			t.Errorf("%s is %q after restarts, want %q", way, got[way], want[way])
		}
	}
}

// structureAt is the least x of the box TestRestartSteps saves as a structure: away from the blocks and mobs, or an item one
// of them dropped slides into it in one run and not in the other.
const structureAt = 58

// restartSteps are the rounds of TestRestartSteps.
func restartSteps() [][]step {
	rounds := make([][]step, 3)
	line := func(round int, format string, args ...any) {
		rounds[round] = append(rounds[round], step{line: fmt.Sprintf(format, args...)})
	}
	line(0, "gamerule domobspawning false")
	line(0, "fill 0 99 0 63 99 15 bedrock")
	for r := range rounds {
		// Free of the wear and use of items; each round ends with a game mode of its own.
		line(r, "gamemode creative @a")
	}
	// Blocks: how each is placed and what is clicked onto it in each round.
	const up = cube.FaceUp
	for i, b := range []struct {
		name  string
		face  cube.Face
		holds [3]string
	}{
		{"campfire", up, [3]string{"beef", "chicken", "porkchop"}},
		{"jukebox", up, [3]string{"music_disc_cat", "", "music_disc_wait"}},
		{"flower_pot", up, [3]string{"poppy", "", "cactus"}},
		{"decorated_pot", up, [3]string{"diamond", "diamond", "diamond"}},
		{"chiseled_bookshelf [\"direction\"=0]", cube.FaceSouth, [3]string{"book", "", "enchanted_book"}},
		{"oak_shelf [\"minecraft:cardinal_direction\"=\"south\"]", cube.FaceSouth, [3]string{"diamond 5", "emerald 3", ""}},
		{"lectern", up, [3]string{"writable_book", "", ""}},
		{"noteblock", up, [3]string{"", "", ""}},
		{"mob_spawner", up, [3]string{"pig_spawn_egg", "cow_spawn_egg", "sheep_spawn_egg"}},
		{"cauldron", up, [3]string{"water_bucket", "red_dye", "blue_dye"}},
		{"composter", up, [3]string{"bread", "bread", "bread"}},
		{"respawn_anchor", up, [3]string{"glowstone", "glowstone", "glowstone"}},
		{"lodestone", up, [3]string{"compass", "compass", "compass"}},
		{"candle", up, [3]string{"candle", "candle", "flint_and_steel"}},
		{"unpowered_comparator", up, [3]string{"", "", ""}},
		{"daylight_detector", up, [3]string{"", "", ""}},
		{"beehive [\"honey_level\"=5]", cube.FaceSouth, [3]string{"glass_bottle", "", ""}},
	} {
		at := cube.Pos{2 + 3*i, 100, 4}
		line(0, "setblock %d %d %d %s", at[0], at[1], at[2], b.name)
		for r, hold := range b.holds {
			rounds[r] = append(rounds[r], step{hold: hold, at: at, face: b.face, spot: mgl32.Vec3{0.2, 0.7, 1}})
		}
	}
	// Item frames on a wall.
	line(0, "fill 0 100 9 20 102 9 stone")
	for i, frame := range []string{"frame", "glow_frame"} {
		wall := cube.Pos{2 + 3*i, 101, 9}
		at := wall.Add(cube.Pos{0, 0, 1})
		rounds[0] = append(rounds[0], step{hold: frame, at: wall, face: cube.FaceSouth}, step{hold: "diamond_sword", at: at, face: cube.FaceSouth})
		for r := 1; r < 3; r++ {
			rounds[r] = append(rounds[r], step{at: at, face: cube.FaceSouth})
		}
	}
	// Entities by name: what they wear and hold, their tags and effects, and what is clicked onto them.
	for i, m := range []struct {
		kind  string
		holds [3]string
	}{
		{"armor_stand", [3]string{"iron_helmet", "diamond_helmet", "iron_boots"}},
		{"cow", [3]string{"", "", ""}},
		{"villager", [3]string{"", "", ""}},
		{"sheep", [3]string{"red_dye", "", "blue_dye"}},
		{"pig", [3]string{"saddle", "", ""}},
		{"allay", [3]string{"diamond", "", "emerald"}},
		{"horse", [3]string{"", "", ""}},
	} {
		name := "the_" + m.kind
		line(0, "summon %s %d.5 100 14.5 0 0 minecraft:entity_spawned %s", m.kind, 16+4*i, name)
		sel := fmt.Sprintf("@e[name=%s]", name)
		for r, hold := range m.holds {
			line(r, "tag %s add round%d", sel, r)
			line(r, "effect %s %s 1000 %d", sel, []string{"speed", "strength", "speed"}[r], r+1)
			line(r, "replaceitem entity %s slot.weapon.mainhand 0 %s", sel, []string{"diamond_sword", "stick 3", "iron_axe"}[r])
			line(r, "replaceitem entity %s slot.armor.chest 0 %s", sel, []string{"iron_chestplate", "air", "golden_chestplate"}[r])
			if hold != "" {
				rounds[r] = append(rounds[r], step{hold: hold, mob: name})
			}
		}
		line(1, "tag %s remove round0", sel)
		line(1, "effect %s clear strength", sel)
	}
	writtenSteps(rounds, line)
	// The player.
	for r, item := range []string{"diamond 5", "air", "emerald 3"} {
		for _, slot := range []string{"slot.inventory", "slot.enderchest"} {
			line(r, "replaceitem entity @a %s 5 %s", slot, item)
			line(r, "replaceitem entity @a %s %d gold_ingot %d", slot, 8+r, r+1)
		}
		line(r, "replaceitem entity @a slot.armor.head 0 %s", []string{"iron_helmet", "air", "diamond_helmet"}[r])
		line(r, "replaceitem entity @a slot.weapon.offhand 0 %s", []string{"shield", "totem_of_undying", "air"}[r])
		line(r, "xp %d @a", 5*(r+1))
		line(r, "effect @a %s 1000 %d", []string{"speed", "strength", "speed"}[r], r+1)
		line(r, "tag @a add round%d", r)
		line(r, "spawnpoint @a %d 100 3", r)
		line(r, "recipe give @a %s", []string{"minecraft:stick", "minecraft:anvil", "minecraft:ladder"}[r])
		line(r, "gamemode %s @a", []string{"creative", "survival", "adventure"}[r])
		// The world.
		line(r, "setworldspawn %d 100 3", r)
		line(r, "gamerule randomtickspeed %d", r+2)
		line(r, "difficulty %s", []string{"easy", "hard", "normal"}[r])
		line(r, "scoreboard objectives add obj%d dummy", r)
		line(r, "scoreboard players set @a obj0 %d", r)
		line(r, "scoreboard players set @e[name=the_pig] obj0 %d", r)
		line(r, "scoreboard players set fake obj%d %d", r, r)
		line(r, "tickingarea add %d 0 0 %d 0 0 area%d", 32*r, 32*r, r)
		line(r, "mobevent minecraft:pillager_patrols_event %v", r%2 == 0)
		line(r, "structure save keep%d %d 99 0 %d 100 3 disk", r, structureAt, structureAt+3)
	}
	line(1, "recipe take @a minecraft:stick")
	line(1, "effect @a clear strength")
	line(1, "scoreboard objectives remove obj1")
	line(2, "scoreboard objectives setdisplay sidebar obj0")
	line(2, "tickingarea remove area0")
	line(2, "structure delete keep0")
	return rounds
}

// writtenSteps adds what a player writes and sets in windows to the rounds, and vehicles with items: a sign, a command
// block, a crafter's closed slots, a book.
func writtenSteps(rounds [][]step, line func(round int, format string, args ...any)) {
	sign, commands, crafter := cube.Pos{30, 100, 9}, cube.Pos{33, 100, 9}, cube.Pos{36, 100, 9}
	for at, name := range map[cube.Pos]string{sign: "standing_sign", commands: "command_block", crafter: "crafter"} {
		line(0, "setblock %d %d %d %s", at[0], at[1], at[2], name)
	}
	vehicles := []string{"chest_minecart", "hopper_minecart", "chest_boat"}
	for i, kind := range vehicles {
		line(0, "summon %s %d.5 100 9.5", kind, 40+4*i)
	}
	const bookSlot, afterHotbar = 20, 9
	line(0, "replaceitem entity @a slot.inventory %d writable_book", bookSlot-afterHotbar)
	book := []*packet.BookEdit{
		{ActionType: packet.BookActionReplacePage, Text: "first"},
		{ActionType: packet.BookActionAddPage, PageNumber: 1, Text: "second"},
		{ActionType: packet.BookActionSign, Title: "steps", Author: stepsPlayer.DisplayName},
	}
	for r, item := range []string{"diamond 5", "air", "emerald 3"} {
		for _, kind := range vehicles {
			line(r, "replaceitem entity @e[type=%s] slot.inventory 0 %s", kind, item)
			line(r, "replaceitem entity @e[type=%s] slot.inventory %d gold_ingot %d", kind, 1+r, r+1)
		}
		line(r, "replaceitem block %d %d %d slot.container %d %s", crafter[0], crafter[1], crafter[2], r, item)
		book[r].InventorySlot = bookSlot
		text := map[string]any{"Text": fmt.Sprintf("round %d", r)}
		for _, then := range []step{
			{at: sign, then: &packet.BlockActorData{Position: blockPos(sign), NBTData: map[string]any{nbtkey.FrontText: text}}},
			{at: commands, then: &packet.CommandBlockUpdate{Block: true, Position: blockPos(commands), Command: fmt.Sprintf("say %d", r), NeedsRedstone: true}},
			{at: crafter, then: &packet.PlayerToggleCrafterSlotRequest{PosX: blockPos(crafter)[0], PosY: blockPos(crafter)[1], PosZ: blockPos(crafter)[2], Slot: byte(6 + r), Disabled: true}}, //nolint:gosec // small
			{at: crafter, then: book[r]},
		} {
			then.face, then.spot = cube.FaceUp, mgl32.Vec3{0.2, 0.7, 1}
			rounds[r] = append(rounds[r], then)
		}
	}
}
