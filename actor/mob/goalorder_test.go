package mob

import (
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/entity/definition"
)

// orderHost is a definition host that runs no event.
type orderHost struct{}

func (orderHost) NameTag() string                                                   { return "" }
func (orderHost) NextFloat() float32                                                { return 0 }
func (orderHost) BeforeEvent(string, definition.Tester) bool                        { return false }
func (orderHost) Respond(definition.Response, definition.Tester)                    {}
func (orderHost) Trigger(*definition.Trigger, definition.Tester, *definition.Guard) {}
func (orderHost) Molang(string, definition.Tester) (definition.Value, bool) {
	return definition.Value{}, false
}

// orderTester passes no filter.
type orderTester struct{}

func (orderTester) Test(*definition.Test) (bool, bool) { return false, true }

// TestGoalListOrder checks the goal lists of mobs as measured on BDS 1.26.70 (gdb, the selector's
// list right after a summon): the base goals in BDS's goal order, then each group the spawn added,
// its goals in that order too.
func TestGoalListOrder(t *testing.T) {
	rt := NewRuntime(nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	entities, err := data.Entities()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		typ    string
		groups []string
		want   string
	}{
		{entityname.Breeze, nil, "float hurt_by_target look_at_player random_look_around random_stroll fire_at_target jump_around_target move_around_target nearest_attackable_target"},
		{entityname.Zombie, []string{"minecraft:zombie_adult", "minecraft:not_on_zombie_horse"}, "stomp_turtle_egg hurt_by_target look_at_player random_look_around random_stroll pickup_items equip_item melee_box_attack nearest_attackable_target mount_pathing use_kinetic_weapon"},
		{entityname.Wolf, []string{"minecraft:wolf_wild"}, "beg float hurt_by_target look_at_player mount_pathing panic stay_while_sitting random_stroll leap_at_target melee_box_attack avoid_mob_type nearest_attackable_target"},
		{entityname.Piglin, []string{"alert_for_attack_targets", "melee_unit"}, "admire_item barter hurt_by_target look_at_player random_look_around random_stroll pickup_items avoid_block avoid_mob_type equip_item nearest_attackable_target use_kinetic_weapon melee_box_attack"},
		{entityname.Fox, []string{"minecraft:fox_adult", "minecraft:docile_fox", "minecraft:fox_red", "minecraft:fox_day"}, "eat_carried_item float look_at_player random_look_around random_look_around_and_sit random_stroll tempt stalk_and_pounce_on_target raid_garden pickup_items avoid_mob_type equip_item breed panic melee_box_attack nearest_prioritized_attackable_target find_cover nap"},
	} {
		if err := rt.Parse(c.typ, entities[c.typ]); err != nil {
			t.Fatal(err)
		}
		in := definition.New(rt.defs[c.typ], orderHost{}, definition.InitLoaded, "")
		for _, g := range c.groups {
			in.AddGroup(g)
		}
		in.Refresh(orderTester{}, nil)
		var got []string
		for _, n := range in.Order() {
			if _, ok := rt.Goals.Rank(n); ok {
				got = append(got, strings.TrimPrefix(n, component.BehaviorPrefix))
			}
		}
		if want := strings.Fields(c.want); !slices.Equal(got, want) {
			t.Errorf("%s: goals %v, want %v", c.typ, got, want)
		}
	}
}
