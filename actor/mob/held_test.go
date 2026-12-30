package mob

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/filtername"
	"github.com/helix-bedrock/helix-data/itemname"
)

// handsPlayer is a player that holds items in its hands, by filter domain; what else a player
// is asked is not used here.
type handsPlayer struct {
	behavior.Actor
	PlayerInfo
	hands map[string][]string
}

// Equipment implements PlayerInfo.
func (p handsPlayer) Equipment(domain string, dst []string) []string {
	return append(dst, p.hands[domain]...)
}

// heldNames are the items the held tests hand out and look for.
var heldNames = []string{itemname.Apple, itemname.Carrot, itemname.Potato, itemname.Bread, itemname.GoldenApple}

// randomHands draws what a player holds: nothing, or any of heldNames, in each hand.
func randomHands(rng *rand.Rand) handsPlayer {
	p := handsPlayer{hands: map[string][]string{}}
	for _, d := range []string{filtername.DomainMainHand, filtername.DomainOffhand} {
		if n := rng.IntN(len(heldNames) + 1); n < len(heldNames) {
			p.hands[d] = []string{heldNames[n]}
		}
	}
	return p
}

// TestHeldItemsSameAnswers checks HoldsItem and Carried answer as they did with a list of their
// own each call, over many players and item lists asked one after another of the same mob.
func TestHeldItemsSameAnswers(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6)) //nolint:gosec // a test's dice
	m := &Mob{}
	diffs := 0
	for range 5000 {
		p := randomHands(rng)
		items := heldNames[:rng.IntN(len(heldNames)+1)]
		main, off := p.hands[filtername.DomainMainHand], p.hands[filtername.DomainOffhand]
		want := slices.ContainsFunc(main, func(h string) bool { return slices.Contains(items, h) }) ||
			slices.ContainsFunc(off, func(h string) bool { return slices.Contains(items, h) })
		if (resolver{m}).HoldsItem(p, items) != want {
			diffs++
		}
		name, ok := m.Carried(p)
		if wantOK := len(main) != 0; ok != wantOK || ok && name != main[0] {
			diffs++
		}
	}
	if diffs != 0 {
		t.Errorf("%d answers differ", diffs)
	}
}

// BenchmarkHoldsItem is a tempt goal's check of one player near: it allocates nothing.
func BenchmarkHoldsItem(b *testing.B) {
	var p behavior.Actor = handsPlayer{hands: map[string][]string{filtername.DomainMainHand: {itemname.Carrot}, filtername.DomainOffhand: {itemname.Potato}}}
	m, items := &Mob{}, []string{itemname.Apple}
	b.ReportAllocs()
	for b.Loop() {
		if (resolver{m}).HoldsItem(p, items) {
			b.Fatal("held an item it does not hold")
		}
	}
}
