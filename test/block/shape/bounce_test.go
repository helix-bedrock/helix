package shape_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/identifier"

	"github.com/helix-bedrock/helix/block/shape"
)

// What lands on a straw bed stays there; only the ordinary bed bounces (measured on BDS 1.26.70:
// an item dropped from 5 blocks rests at once on the straw bed).
func TestBedsBounce(t *testing.T) {
	for name, want := range map[string]float32{
		blockname.Bed: 0.75, blockname.StrawBed: 0, blockname.Slime: 1, blockname.HoneyBlock: -1, blockname.HayBlock: 0,
	} {
		if got := shape.Restitution(identifier.Short(name)); got != want {
			t.Errorf("%s gives back %v of a fall, want %v", name, got, want)
		}
	}
}
