package player

import (
	"math"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// EntityTarget is an entity other than a player that a selector picked (@e). Commands act at
// once on one of the region they run on (OnSource); one of another region is known by what its
// region last wrote down of it, and what a command does to it is queued there (RunOnTarget).
type EntityTarget struct {
	e *world.Entity
	// seen is what is known of an entity of another region, nil for one of the command's own.
	seen *world.Seen
	// rest is the entity in a chunk Helix released and BDS keeps, with e nil and seen set: a
	// change loads its chunk for it.
	rest *world.Resting
}

// typedOwner is an entity owner that knows its entity type, such as a mob.
type typedOwner interface{ Type() string }

// Entity is the picked entity, nil for one in a released chunk (RunOnTarget has it).
func (t EntityTarget) Entity() *world.Entity { return t.e }

// UniqueID is the entity's unique ID. Runs: anywhere.
func (t EntityTarget) UniqueID() int64 {
	if t.rest != nil {
		return t.rest.UniqueID()
	}
	return t.e.UniqueID()
}

// Dimension is the dimension the entity is in. Runs: anywhere.
func (t EntityTarget) Dimension() *world.Dimension {
	if t.rest != nil {
		return t.rest.Dimension()
	}
	return t.e.Dimension()
}

// Tags are the entity's tags; read only. Runs: anywhere.
func (t EntityTarget) Tags() []string {
	if t.rest != nil {
		return t.rest.Tags()
	}
	return t.e.Tags()
}

// AddTag puts a tag on the entity; false if it has it already. Runs: anywhere.
func (t EntityTarget) AddTag(tag string) bool {
	if t.rest != nil {
		return t.rest.AddTag(tag)
	}
	return t.e.AddTag(tag)
}

// RemoveTag takes a tag off the entity; false if it does not have it. Runs: anywhere.
func (t EntityTarget) RemoveTag(tag string) bool {
	if t.rest != nil {
		return t.rest.RemoveTag(tag)
	}
	return t.e.RemoveTag(tag)
}

// end queues fn, which ends an entity of another region or a released chunk, as RunOnTarget
// does, and hides it from selectors from now on.
func (t EntityTarget) end(fn func(t EntityTarget)) {
	run := func(_ *world.Region, e *world.Entity) { fn(EntityTarget{e: e}) }
	if t.rest != nil {
		t.rest.End(run)
		return
	}
	t.e.End(run)
}

// Name is the entity's name tag, else the name clients show for its type; a dropped item goes
// by the item's.
func (t EntityTarget) Name() string {
	if d := t.detail(); d != nil {
		return d.name
	}
	switch o := t.e.Owner().(type) {
	case *Mob:
		if tag := o.m.NameTag(); tag != "" {
			return tag
		}
	case *ItemActor:
		return ItemShownName(o.stack)
	case *Minecart:
		if o.command != nil && o.command.CustomName != "" {
			return o.command.CustomName
		}
	}
	if typ := t.entityType(); typ != "" {
		return registry.ShownEntityName(typ)
	}
	return "Entity"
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
			t.end(func(t EntityTarget) { Kill(t) })
			return
		}
		if l, ok := t.e.Owner().(Living); ok {
			l.TakeDamage(math.MaxFloat32, DamageSource{Cause: DamageSelfDestruct})
			return
		}
		switch o := t.e.Owner().(type) {
		case *Minecart:
			// It leaves its item, whatever the rules say of drops.
			o.Break(t.e.Region(), true)
			return
		case *Boat:
			// Only what is in its chest spills.
			o.Break(t.e.Region(), false)
			return
		}
		if r := t.e.Region(); r != nil {
			r.PostGameEvent(world.GameEvent{ID: int32(gameevent.EntityDie), Pos: t.e.Position(), Source: t.e.Owner()})
		}
		t.e.Remove()
	}
}
