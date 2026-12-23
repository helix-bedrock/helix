package player

import (
	"testing"

	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/world"
)

// TestBadOmenBringsARaid walks a player with Bad Omen through the whole omen: in a village it
// becomes Raid Omen at once, whatever its level, and when that has run out the village is raided.
func TestBadOmenBringsARaid(t *testing.T) {
	t.Parallel()
	p, d, mgr := raidWorld(t, func(*Setup) {})
	onRegion(d, func(r *world.Region) {
		if _, ok := mgr.At(vec(p.feet())); !ok {
			t.Fatal("the player is not in the village")
		}
		p.GiveEffect(ActiveEffect{ID: EffectBadOmen, Amplifier: 4, Duration: 100})
		p.tickEffects()
		if _, bad := p.Effect(EffectBadOmen); bad {
			t.Error("Bad Omen stayed")
		}
		level, omen := p.Effect(EffectRaidOmen)
		if !omen || level != 0 {
			t.Fatalf("Raid Omen %v of level %d", omen, level)
		}
		ticks := 0
		for ; mgr.Raids() == nil && ticks <= 2*raidOmenTicks; ticks++ {
			p.tickEffects()
		}
		// Measured on BDS: the raid's bar comes 30 seconds after Raid Omen.
		if ticks < raidOmenTicks-1 || ticks > raidOmenTicks+1 {
			t.Errorf("the raid came after %d ticks", ticks)
		}
	})
}

// TestRaidHeroes checks who gets Hero of the Village at a win: every hero who is on, one who
// left the area as well, but nobody who only watched.
func TestRaidHeroes(t *testing.T) {
	t.Parallel()
	p, d, mgr := raidWorld(t, func(*Setup) {})
	onRegion(d, func(r *world.Region) {
		away, watcher := testPlayer(t), testPlayer(t)
		away.uniqueID, watcher.uniqueID = 70, 71
		away.s, watcher.s = p.s, p.s
		away.flush, watcher.flush = p.flush, p.flush
		p.s.global.list.Store(&[]*Player{p, away, watcher})
		v, _ := mgr.NearestView(vec(p.feet()), -1)
		const left = 72 // the ID of a player who is not on
		villageEnv{p.s.villages}.RaidEnded(r, village.RaidView{Status: raid.Won, Area: v.Bounds()}, []int64{p.uniqueID, away.uniqueID, left})
		for _, one := range []struct {
			who  *Player
			hero bool
		}{{p, true}, {away, true}, {watcher, false}} {
			one.who.runQueued()
			if _, got := one.who.Effect(EffectVillageHero); got != one.hero {
				t.Errorf("player %d has the effect: %v", one.who.uniqueID, got)
			}
		}
		for _, e := range p.Effects() {
			if e.ID == EffectVillageHero && e.Duration != raid.HeroTicks {
				t.Errorf("a hero for %d ticks", e.Duration)
			}
		}
	})
}

// TestHardRaid runs all seven waves of a hard raid and counts each one's raiders, the riders
// that come on ravagers included.
func TestHardRaid(t *testing.T) {
	t.Parallel()
	p, d, mgr := raidWorld(t, func(*Setup) {})
	p.s.difficulty.Store(3)
	onRegion(d, func(r *world.Region) {
		v, _ := mgr.NearestView(vec(p.feet()), -1)
		mgr.StartRaid(r, v.Bounds().Min)
	})
	want := []int{4, 5, 4, 6, 8, 8, 13}
	for n, count := range want {
		waitVillage(t, p, d, func(*world.Region) bool {
			l := mgr.Raids()
			return len(l) == 1 && l[0].State == raid.Fight && int(l[0].Wave) == n && l[0].Raiders == count
		})
		onRegion(d, func(r *world.Region) {
			spots := map[[3]float32]bool{}
			for _, m := range raiders(r) {
				spots[m.entity.Position()] = true
				m.leaveVillage(r, p)
				m.remove(m.entity)
			}
			if len(spots) < 2 {
				t.Errorf("wave %d came in on one spot", n)
			}
		})
	}
	waitVillage(t, p, d, func(*world.Region) bool {
		l := mgr.Raids()
		return len(l) == 1 && l[0].Status == raid.Won
	})
}
