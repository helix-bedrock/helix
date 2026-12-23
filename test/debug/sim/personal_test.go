package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/protocol/packet"
)

// clockSeen is what a bot was last told its overworld clock shows, and how often it was told.
type clockSeen struct {
	time   int32
	paused bool
	told   int
}

// lastClock is what b was last told of its clock.
func lastClock(b *sim.Bot) clockSeen {
	var c clockSeen
	for _, pk := range b.Received(packet.IDSyncWorldClocks) {
		s := pk.(*packet.SyncWorldClocks)
		for _, st := range s.SyncStates {
			if st.ClockID == daytime.OverworldClockID {
				c = clockSeen{time: st.Time, paused: st.Paused, told: c.told + 1}
			}
		}
		for _, cl := range s.Clocks {
			if cl.ID == daytime.OverworldClockID {
				c = clockSeen{time: cl.Time, paused: cl.Paused, told: c.told + 1}
			}
		}
	}
	return c
}

// weatherSeen is the last rain and thunder events a bot got, with their data, and how many it
// got.
type weatherSeen struct {
	rain, thunder         int32
	rainData, thunderData int32
	told                  int
}

// lastWeather is the weather b was last shown.
func lastWeather(b *sim.Bot) weatherSeen {
	var s weatherSeen
	for _, pk := range b.Received(packet.IDLevelEvent) {
		e := pk.(*packet.LevelEvent)
		switch e.EventType {
		case packet.LevelEventStartRaining, packet.LevelEventStopRaining:
			s.rain, s.rainData = e.EventType, e.EventData
			s.told++
		case packet.LevelEventStartThunderstorm, packet.LevelEventStopThunderstorm:
			s.thunder, s.thunderData = e.EventType, e.EventData
			s.told++
		}
	}
	return s
}

// A plugin gives one player a time of day and weather of its own: it is told them and keeps
// them through the world's time syncs and weather changes, while another player sees the
// world's; reset, it sees the world's again.
func TestPersonalTimeAndWeather(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDSyncWorldClocks, packet.IDLevelEvent)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	beta, err := sim.NewBot(ctx, w.Memory, "beta", 2, &lat, packet.IDSyncWorldClocks, packet.IDLevelEvent)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = beta.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }

	// The world's clock stands still, so every time told is exact.
	clock := w.Server.Clock()
	clock.SetCycle(false)
	w.Server.SetTime(1000)
	shows := func(b *sim.Bot, time int32, paused bool) func() bool {
		return func() bool { c := lastClock(b); return c.time == time && c.paused == paused }
	}
	eventually(t, "alpha told 1000", shows(alpha, 1000, false))
	eventually(t, "beta told 1000", shows(beta, 1000, false))

	// A time standing still: told at once, and kept through the world's syncs.
	on(func(p *player.Player) { p.SetPersonalTime(18000, false) })
	eventually(t, "alpha told its own 18000", shows(alpha, 18000, true))
	on(func(p *player.Player) {
		if tm, rel, ok := p.PersonalTime(); tm != 18000 || rel || !ok {
			t.Errorf("personal time %d %v %v", tm, rel, ok)
		}
		if s := p.SeenTime(); s != 18000 {
			t.Errorf("alpha sees %d", s)
		}
	})
	told := lastClock(alpha).told
	w.Server.SetTime(5000)
	eventually(t, "beta told 5000", shows(beta, 5000, false))
	eventually(t, "alpha told again", func() bool { return lastClock(alpha).told > told })
	if c := lastClock(alpha); c.time != 18000 || !c.paused {
		t.Errorf("the world's sync told alpha %+v", c)
	}

	// A time running ahead of the world's: told at once, and moved with the world's.
	on(func(p *player.Player) { p.SetPersonalTime(500, true) })
	eventually(t, "alpha told 5500", shows(alpha, 5500, false))
	w.Server.SetTime(7000)
	eventually(t, "alpha told 7500", shows(alpha, 7500, false))
	eventually(t, "beta told 7000", shows(beta, 7000, false))
	on(func(p *player.Player) {
		if s := p.SeenTime(); s != 7500 {
			t.Errorf("alpha sees %d", s)
		}
	})
	// Behind the world's, but never before 0.
	on(func(p *player.Player) { p.SetPersonalTime(-8000, true) })
	eventually(t, "alpha told 0", shows(alpha, 0, false))

	// Reset: the world's time again.
	on(func(p *player.Player) { p.ResetPersonalTime() })
	eventually(t, "alpha told 7000", shows(alpha, 7000, false))
	on(func(p *player.Player) {
		if _, _, ok := p.PersonalTime(); ok {
			t.Error("a personal time after the reset")
		}
		if s := p.SeenTime(); s != 7000 {
			t.Errorf("alpha sees %d", s)
		}
	})

	// Weather of its own: thunder, then clear while the world rains.
	full := weather.EventData(1)
	on(func(p *player.Player) { p.SetPersonalWeather(weather.Thundering) })
	eventually(t, "alpha shown thunder", func() bool {
		s := lastWeather(alpha)
		return s.rain == packet.LevelEventStartRaining && s.rainData == full &&
			s.thunder == packet.LevelEventStartThunderstorm && s.thunderData == full
	})
	on(func(p *player.Player) {
		if k, ok := p.PersonalWeather(); k != weather.Thundering || !ok {
			t.Errorf("personal weather %v %v", k, ok)
		}
		p.SetPersonalWeather(weather.Clear)
	})
	eventually(t, "alpha shown clear", func() bool {
		s := lastWeather(alpha)
		return s.rain == packet.LevelEventStopRaining && s.thunder == packet.LevelEventStopThunderstorm
	})
	var wth *weather.Weather
	on(func(p *player.Player) { wth = p.Host().Weather() })
	if wth == nil {
		t.Fatal("no weather")
	}
	shown := lastWeather(alpha).told
	before := lastWeather(beta).told
	wth.Set(6000, 6000, 1, 0)
	eventually(t, "beta shown the rain", func() bool {
		s := lastWeather(beta)
		return s.told > before && s.rain == packet.LevelEventStartRaining
	})
	time.Sleep(300 * time.Millisecond)
	if s := lastWeather(alpha); s.told != shown {
		t.Errorf("alpha, clear of its own, shown the world's rain: %+v", s)
	}

	// Reset: the world's rain at the level it has faded in to, as a joining player is shown
	// it, without thunder.
	on(func(p *player.Player) { p.ResetPersonalWeather() })
	eventually(t, "alpha shown the world's rain", func() bool {
		s := lastWeather(alpha)
		return s.rain == packet.LevelEventStartRaining && s.rainData > 0 && s.thunder == packet.LevelEventStopThunderstorm
	})
	on(func(p *player.Player) {
		if _, ok := p.PersonalWeather(); ok {
			t.Error("a personal weather after the reset")
		}
	})
	wth.Set(6000, 6000, 0, 0)
	eventually(t, "alpha shown the rain stop", func() bool { return lastWeather(alpha).rain == packet.LevelEventStopRaining })
}
