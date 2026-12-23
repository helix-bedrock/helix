package plugin

import "github.com/helix-bedrock/helix/internal/inside"

// Inside tells the engine's own tests how many edits are kept. A Key that is not valid
// gets -1.
func (c *Changes[T]) Inside(k inside.Key) int {
	if !k.Valid() {
		return -1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.edits)
}
