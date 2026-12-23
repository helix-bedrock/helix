package mob_test

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
)

var (
	_ behavior.ItemTransporter = (*mob.Mob)(nil)
	_ behavior.FlowerOfferer   = (*mob.Mob)(nil)
)
