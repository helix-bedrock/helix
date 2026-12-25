package player

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/nbtkey"
)

// mobField is one value of a mob's save. A new one is an entry of mobFields, which every mob has,
// or of mobTypeFields.
type mobField struct {
	// key is BDS's name of the value.
	key string
	// save is the value as BDS writes it; nil leaves the key out.
	save func(o *Mob) any
	// load puts the saved value back, before the mob's first tick; v is nil when the save has no
	// such key. A field without it is written only: the mob works the value out by itself.
	load func(o *Mob, v any)
}

// The keys of the values every mob saves.
const (
	mobKeyFire         = "Fire"
	mobKeySurface      = "Surface"
	mobKeyNaturalSpawn = "NaturalSpawn"
	mobKeyDead         = "Dead"
	// mobKeyOwner is the owner's unique ID, -1 for none (BDS's invalid ID, as NoID).
	mobKeyOwner  = "OwnerNew"
	mobKeyTarget = "TargetID"
	// mobKeyColor2 is the second colour, a tropical fish's pattern.
	mobKeyColor2 = "Color2"
	// mobKeyStrength and mobKeyStrengthMax are a llama's strength, its chest's columns.
	mobKeyStrength    = "Strength"
	mobKeyStrengthMax = "StrengthMax"
	mobKeySkinID      = "SkinID"
)

// The keys only some types save.
const (
	// mobKeyHorns is how many horns a goat has left.
	mobKeyHorns = "GoatHornCount"
	// mobKeyBat is 1 while a bat hangs.
	mobKeyBat = "BatFlags"
	// mobKeySpawnedByNight is the surface-mob flag of an enderman or a vex.
	mobKeySpawnedByNight = "SpawnedByNight"
	// mobKeyVexItem is what a vex holds, beside its main hand.
	mobKeyVexItem = "ItemInHand"
	// mobKeyShulkerFace, mobKeyShulkerPeek and mobKeyShulkerPos are the face a shulker sticks to,
	// how far it is open (0 to 100) and its block, three ints.
	mobKeyShulkerFace = "AttachFace"
	mobKeyShulkerPeek = "Peek"
	mobKeyShulkerPos  = "AttachPos"
	// mobKeyElder is a guardian's elder flag.
	mobKeyElder = "Elder"
)

// mobFields are the values every mob saves from its own state, flags and actor data.
var mobFields = []mobField{
	{nbtkey.Persistent, func(o *Mob) any { return nbtnum.Bool(o.m.Persistent()) }, func(o *Mob, v any) {
		if savedTrue(v) {
			o.m.SetPersistent()
		}
	}},
	{mobKeyFire, func(o *Mob) any { return int16(min(o.m.FireTicks(), math.MaxInt16)) }, func(o *Mob, v any) {
		if n, _ := v.(int16); n > 0 {
			o.m.SetFireTicks(int32(n))
		}
	}},
	{airTag, func(o *Mob) any { air, _ := o.m.Air(); return air }, nil},
	// A dead mob has no save at all; loadMob drops the ones BDS wrote.
	{mobKeyDead, func(*Mob) any { return nbtnum.Bool(false) }, nil},
	{mobKeySurface, func(o *Mob) any { return nbtnum.Bool(o.surface) }, func(o *Mob, v any) { o.surface = savedTrue(v) }},
	{mobKeyNaturalSpawn, func(o *Mob) any { return nbtnum.Bool(o.naturalSpawn) }, func(o *Mob, v any) { o.naturalSpawn = savedTrue(v) }},
	{mobKeyTarget, func(o *Mob) any { return int64(o.m.Target()) }, nil},
	{mobKeyOwner, func(o *Mob) any { return int64(o.m.Owner()) }, func(o *Mob, v any) {
		if id, ok := v.(int64); ok && behavior.ID(id) != behavior.NoID {
			o.m.SetOwner(behavior.ID(id))
		}
	}},

	flagField("Sheared", protocol.EntityDataFlagSheared), flagField("Sitting", protocol.EntityDataFlagSitting),
	flagField("IsBaby", protocol.EntityDataFlagBaby), flagField("IsTamed", protocol.EntityDataFlagTamed),
	flagField("IsTrusting", protocol.EntityDataFlagTrusting), flagField("IsOrphaned", protocol.EntityDataFlagOrphaned),
	flagField("IsAngry", protocol.EntityDataFlagAngry), flagField("Saddled", protocol.EntityDataFlagSaddled),
	flagField("Chested", protocol.EntityDataFlagChested), flagField("ShowBottom", protocol.EntityDataFlagShowBottom),
	flagField("IsGliding", protocol.EntityDataFlagGliding), flagField("IsSwimming", protocol.EntityDataFlagSwimming),
	flagField("IsPregnant", behavior.FlagHasEgg),
	flagField("IsEating", protocol.EntityDataFlagEating), flagField("IsScared", protocol.EntityDataFlagScared),
	flagField("IsStunned", protocol.EntityDataFlagStunned), flagField("IsRoaring", protocol.EntityDataFlagRoaring),

	// The saved colour, variant and strength win over the definition's: a baby's inherited ones
	// differ from them.
	{nbtkey.Color, func(o *Mob) any { return uint8(o.dataValue(protocol.EntityDataKeyColorIndex)) }, func(o *Mob, v any) {
		if c, ok := v.(uint8); ok {
			o.m.RestoreColor(int32(c))
		}
	}},
	{mobKeyColor2, func(o *Mob) any { return uint8(o.dataValue(protocol.EntityDataKeyColorTwoIndex)) }, nil},
	dataField(nbtkey.Variant, protocol.EntityDataKeyVariant),
	dataField(nbtkey.MarkVariant, protocol.EntityDataKeyMarkVariant),
	dataField(mobKeyStrength, protocol.EntityDataKeyStrength),
	dataField(mobKeyStrengthMax, protocol.EntityDataKeyStrengthMax),
	{mobKeySkinID, func(o *Mob) any { return o.dataValue(protocol.EntityDataKeySkinID) }, nil},
}

// mobTypeFields are the values one type saves beside mobFields.
var mobTypeFields = map[string][]mobField{
	entityname.Goat: {{mobKeyHorns, func(o *Mob) any {
		if n, ok := o.m.IntData(protocol.EntityDataKeyGoatHornCount); ok {
			return n
		}
		return nil
	}, loadData(protocol.EntityDataKeyGoatHornCount)}},
	entityname.Bat: {{mobKeyBat, saveFlag(behavior.FlagResting), func(o *Mob, v any) {
		// A new bat hangs, so the flag is taken away too.
		o.m.SetFlag(behavior.FlagResting, savedTrue(v))
	}}},
	entityname.Npc: npcFields,
	entityname.Vex: {
		{mobKeySpawnedByNight, func(o *Mob) any { return nbtnum.Bool(o.surface) }, nil},
		{mobKeyVexItem, func(o *Mob) any {
			if o.items.stacks[mob.EquipMainhand].Empty() {
				return nil
			}
			return o.slotNBT(mob.EquipMainhand)
		}, nil},
	},
	entityname.Enderman: {{mobKeySpawnedByNight, func(o *Mob) any {
		// BDS always writes it, false for a new enderman; a loaded one keeps the value it came with.
		if v, ok := o.saved[mobKeySpawnedByNight]; ok {
			return v
		}
		return nbtnum.Bool(false)
	}, nil}},
	entityname.Shulker: {
		{mobKeyShulkerFace, func(o *Mob) any { face, _, _, _, _ := o.m.ShulkerSave(); return face }, func(o *Mob, v any) {
			_, pos, attached, peek, _ := o.m.ShulkerSave()
			face, _ := v.(uint8)
			o.m.RestoreShulker(face, pos, attached, peek)
		}},
		{mobKeyShulkerPeek, func(o *Mob) any { _, _, _, peek, _ := o.m.ShulkerSave(); return uint8(peek) }, func(o *Mob, v any) {
			face, pos, attached, _, _ := o.m.ShulkerSave()
			o.m.RestoreShulker(face, pos, attached, nbtnum.Int(v))
		}},
		{mobKeyShulkerPos, func(o *Mob) any {
			if _, pos, attached, _, _ := o.m.ShulkerSave(); attached {
				return []int32{pos.X, pos.Y, pos.Z}
			}
			return nil
		}, func(o *Mob, v any) {
			if at := nbtnum.Ints(v); len(at) == 3 {
				face, _, _, peek, _ := o.m.ShulkerSave()
				o.m.RestoreShulker(face, behavior.Pos{X: at[0], Y: at[1], Z: at[2]}, true, peek)
			}
		}},
	},
	entityname.Guardian:      {flagField(mobKeyElder, behavior.FlagElder)},
	entityname.ElderGuardian: {flagField(mobKeyElder, behavior.FlagElder)},
}

// flagField is an actor flag saved as a byte. A saved 0 leaves a flag the mob's definition sets.
func flagField(key string, flag int) mobField {
	return mobField{key: key, save: saveFlag(flag), load: func(o *Mob, v any) {
		if savedTrue(v) {
			o.m.SetFlag(flag, true)
		}
	}}
}

// saveFlag saves an actor flag as a byte, 0 or 1.
func saveFlag(flag int) func(o *Mob) any {
	return func(o *Mob) any { return nbtnum.Bool(o.m.Flag(flag)) }
}

// dataField is an actor data value saved as an int, 0 when the mob has none.
func dataField(key string, data int) mobField {
	return mobField{key: key, save: func(o *Mob) any { return o.dataValue(data) }, load: loadData(data)}
}

// loadData puts a saved int back into the actor data value.
func loadData(data int) func(o *Mob, v any) {
	return func(o *Mob, v any) {
		if n, ok := v.(int32); ok {
			o.m.RestoreIntData(data, n)
		}
	}
}

// savedTrue reports a saved byte that is set; a missing one is not.
func savedTrue(v any) bool {
	b, _ := v.(uint8)
	return b != 0
}

// saveFields writes the table's values of the mob and its type.
func (o *Mob) saveFields(data map[string]any) {
	for _, fields := range [...][]mobField{mobFields, mobTypeFields[o.m.Type()]} {
		for _, f := range fields {
			if v := f.save(o); v != nil {
				data[f.key] = v
			} else {
				delete(data, f.key)
			}
		}
	}
}

// loadFields puts them back.
func (o *Mob) loadFields(data map[string]any) {
	for _, fields := range [...][]mobField{mobFields, mobTypeFields[o.m.Type()]} {
		for _, f := range fields {
			if f.load != nil {
				f.load(o, data[f.key])
			}
		}
	}
}

// dataValue is one of the mob's actor data values for its save, 0 when its components wrote
// none.
func (o *Mob) dataValue(key int) int32 {
	var n int32
	for _, d := range o.m.ActorData() {
		if d.Key == key {
			n = nbtnum.Int(d.Value)
		}
	}
	return n
}
