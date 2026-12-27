package player

import (
	"image/color"
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/debug/view"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// What the tabs of the mob info view list at most, and the attributes they name.
const (
	// mobInfoInventoryMax is how many inventory entries the inventory tab lists.
	mobInfoInventoryMax = 8
	// mobInfoRiderMax is how many riders get a line and a link line.
	mobInfoRiderMax = 4
	// mobInfoMaxAttr is the value from which an attribute's maximum counts as none (BDS
	// gives movement the largest float).
	mobInfoMaxAttr = 1e30
	// mobInfoHealth, mobInfoPosition and mobInfoRotation name the lines of the general tab that
	// players and mobs both have.
	mobInfoHealth   = "Health"
	mobInfoPosition = "Pos"
	mobInfoRotation = "Rot"
)

// The lines the links tab draws.
var (
	// mobInfoTargetColour, mobInfoLeashColour and mobInfoRideColour are the links tab's
	// lines to the target, the leash holder and the ride.
	mobInfoTargetColour = color.RGBA{R: 255, G: 60, B: 60, A: 255}
	mobInfoLeashColour  = color.RGBA{R: 255, G: 255, B: 255, A: 255}
	mobInfoRideColour   = color.RGBA{R: 85, G: 255, B: 255, A: 255}
)

// mobInfoDimensions are the dimensions' names by ID.
var mobInfoDimensions = [...]string{"Overworld", "Nether", "End"}

// general is the general tab: health, position and dimension, velocity, rotation, ground,
// liquids and fire, age, breath and persistence. An entity that is not a mob shows what its
// world entity has: position, rotation and ground.
func (v *mobInfoView) general(e *world.Entity, o *Mob) {
	t := &v.text
	if o == nil {
		if p, ok := e.Owner().(*Player); ok && t.label(mobInfoHealth) {
			t.num(p.Health(), -1)
		}
		if t.label(mobInfoPosition) {
			t.vec(e.Position(), 2)
		}
		// Yaw and head yaw are wrapped to -180..180 for reading only.
		if rot := e.Rotation(); t.label(mobInfoRotation) {
			t.b = append(t.b, "yaw "...)
			t.num(direction.WrapDegrees(rot.Yaw), 1)
			t.b = append(t.b, " pitch "...)
			t.num(rot.Pitch, 1)
			t.b = append(t.b, " head "...)
			t.num(direction.WrapDegrees(rot.HeadYaw), 1)
		}
		if t.label("On ground") {
			t.yesNo(e.OnGround())
		}
		return
	}
	m := o.m
	if t.label(mobInfoHealth) {
		t.num(m.HealthValue(), -1)
		t.b = append(t.b, " / "...)
		t.num(m.MaxHealth(), -1)
	}
	if t.label(mobInfoPosition) {
		t.vec(mglVec(m.Pos()), 2)
		if d := m.Dimension(); d >= 0 && d < len(mobInfoDimensions) {
			t.b = append(t.b, mobInfoLabel+" in "+mobInfoValue...)
			t.b = append(t.b, mobInfoDimensions[d]...)
		}
	}
	if t.label("Vel") {
		t.vec(mglVec(m.Velocity()), 3)
		t.b = append(t.b, mobInfoLabel+" b/t"...)
	}
	// Yaw and head yaw are wrapped to -180..180 for reading only; the mob keeps its own.
	if pitch, yaw, head, _ := m.Rotation(); t.label(mobInfoRotation) {
		t.b = append(t.b, "yaw "...)
		t.num(direction.WrapDegrees(yaw), 1)
		t.b = append(t.b, " pitch "...)
		t.num(pitch, 1)
		t.b = append(t.b, " head "...)
		t.num(direction.WrapDegrees(head), 1)
	}
	if t.label("On ground") {
		t.yesNo(m.OnGround())
		t.b = append(t.b, mobInfoLabel+" water "...)
		t.yesNo(m.InWater())
		t.b = append(t.b, mobInfoLabel+" lava "...)
		t.yesNo(m.InLava())
	}
	if t.label("Fire") {
		if n := m.FireTicks(); n > 0 {
			t.b = append(t.b, mobInfoNo...)
			t.ticks(int64(n))
		} else {
			t.yesNo(false)
		}
	}
	if t.label("Age") {
		age, paused, ageable := m.Age()
		switch {
		case ageable && age < 0:
			t.b = append(t.b, "baby, grows in "...)
			t.ticks(-int64(age))
			if paused {
				t.b = append(t.b, mobInfoNo+" paused"...)
			}
		case m.Baby():
			t.b = append(t.b, "baby"...)
		default:
			t.b = append(t.b, "adult"...)
		}
	}
	if air, maxAir := m.Air(); t.label("Breath") {
		// Breath in ticks, the maximum with its seconds: "300 / 300 t (15.0 s)".
		t.b = strconv.AppendInt(t.b, int64(air), 10)
		t.b = append(t.b, " / "...)
		t.ticks(int64(maxAir))
	}
	if t.label("Persistent") {
		t.yesNo(m.Persistent())
	}
}

// attributes is the attributes tab: each attribute's value, its base and its range.
func (v *mobInfoView) attributes(o *Mob) {
	v.attrs = o.m.AppendAttributes(v.attrs[:0])
	for i, a := range v.attrs {
		v.attribute(a)
		if i == 0 {
			// Absorption is kept by the engine (its effect's extra health), after health.
			v.attribute(mob.AttributeInfo{Name: attribute.Absorption, Value: o.absorption, Max: mobAbsorptionMax, HasMax: true})
		}
	}
	clear(v.attrs)
}

// attribute adds one attribute's line: "Movement 0.25 base 0.25 0 .. 1", then a line per
// modifier on it.
func (v *mobInfoView) attribute(a mob.AttributeInfo) {
	t := &v.text
	if !t.label(v.title(a.Name)) {
		return
	}
	t.num(a.Value, -1)
	t.b = append(t.b, mobInfoLabel+" base "+mobInfoValue...)
	t.num(a.Base, -1)
	if a.HasMax && a.Max < mobInfoMaxAttr {
		t.b = append(t.b, mobInfoSub+" "...)
		t.num(a.Min, -1)
		t.b = append(t.b, ".."...)
		t.num(a.Max, -1)
	}
	for _, m := range a.Modifiers {
		v.modifier(m)
	}
}

// mobInfoOperations are the modifier operations' short names, by attribute.Operation.
var mobInfoOperations = [...]string{"+", "+base x", "x(1+)", "cap"}

// mobInfoOperands are the modifier operands' names, by attribute.Operand.
var mobInfoOperands = [...]string{"min", "max", "value"}

// modifier adds a modifier's line under its attribute: "  Sprinting speed boost x(1+) 0.3
// value", its name, or its UUID when it has none.
func (v *mobInfoView) modifier(m attribute.Modifier) {
	t := &v.text
	if !t.line() {
		return
	}
	t.b = append(t.b, mobInfoSub+"  "...)
	if m.Name != "" {
		t.b = append(t.b, m.Name...)
	} else {
		t.b = append(t.b, m.ID.String()...)
	}
	t.b = append(t.b, ' ')
	if int(m.Operation) < len(mobInfoOperations) {
		t.b = append(t.b, mobInfoOperations[m.Operation]...)
	}
	t.b = append(t.b, ' ')
	t.b = append(t.b, mobInfoValue...)
	t.num(m.Amount, -1)
	if int(m.Operand) < len(mobInfoOperands) {
		t.b = append(t.b, mobInfoSub+" "...)
		t.b = append(t.b, mobInfoOperands[m.Operand]...)
	}
}

// effects is the effects tab: each effect's name, amplifier, time left and whether it is
// ambient; harmful ones in red.
func (v *mobInfoView) effects(o *Mob) {
	t := &v.text
	list := *o.m.Effects()
	if len(list) == 0 {
		if t.line() {
			t.b = append(t.b, mobInfoValue+"no effects"...)
		}
		return
	}
	defs := o.s.game.effects.Get()
	for i := range list {
		e := &list[i]
		if !t.line() {
			continue
		}
		def := defs[e.ID]
		if def != nil && def.Harmful {
			t.b = append(t.b, mobInfoNo...)
		} else {
			t.b = append(t.b, mobInfoYes...)
		}
		if def != nil {
			t.b = append(t.b, v.title(def.Name)...)
		} else {
			t.b = append(t.b, "Effect "...)
			t.b = strconv.AppendInt(t.b, int64(e.ID), 10)
		}
		t.b = append(t.b, mobInfoLabel+" amp "+mobInfoValue...)
		t.b = strconv.AppendInt(t.b, int64(e.Amplifier), 10)
		t.b = append(t.b, ' ')
		if e.Duration == effect.Infinite {
			t.b = append(t.b, "infinite"...)
		} else {
			t.ticks(int64(e.Duration))
		}
		if e.Ambient {
			t.b = append(t.b, mobInfoSub+" ambient"...)
		}
	}
}

// flagList is the flags tab: the names of the actor flags the mob has set, packed onto lines.
func (v *mobInfoView) flagList(o *Mob) {
	f := o.m.Flags()
	v.flags = v.flags[:0]
	for n, name := range view.ActorFlagNames {
		if name != "" && f.Has(n) {
			v.flags = append(v.flags, name)
		}
	}
	v.text.words(v.flags, mobInfoYes)
	clear(v.flags)
}

// links is the links tab: target, leash holder, ride and riders, owner, home and POIs, and
// lines from the mob's centre to the ones in the region.
func (v *mobInfoView) links(o *Mob, centre mgl32.Vec3) {
	t := &v.text
	m := o.m
	v.all = v.r.AppendEntities(v.all[:0])
	n := 0
	n += v.link("Target", mobInfoNo, m.Target(), centre, view.Key{Tag: mobInfoTagTarget}, mobInfoTargetColour)
	n += v.link("Leash holder", mobInfoValue, m.LeashHolder(), centre, view.Key{Tag: mobInfoTagLeash}, mobInfoLeashColour)
	n += v.link("Riding", mobInfoHead, m.Vehicle(), centre, view.Key{Tag: mobInfoTagRide}, mobInfoRideColour)
	for i, id := range m.Riders() {
		if i == mobInfoRiderMax {
			break
		}
		n += v.link("Rider", mobInfoHead, id, centre, view.Key{Tag: mobInfoTagRide, X: int32(i + 1)}, mobInfoRideColour) //nolint:gosec // at most mobInfoRiderMax
	}
	if m.Flag(protocol.EntityDataFlagTamed) || m.Owner() != behavior.NoID {
		n += v.link("Owner", mobInfoYes, m.Owner(), centre, view.Key{}, color.RGBA{})
	}
	if p, dim, ok := m.HomeAt(); ok && t.label("Home") {
		n++
		t.b = strconv.AppendInt(t.b, int64(p.X), 10)
		t.b = append(t.b, ", "...)
		t.b = strconv.AppendInt(t.b, int64(p.Y), 10)
		t.b = append(t.b, ", "...)
		t.b = strconv.AppendInt(t.b, int64(p.Z), 10)
		if dim >= 0 && dim < len(mobInfoDimensions) {
			t.b = append(t.b, mobInfoLabel+" in "+mobInfoValue...)
			t.b = append(t.b, mobInfoDimensions[dim]...)
		}
	}
	for kind, name := range [...]string{behavior.POIBed: "Bed", behavior.POIMeetingArea: "Meeting area", behavior.POIJobSite: "Job site"} {
		if poi, ok := m.POI(behavior.POIKind(kind)); ok && t.label(name) { //nolint:gosec // three kinds
			n++
			t.b = strconv.AppendInt(t.b, int64(poi.Pos.X), 10)
			t.b = append(t.b, ", "...)
			t.b = strconv.AppendInt(t.b, int64(poi.Pos.Y), 10)
			t.b = append(t.b, ", "...)
			t.b = strconv.AppendInt(t.b, int64(poi.Pos.Z), 10)
		}
	}
	if n == 0 && t.line() {
		t.b = append(t.b, mobInfoValue+"no links"...)
	}
}

// link adds one link's line, "Target Zombie #12 4.20 m", and, with a line colour (alpha
// above 0) and the other entity in the region, a line from centre to its box's centre. It
// reports 1 for a link, 0 for none (NoID).
func (v *mobInfoView) link(name, colour string, id behavior.ID, centre mgl32.Vec3, key view.Key, c color.RGBA) int {
	if id == behavior.NoID {
		return 0
	}
	t := &v.text
	var other *world.Entity
	for _, e := range v.all {
		if behavior.ID(e.UniqueID()) == id {
			other = e
			break
		}
	}
	if !t.line() {
		return 1
	}
	t.b = append(t.b, colour...)
	t.b = append(t.b, name...)
	t.b = append(t.b, ' ')
	t.b = append(t.b, mobInfoValue...)
	if other == nil {
		t.b = append(t.b, '#')
		t.b = strconv.AppendInt(t.b, int64(id), 10)
		t.b = append(t.b, mobInfoSub+" not in this region"...)
		return 1
	}
	v.appendName(other)
	t.b = append(t.b, mobInfoLabel+" #"...)
	t.b = strconv.AppendInt(t.b, int64(id), 10)
	to := other.Position()
	if lo, hi, _, _, ok := hitboxOf(other); ok {
		to = lo.Add(hi).Mul(0.5)
	}
	t.b = append(t.b, ' ')
	t.b = append(t.b, mobInfoValue...)
	t.num(to.Sub(centre).Len(), 2)
	t.b = append(t.b, " m"...)
	if c.A > 0 {
		v.things = v.Add(key, view.Shape{Kind: protocol.PrimitiveShapeLine, At: centre, Size: to, Colour: c}, v.at, v.things)
	}
	return 1
}

// components is the components tab: the component group stack (each add and remove after
// the base components, in order), the properties' values, then the variant, mark variant and
// skin ID.
func (v *mobInfoView) components(o *Mob) {
	t := &v.text
	m := o.m
	v.stack = m.AppendStack(v.stack[:0])
	if t.line() {
		t.b = append(t.b, mobInfoSub+"Groups"...)
	}
	for _, g := range v.stack {
		if !t.line() {
			continue
		}
		// The stack lists each add and remove in order, as BDS saves it: a removed
		// group is shown in red.
		if g.Added {
			t.b = append(t.b, mobInfoYes+"  + "...)
		} else {
			t.b = append(t.b, mobInfoNo+"  - "...)
		}
		t.b = append(t.b, g.Group...)
	}
	if len(v.stack) == 0 && t.line() {
		t.b = append(t.b, mobInfoValue+"  none"...)
	}
	clear(v.stack)
	props, values := m.Properties()
	if len(props) > 0 && t.line() {
		t.b = append(t.b, mobInfoSub+"Properties"...)
	}
	for i, p := range props {
		if !t.line() {
			continue
		}
		t.b = append(t.b, mobInfoLabel+"  "...)
		t.b = append(t.b, p.Name...)
		t.b = append(t.b, mobInfoValue+" "...)
		if i >= len(values) {
			t.b = append(t.b, "unset"...)
			continue
		}
		val := values[i]
		switch {
		case val.IsString:
			t.b = append(t.b, val.String...)
		case p.Type == definition.PropertyBool:
			t.b = strconv.AppendBool(t.b, val.Number != 0)
		default:
			t.num(val.Number, -1)
		}
	}
	if t.label("Variant") {
		t.b = strconv.AppendInt(t.b, int64(m.Variant()), 10)
		t.b = append(t.b, mobInfoLabel+" mark "+mobInfoValue...)
		t.b = strconv.AppendInt(t.b, int64(m.MarkVariant()), 10)
		t.b = append(t.b, mobInfoLabel+" skin "+mobInfoValue...)
		t.b = strconv.AppendInt(t.b, int64(m.SkinID()), 10)
	}
}

// mobInfoSlots are the equipment tab's slots and their names.
var mobInfoSlots = [...]struct {
	// slot is the mob's equipment slot (mob.Equip*); name what the tab calls it.
	slot int
	name string
}{
	{mob.EquipHead, "Head"}, {mob.EquipChest, "Chest"}, {mob.EquipLegs, "Legs"}, {mob.EquipFeet, "Feet"},
	{mob.EquipBody, "Body"}, {mob.EquipMainhand, "Main hand"}, {mob.EquipOffhand, "Offhand"},
}

// equipment is the equipment tab: each armour and hand slot's item and count.
func (v *mobInfoView) equipment(o *Mob) {
	for _, s := range mobInfoSlots {
		v.item(s.name, o.m.Equipment(s.slot))
	}
}

// item adds one item's line: "Head Iron Helmet x1", or "empty".
func (v *mobInfoView) item(name string, it behavior.Item) {
	if v.text.label(name) {
		v.itemText(it)
	}
}

// itemText appends an item's clean name and count, or "empty".
func (v *mobInfoView) itemText(it behavior.Item) {
	t := &v.text
	if it.Empty() {
		t.b = append(t.b, mobInfoSub+mobInfoEmpty...)
		return
	}
	t.b = append(t.b, v.title(it.Name)...)
	t.b = append(t.b, mobInfoLabel+" x"+mobInfoValue...)
	t.b = strconv.AppendInt(t.b, int64(it.Count), 10)
}

// inventory is the inventory tab: the minecraft:inventory container's size and how many
// slots hold something, then up to mobInfoInventoryMax of them.
func (v *mobInfoView) inventory(o *Mob) {
	t := &v.text
	slots := o.m.Inventory()
	if slots == nil {
		if t.line() {
			t.b = append(t.b, mobInfoValue+"no inventory"...)
		}
		return
	}
	used := 0
	for _, it := range slots {
		if !it.Empty() {
			used++
		}
	}
	if t.label("Slots") {
		t.b = strconv.AppendInt(t.b, int64(len(slots)), 10)
		t.b = append(t.b, mobInfoLabel+" used "+mobInfoValue...)
		t.b = strconv.AppendInt(t.b, int64(used), 10)
	}
	shown := 0
	for i, it := range slots {
		if it.Empty() {
			continue
		}
		if shown == mobInfoInventoryMax {
			t.over += used - shown
			break
		}
		shown++
		if t.line() {
			t.b = append(t.b, mobInfoLabel+"#"...)
			t.b = strconv.AppendInt(t.b, int64(i), 10)
			t.b = append(t.b, ' ')
			t.b = append(t.b, mobInfoValue...)
			v.itemText(it)
		}
	}
}

// playerAttributes is the attributes tab for a player: every attribute BDS sends a player, in
// its order, with the value, base and range the player's own logic uses (the range's top
// with what effects add, such as Health Boost). Luck is among them.
func (v *mobInfoView) playerAttributes(p *Player) {
	for i := range playerAttributes {
		a := &p.attributes[i]
		v.attribute(mob.AttributeInfo{Name: a.Name(), Value: a.Value(), Base: a.Base(), Min: a.Min(), Max: a.Max(), HasMax: true, Modifiers: a.Modifiers()})
	}
}
