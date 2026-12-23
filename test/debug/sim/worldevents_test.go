package sim_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/entityname"
)

// worldPlugin hears lightning, the night skipped and the weather changing, and refuses each
// while told to.
type worldPlugin struct {
	helix.Plugin
	mu      sync.Mutex
	strikes []strikeHeard
	skips   [][2]int32
	// skipped is when each skip was heard.
	skipped  []time.Time
	weathers []weatherHeard
	// refuse* refuse each kind; moveTo moves strikes there; skipBy shortens skips to it.
	refuseStrike, refuseSkip, refuseRain, refuseThunder atomic.Bool
	moveTo                                              atomic.Pointer[mgl32.Vec3]
	skipBy                                              atomic.Int32
}

// strikeHeard is a strike heard: where and why.
type strikeHeard struct {
	pos   mgl32.Vec3
	cause player.LightningCause
}

// weatherHeard is a rain or thunder change heard.
type weatherHeard struct {
	thunder, on bool
	cause       player.WeatherCause
}

func (*worldPlugin) Info() helix.Info {
	return helix.Info{Name: "World", Description: "Hears the world change."}
}

func (wp *worldPlugin) Setup(s *helix.Setup) error {
	if err := player.OnLightningStrike(s.Player, func(e *player.LightningStrikeEvent) {
		wp.mu.Lock()
		wp.strikes = append(wp.strikes, strikeHeard{pos: e.Pos, cause: e.Cause})
		wp.mu.Unlock()
		if wp.refuseStrike.Load() {
			e.Cancel()
		}
		if to := wp.moveTo.Load(); to != nil {
			e.Pos = *to
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnTimeSkip(s.Player, func(e *player.TimeSkipEvent) {
		wp.mu.Lock()
		wp.skips = append(wp.skips, [2]int32{e.From, e.Skip})
		wp.skipped = append(wp.skipped, time.Now())
		wp.mu.Unlock()
		if wp.refuseSkip.Load() {
			e.Cancel()
		}
		if by := wp.skipBy.Load(); by != 0 {
			e.Skip = by
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnWeatherChange(s.Player, func(e *player.WeatherChangeEvent) {
		wp.mu.Lock()
		wp.weathers = append(wp.weathers, weatherHeard{on: e.Raining, cause: e.Cause})
		wp.mu.Unlock()
		if wp.refuseRain.Load() {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	return player.OnThunderChange(s.Player, func(e *player.ThunderChangeEvent) {
		wp.mu.Lock()
		wp.weathers = append(wp.weathers, weatherHeard{thunder: true, on: e.Thundering, cause: e.Cause})
		wp.mu.Unlock()
		if wp.refuseThunder.Load() {
			e.Cancel()
		}
	}, player.Normal)
}

// heard runs fn with what the plugin heard so far.
func (wp *worldPlugin) heard(fn func()) {
	wp.mu.Lock()
	defer wp.mu.Unlock()
	fn()
}

// A plugin hears, refuses and lets through lightning (moving it), rain and thunder from a
// command, and a night slept through (shortening it), with the weather's clearing after it.
func TestWorldEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	wp := &worldPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{wp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDAddActor, packet.IDLevelEvent)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	var stood mgl32.Vec3
	on(func(p *player.Player) {
		stood = p.Position()
		p.SetGameMode(player.GameModeSurvival)
	})
	alpha.MoveTo(stood)

	// Lightning refused: no bolt. Let through and moved: the bolt strikes where the listener
	// said.
	bolts := func() []mgl32.Vec3 {
		var at []mgl32.Vec3
		for _, pk := range alpha.Received(packet.IDAddActor) {
			if a := pk.(*packet.AddActor); a.EntityType == entityname.LightningBolt {
				at = append(at, a.Position)
			}
		}
		return at
	}
	aim, moved := stood.Add(mgl32.Vec3{6, 0, 0}), stood.Add(mgl32.Vec3{0, 0, 6})
	strike := func() *player.LightningBolt {
		t.Helper()
		var b *player.LightningBolt
		on(func(p *player.Player) { b = p.Host().StrikeFor(p.Entity().Region(), aim, player.LightningTrident) })
		return b
	}
	wp.refuseStrike.Store(true)
	if strike() != nil {
		t.Error("a refused strike made a bolt")
	}
	wp.heard(func() {
		if len(wp.strikes) != 1 || wp.strikes[0].pos != aim || wp.strikes[0].cause != player.LightningTrident {
			t.Errorf("strikes heard %+v", wp.strikes)
		}
	})
	wp.refuseStrike.Store(false)
	wp.moveTo.Store(&moved)
	if strike() == nil {
		t.Error("no bolt")
	}
	eventually(t, "the bolt shown", func() bool { return len(bolts()) >= 1 })
	if b := bolts(); len(b) != 1 || b[0].Sub(moved).Len() > 0.01 {
		t.Errorf("bolts shown at %v, want one at %v", b, moved)
	}

	// Rain from a command refused, then let through with thunder refused.
	var wth *weather.Weather
	on(func(p *player.Player) { wth = p.Host().Weather() })
	if wth == nil {
		t.Fatal("no weather")
	}
	rainEvents := func(event int32) int {
		n := 0
		for _, pk := range alpha.Received(packet.IDLevelEvent) {
			if pk.(*packet.LevelEvent).EventType == event {
				n++
			}
		}
		return n
	}
	wp.refuseRain.Store(true)
	wth.Set(6000, 6000, 1, 0)
	if q := wth.Query(); q != weather.Clear {
		t.Errorf("refused, the weather is %v", q)
	}
	wp.heard(func() {
		if len(wp.weathers) != 1 || wp.weathers[0] != (weatherHeard{on: true, cause: player.WeatherCommand}) {
			t.Errorf("weather heard %+v", wp.weathers)
		}
	})
	wp.refuseRain.Store(false)
	wp.refuseThunder.Store(true)
	wth.Set(6000, 6000, 1, 1)
	if q := wth.Query(); q != weather.Raining {
		t.Errorf("rain let through and thunder refused, the weather is %v", q)
	}
	wp.heard(func() {
		want := []weatherHeard{{on: true, cause: player.WeatherCommand}, {on: true, cause: player.WeatherCommand}, {thunder: true, on: true, cause: player.WeatherCommand}}
		if len(wp.weathers) != len(want) {
			t.Fatalf("weather heard %+v", wp.weathers)
		}
		for i := range want {
			if wp.weathers[i] != want[i] {
				t.Errorf("weather heard %+v, want %+v", wp.weathers, want)
			}
		}
	})
	eventually(t, "the rain shown", func() bool { return rainEvents(packet.LevelEventStartRaining) == 1 })
	if n := rainEvents(packet.LevelEventStartThunderstorm); n != 0 {
		t.Errorf("thunder shown %d times", n)
	}
	wp.refuseThunder.Store(false)

	// A bed two blocks east, its head south of its foot.
	feet := world.BlockAt(alpha.Feet())
	foot := feet.Add(cube.Pos{2, 0, 0})
	head := foot.Side(cube.FaceSouth)
	on(func(p *player.Player) {
		blocks := w.Server.Registry().Blocks
		bed, ok := blocks.Block(blockname.Bed)
		if !ok {
			t.Fatal("no bed")
		}
		bed = blockuse.BedWithFacing(blocks, bed, 0)
		r := p.Entity().Region()
		r.SetBlock(foot, 0, bed)
		r.SetBlock(head, 0, blockuse.BedSet(blocks, bed, blockuse.BedHead, true))
	})
	sleeping := func() (asleep bool) {
		on(func(p *player.Player) { asleep = p.Sleeping() })
		return asleep
	}
	clock := func() (now int32) {
		on(func(p *player.Player) { now = p.Host().Clock().Time() })
		return now
	}
	sleep := func() {
		t.Helper()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			BlockPosition: protocol.BlockPos{int32(head[0]), int32(head[1]), int32(head[2])}, BlockFace: int32(cube.FaceUp),
			Position: alpha.Pos, ClickedPosition: mgl32.Vec3{0.5, 0.5625, 0.5},
		}}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "asleep", sleeping)
	}
	skips := func() (n int) {
		wp.heard(func() { n = len(wp.skips) })
		return n
	}

	// The night slept through, its skip refused: the time goes on and the sleeper wakes all the
	// same. The rain's clearing refused too: it rains on.
	w.Server.SetTime(18000)
	wp.refuseSkip.Store(true)
	wp.refuseRain.Store(true)
	sleep()
	eventually(t, "the skip heard", func() bool { return skips() == 1 })
	eventually(t, "awake", func() bool { return !sleeping() })
	if now := clock(); now < 18000 || now >= 24000 {
		t.Errorf("the skip refused, it is %d", now)
	}
	wp.heard(func() {
		if from, skip := wp.skips[0][0], wp.skips[0][1]; from < 18000 || from+skip != 24000 {
			t.Errorf("skip heard from %d by %d, want to 24000", from, skip)
		}
		last := wp.weathers[len(wp.weathers)-1]
		if last != (weatherHeard{on: false, cause: player.WeatherSleep}) {
			t.Errorf("the rain's clearing heard as %+v", last)
		}
	})
	if q := wth.Query(); q != weather.Raining {
		t.Errorf("the clearing refused, the weather is %v", q)
	}

	// Again, let through and shortened to 1000 ticks, the rain clearing.
	wp.refuseSkip.Store(false)
	wp.refuseRain.Store(false)
	wp.skipBy.Store(1000)
	sleep()
	eventually(t, "the second skip heard", func() bool { return skips() == 2 })
	eventually(t, "awake again", func() bool { return !sleeping() })
	var from int32
	var heard time.Time
	wp.heard(func() { from, heard = wp.skips[1][0], wp.skipped[1] })
	// The clock runs on while the test looks: a tick each 50ms since the skip, and some to
	// spare for a slow machine catching up.
	now := clock()
	if late := int32(time.Since(heard)/(50*time.Millisecond)) + 40; now < from+1000 || now > from+1000+late {
		t.Errorf("skipped from %d by 1000, it is %d, %d ticks at most after", from, now, late)
	}
	if q := wth.Query(); q != weather.Clear {
		t.Errorf("the clearing let through, the weather is %v", q)
	}
}
