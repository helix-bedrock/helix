package player

import (
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob"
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
	// mobInfoScale is the panel's text size, of the client's default.
	mobInfoScale = 0.6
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

// mobInfoView is the mob info debug view of one player.
type mobInfoView struct {
	debugShapeSet
	// p is the player who looks.
	p *Player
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
	hit, v.near = v.p.lookAt(r, radius, v.near)
	if hit.isBlock {
		return v.blockGather(v.p.s, r, at, hit, dst)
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
