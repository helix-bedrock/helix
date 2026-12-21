package player

import (
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/server/registry"
)

// entityType is the identifier the selector's type argument compares with, "" for an entity
// a plugin made its own way.
func (t EntityTarget) entityType() string {
	switch o := t.e.Owner().(type) {
	case typedOwner:
		return o.Type()
	case *Player:
		return registry.Player
	case *Boat:
		return o.id()
	case *Minecart:
		return o.spec.id
	case *Projectile:
		return o.spec.ID
	case *ItemActor:
		return itemEntityID
	case *XPOrb:
		return entityname.XpOrb
	case *PrimedTNT:
		return nameTNT
	case *FallingBlock:
		return fallingBlockID
	case *EndCrystal:
		return entityname.EnderCrystal
	case *EnderEye:
		return entityname.EyeOfEnderSignal
	case *EvokerFang:
		return nameEvokerFang
	case *FireworkRocket:
		return entityname.FireworksRocket
	case *FishingHook:
		return entityname.FishingHook
	case *AreaEffectCloud:
		return entityname.AreaEffectCloud
	case *LeashKnot:
		return leashKnotID
	case *LightningBolt:
		return entityname.LightningBolt
	case *Painting:
		return itemname.Painting
	case *OminousItemSpawner:
		return entityname.OminousItemSpawner
	case *Cushion:
		return entityname.Cushion
	}
	return ""
}
