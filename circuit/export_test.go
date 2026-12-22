package circuit

import "github.com/helix-bedrock/helix/world"

// StepFar takes the far circuits' look of a tick for tests.
func StepFar(t *Ticker, d *world.Dimension, tick int64) { t.farOf(d).step(d, tick) }
