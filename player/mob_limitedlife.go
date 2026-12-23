package player

import "maps"

// A limited life (a summoned entity's entity_lifespan) is saved as BDS 1.26.60 does: the ticks
// left, only while there are any, under the actor's internal components.

const (
	keyInternalComponents = "internalComponents"
	keyLimitedLifetime    = "ActorLimitedLifetimeComponent"
	keyLimitedLife        = "limitedLife"
)

// saveLimitedLife writes the ticks left into data, or takes a saved life away at 0.
func saveLimitedLife(data map[string]any, ticks int32) {
	old, _ := data[keyInternalComponents].(map[string]any)
	if _, had := old[keyLimitedLifetime]; !had && ticks <= 0 {
		return
	}
	// A copy: the saved data may still be read elsewhere.
	c := maps.Clone(old)
	if c == nil {
		c = map[string]any{}
	}
	delete(c, keyLimitedLifetime)
	if ticks > 0 {
		c[keyLimitedLifetime] = map[string]any{keyLimitedLife: ticks}
	}
	data[keyInternalComponents] = c
}

// loadLimitedLife is the ticks left in data, 0 for no limit.
func loadLimitedLife(data map[string]any) int32 {
	c, _ := data[keyInternalComponents].(map[string]any)
	l, _ := c[keyLimitedLifetime].(map[string]any)
	ticks, _ := l[keyLimitedLife].(int32)
	return max(ticks, 0)
}
