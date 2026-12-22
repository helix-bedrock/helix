package player

import (
	"math"
	"strings"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
)

// EntityTarget is an entity other than a player that a selector picked (@e). Commands act at
// once on one of the region they run on (OnSource); one of another region is known by what its
// region last wrote down of it, and what a command does to it is queued there (RunOnTarget).
type EntityTarget struct {
	e *world.Entity
	// seen is what is known of an entity of another region, nil for one of the command's own.
	seen *world.Seen
}

// typedOwner is an entity owner that knows its entity type, such as a mob.
type typedOwner interface{ Type() string }

// Entity is the picked entity.
func (t EntityTarget) Entity() *world.Entity { return t.e }

// Name is the entity's name tag, else its type without the namespace.
func (t EntityTarget) Name() string {
	if d := t.detail(); d != nil {
		return d.name
	}
	if m, ok := t.e.Owner().(*Mob); ok {
		if tag := m.m.NameTag(); tag != "" {
			return tag
		}
	}
	if typ := t.entityType(); typ != "" {
		return strings.TrimPrefix(typ, "minecraft:")
	}
	return "entity"
}

// KillCreative reports whether /kill leaves a player alone as BDS's KillCommand filter
// does: in creative, or on default in a creative world.
func KillCreative(p *Player) bool {
	mode := p.State().GameMode
	return mode == GameModeCreative || mode == GameModeDefault && p.s.level.GameMode == GameModeCreative
}

// Kill matches BDS as /kill calls it: anything living takes a self destruct hurt
// no health survives (no hurt time, absorption or totem stops it), anything else is
// removed. Each is killed on its own region: at once on the caller's, else at its next tick.
func Kill(t command.Target) {
	switch t := t.(type) {
	case *Player:
		t.Run(func(p *Player) { p.TakeDamage(math.MaxFloat32, DamageSource{Cause: DamageSelfDestruct}) })
	case EntityTarget:
		if t.seen != nil {
			t.e.Doom()
			RunOnTarget(t, Kill)
			return
		}
		if l, ok := t.e.Owner().(Living); ok {
			l.TakeDamage(math.MaxFloat32, DamageSource{Cause: DamageSelfDestruct})
			return
		}
		t.e.Remove()
	}
}
