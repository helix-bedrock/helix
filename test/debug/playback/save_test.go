package playback_test

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/playback"
	"github.com/helix-bedrock/helix/debug/playback/film"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// savedSide is how many chunks wide the area is the tests save.
const savedSide = 4

// scene is a world with one player and a recorder that saves in a folder of its own.
type scene struct {
	t   *testing.T
	w   *sim.World
	bot *sim.Bot
	p   *player.Player
	rec *playback.Recorder
	dir string
}

// newScene starts one whose world stands still but for the recorder. The bot keeps the packets a film is shown by.
func newScene(t *testing.T) *scene {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	t.Cleanup(cancel)
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	bot, err := sim.NewBot(ctx, w.Memory, "Viewer", 1, &sim.Latencies{}, packet.IDUpdateBlock, packet.IDAddActor, packet.IDRemoveActor, packet.IDLevelChunk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bot.Close() })
	conf := playback.DefaultConfig()
	conf.Side, conf.Dir = savedSide, filepath.Join(t.TempDir(), "playback")
	s := &scene{t: t, w: w, bot: bot, p: w.Host.Online()[0], dir: conf.Dir}
	s.rec = playback.New(w.Host, conf, func(*player.Player, packet.Packet) bool { return false }, w.Host.Dimensions()...)
	return s
}

// run runs a console command.
func (s *scene) run(line string) {
	s.t.Helper()
	if out := s.w.Server.RunCommandAndWait(line).Messages(); len(out) == 0 || !out[0].Success {
		s.t.Fatalf("%s: %+v", line, out)
	}
}

// must fails the test for an error of the recorder.
func (s *scene) must(said string, err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Log(said)
}

// until waits for ok.
func (s *scene) until(what string, ok func() bool) {
	s.t.Helper()
	for end := time.Now().Add(testwait.Limit); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatal("waited too long until ", what)
		}
	}
}

// step runs n ticks of the frozen world, in every part of it.
func (s *scene) step(n int64) {
	s.t.Helper()
	sched := s.w.Dim.Scheduler()
	to := sched.CurrentTick() + n
	if err := sched.Step(n); err != nil {
		s.t.Fatal(err)
	}
	s.until("the ticks ran", func() bool {
		h, ok := s.w.Dim.Hold()
		if !ok {
			s.t.Fatal("the dimension is closed")
		}
		defer h.Release()
		return !slices.ContainsFunc(h.Regions(), func(r *world.Region) bool { return r.CurrentTick() < to })
	})
}

// record records until there are n ticks and leaves the world standing at the last.
func (s *scene) record(n int, during ...string) {
	s.t.Helper()
	s.must(s.rec.Do(playback.Record))
	for _, line := range during {
		s.run(line)
	}
	s.until("it is recorded", func() bool {
		st, err := s.rec.Status()
		if err != nil {
			s.t.Fatal(err)
		}
		return st.Ticks >= n
	})
	s.must(s.rec.Do(playback.Pause))
}

// picture is the area as a test compares it.
type picture struct {
	blocks        map[cube.Pos][2]uint32
	blockEntities map[cube.Pos]map[string]any
	// entities are the saved entities by their unique ID.
	entities map[int64]map[string]any
}

// area is the area saved round the player.
func (s *scene) area() film.Area {
	at := world.BlockAt(s.p.State().Position)
	r := s.w.Dim.Range()
	return film.AreaRound(int32(s.w.Dim.ID()), world.ChunkPos(int32(at[0]), int32(at[2])), savedSide, int32(r[0]), int32(r[1]-r[0]+1)) //nolint:gosec // small
}

// picture takes one of the area.
func (s *scene) picture() picture {
	s.t.Helper()
	h, ok := s.w.Dim.Hold()
	if !ok {
		s.t.Fatal("the dimension is closed")
	}
	defer h.Release()
	area := s.area()
	out := picture{map[cube.Pos][2]uint32{}, map[cube.Pos]map[string]any{}, map[int64]map[string]any{}}
	rg := s.w.Dim.Range()
	for _, c := range area.Chunks() {
		r, ok := h.RegionAt(c)
		if !ok {
			s.t.Fatal("nothing ticks at ", c)
		}
		lo := cube.Pos{int(c[0]) * film.Width, rg[0], int(c[1]) * film.Width}
		hi := cube.Pos{lo[0] + film.Width - 1, rg[1], lo[2] + film.Width - 1}
		for x := lo[0]; x <= hi[0]; x++ {
			for y := lo[1]; y <= hi[1]; y++ {
				for z := lo[2]; z <= hi[2]; z++ {
					at := cube.Pos{x, y, z}
					block, ok := r.Block(at, 0)
					if !ok {
						s.t.Fatal("not loaded: ", at)
					}
					extra, _ := r.Block(at, 1)
					out.blocks[at] = [2]uint32{block, extra}
				}
			}
		}
		r.BlockEntitiesIn(lo, hi, func(at cube.Pos, be world.BlockEntity) { out.blockEntities[at] = be.SaveData(at) })
	}
	for _, r := range h.Regions() {
		for _, e := range r.AppendEntities(nil) {
			at := e.Position()
			if saved, ok := e.Saved(); ok && !e.Removed() && area.Holds(at[0], at[1], at[2]) {
				out.entities[saved.ID] = saved.Data
			}
		}
	}
	return out
}

// same fails the test where two pictures differ. With ids the entities are the very same ones, else only of the same
// kinds at the same places, to a thousandth of a block: a structure moves what it places by its corner and back.
func (s *scene) same(what string, want, got picture, ids bool) {
	s.t.Helper()
	wrong := 0
	for at, b := range want.blocks {
		if got.blocks[at] != b {
			if wrong++; wrong < 5 {
				s.t.Errorf("%s: block at %v is %s, not %s", what, at, s.name(got.blocks[at][0]), s.name(b[0]))
			}
		}
	}
	if wrong > 0 {
		s.t.Errorf("%s: %d blocks differ", what, wrong)
	}
	if !reflect.DeepEqual(want.blockEntities, got.blockEntities) {
		s.t.Errorf("%s: block entities\n%v, not\n%v", what, got.blockEntities, want.blockEntities)
	}
	if ids {
		if !reflect.DeepEqual(want.entities, got.entities) {
			s.t.Errorf("%s: entities\n%v, not\n%v", what, got.entities, want.entities)
		}
		return
	}
	places := func(p picture) map[any]int {
		out := map[any]int{}
		for _, data := range p.entities {
			at, _ := data[nbtkey.Pos].([]float32)
			var near [3]int
			for i := range near {
				near[i] = int(math.Round(float64(at[i]) * 1000))
			}
			out[[2]any{data[nbtkey.Identifier], near}]++
		}
		return out
	}
	if a, b := places(want), places(got); !maps.Equal(a, b) {
		s.t.Errorf("%s: entities\n%v, not\n%v", what, b, a)
	}
}

// name is a block's name.
func (s *scene) name(block uint32) string { return s.w.Host.Registry().Blocks.Name(block) }

// TestSavedRecording saves a recording of a blast beside a filled chest and a cow, then plays it over an area that is
// another one by now: replay leaves the world as it was before, load as it was at the end of the recording.
func TestSavedRecording(t *testing.T) {
	s := newScene(t)
	for _, line := range []string{
		"gamerule domobspawning false", "gamerule randomtickspeed 0", "fill 2 -60 2 4 -58 4 sand", "setblock 8 -60 8 chest",
		"replaceitem block 8 -60 8 slot.container 3 diamond 5", "setblock 9 -60 3 oak_fence", "setblock 9 -60 3 water", "summon cow -6 -60 -6",
	} {
		s.run(line)
	}
	s.until("the cow is there", func() bool { return len(s.picture().entities) > 0 })
	s.w.Dim.Scheduler().Freeze() // so it also stands still after the recorder let it go
	const ticks = 110
	s.record(ticks, "summon tnt 3 -56 3", "setblock 10 -60 10 gold_block")
	end := s.picture()
	s.must(s.rec.Save(s.p, "Blast-1"))
	s.same("after the save", end, s.picture(), true)
	if now, err := s.rec.Status(); err != nil || now.At != now.Ticks || now.Ticks < ticks || !now.Live || now.Differs != 0 {
		t.Errorf("after the save %+v, %v", now, err)
	}
	if _, err := s.rec.Save(s.p, "blast-1"); !errors.Is(err, playback.ErrExists) {
		t.Errorf("saved twice: %v", err)
	}
	if _, err := s.rec.Replay(s.p, "blast-1", false); !errors.Is(err, playback.ErrBusy) {
		t.Errorf("replay while recording: %v", err)
	}
	s.must(s.rec.Do(playback.Stop))

	for _, line := range []string{"kill @e[type=cow]", "setblock 8 -60 8 air", "fill 0 -60 0 5 -57 5 stone", "setblock 1 -56 1 barrel", "summon pig 6 -60 -6"} {
		s.run(line)
	}
	s.step(40) // what was killed leaves
	s.until("the cow is gone and the pig there", func() bool {
		kinds := map[any]bool{}
		for _, data := range s.picture().entities {
			kinds[data[nbtkey.Identifier]] = true
		}
		return !kinds[entityname.Cow] && kinds[entityname.Pig]
	})
	before := s.picture()
	seen := func(id uint32) int { return len(s.bot.Received(id)) }
	sets, chunks := seen(packet.IDUpdateBlock), seen(packet.IDLevelChunk)
	s.must(s.rec.Replay(s.p, "BLAST-1", false))
	s.must(s.rec.Do(playback.Pause))
	s.must(s.rec.Step(ticks / 2))
	s.same("while it is shown", before, s.picture(), true)
	s.must(s.rec.Do(playback.Resume))
	s.until("it is over", func() bool { return !s.rec.Active() })
	s.same("after the replay", before, s.picture(), true)
	s.step(20)
	s.until("the bot was shown the film and then the world", func() bool {
		cows := 0
		for _, pk := range s.bot.Received(packet.IDAddActor) {
			if add, ok := pk.(*packet.AddActor); ok && add.EntityType == entityname.Cow {
				cows++
			}
		}
		return cows >= 2 && seen(packet.IDUpdateBlock) > sets && seen(packet.IDLevelChunk) >= chunks+savedSide*savedSide
	})

	s.must(s.rec.Replay(s.p, "blast-1", true))
	s.until("it is over", func() bool { return !s.rec.Active() })
	s.same("after the load", end, s.picture(), false)

	s.must(s.rec.Delete("blast-1"))
	if _, err := s.rec.Replay(s.p, "blast-1", false); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("replay of a deleted one: %v", err)
	}
}

// TestBadRecordings gives names that lead elsewhere and files that are no film, or one with nonsense in it: each is
// refused or shown as far as it goes, and the world stays as it is.
func TestBadRecordings(t *testing.T) {
	s := newScene(t)
	s.run("gamerule domobspawning false")
	s.run("setblock 3 -60 3 chest")
	s.w.Dim.Scheduler().Freeze()
	if _, err := s.rec.Save(s.p, "early"); !errors.Is(err, playback.ErrNoRecording) {
		t.Errorf("saved without a recording: %v", err)
	}
	outside := filepath.Join(filepath.Dir(s.dir), "outside.film")
	if err := os.WriteFile(outside, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.record(3)
	for _, name := range []string{"", ".", "..", "../outside", `..\outside`, "a/b", "C:x", "a.film", "ä", string(make([]byte, 5)), string(slices.Repeat([]byte("a"), 65))} {
		_, saved := s.rec.Save(s.p, name)
		_, deleted := s.rec.Delete(name)
		if !errors.Is(saved, playback.ErrName) || !errors.Is(deleted, playback.ErrName) {
			t.Errorf("%q: %v, %v", name, saved, deleted)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error(err)
	}
	s.must(s.rec.Save(s.p, "good"))
	s.must(s.rec.Do(playback.Stop))
	before := s.picture()

	good, err := os.ReadFile(filepath.Join(s.dir, "good.film"))
	if err != nil {
		t.Fatal(err)
	}
	put := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(s.dir, name+".film"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("empty", nil)
	put("text", []byte("not a film"))
	put("cut", good[:len(good)/2])
	for _, name := range []string{"empty", "text", "cut"} {
		if _, err := s.rec.Replay(s.p, name, true); !errors.Is(err, film.ErrBroken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	put("odd", s.odd())
	put("far", s.far())
	if _, err := s.rec.Replay(s.p, "far", true); err == nil {
		t.Error("played where nothing is loaded")
	}
	s.must(s.rec.Replay(s.p, "odd", false))
	s.until("it is over", func() bool { return !s.rec.Active() })
	s.same("after the bad ones", before, s.picture(), true)
	// Its end may be placed or refused, but the server goes on.
	if _, err := s.rec.Replay(s.p, "odd", true); err != nil {
		t.Log("load: ", err)
	}
	s.until("it is over", func() bool { return !s.rec.Active() })
	s.picture()
}

// far is a film of a place nobody is at.
func (s *scene) far() []byte {
	return s.made(film.AreaRound(int32(s.w.Dim.ID()), mcdb.ChunkPos{1 << 27, -1 << 27}, 1, s.area().Low, s.area().Height), &film.Frame{})
}

// odd is a film whose blocks, block entities and entities are saved as nothing would save them.
func (s *scene) odd() []byte {
	at := s.area()
	x, z := (at.ChunkX+1)*film.Width, (at.ChunkZ+1)*film.Width
	feet := []float32{float32(x) + 0.5, 0, float32(z) + 0.5}
	fr := &film.Frame{}
	fr.AddSet(film.Set{X: x, Z: z, Block: 1})
	fr.AddSet(film.Set{X: x + 1, Z: z, Block: 2})
	fr.AddSet(film.Set{X: x + 1, Y: 1, Z: z, Block: 3})
	for i, id := range []any{"Chest", "MobSpawner", "Sign", "PistonArm", "NoSuchThing", int32(4), int64(5)} {
		fr.BlockEntities = append(fr.BlockEntities, map[string]any{
			nbtkey.ID: id, nbtkey.X: x + int32(i), nbtkey.Y: int32(0), nbtkey.Z: z, nbtkey.Items: "none", //nolint:gosec // small
		})
	}
	for i, id := range []any{entityname.Cow, entityname.Villager, "minecraft:item", entityname.Tnt, entityname.Arrow, "x:y", int32(3), int64(4)} {
		fr.Entities = append(fr.Entities, film.Entity{
			ID: int64(i), At: feet, Turned: []float32{0, 0, 0},
			Saved: map[string]any{nbtkey.Identifier: id, nbtkey.Pos: feet, nbtkey.Item: int32(1), nbtkey.Motion: "up", nbtkey.Health: []any{}},
			Meta:  []film.Meta{film.MetaOf(0, "not flags"), film.MetaOf(4, map[string]any{})},
		})
	}
	return s.made(film.AreaRound(at.Dimension, mcdb.ChunkPos{at.ChunkX + 1, at.ChunkZ + 1}, 1, at.Low, at.Height), fr)
}

// made is a film of air in area with one tick, fr, which is its end too.
func (s *scene) made(area film.Area, fr *film.Frame) []byte {
	s.t.Helper()
	f := &film.Film{Area: area, Palette: []map[string]any{
		s.w.Host.BlockState(s.w.Host.Registry().Blocks.Air()), {nbtkey.BlockName: blockname.Stone, nbtkey.States: "none"},
		{nbtkey.BlockName: "x:nothing"}, {},
	}}
	err := errors.Join(
		f.AddChunk(&film.Chunk{X: area.ChunkX, Z: area.ChunkZ, Runs: []int32{int32(area.CellCount()), 0}}), //nolint:gosec // small
		f.AddFrame(&film.Frame{}), f.AddFrame(fr), f.SetEnd(fr),
	)
	name := filepath.Join(s.t.TempDir(), "made")
	out, errCreate := os.Create(name) //nolint:gosec // the test's own folder
	if err = errors.Join(err, errCreate); err != nil {
		s.t.Fatal(err)
	}
	if err := errors.Join(f.Write(out), out.Close()); err != nil {
		s.t.Fatal(err)
	}
	data, err := os.ReadFile(name) //nolint:gosec // the test's own folder
	if err != nil {
		s.t.Fatal(err)
	}
	return data
}

// TestStopWhilePaused stops the server while a recording stands still, and while a saved one does: both end, the player
// leaves, and nothing waits for the other.
func TestStopWhilePaused(t *testing.T) {
	for _, saved := range []bool{false, true} {
		s := newScene(t)
		s.record(3)
		if saved {
			s.must(s.rec.Save(s.p, "stop"))
			s.must(s.rec.Do(playback.Stop))
			s.must(s.rec.Replay(s.p, "stop", false))
			s.must(s.rec.Do(playback.Pause))
		}
		closed := make(chan error, 1)
		go func() { closed <- s.w.Close() }()
		select {
		case err := <-closed:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(testwait.Limit):
			t.Fatal("the server does not stop; saved: ", saved)
		}
	}
}
