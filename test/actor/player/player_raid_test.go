package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// TestBadOmenBringsARaid walks a player with Bad Omen through the whole omen: in a village it
// becomes Raid Omen at once, whatever its level, and when that has run out the village is raided.
func TestBadOmenBringsARaid(t *testing.T) {
	t.Parallel()
	w := openRaid(t, nil)
	w.Run(func(r *world.Region) {
		if _, ok := w.villages.At(w.feet()); !ok {
			t.Fatal("the player is not in the village")
		}
		w.Player.GiveEffect(player.ActiveEffect{ID: player.EffectBadOmen, Amplifier: 4, Duration: 100})
		w.In.TickEffects()
		if _, bad := w.Player.Effect(player.EffectBadOmen); bad {
			t.Error("Bad Omen stayed")
		}
		level, omen := w.Player.Effect(player.EffectRaidOmen)
		if !omen || level != 0 {
			t.Fatalf("Raid Omen %v of level %d", omen, level)
		}
		ticks := 0
		for ; w.villages.Raids() == nil && ticks <= 2*player.RaidOmenTicks; ticks++ {
			w.In.TickEffects()
		}
		// Measured on BDS: the raid's bar comes 30 seconds after Raid Omen.
		if ticks < player.RaidOmenTicks-1 || ticks > player.RaidOmenTicks+1 {
			t.Errorf("the raid came after %d ticks", ticks)
		}
	})
}

// hero is a player a raid may make a hero, with its private state.
type hero struct {
	*player.Player
	in *player.Inside
}

// TestRaidHeroes checks who gets Hero of the Village at a win: every hero who is on, one who
// left the area as well, but nobody who only watched and nobody who lies dead.
func TestRaidHeroes(t *testing.T) {
	t.Parallel()
	w := openRaid(t, nil)
	w.Run(func(r *world.Region) {
		// guest is another player of the server, with that unique ID.
		guest := func(id int64) hero {
			p, in := w.Guest(t)
			*in.UniqueID, *in.Flush = id, func() {}
			return hero{p, in}
		}
		here, away, watcher, dead := hero{w.Player, w.In}, guest(70), guest(71), guest(73)
		dead.in.SetHealth(0)
		w.HostIn.SetOnline(here.Player, away.Player, watcher.Player, dead.Player)
		v, _ := w.villages.NearestView(w.feet(), -1)
		const left = 72 // the ID of a player who is not on
		w.HostIn.VillageEnv().RaidEnded(r, village.RaidView{Status: raid.Won, Area: v.Bounds()}, []int64{*here.in.UniqueID, *away.in.UniqueID, left, *dead.in.UniqueID})
		for _, one := range []struct {
			who  hero
			hero bool
		}{{here, true}, {away, true}, {watcher, false}, {dead, false}} {
			one.who.in.RunQueued()
			if _, got := one.who.Effect(player.EffectVillageHero); got != one.hero {
				t.Errorf("player %d has the effect: %v", *one.who.in.UniqueID, got)
			}
		}
		for _, e := range w.Player.Effects() {
			if e.ID == player.EffectVillageHero && e.Duration != raid.HeroTicks {
				t.Errorf("a hero for %d ticks", e.Duration)
			}
		}
	})
}

// TestRaidBarBesideOwnBar checks a raid's bar and a plugin's both show: the raid's has the
// player as its boss, as in BDS, and the plugin's moves to a stand-in and back.
func TestRaidBarBesideOwnBar(t *testing.T) {
	t.Parallel()
	w := openRaid(t, nil)
	w.Run(func(r *world.Region) {
		bars, actors := map[int64]string{}, map[int64]bool{}
		*w.In.Unsent = func(pk packet.Packet) {
			switch pk := pk.(type) {
			case *packet.AddActor:
				actors[pk.EntityUniqueID] = true
			case *packet.RemoveActor:
				delete(actors, pk.EntityUniqueID)
			case *packet.BossEvent:
				switch pk.EventType {
				case packet.BossEventShow:
					if pk.BossEntityUniqueID != *w.In.UniqueID && !actors[pk.BossEntityUniqueID] {
						t.Errorf("a bar of the unknown actor %d", pk.BossEntityUniqueID)
					}
					bars[pk.BossEntityUniqueID] = pk.BossBarTitle
				case packet.BossEventHide:
					delete(bars, pk.BossEntityUniqueID)
				}
			}
		}
		const own, changed = "own", "changed"
		w.Player.ShowBossBar(player.BossBar{Title: own})
		w.startRaid(r)
		w.In.TickRaidBar()
		w.Player.ShowBossBar(player.BossBar{Title: changed})
		_, standIn := w.In.BossBar()
		if len(bars) != 2 || bars[*w.In.UniqueID] != player.RaidBarName || bars[standIn] != changed {
			t.Errorf("during the raid: %v", bars)
		}
		w.HostIn.Difficulty(player.DifficultyPeaceful)
	})
	w.waitVillage(t, func(*world.Region) bool { return w.villages.Raids() == nil })
	w.Run(func(*world.Region) {
		w.In.TickRaidBar()
		if shown, standIn := w.In.BossBar(); standIn != 0 || w.In.RaidBarShown() || !shown {
			t.Errorf("after the raid: own bar %v by %d, the raid's %v", shown, standIn, w.In.RaidBarShown())
		}
	})
}

// TestHardRaid runs all seven waves of a hard raid and counts each one's raiders, the riders
// that come on ravagers included.
func TestHardRaid(t *testing.T) {
	t.Parallel()
	w := openRaid(t, nil)
	w.HostIn.Difficulty(player.DifficultyHard)
	w.Run(func(r *world.Region) {
		w.startRaid(r)
	})
	want := []int{4, 5, 4, 6, 8, 8, 13}
	for n, count := range want {
		w.waitVillage(t, func(*world.Region) bool {
			l := w.villages.Raids()
			return len(l) == 1 && l[0].State == raid.Fight && int(l[0].Wave) == n && l[0].Raiders == count
		})
		w.Run(func(r *world.Region) {
			spots := map[[3]float32]bool{}
			for _, m := range raiders(r) {
				spots[m.Entity().Position()] = true
				playertest.Mob(m).LeaveVillage(r, w.Player)
				m.Remove()
			}
			if len(spots) < 2 {
				t.Errorf("wave %d came in on one spot", n)
			}
		})
	}
	w.waitVillage(t, func(*world.Region) bool {
		l := w.villages.Raids()
		return len(l) == 1 && l[0].Status == raid.Won
	})
}

// TestRaidSeesPlayersOfOtherRegions raids a village whose only player near is in another
// region: a wave comes in all the same.
func TestRaidSeesPlayersOfOtherRegions(t *testing.T) {
	t.Parallel()
	w := openRaid(t, nil)
	const away = 40 // chunks
	ticket := w.Dim.KeepLoaded(world.Chunks(mcdb.ChunkPos{away, 0}), true)
	t.Cleanup(ticket.Release)
	near, in := w.Guest(t)
	regiontest.Wait(t, w.Dim, mcdb.ChunkPos{away, 0}, func(o *world.Region) bool {
		in.SetState(player.PlayerState{Region: o, Position: w.Player.Position()})
		return true
	})
	w.Run(func(r *world.Region) {
		if r == near.State().Region {
			t.Fatal("one region holds both")
		}
		w.HostIn.SetOnline(near)
		w.startRaid(r)
	})
	w.waitVillage(t, func(*world.Region) bool {
		l := w.villages.Raids()
		return len(l) == 1 && l[0].State == raid.Fight
	})
}
