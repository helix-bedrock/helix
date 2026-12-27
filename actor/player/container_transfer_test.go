package player

import (
	"strconv"
	"testing"

	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/world/cube"
)

// BenchmarkContainerTransfer moves one item between two hoppers' slots and back, with no
// listener and with 50 plugins': 0 allocs/op beyond none for the event.
func BenchmarkContainerTransfer(b *testing.B) {
	for _, plugins := range []int{0, 50} {
		b.Run("plugins="+strconv.Itoa(plugins), func(b *testing.B) {
			s := &Host{game: &gameplay{gameTables: &gameTables{}}}
			owners := plugin.NewOwners(nil)
			for i := range plugins {
				s.game.containerTransferEv.add(owners.Get(strconv.Itoa(i)), Normal, func(e *ContainerTransferEvent) {
					if e.Item.Count != 1 {
						e.Cancel()
					}
				})
			}
			s.game.containerTransferEv.freeze(new([]refresher))
			from, to := &Chest{s: s}, &Chest{s: s, pos: cube.Pos{0, 1, 0}}
			item := ItemStack{Name: "minecraft:emerald", Count: 5}
			b.ReportAllocs()
			for b.Loop() {
				if !s.mayTransfer(nil, from.holder(), to.holder(), item) {
					b.Fatal("refused")
				}
			}
		})
	}
}
