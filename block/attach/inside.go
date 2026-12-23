package attach

import (
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/internal/inside"
)

// Inside is the private state of a Table that the tests in test/ look at.
type Inside struct {
	// Rules are the support rules by block name.
	Rules map[string]data.SupportRule
	// Ruled says per block state whether the block hangs on something; nil turns the
	// shortcut off, so every state is looked up by name.
	Ruled *[]bool
	// Rule is each block state's support rule as a number, nil when they do not fit a byte.
	Rule []uint8
	// Wire is what redstone wire reads of each block state.
	Wire []uint8
}

// Inside gives the engine's own tests the Table's private state. A Key that is not valid
// gets an empty Inside.
func (t *Table) Inside(k inside.Key) Inside {
	if !k.Valid() {
		return Inside{}
	}
	return Inside{Rules: t.rules, Ruled: &t.ruled, Rule: t.rule, Wire: t.wire}
}
