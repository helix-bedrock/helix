package sim_test

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/server/form"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// updateRecording writes testdata/recording.txt again instead of comparing with it, after a change that is meant
// to send something else.
var updateRecording = flag.Bool("update-recording", false, "write what TestRecording records instead of comparing it")

// recordingFile is what TestRecording's bots received when it was last accepted.
var recordingFile = filepath.Join("testdata", "recording.txt")

// recordedStep is one part of the busy scene: console lines, what a bot sends, then ticks of the world.
type recordedStep struct {
	name  string
	lines []string
	// send is what the first bot sends after the lines; nil for nothing.
	send func(b *sim.Bot) packet.Packet
	// act is what else happens then; nil for nothing.
	act func(on *recordedStage)
	// ticks is how many ticks the frozen world runs then.
	ticks int64
	// until has the world run on, a few ticks at a time, until it is true: for what the server decides outside the
	// ticks of a region. Nil for nothing.
	until func(on *recordedStage) bool
	// join has a third bot join and leave.
	join bool
	// loose says the counts differ from run to run, as the blocks an explosion breaks do: only the kinds are recorded.
	loose bool
	// clock says the step sets the time: that clocks came is recorded here only, and not how many, as they are also sent
	// now and then in real time.
	clock bool
}

// recordedStage is where a step acts: the server and its two bots.
type recordedStage struct {
	t    *testing.T
	ctx  context.Context //nolint:containedctx // of the test
	w    *sim.World
	bots []*sim.Bot
}

// send sends pk as b.
func (on *recordedStage) send(b *sim.Bot, pk packet.Packet) {
	on.t.Helper()
	if err := b.Send(pk); err != nil {
		on.t.Fatal(err)
	}
}

// layBed puts a bed with its foot at foot and its head to the south, and returns where its head is.
func (on *recordedStage) layBed(foot cube.Pos) (head cube.Pos) {
	on.t.Helper()
	head = foot.Side(cube.FaceSouth)
	onPlayer(on.ctx, on.t, on.w, on.bots[0], func(p *player.Player) {
		blocks := on.w.Server.Registry().Blocks
		bed, ok := blocks.Block(blockname.Bed)
		if !ok {
			on.t.Error("no bed")
			return
		}
		bed = blockuse.BedWithFacing(blocks, bed, 0)
		r := p.Entity().Region()
		r.SetBlock(foot, 0, bed)
		r.SetBlock(head, 0, blockuse.BedSet(blocks, bed, blockuse.BedHead, true))
	})
	return head
}

// bothSleep has each bot lie down in a bed of its own.
func bothSleep(on *recordedStage) {
	for i, b := range on.bots {
		head := on.layBed(cube.Pos{i, -60, 1})
		on.send(b, &packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			BlockPosition: protocol.BlockPos{int32(head[0]), int32(head[1]), int32(head[2])}, BlockFace: int32(cube.FaceUp), //nolint:gosec // near the origin
			Position: b.Pos, ClickedPosition: mgl32.Vec3{0.5, 0.5625, 0.5},
		}})
	}
}

// bothUp reports whether no bot sleeps any more.
func bothUp(on *recordedStage) bool {
	up := true
	for _, b := range on.bots {
		onPlayer(on.ctx, on.t, on.w, b, func(p *player.Player) { up = up && !p.Sleeping() })
	}
	return up
}

// drawMap has the first bot use the empty map it holds.
func drawMap(on *recordedStage) {
	b := on.bots[0]
	onPlayer(on.ctx, on.t, on.w, b, func(p *player.Player) {
		if st, ok := on.w.Host.NewItem(itemname.EmptyMap, 1, 0); !ok || !p.Give(st).Empty() {
			on.t.Error("no empty map given")
		}
	})
	it, _ := on.w.Host.Registry().Items.ByName(itemname.EmptyMap)
	on.send(b, &packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
		ActionType: protocol.UseItemActionClickAir, TriggerType: protocol.TriggerTypePlayerInput, Position: b.Pos,
		HeldItem: protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: int32(it.ID)}, Count: 1}},
	}})
}

// mapGone takes the map away again, so that the steps after it get none of its drawing.
func mapGone(on *recordedStage) bool {
	runLines(on.t, on.w, []string{"clear " + on.bots[0].Name})
	return true
}

// showForm shows the first bot a form.
func showForm(on *recordedStage) {
	onPlayer(on.ctx, on.t, on.w, on.bots[0], func(p *player.Player) {
		if !p.SendForm(form.ActionForm{Title: "form", Body: "body", Buttons: []form.Button{{Text: "ok"}}}, nil) {
			on.t.Error("no form sent")
		}
	})
}

// recordedScene uses what reaches more than the players near a spot, one system in each step, and a few things
// that reach only those near. Raids are not in it: the size of a wave, where it comes in and what its mobs do are
// left to chance.
func recordedScene() []recordedStep {
	return []recordedStep{
		{name: "chat", send: func(b *sim.Bot) packet.Packet {
			return &packet.Text{TextType: packet.TextTypeChat, SourceName: b.Name, Message: "hello"}
		}},
		{name: "say, me, tell", lines: []string{"say all", "me waves", "tell bravo only you"}},
		{name: "titles", lines: []string{"title @a title big", "title bravo actionbar small", `tellraw @a {"rawtext":[{"text":"raw"}]}`}},
		{name: "join and leave", join: true},
		{name: "time", lines: []string{"time set noon"}, ticks: 2, clock: true},
		{name: "weather", lines: []string{"weather thunder 6000"}, ticks: 2},
		{name: "weather ends", lines: []string{"weather clear 6000"}, ticks: 2},
		{name: "game rules", lines: []string{"gamerule showcoordinates true", "gamerule keepinventory true"}},
		{name: "difficulty", lines: []string{"difficulty hard", "difficulty easy"}},
		{name: "scoreboard", lines: []string{
			"scoreboard objectives add points dummy Points", "scoreboard objectives setdisplay sidebar points",
			"scoreboard players set alpha points 3", "scoreboard players add @a points 2", "scoreboard objectives remove points",
		}},
		{name: "world spawn", lines: []string{"setworldspawn 4 -60 4"}},
		{name: "operator", lines: []string{"op bravo", "deop bravo"}},
		{name: "game mode", lines: []string{"gamemode creative alpha", "gamemode survival alpha"}},
		{name: "effect, experience", lines: []string{"effect alpha speed 600 1", "xp 5 alpha"}},
		{name: "sounds", lines: []string{"playsound random.orb @a", "playsound note.pling bravo"}},
		{name: "blocks", lines: []string{"fill 2 -58 2 4 -58 4 stone", "setblock 3 -57 3 redstone_lamp"}, ticks: 4},
		{name: "redstone", lines: []string{"setblock 3 -56 3 redstone_block"}, ticks: 4},
		{name: "redstone off", lines: []string{"setblock 3 -56 3 air"}, ticks: 8},
		{name: "stand", lines: []string{"summon armor_stand 5 -60 5"}, ticks: 4},
		{name: "stand dies", lines: []string{"kill @e[type=armor_stand]"}, ticks: 25},
		// Out of reach of the blasts: they break the block an arrow is stuck in only now and then, and it shakes again then.
		{name: "arrow", lines: []string{"summon arrow -12 -55 -12"}, ticks: 30},
		{name: "explosion", lines: []string{"gamerule dotiledrops false", "summon tnt 8 -40 8"}, ticks: 100, loose: true},
		{name: "boss bar", lines: []string{"summon wither 8 -35 8"}, ticks: 20},
		{name: "boss bar ends", lines: []string{"gamerule domobloot false", "kill @e[type=wither]"}, ticks: 250},
		// The blocks beside the TNT always break, bedrock never does: only then is their number the same each time.
		{name: "explosion on bedrock", lines: []string{
			"fill -8 -61 -8 20 -61 20 bedrock", "fill 10 -60 10 12 -60 10 glass", "setblock 11 -60 12 glass", "summon tnt 11 -60 11",
		}, ticks: 100},
		{name: "function", lines: []string{"function deep/one"}, ticks: 2},
		{name: "scheduled function", lines: []string{"schedule delay add deep/one 5t"}, ticks: 10},
		{name: "form", act: showForm},
		{name: "map", act: drawMap, ticks: 40, until: mapGone, loose: true},
		{name: "beds", lines: []string{"gamerule dodaylightcycle true", "time set midnight"}, act: bothSleep, ticks: 110, until: bothUp, clock: true},
		{name: "death", lines: []string{"kill bravo"}, ticks: 25},
		{name: "selectors", lines: []string{"tag @a add here", "tell @a[tag=here,name=alpha] found", "kill @e[type=arrow]"}, ticks: 25},
	}
}

// unsteady are the packets that differ from run to run: they follow the real time or the order chunks come in,
// or are about how things move. TestRecording leaves them out.
func unsteady() map[uint32]bool {
	return map[uint32]bool{
		packet.IDLevelChunk: true, packet.IDSubChunk: true, packet.IDNetworkChunkPublisherUpdate: true,
		packet.IDMoveActorDelta: true, packet.IDMoveActorAbsolute: true, packet.IDSetActorMotion: true, packet.IDMovePlayer: true,
		packet.IDSetActorData: true, packet.IDUpdateAttributes: true, packet.IDNetworkStackLatency: true,
	}
}

// recordedMore is how many ticks the world runs between two looks at recordedStep.until.
const recordedMore = 5

// recordingMark is the text that ends each step in what the bots got.
const recordingMark = "-- "

// recordedActed starts the mark after what a step's act does. It is not in the recording: what came until then belongs to
// the step.
const recordedActed = "acted: "

// TestRecording records what one world sends to two players over a busy scene and compares it with the accepted
// recording: how many packets of each kind a step brings, and for the ones that say something to a player what they
// say, in order. What moves, chunks and exact ticks are left out (unsteady).
func TestRecording(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{Cores: 1, Dir: functionWorld(t)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	clock := w.Dim.Scheduler()
	clock.Freeze()
	runLines(t, w, []string{"gamerule domobspawning false", "gamerule dodaylightcycle false", "gamerule doweathercycle false", "gamerule randomtickspeed 0", "setworldspawn 0 -60 0"})
	var ids []uint32
	skip := unsteady()
	for id := range packet.NewServerPool() {
		if !skip[id] {
			ids = append(ids, id)
		}
	}
	var lat sim.Latencies
	join := func(name string) *sim.Bot {
		b, err := sim.NewBot(ctx, w.Memory, name, 1, &lat, ids...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	bots := []*sim.Bot{join("alpha"), join("bravo")}
	runLines(t, w, []string{"tp alpha 0 -60 0", "tp bravo 1 -60 0", "gamemode survival @a"})
	host := player.InsideHost(inside.Open(), w.Host)
	// settle waits until everything the server had to send is on its way, then ends the step for both bots.
	settle := func(mark string) {
		for range 3 {
			w.Server.RunCommandAndWait("list")
			for _, b := range bots {
				onPlayer(ctx, t, w, b, func(*player.Player) {})
			}
			time.Sleep(100 * time.Millisecond)
		}
		// The mark goes straight to the players: it must not overtake what still waits for its turn.
		host.Queued()
		w.Host.Broadcast(&packet.Text{TextType: packet.TextTypeRaw, Message: recordingMark + mark})
		for _, b := range bots {
			eventually(t, mark, func() bool {
				return slices.ContainsFunc(b.Texts(), func(pk packet.Text) bool { return pk.Message == recordingMark+mark })
			})
		}
	}
	settle("start")
	scene := recordedScene()
	stage := &recordedStage{t: t, ctx: ctx, w: w, bots: bots}
	for _, st := range scene {
		// Not every command that worked answers the console: /say does not.
		for _, line := range st.lines {
			if out := w.Server.RunCommandAndWait(line).Messages(); len(out) > 0 && !out[0].Success {
				t.Errorf("%s: %+v", line, out)
			}
		}
		if st.send != nil {
			if err := bots[0].Send(st.send(bots[0])); err != nil {
				t.Fatal(err)
			}
		}
		if st.act != nil {
			st.act(stage)
			// What a bot sends has arrived when the ticks run.
			settle(recordedActed + st.name)
		}
		if st.join {
			c := join("charlie")
			settle("join")
			_ = c.Close()
			eventually(t, "charlie to leave", func() bool { return len(w.Host.Online()) == len(bots) })
		}
		if st.ticks > 0 {
			sprint(t, clock, st.ticks)
		}
		if st.until != nil {
			eventually(t, st.name, func() bool {
				sprint(t, clock, recordedMore)
				return st.until(stage)
			})
		}
		settle(st.name)
	}
	var out strings.Builder
	for _, b := range bots {
		writeRecording(&out, b, scene)
	}
	got := out.String()
	if *updateRecording {
		if err := os.WriteFile(recordingFile, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(recordingFile)
	if err != nil {
		t.Fatal(err)
	}
	compareRecordings(t, strings.ReplaceAll(string(raw), "\r\n", "\n"), got)
}

// compareRecordings reports each line that only one of the two recordings has at its place.
func compareRecordings(t *testing.T, want, got string) {
	t.Helper()
	ws, gs := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := range max(len(ws), len(gs)) {
		var a, b string
		if i < len(ws) {
			a = ws[i]
		}
		if i < len(gs) {
			b = gs[i]
		}
		if a != b {
			t.Fatalf("line %d of the recording: %q, was %q\n%s", i+1, b, a, strings.Join(gs[max(0, i-8):min(len(gs), i+8)], "\n"))
		}
	}
}

// writeRecording writes what b got, step by step: a line for each kind of packet with how many came, and under it
// what they said.
func writeRecording(out *strings.Builder, b *sim.Bot, scene []recordedStep) {
	steps := map[string]recordedStep{}
	for _, st := range scene {
		steps[recordingMark+st.name] = st
	}
	kinds := map[string][]string{}
	started := false
	for _, pk := range b.AllReceived() {
		if txt, ok := pk.(*packet.Text); ok && strings.HasPrefix(txt.Message, recordingMark) {
			if strings.HasPrefix(txt.Message, recordingMark+recordedActed) {
				continue
			}
			if started {
				fmt.Fprintf(out, "%s %s\n", b.Name, txt.Message)
				if !steps[txt.Message].clock {
					delete(kinds, kindOf(&packet.SyncWorldClocks{}))
				}
				for _, kind := range slices.Sorted(maps.Keys(kinds)) {
					if steps[txt.Message].loose || kind == kindOf(&packet.SyncWorldClocks{}) {
						fmt.Fprintf(out, "  %s\n", kind)
						continue
					}
					fmt.Fprintf(out, "  %s %d\n", kind, len(kinds[kind]))
					for _, says := range kinds[kind] {
						if says != "" {
							fmt.Fprintf(out, "    %s\n", says)
						}
					}
				}
			}
			started = true
			clear(kinds)
			continue
		}
		kind := kindOf(pk)
		kinds[kind] = append(kinds[kind], packetSays(pk))
	}
}

// kindOf is the name of pk's type.
func kindOf(pk packet.Packet) string { return reflect.TypeOf(pk).Elem().Name() }

// packetSays is what pk tells a player, without IDs and places that differ between runs; empty for a packet that is
// only counted.
func packetSays(pk packet.Packet) string {
	switch pk := pk.(type) {
	case *packet.Text:
		return fmt.Sprintf("%d %q %q %q", pk.TextType, pk.SourceName, pk.Message, pk.Parameters)
	case *packet.SetTitle:
		return fmt.Sprintf("%d %q", pk.ActionType, pk.Text)
	case *packet.LevelEvent:
		return fmt.Sprint(pk.EventType)
	case *packet.LevelSoundEvent:
		return pk.SoundType + " " + pk.EntityType
	case *packet.PlaySound:
		return pk.SoundName
	case *packet.BossEvent:
		return fmt.Sprintf("%d %q", pk.EventType, pk.BossBarTitle)
	case *packet.SetDifficulty:
		return fmt.Sprint(pk.Difficulty)
	case *packet.SetTime:
		return fmt.Sprint(pk.Time)
	case *packet.GameRulesChanged:
		return says(pk.GameRules, func(r protocol.GameRule) string { return fmt.Sprintf("%s=%v", r.Name, r.Value) })
	case *packet.SetDisplayObjective:
		return pk.DisplaySlot + " " + pk.ObjectiveName + " " + pk.DisplayName
	case *packet.SetScore:
		return says(pk.Entries, func(e protocol.ScoreboardEntry) string { return fmt.Sprintf("%s=%d", e.ObjectiveName, e.Score) })
	case *packet.SetSpawnPosition:
		return fmt.Sprintf("%d %v", pk.SpawnType, pk.Position)
	case *packet.PlayerList:
		return says(pk.Entries, func(e protocol.PlayerListEntry) string { return e.Username })
	case *packet.AddActor:
		return pk.EntityType
	case *packet.AddPlayer:
		return pk.Username
	case *packet.ModalFormRequest:
		return string(pk.FormData)
	case *packet.Event:
		return fmt.Sprintf("%+v", pk.Event)
	case *packet.ActorEvent:
		return fmt.Sprint(pk.EventType)
	case *packet.SetPlayerGameType:
		return fmt.Sprint(pk.GameType)
	}
	return ""
}

// says joins what each of a packet's entries says.
func says[E any](entries []E, say func(E) string) string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = say(e)
	}
	return strings.Join(out, ", ")
}
