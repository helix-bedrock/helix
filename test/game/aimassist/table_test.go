package aimassist_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/entity/family"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/aimassist"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// row is one priority as clients are sent it: preset, category, target and what it counts.
type row = [4]int32

// rows are the priorities of a packet, nil for none.
func rows(pk *packet.CameraAimAssistActorPriority) (all []row) {
	if pk == nil {
		return nil
	}
	for _, d := range pk.PriorityData {
		all = append(all, row{d.PresetIndex, d.CategoryIndex, d.ActorIndex, d.Priority})
	}
	return all
}

// TestVanillaPriorities follows a server as BDS 1.26.70 was recorded: a player that holds a bucket as
// its help starts, then nothing, then a stone, with one more kind of mob meanwhile.
func TestVanillaPriorities(t *testing.T) {
	known, err := data.CameraAimAssistPresets()
	if err != nil {
		t.Fatal(err)
	}
	table := aimassist.NewTable(known)
	if table.Active() || table.Changes() != nil {
		t.Error("a table nobody uses has something to say")
	}
	const preset = data.DefaultAimAssistPreset
	table.Join(preset)
	hold := func(item string, want int32) {
		t.Helper()
		if p, c := table.Held(preset, item); p.Data() != 0 || c.Data() != want {
			t.Errorf("with %q in hand: preset %d, category %d, want 0 and %d", item, p.Data(), c.Data(), want)
		}
	}
	hold(itemname.Bucket, 1)
	for i, kind := range []string{entityname.Player, entityname.Cow, entityname.Player} {
		if got := table.Target(kind, nil).Data(); got != int32(i%2) { //nolint:gosec // small
			t.Errorf("%s is target %d", kind, got)
		}
	}
	want := []row{{0, 1, 0, 30}, {0, 1, 1, 30}, {0, 2, 0, 1}, {0, 2, 1, 1}, {0, 3, 0, 30}, {0, 3, 1, 30}}
	if got := rows(table.Changes()); !slices.Equal(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
	if table.Changes() != nil {
		t.Error("an unchanged table is sent again")
	}
	hold("", 3)
	hold(blockname.Stone, 2)
	table.Target(entityname.Zombie, nil)
	if got := rows(table.Changes()); len(got) != 9 {
		t.Errorf("sent %v after a third kind, want 9 rows", got)
	}
	table.Leave(preset)
	if table.Active() {
		t.Error("the table is still looked at once nobody uses it")
	}
	if p, c := table.Held("minecraft:nosuch", ""); p != 0 || c != 0 {
		t.Error("an unknown preset has an index")
	}
}

// TestListedPriorities checks what a category lists by kind and by family, and what a preset leaves out.
func TestListedPriorities(t *testing.T) {
	const preset, category = "a:preset", "a:category"
	table := aimassist.NewTable(&packet.CameraAimAssistPresets{
		Presets: []protocol.CameraAimAssistPreset{{
			Identifier: preset, EntityExclusions: []string{entityname.Cow}, EntityTypeFamilyExclusions: []string{family.Player},
			HandSettings: protocol.Option(category),
		}},
		Categories: []protocol.CameraAimAssistCategory{{Name: category, Priorities: protocol.CameraAimAssistPriorities{
			Entities:           []protocol.CameraAimAssistPriority{{Identifier: entityname.Zombie, Priority: 5}, {Identifier: entityname.Husk, Priority: 50}},
			EntityTypeFamilies: []protocol.CameraAimAssistPriority{{Identifier: family.Mob, Priority: 20}},
			EntityDefault:      protocol.Option(int32(3)),
		}}},
	})
	table.Join(preset)
	mob := []string{family.Mob}
	table.Target(entityname.Zombie, mob)
	table.Target(entityname.Husk, mob)
	table.Target(entityname.Pig, nil)
	table.Target(entityname.Cow, nil)
	table.Target(entityname.Player, []string{family.Player})
	want := []row{{0, 0, 3, -2}, {0, 0, 4, -2}, {0, 1, 0, 20}, {0, 1, 1, 50}, {0, 1, 2, 3}}
	if got := rows(table.Changes()); !slices.Equal(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
}
