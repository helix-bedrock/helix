package mob

import "github.com/helix-bedrock/entity/behavior"

// A mob eating the food in its hand (eat_carried_item: the fox), as BDS 1.26.60. Every fifth
// tick of chewing plays the eating effect: actor event 57 with the item's ID and aux for
// those who see the mob, and the eat game event at its mouth. When done, the food's use
// leaves one fewer in the hand, and what it turns into (a bowl) goes in the hand when that
// was the last one, else in the inventory.

// dataEatCounter is the eating counter actor data.
const dataEatCounter = 91

// attachMouth is the mouth attach point the eat game event is posted at.
const attachMouth = 8

// FoodEnv is what an engine whose mobs eat food implements on its Env. An Env without it
// gives mobs no food. Runs: any core, read only.
type FoodEnv interface {
	// FoodOf reports an item with a food component and the item eating it leaves, empty
	// for none.
	FoodOf(it behavior.Item) (becomes string, ok bool)
}

// FeedHooks is what an engine that shows mobs eating implements on its Hooks. Runs: Apply.
type FeedHooks interface {
	// Feed sends actor event 57 with the item's ID and aux about the mob.
	Feed(m *Mob, it behavior.Item)
}

var _ behavior.FoodEater = (*Mob)(nil)

// Food implements behavior.Eater.
func (m *Mob) Food(it behavior.Item) bool {
	_, ok := m.foodOf(it)
	return ok
}

func (m *Mob) foodOf(it behavior.Item) (string, bool) {
	e, ok := m.rt.Env.(FoodEnv)
	if !ok || it.Empty() {
		return "", false
	}
	return e.FoodOf(it)
}

// EatCounter implements behavior.Eater: 0 while the actor data is unset.
func (m *Mob) EatCounter() int32 {
	for _, d := range m.data {
		if d.Key == dataEatCounter {
			c, _ := d.Value.(int32)
			return c
		}
	}
	return 0
}

// SetEatCounter implements behavior.Eater.
func (m *Mob) SetEatCounter(c int32) { m.setData(dataEatCounter, c) }

// EatEffect implements behavior.Eater: the event goes out at Apply.
func (m *Mob) EatEffect(it behavior.Item) {
	m.do(op{kind: opFeed, item: it})
	m.EatGameEvent(m.AttachPos(attachMouth))
}

// Eat implements behavior.FoodEater: one of the stack is eaten.
func (m *Mob) Eat(it behavior.Item) (rest, leftover behavior.Item, ok bool) {
	becomes, ok := m.foodOf(it)
	if !ok {
		return it, leftover, false
	}
	rest = it
	rest.Count--
	if rest.Count <= 0 {
		rest = behavior.Item{}
	}
	if becomes != "" {
		leftover = behavior.Item{Name: becomes, Count: 1}
	}
	return rest, leftover, true
}

// AddToInventory implements behavior.FoodEater.
func (m *Mob) AddToInventory(it behavior.Item) bool {
	if m.items.Inventory == nil {
		return false
	}
	_, fit := m.inv.Add(it)
	return fit
}
