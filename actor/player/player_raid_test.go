package player

import (
	"testing"

	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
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
// left the area as well, but nobody who only watched and nobody who lies dead.
func TestRaidHeroes(t *testing.T) {
	t.Parallel()
	p, d, mgr := raidWorld(t, func(*Setup) {})
	onRegion(d, func(r *world.Region) {
		away, watcher, dead := testPlayer(t), testPlayer(t), testPlayer(t)
		away.uniqueID, watcher.uniqueID, dead.uniqueID = 70, 71, 73
		away.s, watcher.s, dead.s = p.s, p.s, p.s
		away.flush, watcher.flush, dead.flush = p.flush, p.flush, p.flush
		dead.attributes.set(attrHealth, 0)
		p.s.global.list.Store(&[]*Player{p, away, watcher, dead})
		v, _ := mgr.NearestView(vec(p.feet()), -1)
		const left = 72 // the ID of a player who is not on
		villageEnv{p.s.villages}.RaidEnded(r, village.RaidView{Status: raid.Won, Area: v.Bounds()}, []int64{p.uniqueID, away.uniqueID, left, dead.uniqueID})
		for _, one := range []struct {
			who  *Player
			hero bool
		}{{p, true}, {away, true}, {watcher, false}, {dead, false}} {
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

// TestRaidBarBesideOwnBar checks a raid's bar and a plugin's both show: the raid's has the
// player as its boss, as in BDS, and the plugin's moves to a stand-in and back.
func TestRaidBarBesideOwnBar(t *testing.T) {
	t.Parallel()
	p, d, mgr := raidWorld(t, func(*Setup) {})
	onRegion(d, func(r *world.Region) {
		bars, actors := map[int64]string{}, map[int64]bool{}
		p.unsent = func(pk packet.Packet) {
			switch pk := pk.(type) {
			case *packet.AddActor:
				actors[pk.EntityUniqueID] = true
			case *packet.RemoveActor:
				delete(actors, pk.EntityUniqueID)
			case *packet.BossEvent:
				switch pk.EventType {
				case packet.BossEventShow:
					if pk.BossEntityUniqueID != p.uniqueID && !actors[pk.BossEntityUniqueID] {
						t.Errorf("a bar of the unknown actor %d", pk.BossEntityUniqueID)
					}
					bars[pk.BossEntityUniqueID] = pk.BossBarTitle
				case packet.BossEventHide:
					delete(bars, pk.BossEntityUniqueID)
				}
			}
		}
		const own, changed = "own", "changed"
		p.ShowBossBar(BossBar{Title: own})
		v, _ := mgr.NearestView(vec(p.feet()), -1)
		mgr.StartRaid(r, v.Bounds().Min)
		p.tickRaidBar()
		p.ShowBossBar(BossBar{Title: changed})
		if len(bars) != 2 || bars[p.uniqueID] != raidBarName || bars[p.bossBar.standIn] != changed {
			t.Errorf("during the raid: %v", bars)
		}
		p.s.difficulty.Store(DifficultyPeaceful)
	})
	waitVillage(t, p, d, func(*world.Region) bool { return mgr.Raids() == nil })
	onRegion(d, func(*world.Region) {
		p.tickRaidBar()
		if p.bossBar.standIn != 0 || p.raid.shown || !p.bossBar.shown {
			t.Errorf("after the raid: %+v", p.bossBar)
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

// TestRaidSeesPlayersOfOtherRegions raids a village whose only player near is in another
// region: a wave comes in all the same.
func TestRaidSeesPlayersOfOtherRegions(t *testing.T) {
	t.Parallel()
	p, d, mgr := raidWorld(t, func(*Setup) {})
	const away = 40 // chunks
	ticket := d.KeepLoaded(world.Chunks(mcdb.ChunkPos{away, 0}), true)
	t.Cleanup(ticket.Release)
	near := testPlayer(t)
	regiontest.Wait(t, d, mcdb.ChunkPos{away, 0}, func(o *world.Region) bool {
		near.seen.store(PlayerState{Region: o, Position: p.feet()})
		return true
	})
	onRegion(d, func(r *world.Region) {
		if r == near.State().Region {
			t.Fatal("one region holds both")
		}
		p.s.global.list.Store(&[]*Player{near})
		v, _ := mgr.NearestView(vec(p.feet()), -1)
		mgr.StartRaid(r, v.Bounds().Min)
	})
	waitVillage(t, p, d, func(*world.Region) bool {
		l := mgr.Raids()
		return len(l) == 1 && l[0].State == raid.Fight
	})
}
