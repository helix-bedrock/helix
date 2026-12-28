package player

import (
	"testing"

	"github.com/helix-bedrock/helix/game/container"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// chosen is a beacon's primary effect.
func chosen(b *Beacon) int32 {
	primary, _ := b.Effects()
	return primary
}

// TestBeaconPaymentUsedUp pays a beacon as its screen does, and with the payment taken back
// in the same request, which must change nothing.
func TestBeaconPaymentUsedUp(t *testing.T) {
	t.Parallel()
	p, d := apiWorld(t, func(*Setup) {})
	p.flush = func() {}
	at := cube.Pos{4, 0, 4}
	runIn(t, d, func(r *world.Region) {
		b := &Beacon{s: p.s}
		b.SetLevels(container.BeaconLayers)
		if !r.SetBlockEntity(at, b) {
			t.Error("no beacon")
			return
		}
		p.window.open, p.window.kind, p.window.pos = true, ContainerBeacon, at
		pay := func(useUp bool) uint8 {
			ingot := p.s.freshStack(ItemStack{Name: "minecraft:iron_ingot", Count: 1})
			p.inventory.ui[container.BeaconPayment] = ingot
			from := slotInfo(protocol.ContainerBeaconPayment, container.BeaconPayment, ingot.NetID)
			var after protocol.StackRequestAction
			if useUp {
				after = &protocol.ConsumeStackRequestAction{DestroyStackRequestAction: protocol.DestroyStackRequestAction{Count: 1, Source: from}}
			} else {
				take := &protocol.TakeStackRequestAction{}
				take.Count, take.Source, take.Destination = 1, from, slotInfo(containerCursor, cursorSlot, 0)
				after = take
			}
			return p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: []protocol.StackRequestAction{
				&protocol.BeaconPaymentStackRequestAction{PrimaryEffect: EffectSpeed}, after,
			}}).Status
		}
		if s := pay(false); s == protocol.ItemStackResponseStatusOK || chosen(b) != 0 || p.inventory.ui[container.BeaconPayment].Empty() {
			t.Errorf("payment taken back: status %d, effect %d", s, chosen(b))
		}
		if s := pay(true); s != protocol.ItemStackResponseStatusOK || chosen(b) != EffectSpeed || !p.inventory.ui[container.BeaconPayment].Empty() {
			t.Errorf("payment used up: status %d, effect %d", s, chosen(b))
		}
	})
}

// TestBeaconLeavesSpectatorsOut gives a beacon's effect to a player in every game mode but spectator.
func TestBeaconLeavesSpectatorsOut(t *testing.T) {
	t.Parallel()
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	p.flush = func() {}
	runIn(t, d, func(r *world.Region) {
		b := &Beacon{s: p.s}
		b.SetLevels(1)
		b.Choose(EffectSpeed, 0)
		for mode, want := range map[int32]bool{
			GameModeSurvival: true, GameModeCreative: true, GameModeAdventure: true, GameModeSpectator: false,
		} {
			p.gameMode = mode
			p.ClearEffects()
			b.applyEffects(r, cube.Pos{4, 0, 4})
			if _, got := p.Effect(chosen(b)); got != want {
				t.Errorf("game mode %d has the effect: %v, want %v", mode, got, want)
			}
		}
	})
}

// TestConduitReach gives Conduit Power to a player under water whose eyes, not feet, are in reach, in every game mode but
// spectator.
func TestConduitReach(t *testing.T) {
	t.Parallel()
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	p.flush = func() {}
	water, ok := p.s.reg.Blocks.Block(blockname.Water)
	if !ok {
		t.Fatal("no water")
	}
	runIn(t, d, func(r *world.Region) {
		r.SetBlock(p.eyeBlock(), 0, water)
		feet := world.BlockAt(p.feet())
		has := func(up int) bool {
			p.ClearEffects()
			c := &Conduit{s: p.s, reach: conduitRangeBlock}
			c.giveEffect(r, feet.Add(cube.Pos{0, up, 0}))
			_, got := p.Effect(EffectConduitPower)
			return got
		}
		if !has(conduitRangeBlock) {
			t.Error("nothing with the eyes in reach and the feet at its lower end")
		}
		if has(1 - conduitRangeBlock) {
			t.Error("the effect with the feet in reach and the eyes above it")
		}
		p.gameMode = GameModeSpectator
		if has(0) {
			t.Error("a spectator has the effect")
		}
	})
}
