package playback_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/playback"
	"github.com/helix-bedrock/helix/debug/playback/film"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/hxdb"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

const (
	// siteCount is how many places far apart things are built at, siteGap how many blocks lie between two of them: so many
	// that each ticks in a region of its own, and one between two joins them.
	siteCount, siteGap = 3, 320
	// linesPerSite is how many chest and hopper lines a site has, and itemsPerChest what each first chest holds.
	linesPerSite, itemsPerChest = 6, 64
	// farTicks is how long the tests with several sites record.
	farTicks = 80
)

// far is a scene whose player goes from site to site while chests, hoppers and droppers there move items.
type far struct {
	*scene
	ctx  context.Context //nolint:containedctx // the test's own
	conf sim.Config
	ids  mcdb.PlayerIDs
	rnd  *rand.Rand
	// regions are the numbers of regions seen while recording.
	regions map[int]bool
}

// newFar builds the sites: every line holds its items in a chest over a row of hoppers that ends in a barrel, beside a
// dropper that throws.
func newFar(t *testing.T) *far {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	t.Cleanup(cancel)
	seed := rand.Uint64()
	t.Log("seed", seed)
	f := &far{ctx: ctx, conf: sim.Config{Dir: t.TempDir()}, rnd: rand.New(rand.NewPCG(seed, 0)), regions: map[int]bool{}}
	w, err := sim.Start(ctx, f.conf, 0)
	if err != nil {
		t.Fatal(err)
	}
	bot, err := sim.NewBot(ctx, w.Memory, "Viewer", 1, &sim.Latencies{})
	if err != nil {
		t.Fatal(err)
	}
	conf := playback.DefaultConfig()
	conf.Dir = filepath.Join(f.conf.Dir, "playback")
	f.scene = &scene{t: t, w: w, bot: bot, p: w.Host.Online()[0], dir: conf.Dir}
	f.ids = mcdb.PlayerIDs{SelfSignedID: bot.SelfSigned}
	f.rec = playback.New(w.Host, conf, func(*player.Player, packet.Packet) bool { return false }, w.Host.Dimensions()...)
	f.run("gamerule domobspawning false")
	f.run("op Viewer")
	for site := range siteCount {
		x := site * siteGap
		f.run(fmt.Sprintf("tickingarea add %d 0 0 %d 0 15 site%d", x, x+15, site))
		f.until("the site is loaded", func() bool {
			out := f.w.Server.RunCommandAndWait(fmt.Sprintf("testforblock %d -50 1 air", x)).Messages()
			return len(out) > 0 && out[0].Success
		})
		for line := range linesPerSite {
			z := 1 + 2*line
			f.run(fmt.Sprintf(`setblock %d -57 %d barrel`, x+6, z))
			for i := range 4 {
				f.run(fmt.Sprintf(`setblock %d -57 %d hopper ["facing_direction"=5]`, x+2+i, z))
			}
			f.run(fmt.Sprintf("setblock %d -56 %d chest", x+2, z))
			f.run(fmt.Sprintf("replaceitem block %d -56 %d slot.container 0 diamond %d", x+2, z, itemsPerChest))
			f.run(fmt.Sprintf(`setblock %d -57 %d dropper ["facing_direction"=1]`, x+9, z))
			f.run(fmt.Sprintf("replaceitem block %d -57 %d slot.container 0 emerald %d", x+9, z, itemsPerChest))
		}
		if site > 0 {
			f.run(fmt.Sprintf("tickingarea remove site%d", site))
		}
	}
	return f
}

// total is how many items the sites were built with.
func (f *far) total() int { return siteCount * linesPerSite * 2 * itemsPerChest }

// order is a command the player types: it is a part of what is recorded.
func (f *far) order() string {
	site := f.rnd.IntN(siteCount)
	x, z := site*siteGap, 1+2*f.rnd.IntN(linesPerSite)
	switch f.rnd.IntN(8) {
	case 0, 1:
		return fmt.Sprintf("tp @s %d -55 %d", x+4, z)
	case 2:
		return fmt.Sprintf("tp @s %d -55 %d", x+siteGap/2, z)
	case 3:
		return fmt.Sprintf("tickingarea add %d 0 0 %d 0 15 site%d", x, x+15, site)
	case 4:
		return fmt.Sprintf("tickingarea remove site%d", site)
	case 5:
		return fmt.Sprintf("setblock %d %d %d air destroy", x+2, -57+f.rnd.IntN(2), z)
	case 6:
		return fmt.Sprintf("setblock %d -57 %d redstone_block", x+10, z)
	}
	return fmt.Sprintf("setblock %d -57 %d air", x+10, z)
}

// film records farTicks ticks in which the player types an order every few of them.
func (f *far) film() {
	f.t.Helper()
	f.must(f.rec.Do(playback.Record))
	next := 0
	f.until("it is recorded", func() bool {
		st, err := f.rec.Status()
		if err != nil {
			f.t.Fatal(err)
		}
		f.regions[len(f.w.Dim.Regions())] = true
		if st.Ticks >= next {
			next = st.Ticks + 4
			line := f.order()
			if err := f.bot.Send(&packet.CommandRequest{CommandLine: "/" + line}); err != nil {
				f.t.Fatal(err)
			}
		}
		return st.Ticks >= farTicks
	})
	f.must(f.rec.Do(playback.Pause))
	if len(f.regions) < 2 {
		f.t.Errorf("the regions never changed: %v", f.regions)
	}
}

// ran fails the test when a tick came out differently, and returns how many ticks there are.
func (f *far) ran() int {
	f.t.Helper()
	st, err := f.rec.Status()
	if err != nil {
		f.t.Fatal(err)
	}
	if st.Differs != 0 {
		f.t.Errorf("tick %d of %d came out differently", st.Differs, st.Ticks)
	}
	return st.Ticks
}

// stored stops the server and counts the items its world has on disk.
func (f *far) stored() int {
	f.t.Helper()
	blocks := regtest.Vanilla(f.t).Blocks
	_ = f.bot.Close()
	if err := f.w.Close(); err != nil {
		f.t.Fatal(err)
	}
	db, err := hxdb.Config{Blocks: blocks}.Open(filepath.Join(f.conf.Dir, "sim"))
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	data, ok, err := db.LoadPlayer(f.ids)
	if err != nil || !ok {
		f.t.Fatal("the player is not saved: ", err)
	}
	n := itemsIn(data)
	for site := range siteCount {
		for cx := int32(site*siteGap/film.Width) - 2; cx <= int32(site*siteGap/film.Width)+3; cx++ { //nolint:gosec // small
			for cz := int32(-2); cz <= 3; cz++ {
				col, err := db.LoadColumn(mcdb.ChunkPos{cx, cz}, mcdb.Overworld)
				if err != nil {
					continue // never made
				}
				for _, be := range col.BlockEntities {
					n += itemsIn(be.Data)
				}
				for _, e := range col.Entities {
					n += itemsIn(e.Data)
				}
			}
		}
	}
	return n
}

// itemsIn counts the items the sites were built with in a saved container, player or dropped item: a chest broken there
// drops one of itself too.
func itemsIn(data map[string]any) (n int) {
	count := func(v any) {
		if m, ok := v.(map[string]any); ok && (m[nbtkey.Name] == itemname.Diamond || m[nbtkey.Name] == itemname.Emerald) {
			c, _ := m[nbtkey.Count].(byte)
			n += int(c)
		}
	}
	for _, key := range []string{"Items", "Inventory"} {
		switch list := data[key].(type) {
		case []any:
			for _, v := range list {
				count(v)
			}
		case []map[string]any:
			for _, v := range list {
				count(v)
			}
		}
	}
	count(data["Item"])
	return n
}

// TestRegionsAndItems records a player who goes to and fro between places far apart, so regions begin, join, split and
// end and chunks unload and load again while items move. However far the recording is taken back, the world that is
// saved then has every item once, as it has without going back.
func TestRegionsAndItems(t *testing.T) {
	for name, back := range map[string]func(f *far){
		"none":  func(*far) {},
		"start": func(f *far) { f.must(f.rec.Do(playback.Rewind)) },
		"start and forward": func(f *far) {
			f.must(f.rec.Do(playback.Rewind))
			f.must(f.rec.Step(f.ran()))
		},
		"to and fro": func(f *far) {
			for range 6 {
				f.must(f.rec.Step(f.rnd.IntN(farTicks) - farTicks/2))
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFar(t)
			f.film()
			back(f)
			f.ran()
			f.must(f.rec.Do(playback.Stop))
			if n := f.stored(); n != f.total() {
				t.Errorf("%d items are saved, not %d", n, f.total())
			}
		})
	}
}
