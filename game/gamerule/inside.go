package gamerule

import "github.com/helix-bedrock/helix/internal/inside"

// Inside gives the engine's own tests the list of all rules, which nothing may change. A Key
// that is not valid gets nil.
func Inside(k inside.Key) []Rule {
	if !k.Valid() {
		return nil
	}
	return rules
}
