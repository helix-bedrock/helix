package player

import (
	"reflect"

	"github.com/helix-bedrock/helix/server/plugin"
)

// by is who a change made through this Setup is kept for, nil for vanilla's own, which is
// never taken back.
func (s *Setup) by() *plugin.Owner {
	if s.owner == vanillaOwner {
		return nil
	}
	return s.ownerState()
}

// tableChanges is a table plugins change, by ID.
type tableChanges[K comparable, V any] = plugin.Changes[map[K]*V]

// setEntry adds an entry or replaces the one with its ID.
func setEntry[K comparable, V any](c *tableChanges[K, V], by *plugin.Owner, id K, v V) {
	c.Set(by, id, func(m *map[K]*V) { (*m)[id] = &v })
}

// removeEntry takes an entry out.
func removeEntry[K comparable, V any](c *tableChanges[K, V], by *plugin.Owner, id K) {
	c.Set(by, id, func(m *map[K]*V) { delete(*m, id) })
}

// editEntry changes fields of an entry: fn gets a copy, and over, which may be nil, puts the
// functions it replaced over those they replaced. It reports whether there is such an entry
// and the plugin is on.
func editEntry[K comparable, V any](c *tableChanges[K, V], by *plugin.Owner, id K, fn func(v *V), over func(by *plugin.Owner, v, below *V)) bool {
	found := false
	on := c.Change(by, func(cur *map[K]*V) []plugin.Edit[map[K]*V] {
		old, ok := (*cur)[id]
		if found = ok; !ok {
			return nil
		}
		next := plugin.Copy(*old)
		fn(&next)
		if over != nil && by != nil {
			over(by, &next, old)
		}
		diff := plugin.Diff(id, old, &next)
		edits := make([]plugin.Edit[map[K]*V], len(diff))
		for i, e := range diff {
			edits[i] = plugin.Edit[map[K]*V]{Key: e.Key, Apply: func(m *map[K]*V) {
				if v, ok := (*m)[id]; ok {
					changed := *v
					e.Apply(&changed)
					(*m)[id] = &changed
				}
			}}
		}
		return edits
	})
	return found && on
}

// sameEntry reports whether two entries hold the same; nil is no entry.
func sameEntry[V any](a, b *V) bool {
	return a == b || a != nil && b != nil && reflect.TypeFor[V]().Kind() == reflect.Struct && len(plugin.Diff(nil, a, b)) == 0
}

// enchantOver puts what a plugin made an enchantment do over what it did.
func enchantOver(by *plugin.Owner, e, below *Enchantment) {
	e.MinCost = over1r(by, e.MinCost, below.MinCost)
	e.MaxCost = over1r(by, e.MaxCost, below.MaxCost)
	e.Compatible = over2r(by, e.Compatible, below.Compatible)
	e.ToolSpeed = over3r(by, e.ToolSpeed, below.ToolSpeed)
	e.DamageChance = over1r(by, e.DamageChance, below.DamageChance)
	e.Melee = over3r(by, e.Melee, below.Melee)
	e.Protection = over2r(by, e.Protection, below.Protection)
	e.Breach = over2r(by, e.Breach, below.Breach)
	e.AfterHurt = over3r(by, e.AfterHurt, below.AfterHurt)
	e.AfterAttack = over2(by, e.AfterAttack, below.AfterAttack)
}

// effectOver puts what a plugin made an effect do over what it did.
func effectOver(by *plugin.Owner, e, below *Effect) {
	e.BreakSpeed = over3r(by, e.BreakSpeed, below.BreakSpeed)
	e.BreakRate = over3r(by, e.BreakRate, below.BreakRate)
	e.Attack = over2r(by, e.Attack, below.Attack)
	e.Resist = over2r(by, e.Resist, below.Resist)
	e.Added = over2(by, e.Added, below.Added)
	e.Removed = over1(by, e.Removed, below.Removed)
	e.Expired = over1(by, e.Expired, below.Expired)
	e.Tick = over3(by, e.Tick, below.Tick)
	e.Apply = over3(by, e.Apply, below.Apply)
	e.Died = over2(by, e.Died, below.Died)
	e.Hurt = over3(by, e.Hurt, below.Hurt)
	e.MobTick = over3(by, e.MobTick, below.MobTick)
	e.MobApply = over3(by, e.MobApply, below.MobApply)
	e.MobAdded = over2(by, e.MobAdded, below.MobAdded)
	e.MobRemoved = over1(by, e.MobRemoved, below.MobRemoved)
	e.MobDied = over2(by, e.MobDied, below.MobDied)
	e.MobHurt = over3(by, e.MobHurt, below.MobHurt)
}
