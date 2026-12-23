package mob

import "github.com/helix-bedrock/entity/behavior"

var (
	_ behavior.ItemTransporter = (*Mob)(nil)
	_ behavior.FlowerOfferer   = (*Mob)(nil)
)
