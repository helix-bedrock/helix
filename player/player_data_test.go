package player

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/helix-bedrock/world/mcdb"
)

// Any total experience comes back as it was set, through the level and progress it makes.
func TestTotalExperience(t *testing.T) {
	t.Parallel()
	p, _ := apiWorld(t, func(*Setup) {})
	p.attributes = DefaultAttributes()
	for total := int32(0); total <= 5000; total += 7 {
		p.SetTotalExperience(total)
		if got := p.TotalExperience(); got != total {
			t.Fatalf("SetTotalExperience(%d): level %d progress %v reads back %d", total, p.Level(), p.ExperienceProgress(), got)
		}
	}
	p.SetTotalExperience(-5)
	if p.Level() != 0 || p.TotalExperience() != 0 {
		t.Errorf("negative experience: level %d total %d", p.Level(), p.TotalExperience())
	}
	// The top level stands for more than an int32 holds: the total stops at the most.
	p.SetLevel(maxLevel, 0)
	if got := p.TotalExperience(); got != math.MaxInt32 {
		t.Errorf("level %d: total %d, want %d", maxLevel, got, math.MaxInt32)
	}
}

// A base set on an attribute (SetMovementSpeed) is saved and loaded, also into a list the
// player was loaded with.
func TestAttributeBaseSaved(t *testing.T) {
	a := DefaultAttributes()
	data := map[string]any{}
	a.save(data) // a fresh list
	a[attrMovement].SetBase(0.25)
	a.save(data) // the list now exists: a copy of it is updated
	b := DefaultAttributes()
	b.load(data)
	if b[attrMovement].Base() != 0.25 || b.get(attrMovement) != 0.25 {
		t.Fatalf("movement after saving: base %v current %v, want 0.25", b[attrMovement].Base(), b.get(attrMovement))
	}
}

// A speed ability reads from the highest layer that sets it; flags are not speeds.
func TestAbilitySpeed(t *testing.T) {
	a := DefaultAbilities()
	if a.Speed(AbilityFlySpeed) != 0.05 || a.Speed(AbilityWalkSpeed) != 0.1 {
		t.Fatalf("defaults: fly %v walk %v", a.Speed(AbilityFlySpeed), a.Speed(AbilityWalkSpeed))
	}
	a.SetSpeed(AbilityLayerSpectator, AbilityFlySpeed, 0.3)
	if a.Speed(AbilityFlySpeed) != 0.3 {
		t.Errorf("spectator layer fly speed %v, want 0.3", a.Speed(AbilityFlySpeed))
	}
	a.Unset(AbilityLayerSpectator)
	if a.Speed(AbilityFlySpeed) != 0.05 || a.Speed(AbilityMayFly) != 0 {
		t.Errorf("after unset: fly %v, flag as speed %v", a.Speed(AbilityFlySpeed), a.Speed(AbilityMayFly))
	}
}

// A save on its way to the store shares what is in its compounds with the player's data: the
// next save must leave it as it was.
func TestSaveLeavesEarlierSave(t *testing.T) {
	abilities, attributes, data := DefaultAbilities(), DefaultAttributes(), map[string]any{}
	save := func() map[string]any {
		abilities.save(data)
		attributes.save(data)
		return map[string]any{"abilities": data["abilities"], "attributes": data["Attributes"]}
	}
	save()
	earlier := save()
	want := map[string]any{}
	for k, v := range earlier {
		want[k] = deepCopy(v)
	}
	abilities.SetSpeed(AbilityLayerBase, AbilityFlySpeed, 0.4)
	attributes[attrMovement].SetBase(0.25)
	if later := save(); reflect.DeepEqual(later, want) {
		t.Fatal("the later save holds no change")
	}
	if !reflect.DeepEqual(earlier, want) {
		t.Errorf("the earlier save changed: %v, want %v", earlier, want)
	}
}

func deepCopy(v any) any {
	switch v := v.(type) {
	case map[string]any:
		m := map[string]any{}
		for k, e := range v {
			m[k] = deepCopy(e)
		}
		return m
	case []any:
		l := make([]any, len(v))
		for i, e := range v {
			l[i] = deepCopy(e)
		}
		return l
	}
	return v
}

// unreadableStore is a player store whose disk cannot be read.
type unreadableStore struct{ mcdb.PlayerStore }

var errUnreadable = errors.New("unreadable")

func (unreadableStore) LoadPlayer(mcdb.PlayerIDs) (map[string]any, bool, error) {
	return nil, false, errUnreadable
}

// A player whose data cannot be read does not get to play as a new one, which would be saved
// over it.
func TestUnreadablePlayer(t *testing.T) {
	p := testPlayer(t)
	p.s.playerStore = unreadableStore{}
	if _, _, ok, err := p.load(); ok || !errors.Is(err, errUnreadable) {
		t.Errorf("load: %v, %v, want the store's error", ok, err)
	}
}
