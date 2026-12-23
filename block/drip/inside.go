package drip

import "github.com/helix-bedrock/helix/internal/inside"

// Inside is the private state of a Ticker that the tests in test/ look at.
type Inside struct {
	// Attached says per block state whether an icicle has its attached bit.
	Attached []bool
}

// Inside gives the engine's own tests the Ticker's private state. A Key that is not valid
// gets an empty Inside.
func (t *Ticker) Inside(k inside.Key) Inside {
	if !k.Valid() {
		return Inside{}
	}
	return Inside{Attached: t.attached}
}
