package player

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/game/trade"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// TestAnimalTradeAndCombustEvents refuses, then lets through, a player taming a wolf, two cows
// having a calf, a trade with a villager and a player and a cow set on fire.
func TestAnimalTradeAndCombustEvents(t *testing.T) {
	t.Parallel()
	refuse := false
	var tames []TameEvent
	var breeds []BreedEvent
	var trades []TradeEvent
	var combusts []CombustEvent
	p, d := apiWorldOf(t, func(s *Setup) {
		_ = OnTame(s, func(e *TameEvent) {
			tames = append(tames, *e)
			if refuse {
				e.Cancel()
			}
		}, Normal)
		_ = OnBreed(s, func(e *BreedEvent) {
			breeds = append(breeds, *e)
			if refuse {
				e.Cancel()
			}
		}, Normal)
		_ = OnTrade(s, func(e *TradeEvent) {
			trades = append(trades, *e)
			if refuse {
				e.Cancel()
			}
		}, Normal)
		_ = OnCombust(s, func(e *CombustEvent) {
			e.Seconds = 2
			combusts = append(combusts, *e)
			if refuse {
				e.Cancel()
			}
		}, Normal)
	}, true)
	p.flush = func() {} // no client to flush to
	p.s.setUpMobs()
	p.attributes.set(attrHealth, 20)
	// No t.Fatal on the region's goroutine: the world could not close after it.
	// spawn puts a mob of typ beside the player, in its region once the next runIn runs.
	spawn := func(typ string) *Mob {
		t.Helper()
		var o *Mob
		runIn(t, d, func(r *world.Region) {
			var ok bool
			if o, ok = p.s.newMob(typ, mgl32.Vec3{5, 0, 5}, 0, definition.InitSpawned, "minecraft:spawn_adult"); !ok {
				t.Errorf("no %s", typ)
				return
			}
			if !o.spawn(r, SpawnCommand) {
				t.Errorf("%s not spawned", typ)
				return
			}
		})
		for end := time.Now().Add(testwait.Limit); o.entity.Region() == nil; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s never reached a region", typ)
			}
		}
		return o
	}
	wolf, cow, bull, villager := spawn("minecraft:wolf"), spawn("minecraft:cow"), spawn("minecraft:cow"), spawn("minecraft:villager_v2")

	runIn(t, d, func(r *world.Region) {
		// Taming refused: bones are used, the wolf stays wild.
		refuse = true
		tame := func() bool {
			p.Inventory().SetItem(0, ItemStack{Name: "minecraft:bone", Count: 1})
			p.tameMob(wolf)
			return wolf.m.Flag(behavior.FlagTamed)
		}
		for range 40 {
			if tame() {
				t.Error("refused, the wolf was tamed")
				return
			}
		}
		if len(tames) == 0 || tames[0].Player != p || tames[0].Mob != wolf {
			t.Errorf("taming heard as %+v", tames)
			return
		}
		refuse = false
		for i := 0; !tame(); i++ {
			if i == 200 {
				t.Error("the wolf never tamed")
				return
			}
		}
		if wolf.m.Owner() != behavior.ID(p.entity.UniqueID()) {
			t.Errorf("the wolf's owner is %d", wolf.m.Owner())
		}

		// A calf refused, then born.
		refuse = true
		birth := state.Birth{Baby: "minecraft:cow", Partner: bull.m.ID(), Owner: behavior.NoID, LoveCause: behavior.ID(p.entity.UniqueID())}
		if cow.Born(cow.m, birth) != nil {
			t.Error("refused, a calf was born")
		}
		if len(breeds) != 1 || breeds[0].Mob != cow || breeds[0].Partner != bull || breeds[0].Baby == nil || breeds[0].Breeder != p ||
			breeds[0].Region != r {
			t.Errorf("breeding heard as %+v", breeds)
			return
		}
		refuse = false
		if cow.Born(cow.m, birth) == nil {
			t.Error("no calf born")
		}

		// A trade refused, then started.
		villager.trades = &villagerTrades{Offers: trade.Offers{List: []trade.Offer{{
			BuyA: ItemStack{Name: "minecraft:emerald", Count: 2}, Sell: ItemStack{Name: "minecraft:bread", Count: 3}, MaxUses: 5, NetID: 7,
		}}}}
		p.window.trader = villager
		refuse = true
		if st := p.craftTrade(7, 2, false); st != protocol.ItemStackResponseStatusInvalidCraftRequest || p.requests.craft.active {
			t.Errorf("refused, the trade answered %d, active %v", st, p.requests.craft.active)
		}
		if len(trades) != 1 || trades[0].Player != p || trades[0].Mob != villager || trades[0].BuyA.Name != "minecraft:emerald" ||
			trades[0].Sell.Name != "minecraft:bread" || trades[0].Sell.Count != 3 || trades[0].Times != 2 || !trades[0].BuyB.Empty() {
			t.Errorf("the trade heard as %+v", trades)
			return
		}
		refuse = false
		if st := p.craftTrade(7, 2, false); st != protocol.ItemStackResponseStatusOK || !p.requests.craft.active {
			t.Errorf("the trade answered %d, active %v", st, p.requests.craft.active)
		}
		p.requests.craft = craftState{}
		p.window.trader = nil

		// Fire refused, then let through for the 2 seconds the listener set.
		refuse = true
		p.SetOnFire(8)
		cow.SetOnFire(8)
		if p.OnFire() != 0 || cow.OnFire() != 0 {
			t.Errorf("refused, burning %d and %d ticks", p.OnFire(), cow.OnFire())
		}
		if len(combusts) != 2 || combusts[0].Entity != p || combusts[1].Entity != cow || combusts[1].Region != r {
			t.Errorf("burning heard as %+v", combusts)
			return
		}
		refuse = false
		p.SetOnFire(8)
		cow.SetOnFire(8)
		if p.OnFire() != 2*ticksPerSec || cow.OnFire() != 2*ticksPerSec {
			t.Errorf("burning %d and %d ticks, want %d", p.OnFire(), cow.OnFire(), 2*ticksPerSec)
		}
	})
}
