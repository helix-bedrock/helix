package player

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// TestBeaconPaymentUsedUp pays a beacon as its screen does, and with the payment taken back
// in the same request, which must change nothing.
func TestBeaconPaymentUsedUp(t *testing.T) {
	t.Parallel()
	p, d := apiWorld(t, func(*Setup) {})
	p.flush = func() {}
	at := cube.Pos{4, 0, 4}
	runIn(t, d, func(r *world.Region) {
		b := &Beacon{s: p.s, levels: beaconLayers}
		if !r.SetBlockEntity(at, b) {
			t.Error("no beacon")
			return
		}
		p.window.open, p.window.kind, p.window.pos = true, ContainerBeacon, at
		pay := func(useUp bool) uint8 {
			ingot := p.s.freshStack(ItemStack{Name: "minecraft:iron_ingot", Count: 1})
			p.inventory.ui[beaconPaymentSlot] = ingot
			from := slotInfo(protocol.ContainerBeaconPayment, beaconPaymentSlot, ingot.NetID)
			var after protocol.StackRequestAction
			if useUp {
				after = &protocol.ConsumeStackRequestAction{DestroyStackRequestAction: protocol.DestroyStackRequestAction{Count: 1, Source: from}}
			} else {
				take := &protocol.TakeStackRequestAction{}
				take.Count, take.Source, take.Destination = 1, from, slotInfo(containerCursor, cursorSlot, 0)
				after = take
			}
			return p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: []protocol.StackRequestAction{
				&protocol.BeaconPaymentStackRequestAction{PrimaryEffect: 1}, after,
			}}).Status
		}
		if s := pay(false); s == protocol.ItemStackResponseStatusOK || b.primary != 0 || p.inventory.ui[beaconPaymentSlot].Empty() {
			t.Errorf("payment taken back: status %d, effect %d", s, b.primary)
		}
		if s := pay(true); s != protocol.ItemStackResponseStatusOK || b.primary != 1 || !p.inventory.ui[beaconPaymentSlot].Empty() {
			t.Errorf("payment used up: status %d, effect %d", s, b.primary)
		}
	})
}

// TestBeaconLeavesSpectatorsOut gives a beacon's effect to a player in every game mode but spectator.
func TestBeaconLeavesSpectatorsOut(t *testing.T) {
	t.Parallel()
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	p.flush = func() {}
	runIn(t, d, func(r *world.Region) {
		b := &Beacon{s: p.s, primary: beaconTiers[0][0], levels: 1}
		for mode, want := range map[int32]bool{
			GameModeSurvival: true, GameModeCreative: true, GameModeAdventure: true, GameModeSpectator: false,
		} {
			p.gameMode = mode
			p.ClearEffects()
			b.applyEffects(r, cube.Pos{4, 0, 4})
			if _, got := p.Effect(b.primary); got != want {
				t.Errorf("game mode %d has the effect: %v, want %v", mode, got, want)
			}
		}
	})
}
