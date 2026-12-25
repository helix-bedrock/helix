package player

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/dialogue"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/nbtkey"
)

// typeSaves are the values of the types with fields of their own, as a BDS world holds them: the keys and
// the kinds of number are the format, so they are written out here.
var typeSaves = map[string]map[string]any{
	entityname.Goat:          {"GoatHornCount": int32(1)},
	entityname.Bat:           {"BatFlags": uint8(0)},
	entityname.Vex:           {"SpawnedByNight": uint8(1), "Surface": uint8(1)},
	entityname.Enderman:      {"SpawnedByNight": uint8(1)},
	entityname.Shulker:       {"AttachFace": uint8(3), "Peek": uint8(30), "AttachPos": []int32{4, -5, 6}},
	entityname.Guardian:      {"Elder": uint8(0)},
	entityname.ElderGuardian: {"Elder": uint8(1)},
	entityname.Cow:           {"OwnerNew": int64(12), "Fire": int16(40), "Variant": int32(2), "Color": uint8(5), "IsBaby": uint8(1)},
	entityname.Npc: {
		"RawtextName":    "Guide",
		"InterativeText": "Where to?",
		"Actions": dialogue.Actions{{
			ButtonName: "Home", Kind: dialogue.KindCommand, Text: "/tp 0 70 0\n",
			Commands: []dialogue.Command{{Line: "/tp 0 70 0", Version: 45}},
		}}.Data(),
		"SceneName":          "start",
		"PlayerSceneMapping": []any{map[string]any{"PlayerID": int64(-7), "SceneName": "second"}},
	},
}

// changed is a value of v's kind that no new mob has.
func changed(v any) any {
	switch v.(type) {
	case uint8:
		return uint8(1)
	case int16:
		return int16(7)
	case int32:
		return int32(3)
	case int64:
		return int64(42)
	}
	return v
}

// fieldsAfterLoad loads a mob of the type from data and saves its fields again.
func fieldsAfterLoad(t *testing.T, s *Host, typ string, data map[string]any) map[string]any {
	t.Helper()
	data = maps.Clone(data)
	data[nbtkey.Identifier], data[nbtkey.Pos] = typ, []float32{8.5, 70, 8.5}
	o, _, _, ok := s.restoreMob(chunk.Entity{ID: 9, Data: data}, typ)
	if !ok {
		t.Fatalf("%s did not load", typ)
	}
	out := map[string]any{}
	o.saveFields(out)
	return out
}

// TestMobFieldsSaveAndLoad goes over the tables of what mobs save: every value a save holds is the same
// after a load and a save, for every type with values of its own.
func TestMobFieldsSaveAndLoad(t *testing.T) {
	t.Parallel()
	p, _ := machineWorld(t)
	p.s.setUpMobs()
	for typ := range mobTypeFields {
		if typeSaves[typ] == nil {
			t.Errorf("%s has fields of its own and no save here", typ)
		}
	}
	for typ, own := range typeSaves {
		fresh := fieldsAfterLoad(t, p.s, typ, map[string]any{})
		// The values as BDS wrote them, then every field changed.
		all := maps.Clone(own)
		for _, f := range slices.Concat(mobFields, mobTypeFields[typ]) {
			if _, has := all[f.key]; !has && f.load != nil {
				all[f.key] = changed(fresh[f.key])
			}
		}
		for _, saved := range []map[string]any{own, all} {
			got := fieldsAfterLoad(t, p.s, typ, saved)
			for key, want := range saved {
				if !reflect.DeepEqual(got[key], want) {
					t.Errorf("%s: %s was %T %v, is %T %v", typ, key, want, want, got[key], got[key])
				}
			}
		}
	}
	// A list built in memory, as a structure's, holds its numbers one by one.
	listed := map[string]any{"AttachPos": []any{int32(4), int32(-5), int32(6)}}
	if got := fieldsAfterLoad(t, p.s, entityname.Shulker, listed)["AttachPos"]; !reflect.DeepEqual(got, []int32{4, -5, 6}) {
		t.Errorf("a shulker's block from a list: %v", got)
	}
}
