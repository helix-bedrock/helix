package player

import (
	"image/color"
	"strconv"

	"github.com/helix-bedrock/entity/attribute"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Mob info view (the "mobinfo" debug view, debug_view.go, on a debug shape set): the mob or
// entity the player looks at within range gets a text panel just above its head, the first
// section of the entity's merged label (debug_labels.go; the goal text of the paths view goes
// under it in the same label), raised by half its height so it never sits inside the mob. The look
// (lookAt, debug_lookray.go) stops at the first block whose real collision boxes it meets, so a mob
// behind a wall is not picked but one seen over a slab or fence is. The
// panel shows one tab of the entity's live server state, the same values its logic uses:
// general, attributes, effects, flags, links, components, equipment, inventory or boxes
// (MobInfoTabs; /debug tab <name> or the view's page in the debug menu picks one).
// A player shows general, attributes (all of its attributes, luck included) and boxes. When
// the look meets a block with a block entity first, that block gets the panel instead: an
// item frame's item, rotation, drop chance, glow and facing, any other block's name,
// position and block entity ID.
// The links tab also draws lines to the target (red), the leash holder (white) and the ride
// (aqua); the boxes tab draws the box and its eye height as the hitbox view does. The text
// is rebuilt into a reused buffer each refresh and made a string only when it reads
// differently, and a player with the view off costs nothing.

const (
	// mobInfoLines is how many lines a tab shows under its header at most; the rest are
	// counted in a last "+N more" line.
	mobInfoLines = 12
	// mobInfoScale is the panel's text size, of the client's default.
	mobInfoScale = 0.6
	// mobInfoLineWidth is how many bytes of flag names one line of the flags tab holds
	// before the next starts.
	mobInfoLineWidth = 40
	// mobInfoInventoryMax is how many inventory entries the inventory tab lists.
	mobInfoInventoryMax = 8
	// mobInfoRiderMax is how many riders get a line and a link line.
	mobInfoRiderMax = 4
	// mobInfoMaxAttr is the value from which an attribute's maximum counts as none (BDS
	// gives movement the largest float).
	mobInfoMaxAttr = 1e30
	// mobInfoLabel, mobInfoValue, mobInfoYes, mobInfoNo, mobInfoHead and mobInfoSub are the §
	// colour codes of a line's label (yellow), its value (white), a yes or good thing
	// (green), a no or bad thing (red), the header (aqua) and a sub-heading (gold): all
	// bright, since grey is hard to read against the sky and the ground.
	mobInfoLabel = "§e"
	mobInfoValue = "§f"
	mobInfoYes   = "§a"
	mobInfoNo    = "§c"
	mobInfoHead  = "§b"
	mobInfoSub   = "§6"
)

// Words of the panel that more than one of its tabs or kinds of entity shows.
const (
	// mobInfoHealth, mobInfoPosition and mobInfoRotation name the lines of the general tab that
	// players and mobs both have.
	mobInfoHealth   = "Health"
	mobInfoPosition = "Pos"
	mobInfoRotation = "Rot"
	// mobInfoEmpty is what a slot or frame without an item shows.
	mobInfoEmpty = "empty"
)

// Shape tags of the mob info view (debugKey.tag).
const (
	// mobInfoTagBox is the boxes tab's box. The text panel is a section of the entity's or
	// block's merged label (debug_labels.go), not a shape of its own.
	mobInfoTagBox uint8 = iota + 1
	// mobInfoTagEye is the boxes tab's eye height line.
	mobInfoTagEye
	// mobInfoTagTarget is the links tab's line to the target.
	mobInfoTagTarget
	// mobInfoTagLeash is the links tab's line to the leash holder.
	mobInfoTagLeash
	// mobInfoTagRide is a links tab's line to the vehicle (x 0) or a rider (x 1 on).
	mobInfoTagRide
)

var (
	// mobInfoTargetColour, mobInfoLeashColour and mobInfoRideColour are the links tab's
	// lines to the target, the leash holder and the ride.
	mobInfoTargetColour = color.RGBA{R: 255, G: 60, B: 60, A: 255}
	mobInfoLeashColour  = color.RGBA{R: 255, G: 255, B: 255, A: 255}
	mobInfoRideColour   = color.RGBA{R: 85, G: 255, B: 255, A: 255}
)

// mobInfoTab is one tab of the mob info panel.
type mobInfoTab uint8

// The mob info tabs, in MobInfoTabs' order.
const (
	// mobInfoGeneral is type, name, ID, health, position, motion, rotation, state, age,
	// breath and persistence.
	mobInfoGeneral mobInfoTab = iota
	// mobInfoAttributes is every attribute with its value, base and range.
	mobInfoAttributes
	// mobInfoEffects is every effect with amplifier, time left and ambient.
	mobInfoEffects
	// mobInfoFlags is the actor flags that are set.
	mobInfoFlags
	// mobInfoLinks is target, leash holder, ride, owner, home and POIs, with lines.
	mobInfoLinks
	// mobInfoComponents is the component groups, properties and variants.
	mobInfoComponents
	// mobInfoEquipment is the armour and hand slots.
	mobInfoEquipment
	// mobInfoInventory is the minecraft:inventory container.
	mobInfoInventory
	// mobInfoBoxes is the collision box, scale and eye height, with the box drawn.
	mobInfoBoxes
	// mobInfoTabCount is how many tabs there are.
	mobInfoTabCount
)

// mobInfoTabNames are the tabs' names, by mobInfoTab.
var mobInfoTabNames = [mobInfoTabCount]string{"general", "attributes", "effects", "flags", "links", "components", "equipment", "inventory", "boxes"}

// MobInfoTabs lists the mob info view's tabs, in the order the debug menu shows them; the
// first is the default. Runs: anywhere.
func MobInfoTabs() []string { return append([]string(nil), mobInfoTabNames[:]...) }

// mobInfoTabNamed is the tab with the name, false for none.
func mobInfoTabNamed(name string) (mobInfoTab, bool) {
	for i, n := range mobInfoTabNames {
		if n == name {
			return mobInfoTab(i), true //nolint:gosec // fewer than 256 tabs
		}
	}
	return 0, false
}

// SetMobInfoTab picks the tab the mob info view shows, by name (MobInfoTabs); false for an
// unknown one. The view shows it on its next tick. Runs: the player's region.
func (p *Player) SetMobInfoTab(name string) bool {
	tab, ok := mobInfoTabNamed(name)
	if !ok {
		return false
	}
	m := p.debugManager()
	m.mobInfo.tab = tab
	if s := m.slot(mobInfoName); s != nil {
		s.due = 0
	}
	return true
}

// MobInfoTab is the name of the tab the mob info view shows. Runs: the player's region.
func (p *Player) MobInfoTab() string {
	if p.debug == nil {
		return mobInfoTabNames[mobInfoGeneral]
	}
	return mobInfoTabNames[p.debug.mobInfo.tab]
}

// mobInfoName is the mob info view's name in DebugViews.
const mobInfoName = "mobinfo"

// mobInfoText is a panel's text being built: a reused buffer and its line count.
type mobInfoText struct {
	// b is the text, with § colour codes and '\n' between lines.
	b []byte
	// lines is how many lines b has, the header included; over how many did not fit.
	lines, over int
}

// reset starts an empty text, keeping the buffer.
func (t *mobInfoText) reset() { t.b, t.lines, t.over = t.b[:0], 0, 0 }

// line starts a new line and reports true, or counts it in over and reports false when the
// header and mobInfoLines lines are already there.
func (t *mobInfoText) line() bool {
	if t.lines > mobInfoLines {
		t.over++
		return false
	}
	if t.lines > 0 {
		t.b = append(t.b, '\n')
	}
	t.lines++
	return true
}

// finish adds the "+N more" line when lines did not fit.
func (t *mobInfoText) finish() {
	if t.over == 0 {
		return
	}
	t.b = append(t.b, '\n')
	t.b = append(t.b, mobInfoSub+"+"...)
	t.b = strconv.AppendInt(t.b, int64(t.over), 10)
	t.b = append(t.b, " more"...)
	t.lines++
}

// label starts a line with a label, false when it does not fit.
func (t *mobInfoText) label(name string) bool {
	if !t.line() {
		return false
	}
	t.b = append(t.b, mobInfoLabel...)
	t.b = append(t.b, name...)
	t.b = append(t.b, ' ')
	t.b = append(t.b, mobInfoValue...)
	return true
}

// num appends a number with prec decimals (-1 for the fewest that read back the same).
func (t *mobInfoText) num(v float32, prec int) {
	t.b = strconv.AppendFloat(t.b, float64(v), 'f', prec, 32)
}

// vec appends a vector with prec decimals, its parts split by ", ".
func (t *mobInfoText) vec(v mgl32.Vec3, prec int) {
	for i := range 3 {
		if i > 0 {
			t.b = append(t.b, ", "...)
		}
		t.num(v[i], prec)
	}
}

// yesNo appends yes in green or no in red.
func (t *mobInfoText) yesNo(on bool) {
	if on {
		t.b = append(t.b, mobInfoYes+"yes"...)
	} else {
		t.b = append(t.b, mobInfoNo+"no"...)
	}
}

// ticks appends a tick count with its seconds: "600 t (30.0 s)".
func (t *mobInfoText) ticks(n int64) {
	t.b = strconv.AppendInt(t.b, n, 10)
	t.b = append(t.b, " t ("...)
	t.b = strconv.AppendInt(t.b, n/20, 10)
	t.b = append(t.b, '.')
	t.b = strconv.AppendInt(t.b, (n%20)/2, 10)
	t.b = append(t.b, " s)"...)
}

// words packs names onto lines of at most mobInfoLineWidth bytes, split by ", ", each line
// in colour; "none" when there are none. Names past the last line are counted one by one in
// over.
func (t *mobInfoText) words(names []string, colour string) {
	if len(names) == 0 {
		if t.line() {
			t.b = append(t.b, mobInfoValue+"none"...)
		}
		return
	}
	width := mobInfoLineWidth
	for _, n := range names {
		if t.over > 0 {
			// Past the last line: the rest are only counted.
			t.over++
			continue
		}
		if width+len(n)+2 > mobInfoLineWidth {
			if !t.line() {
				continue
			}
			t.b = append(t.b, colour...)
			width = 0
		} else {
			t.b = append(t.b, ", "...)
			width += 2
		}
		t.b = append(t.b, n...)
		width += len(n)
	}
}

// mobInfoView is the mob info debug view of one player.
type mobInfoView struct {
	debugShapeSet
	// tab is the tab shown, mobInfoGeneral until picked.
	tab mobInfoTab
	// r is the refresh's region, nil between refreshes.
	r *world.Region
	// at is the player's position, for the shapes' distances.
	at mgl32.Vec3
	// text is the panel's text, reused.
	text mobInfoText
	// near is the entities near the look (lookAt's buffer), all the region's entities for
	// the links tab; attrs and flags are reused for the tabs' lists.
	near, all []*world.Entity
	attrs     []mob.AttributeInfo
	flags     []string
	// stack is the components tab's group stack, reused.
	stack []definition.StackEntry
	// beID, bePos and beBlock cache the block panel's block entity ID for the block at bePos
	// with runtime ID beBlock: the ID is read from the block entity's save once per block
	// looked at, not on every refresh.
	beID    string
	bePos   cube.Pos
	beBlock uint32
	// things is the gather's list being filled.
	things []debugThing
	// m is the view's manager, set by gather, whose labels take the panel's text.
	m *debugViews
	// titles caches clean names ("Iron Helmet") by identifier ("minecraft:iron_helmet").
	titles map[string]string
}

// gather finds what the player looks at within radius blocks (lookAt: the first entity in
// front of the first block that blocks the look, else that block) and wants its panel and the
// tab's shapes. An item frame or another block with a block entity gets a block panel
// (blockPanel) whatever the tab.
func (v *mobInfoView) gather(m *debugViews, r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing {
	v.reset()
	v.m = m
	var hit lookHit
	hit, v.near = m.p.lookAt(r, radius, v.near)
	if hit.isBlock {
		return v.blockGather(m.p.s, r, at, hit, dst)
	}
	e := hit.entity
	if e == nil {
		return dst
	}
	lo, hi, _, _, ok := hitboxOf(e)
	if !ok {
		return dst
	}
	v.r, v.at, v.things = r, at, dst
	v.text.reset()
	o, _ := e.Owner().(*Mob)
	if o != nil && (o.gone || o.m == nil) {
		o = nil
	}
	v.header(e, o)
	centre := lo.Add(hi).Mul(0.5)
	pl, _ := e.Owner().(*Player)
	switch {
	case v.tab == mobInfoBoxes:
		v.boxes(o, lo, hi)
	case v.tab == mobInfoGeneral:
		v.general(e, o)
	case v.tab == mobInfoAttributes && pl != nil:
		v.playerAttributes(pl)
	case o == nil:
		if v.text.line() {
			v.text.b = append(v.text.b, mobInfoValue+"not a mob: only general and boxes"...)
			if pl != nil {
				v.text.b = append(v.text.b, ", attributes"...)
			}
		}
	case v.tab == mobInfoAttributes:
		v.attributes(o)
	case v.tab == mobInfoEffects:
		v.effects(o)
	case v.tab == mobInfoFlags:
		v.flagList(o)
	case v.tab == mobInfoLinks:
		v.links(o, centre)
	case v.tab == mobInfoComponents:
		v.components(o)
	case v.tab == mobInfoEquipment:
		v.equipment(o)
	case v.tab == mobInfoInventory:
		v.inventory(o)
	}
	v.text.finish()
	v.panel(debugEntityLabel(e), debugSecMobInfo, mgl32.Vec3{centre[0], hi[1], centre[2]})
	dst, v.things, v.r = v.things, nil, nil
	clear(v.all)
	v.all = v.all[:0]
	return dst
}

// rayBoxDistance reports how far along dir (a unit vector) from from the ray first meets the box
// lo-hi, and whether it does so within reach.
func rayBoxDistance(from, dir, lo, hi mgl32.Vec3, reach float32) (float32, bool) {
	near, far := float32(0), reach
	for i := range 3 {
		if dir[i] == 0 {
			if from[i] < lo[i] || from[i] > hi[i] {
				return 0, false
			}
			continue
		}
		t1, t2 := (lo[i]-from[i])/dir[i], (hi[i]-from[i])/dir[i]
		if t1 > t2 {
			t1, t2 = t2, t1
		}
		near, far = max(near, t1), min(far, t2)
		if near > far {
			return 0, false
		}
	}
	return near, true
}

// panel sets the panel's text as section sec of the merged label on key (debug_labels.go):
// over an entity, whose box's top middle is base, the label's bottom line stays
// pathTextAbove over the head, with the goal text under the panel.
func (v *mobInfoView) panel(key debugLabelKey, sec debugSection, base mgl32.Vec3) {
	v.m.labels.set(key, sec, v.text.b, v.text.lines, mobInfoScale, base, v.m.tick)
}

// title is the clean name of an identifier, "Iron Helmet" for "minecraft:iron_helmet",
// worked out once for each.
func (v *mobInfoView) title(id string) string {
	if v.titles == nil {
		v.titles = map[string]string{}
	}
	t, ok := v.titles[id]
	if !ok {
		t = goalTitle(id)
		v.titles[id] = t
	}
	return t
}

// header is the first line: the entity's type, name tag and unique ID.
func (v *mobInfoView) header(e *world.Entity, o *Mob) {
	t := &v.text
	t.line()
	t.b = append(t.b, mobInfoHead...)
	v.appendName(e)
	if o != nil {
		if tag := o.m.NameTag(); tag != "" {
			t.b = append(t.b, mobInfoValue+" \""...)
			t.b = append(t.b, tag...)
			t.b = append(t.b, '"')
		}
	}
	t.b = append(t.b, mobInfoLabel+" #"...)
	t.b = strconv.AppendInt(t.b, e.UniqueID(), 10)
	t.b = append(t.b, mobInfoSub+" ["...)
	t.b = append(t.b, mobInfoTabNames[v.tab]...)
	t.b = append(t.b, ']')
}

// appendName appends the entity's clean type name: a player's name, "Item" with an item
// entity's item, "Entity" for a kind the view does not know.
func (v *mobInfoView) appendName(e *world.Entity) {
	t := &v.text
	switch o := e.Owner().(type) {
	case *Player:
		t.b = append(t.b, "Player "...)
		t.b = append(t.b, o.Name()...)
	case *ItemActor:
		t.b = append(t.b, "Item "...)
		t.b = append(t.b, v.title(o.Stack().Name)...)
	default:
		if id := entityTypeID(o); id != "" {
			t.b = append(t.b, v.title(id)...)
		} else {
			t.b = append(t.b, "Entity"...)
		}
	}
}

// entityTypeID is the entity type identifier of an entity's owner, "" for a kind not listed.
func entityTypeID(owner any) string {
	switch o := owner.(type) {
	case *Mob:
		return o.m.Type()
	case *Projectile:
		return o.spec.ID
	case *Minecart:
		return o.spec.id
	case *Boat:
		return o.id()
	case *FallingBlock:
		return fallingBlockID
	case *PrimedTNT:
		return nameTNT
	case *XPOrb:
		return entityname.XpOrb
	case *FishingHook:
		return entityname.FishingHook
	case *LeashKnot:
		return leashKnotID
	case *EndCrystal:
		return entityname.EnderCrystal
	case *AreaEffectCloud:
		return entityname.AreaEffectCloud
	case *FireworkRocket:
		return entityname.FireworksRocket
	case *EvokerFang:
		return nameEvokerFang
	case *EnderEye:
		return entityname.EyeOfEnderSignal
	case *LightningBolt:
		return entityname.LightningBolt
	case *Cushion:
		return entityname.Cushion
	}
	return ""
}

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
	for n, name := range mobInfoFlagNames {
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
	n += v.link("Target", mobInfoNo, m.Target(), centre, debugKey{tag: mobInfoTagTarget}, mobInfoTargetColour)
	n += v.link("Leash holder", mobInfoValue, m.LeashHolder(), centre, debugKey{tag: mobInfoTagLeash}, mobInfoLeashColour)
	n += v.link("Riding", mobInfoHead, m.Vehicle(), centre, debugKey{tag: mobInfoTagRide}, mobInfoRideColour)
	for i, id := range m.Riders() {
		if i == mobInfoRiderMax {
			break
		}
		n += v.link("Rider", mobInfoHead, id, centre, debugKey{tag: mobInfoTagRide, x: int32(i + 1)}, mobInfoRideColour) //nolint:gosec // at most mobInfoRiderMax
	}
	if m.Flag(protocol.EntityDataFlagTamed) || m.Owner() != behavior.NoID {
		n += v.link("Owner", mobInfoYes, m.Owner(), centre, debugKey{}, color.RGBA{})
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
func (v *mobInfoView) link(name, colour string, id behavior.ID, centre mgl32.Vec3, key debugKey, c color.RGBA) int {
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
		v.things = v.add(key, debugShape{kind: protocol.PrimitiveShapeLine, at: centre, size: to, colour: c}, v.at, v.things)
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

// boxes is the boxes tab: the collision box's size and corners, the scale and the eye
// height, with the box and an eye height line drawn as the hitbox view does.
func (v *mobInfoView) boxes(o *Mob, lo, hi mgl32.Vec3) {
	t := &v.text
	size, mid := hi.Sub(lo), lo.Add(hi).Mul(0.5)
	var eye float32
	if o != nil {
		w, h := o.m.Size()
		if t.label("Collision") {
			t.num(w, 2)
			t.b = append(t.b, mobInfoLabel+" wide, "+mobInfoValue...)
			t.num(h, 2)
			t.b = append(t.b, mobInfoLabel+" high"...)
		}
		if t.label("Scale") {
			t.num(o.m.Scale(), 2)
		}
		eye = o.m.Eyes().Y
		if t.label("Eye height") {
			t.num(eye-o.m.Pos().Y, 3)
		}
	} else if t.label("Box") {
		t.num(size[0], 2)
		t.b = append(t.b, " x "...)
		t.num(size[1], 2)
		t.b = append(t.b, " x "...)
		t.num(size[2], 2)
	}
	if t.label("Min") {
		t.vec(lo, 2)
	}
	if t.label("Max") {
		t.vec(hi, 2)
	}
	v.things = v.add(debugKey{tag: mobInfoTagBox}, debugShape{kind: protocol.PrimitiveShapeBox, at: mid, size: size, colour: hitboxColour}, v.at, v.things)
	if o != nil {
		// Only a mob's eye height comes from its data; other entities have none to show.
		v.things = v.add(debugKey{tag: mobInfoTagEye}, debugShape{kind: protocol.PrimitiveShapeBox, at: mgl32.Vec3{mid[0], eye, mid[2]}, size: mgl32.Vec3{size[0], 0, size[2]}, colour: hitboxEyeColour}, v.at, v.things)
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

// blockGather wants the block panel over the block hit: what its block entity holds now, read
// from the server's block entity.
func (v *mobInfoView) blockGather(s *Host, r *world.Region, at mgl32.Vec3, hit lookHit, dst []debugThing) []debugThing {
	be, ok := r.BlockEntity(hit.pos)
	if !ok {
		return dst
	}
	v.at, v.things = at, dst
	v.text.reset()
	blocks := s.reg.Blocks
	name := blocks.Name(hit.block)
	t := &v.text
	t.line()
	t.b = append(t.b, mobInfoHead...)
	t.b = append(t.b, v.title(name)...)
	t.b = append(t.b, mobInfoLabel+" at "+mobInfoValue...)
	t.b = strconv.AppendInt(t.b, int64(hit.pos[0]), 10)
	t.b = append(t.b, ", "...)
	t.b = strconv.AppendInt(t.b, int64(hit.pos[1]), 10)
	t.b = append(t.b, ", "...)
	t.b = strconv.AppendInt(t.b, int64(hit.pos[2]), 10)
	if f, ok := be.(*ItemFrame); ok {
		v.frame(f, blocks.States(hit.block))
	} else if t.label("Block entity") {
		t.b = append(t.b, v.blockEntityID(be, hit)...)
	}
	t.finish()
	v.panel(debugBlockLabel(hit.pos), debugSecMobInfoBlock, mgl32.Vec3{})
	dst, v.things = v.things, nil
	return dst
}

// frame adds an item frame's lines: its item, the item's rotation step (0 to 7, each 45
// degrees), the drop chance, whether it is a glow frame and the way it faces (its block's
// facing_direction).
func (v *mobInfoView) frame(f *ItemFrame, states map[string]any) {
	t := &v.text
	if t.label("Item") {
		if f.item.Empty() {
			t.b = append(t.b, mobInfoSub+mobInfoEmpty...)
		} else {
			t.b = append(t.b, v.title(f.item.Name)...)
			t.b = append(t.b, mobInfoLabel+" x"+mobInfoValue...)
			t.b = strconv.AppendInt(t.b, int64(f.item.Count), 10)
		}
	}
	if t.label("Rotation") {
		t.b = strconv.AppendInt(t.b, int64(f.rotation/frameRotationStep), 10)
		t.b = append(t.b, mobInfoLabel+" of 7, "+mobInfoValue...)
		t.num(f.rotation, 0)
		t.b = append(t.b, " deg"...)
	}
	if t.label("Drop chance") {
		t.num(f.dropChance, -1)
	}
	if t.label("Glow") {
		t.yesNo(f.glow)
	}
	if t.label("Facing") {
		if face, ok := states[statename.FacingDirection].(int32); ok && cube.Face(face) >= cube.FaceDown && cube.Face(face) <= cube.FaceEast {
			t.b = append(t.b, cube.Face(face).String()...)
		} else {
			t.b = append(t.b, mobInfoNo+"unknown"...)
		}
	}
}

// blockEntityID is the ID a block entity saves under ("Chest", "Sign"...), read from its save
// once per block looked at and kept in beID; "" for a save without one.
func (v *mobInfoView) blockEntityID(be world.BlockEntity, hit lookHit) string {
	if v.beID != "" && v.bePos == hit.pos && v.beBlock == hit.block {
		return v.beID
	}
	id, _ := be.SaveData(hit.pos)[nbtkey.ID].(string)
	v.beID, v.bePos, v.beBlock = id, hit.pos, hit.block
	return id
}
