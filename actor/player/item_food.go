package player

import (
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/itemcomponent"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Numbers of BDS 1.26.60's item use.
const (
	// eatEffectStart and eatEffectEvery are when the eating effects show: every 4
	// ticks once fewer than 26 are left.
	eatEffectStart = 26
	eatEffectEvery = 4
	// foodEffectTicks turns a food effect's seconds into ticks.
	foodEffectTicks = 20
	// useMethodNone is the use method BDS names for an item whose use counts as none: milk
	// and a loaded crossbow.
	useMethodNone = -1
)

// FoodEffect is an effect a food may give.
type FoodEffect struct {
	ID, Amplifier int32
	// Duration is in ticks.
	Duration int32
	// Chance is 0 to 1.
	Chance float32
}

// FoodItem is what eating an item does, from the item's own data.
type FoodItem struct {
	Nutrition          int32
	SaturationModifier float32
	CanAlwaysEat       bool
	// Duration is how many ticks eating takes.
	Duration int32
	// Becomes names the item left over, such as a bowl.
	Becomes string
	Effects []FoodEffect
	// RemoveEffects are the effect IDs eating it takes away (remove_effects: the honey
	// bottle's poison).
	RemoveEffects []int32
	// OnUseAction is what eating it does besides feeding (on_use_action): "chorus_teleport"
	// moves the player within OnUseRange blocks each way on x, y and z.
	OnUseAction string
	OnUseRange  [3]float32
	// CooldownType and CooldownTime are the cooldown eating it starts, in ticks; while it
	// runs the food is not eaten.
	CooldownType string
	CooldownTime int32
}

// usingState is the item the player is using, as BDS keeps a copy of it.
type usingState struct {
	active bool
	slot   uint8
	item   ItemStack
	food   FoodItem
	left   int32
	// bow is a bow being drawn, which ends when the player lets go.
	bow bool
	// milk is a milk bucket being drunk, potion a potion and ominous an ominous bottle.
	milk, potion, ominous bool
	// crossbow is a crossbow being loaded: it loads when the draw is done or let go after.
	crossbow bool
	// spear is a spear's charge (combat_spear.go), held until let go.
	spear bool
}

// ItemUseEvent fires before a player starts using the item it holds in the air.
type ItemUseEvent struct {
	Cancellable
	Player *Player
	Item   ItemStack
}

// ItemEatEvent fires when a player finishes eating, before the food does anything.
// FoodItem may be changed.
type ItemEatEvent struct {
	Cancellable
	Player *Player
	Item   ItemStack
	Food   FoodItem
}

// OnItemUse listens to players using items in the air.
func OnItemUse(s *Setup, fn func(e *ItemUseEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.itemUseEv, fn, p, opts...)
}

// OnItemEat listens to players finishing a food.
func OnItemEat(s *Setup, fn func(e *ItemEatEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.itemEatEv, fn, p, opts...)
}

// UseItemFunc is the player clicking the air with held; false if nothing happened.
type UseItemFunc func(p *Player, held ItemStack) bool

// EatFunc finishes eating: the food's effects on the player and the item used up.
type EatFunc func(p *Player, held ItemStack, food FoodItem)

// FoodOfFunc returns what eating an item does; false if it is not eaten.
type FoodOfFunc func(p *Player, item ItemStack) (FoodItem, bool)

// foodTable reads every item's food from its item data.
func foodTable(items *registry.Items) map[string]FoodItem {
	foods := map[string]FoodItem{}
	items.Each(func(t registry.ItemType) {
		if f, ok := foodFromComponents(t.Components); ok {
			foods[t.Name] = f
		}
	})
	return foods
}

// foodFromComponents reads a food from an item's component data.
func foodFromComponents(item map[string]any) (FoodItem, bool) {
	m, ok := itemcomponent.Fields(item, itemcomponent.Food)
	if !ok {
		return FoodItem{}, false
	}
	f := FoodItem{Nutrition: nbtnum.Int(m[itemcomponent.Nutrition]), SaturationModifier: nbtFloat(m[itemcomponent.SaturationModifier]), CanAlwaysEat: nbtnum.Int(m[itemcomponent.CanAlwaysEat]) != 0}
	if use, ok := itemcomponent.Fields(item, itemcomponent.UseModifiers); ok && use[itemcomponent.StartUsing] == itemcomponent.StartUsingAlways {
		f.CanAlwaysEat = true // the apple, which the food itself does not say
	}
	f.Becomes, _ = m[itemcomponent.UsingConvertsTo].(string)
	if v := itemcomponent.In(item, itemcomponent.UseDurationComponent); v != nil {
		f.Duration = nbtnum.Int(v)
	} else if props, ok := itemcomponent.Fields(item, itemcomponent.Properties); ok {
		f.Duration = nbtnum.Int(props[itemcomponent.UseDuration])
	}
	f.RemoveEffects = nbtnum.Ints(m[itemcomponent.RemoveEffects])
	f.OnUseAction = onUseAction(m[itemcomponent.OnUseAction])
	if reach := nbtFloats(m[itemcomponent.OnUseRange]); len(reach) == len(f.OnUseRange) {
		copy(f.OnUseRange[:], reach)
	}
	f.CooldownType, _ = m[itemcomponent.CooldownType].(string)
	f.CooldownTime = nbtnum.Int(m[itemcomponent.CooldownTime])
	if list, ok := m[itemcomponent.Effects].([]any); ok {
		for _, e := range list {
			if em, ok := e.(map[string]any); ok {
				f.Effects = append(f.Effects, FoodEffect{
					ID: nbtnum.Int(em[itemcomponent.EffectID]), Amplifier: nbtnum.Int(em[itemcomponent.EffectAmplifier]),
					Duration: nbtnum.Int(em[itemcomponent.EffectDuration]) * foodEffectTicks, Chance: nbtFloat(em[itemcomponent.EffectChance]),
				})
			}
		}
	}
	return f, true
}

// onUseAction reads a food's on_use_action: the name, or BDS's number in the item's network
// data (0 chorus_teleport, 1 suspicious_stew_effect, -1 none).
func onUseAction(v any) string {
	if name, ok := v.(string); ok {
		return name
	}
	switch nbtnum.Int(v) {
	case 0:
		if v != nil {
			return onUseChorusTeleport
		}
	case 1:
		return onUseSuspiciousStew
	}
	return ""
}

// nbtFloats reads an NBT list of numbers.
func nbtFloats(v any) []float32 {
	switch l := v.(type) {
	case []float32:
		return l
	case []int32:
		out := make([]float32, 0, len(l))
		for _, x := range l {
			out = append(out, float32(x))
		}
		return out
	case []any:
		out := make([]float32, 0, len(l))
		for _, x := range l {
			out = append(out, nbtFloat(x))
		}
		return out
	}
	return nil
}

// nbtFloat reads an NBT float.
func nbtFloat(v any) float32 {
	switch n := v.(type) {
	case float32:
		return n
	case float64:
		return float32(n)
	}
	return float32(nbtnum.Int(v))
}

// vanillaFoodOf is the item's own food data.
func vanillaFoodOf(p *Player, item ItemStack) (FoodItem, bool) {
	f, ok := p.s.foods[item.Name]
	return f, ok
}

// handleUseAir is BDS's click in the air: the slot and item are checked as for a
// click on a block, then GameMode's useItem runs.
func (p *Player) handleUseAir(d *protocol.UseItemTransactionData) {
	if !p.selectUsed(d) {
		p.sendHeld()
		p.flush()
		return
	}
	if held := p.inventory.Held(); !held.Empty() {
		p.useRepeat = d.TriggerType == protocol.TriggerTypeSimulationTick
		p.s.game.sys.UseItem(p, held)
		p.useRepeat = false
	}
}

// vanillaUseItem is BDS's useItem as far as built: armour goes on, a bundle drops a stack, snowballs, eggs and
// pearls are thrown, a fishing rod casts or reels in, a bow starts drawing, and foods start being eaten when the player may
// eat. Potions are drunk as milk is.
func vanillaUseItem(p *Player, held ItemStack) bool {
	g := p.s.game
	if g.itemUseEv.Has() {
		e := ItemUseEvent{Player: p, Item: held}
		g.itemUseEv.fire(&e)
		if e.Cancelled() {
			return false
		}
	}
	if g.sys.EquipArmor(p, held) {
		return true
	}
	if p.dropStored(held) {
		return true
	}
	if p.boostMount(held) {
		return true
	}
	if p.throwItem(held) {
		return true
	}
	if use := g.itemUses[held.Name].inAir; use != nil {
		return use(p, held)
	}
	if w, ok := g.kinetic[held.Name]; ok {
		p.startSpear(held, w)
		return true
	}
	food, ok := g.sys.FoodOf(p, held)
	if !ok || !p.mayEat(food) || food.CooldownType != "" && p.Cooldown(food.CooldownType) > 0 {
		return false
	}
	p.startUsing(held, food)
	return true
}

// mayEat is BDS's food use rule: creative, peaceful, not full, or a food that can
// always be eaten.
func (p *Player) mayEat(food FoodItem) bool {
	return p.creative() || p.s.Difficulty() == DifficultyPeaceful || food.CanAlwaysEat ||
		p.attributes.get(attrHunger) < p.attributes.maximum(attrHunger)
}

// startUsing is BDS's startUsingItem: nothing changes while the same item in the same
// slot is in use, else the player starts over and those who see it are told.
func (p *Player) startUsing(held ItemStack, food FoodItem) {
	u := &p.using
	slot := p.inventory.held
	if u.active && u.slot == slot && u.item.Name == held.Name && u.item.Meta == held.Meta {
		return
	}
	*u = usingState{active: true, slot: slot, item: held, food: food, left: food.Duration}
	p.sendActorFlags()
}

// startMilk starts drinking milk, which any player may.
func (p *Player) startMilk(held ItemStack) {
	u := &p.using
	slot := p.inventory.held
	if u.active && u.slot == slot && u.item.Name == held.Name {
		return
	}
	*u = usingState{active: true, slot: slot, item: held, left: bucketUseTicks, milk: true}
	p.sendActorFlags()
}

// startDrawing starts drawing a bow.
func (p *Player) startDrawing(held ItemStack) {
	u := &p.using
	slot := p.inventory.held
	if u.active && u.slot == slot && u.item.Name == held.Name {
		return
	}
	*u = usingState{active: true, slot: slot, item: held, left: bowUseTicks, bow: true}
	p.sendActorFlags()
}

// letGo is the client saying it let go of what it was using: a drawn bow shoots.
func (p *Player) letGo() {
	u := p.using
	if u.active && u.crossbow && p.inventory.held == u.slot {
		if held := p.inventory.Held(); held.Name == u.item.Name {
			p.loadCrossbow(held, crossbowLoadTime(u.item)-u.left)
		}
	}
	if u.active && u.bow && p.inventory.held == u.slot {
		if held := p.inventory.Held(); held.Name == u.item.Name {
			if held.Name == itemname.Trident {
				p.releaseTrident(held, bowUseTicks-u.left)
			} else {
				p.releaseBow(held, bowUseTicks-u.left)
			}
		}
	}
	p.stopUsing()
}

// stopUsing is BDS's stopUsingItem.
func (p *Player) stopUsing() {
	if !p.using.active {
		return
	}
	p.using = usingState{}
	p.stopSpear()
	p.sendActorFlags()
}

// tickUsing moves the item in use on, once a tick: it must stay in its slot, the
// eating effects show, and at the end the item is eaten.
func (p *Player) tickUsing() {
	u := &p.using
	if !u.active {
		return
	}
	held := p.inventory.Held()
	if p.dead() || p.inventory.held != u.slot || held.Empty() || held.Name != u.item.Name || held.Meta != u.item.Meta {
		p.stopUsing()
		return
	}
	u.left--
	if u.crossbow {
		// As BDS, the draw ends by itself once it is done: the crossbow loads and the use
		// stops, so the client stops drawing and shows it loaded while the button is still
		// down. The uses the held button keeps sending do not shoot it (useCrossbow).
		if u.left <= 0 {
			p.stopUsing()
			p.sendUseDone(held, useMethodNone)
			p.loadCrossbow(held, crossbowLoadTime(u.item))
		}
		return
	}
	if u.bow || u.spear {
		if u.left <= 0 {
			p.stopUsing()
		}
		return
	}
	if u.left > 0 {
		if u.left < eatEffectStart && u.left%eatEffectEvery == 0 {
			p.showEating(held)
		}
		return
	}
	food, milk, potion, ominous := u.food, u.milk, u.potion, u.ominous
	p.stopUsing()
	if ominous {
		p.sendUseDone(held, packet.UseItemConsume)
		p.drinkOminousBottle(held)
		return
	}
	if milk {
		p.sendUseDone(held, useMethodNone)
		p.drinkMilk()
		return
	}
	if potion {
		p.sendUseDone(held, packet.UseItemConsume)
		p.drinkPotion(held)
		return
	}
	p.s.game.sys.Eat(p, held, food)
}

// sendUseDone tells the player's client that it used held up by method (packet.UseItemEat and so
// on), as BDS does when an item's use time ends. The client counts foods eaten only from this
// (IronBelly, Castaway). BDS sends the hunger it gave after it, so this goes first.
func (p *Player) sendUseDone(held ItemStack, method int32) {
	if t, ok := p.s.reg.Items.ByName(held.Name); ok {
		p.send(&packet.CompletedUsingItem{UsedItemID: t.ID, UseMethod: method})
	}
}

// showEating sends those who see the player the eating event, with the item.
func (p *Player) showEating(held ItemStack) {
	t, ok := p.s.reg.Items.ByName(held.Name)
	if !ok || p.entity == nil {
		return
	}
	p.entity.Send(actorEventData(p.runtimeID, packet.ActorEventFeed, int32(t.ID)<<16|int32(uint16(held.Meta))))
}

// vanillaEat is BDS's finishing a food: hunger and saturation, the burp, one item
// gone, what it leaves behind, and its effects.
func vanillaEat(p *Player, held ItemStack, food FoodItem) {
	g := p.s.game
	if g.itemEatEv.Has() {
		e := ItemEatEvent{Player: p, Item: held, Food: food}
		g.itemEatEv.fire(&e)
		if e.Cancelled() {
			p.sendHeld()
			p.flush()
			return
		}
		food = e.Food
	}
	p.sendUseDone(held, packet.UseItemEat)
	// BDS runs the food's on_use_action before it is eaten, so the burp is heard where the
	// player arrives.
	switch food.OnUseAction {
	case onUseChorusTeleport:
		p.chorusTeleport(food.OnUseRange)
	case onUseSuspiciousStew:
		p.stewEffect(held)
	}
	p.feed(food.Nutrition, food.SaturationModifier)
	if r := p.entity.Region(); r != nil {
		playSound(r, p.eyeBlock(), soundEvent{name: packet.SoundEventBurp, pos: p.entity.Position(), extra: -1, entity: entityname.Player}, nil)
	}
	if !p.creative() {
		p.useHeld()
		if food.Becomes != "" {
			left := ItemStack{Name: identifier.Full(food.Becomes), Count: 1, netID: p.s.stackIDs.Add(1)}
			p.giveOrDrop(left)
		}
	}
	for _, id := range food.RemoveEffects {
		p.RemoveEffect(id)
	}
	for _, e := range food.Effects {
		if p.rng.Float32() < e.Chance {
			p.AddEffect(e.ID, e.Amplifier, e.Duration)
		}
	}
	if food.CooldownType != "" && food.CooldownTime > 0 {
		p.StartCooldown(food.CooldownType, food.CooldownTime)
	}
	p.flush()
}

// stewEffects are what a suspicious stew gives, by its aux value, which its recipe sets from the
// flower: matches BDS 1.26.70.
var stewEffects = [...]struct {
	// effect is an effect ID, always at its first level.
	effect int32
	// ticks is how long it lasts.
	ticks int32
}{
	{EffectNightVision, 100},   // poppy
	{EffectJumpBoost, 100},     // cornflower
	{EffectWeakness, 140},      // tulips
	{EffectBlindness, 140},     // azure bluet
	{EffectPoison, 220},        // lily of the valley
	{EffectSaturation, 6},      // dandelions
	{EffectSaturation, 6},      // blue orchid
	{EffectFireResistance, 60}, // allium
	{EffectRegeneration, 140},  // oxeye daisy
	{EffectWither, 140},        // wither rose
	{EffectNightVision, 100},   // torchflower
	{EffectBlindness, 140},     // open eyeblossom
	{EffectNausea, 140},        // closed eyeblossom
}

// stewEffect gives the player the effect of the suspicious stew it eats; none for a stew of an
// unknown flower.
func (p *Player) stewEffect(stew ItemStack) {
	if stew.Meta < 0 || int(stew.Meta) >= len(stewEffects) {
		return
	}
	e := stewEffects[stew.Meta]
	p.AddEffect(e.effect, 0, e.ticks)
}

// feed is BDS's eat: hunger goes up, saturation may not pass hunger, and saturation
// goes up by twice the nutrition times the modifier.
func (p *Player) feed(nutrition int32, modifier float32) {
	f := p.Food()
	f.Hunger = p.hungerTo(f.Hunger, min(f.Hunger+float32(nutrition)*p.Tuning(TuneFoodNutritionScale), p.attributes.maximum(attrHunger)), FoodEaten)
	gain := modifier * float32(nutrition) * p.Tuning(TuneFoodSaturationScale)
	f.Saturation = min(f.Saturation+gain+gain, f.Hunger)
	p.SetFood(f)
}

// FoodReason is why a player's hunger changes.
type FoodReason int

// The food reasons.
const (
	// FoodEaten is a food eaten or a slice of cake.
	FoodEaten FoodReason = iota
	// FoodBurnt is exhaustion burning a point of hunger.
	FoodBurnt
	// FoodPeaceful is the peaceful difficulty giving hunger back.
	FoodPeaceful
)

// FoodEvent fires when a player's hunger is about to change from playing: a food eaten,
// exhaustion burning it, or the peaceful difficulty giving it back. Cancelled, it stays as it
// was; Hunger, what it becomes, may be changed (it is kept within 0 and the most the player
// holds). SetFood fires none. Runs: the player's region.
type FoodEvent struct {
	Cancellable
	Player *Player
	// Was is the hunger before, Hunger what it becomes.
	Was, Hunger float32
	Reason      FoodReason
}

// OnFood listens to players' hunger changing.
func OnFood(s *Setup, fn func(e *FoodEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.foodEv, fn, p, opts...)
}

// hungerTo is what the player's hunger goes to from was for reason: to, unless a FoodEvent
// listener changes it or keeps was.
func (p *Player) hungerTo(was, to float32, reason FoodReason) float32 {
	ev := &p.s.game.foodEv
	if to == was || !ev.Has() {
		return to
	}
	e := FoodEvent{Player: p, Was: was, Hunger: to, Reason: reason}
	ev.fire(&e)
	if e.Cancelled() {
		return was
	}
	// The hunger attribute keeps it within 0 and the most the player holds.
	return e.Hunger
}

// Exhaust costs the player amount exhaustion, as running, jumping or fighting does: once it
// reaches TuneExhaustStep, that much is taken off and a point of saturation burns, or of
// hunger once there is no saturation (not on peaceful). Nothing in creative or spectator.
// Runs: the player's region.
func (p *Player) Exhaust(amount float32) {
	p.s.game.sys.Exhaust(p, amount)
	p.flush()
}
