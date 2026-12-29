package item_test

import (
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/world/nbtkey"
)

// saved is an item of an old world as BDS saves it, with no tag.
func saved(name string) map[string]any {
	return map[string]any{nbtkey.Name: name, nbtkey.Count: uint8(1), nbtkey.Damage: int16(0)}
}

// flight is a rocket's Flight value.
func flight(s item.Stack) uint8 {
	f, _ := s.Rocket()[item.RocketFlightTag].(uint8)
	return f
}

// TestNewItemOwnTag checks that a new item carries the tag BDS gives it: a rocket flies at Flight 1
// and stacks with a crafted one of one gunpowder, a star is the crafted black small ball.
func TestNewItemOwnTag(t *testing.T) {
	rocket := item.New(itemname.FireworkRocket, 1, 0)
	if got := flight(rocket); got != 1 {
		t.Fatalf("new rocket flight %d, BDS 1", got)
	}
	if crafted := item.NewRocket(1); !rocket.StacksWith(crafted) {
		t.Errorf("new rocket %v does not stack with a crafted one %v", rocket.Tag, crafted.Tag)
	}
	star := item.New(itemname.FireworkStar, 1, 0)
	if crafted := item.NewStar(item.StarSmallBall, []byte{0}, nil, false, false); !star.StacksWith(crafted) {
		t.Errorf("new star %v does not stack with a crafted black ball %v", star.Tag, crafted.Tag)
	}
	if sword := item.New(itemname.DiamondSword, 1, 0); sword.Damage() != 0 || sword.Tag[nbtkey.Damage] == nil {
		t.Errorf("new sword tag %v, BDS {Damage: 0}", sword.Tag)
	}
	if worn := item.New(itemname.DiamondSword, 1, 5); worn.Damage() != 5 || worn.Meta != 0 {
		t.Errorf("sword made with aux 5: damage %d aux %d", worn.Damage(), worn.Meta)
	}
	if item.New(itemname.Stick, 1, 0).Tag != nil {
		t.Error("a stick got a tag")
	}
	for _, it := range []item.Stack{rocket, star, item.New(itemname.Banner, 1, 0)} {
		if back := item.FromNBT(it.NBT(0, false)); !back.StacksWith(it) {
			t.Errorf("%s saved and read %v, made %v", it.Name, back.Tag, it.Tag)
		}
	}
	// Each new item has a tag of its own.
	other := item.New(itemname.FireworkRocket, 1, 0)
	other.Rocket()[item.RocketFlightTag] = uint8(3)
	if flight(rocket) != 1 {
		t.Error("changing one new rocket changed another")
	}
}

// TestOldItemOwnTag checks what loading does to an item saved with no tag, as BDS: a banner gets its
// Type, a sword its Damage, and a banner stacks with a new one, an old rocket stays without a tag and apart from new rockets.
func TestOldItemOwnTag(t *testing.T) {
	if old, made := item.FromNBT(saved(itemname.Banner)), item.New(itemname.Banner, 1, 0); !old.StacksWith(made) {
		t.Errorf("old banner %v does not stack with a new one %v", old.Tag, made.Tag)
	}
	if sword := item.FromNBT(saved(itemname.DiamondSword)); sword.Tag[nbtkey.Damage] == nil {
		t.Errorf("old sword got %v, BDS {Damage: 0}", sword.Tag)
	}
	old := item.FromNBT(saved(itemname.FireworkRocket))
	if old.Tag != nil || old.StacksWith(item.New(itemname.FireworkRocket, 1, 0)) {
		t.Errorf("old rocket %v stacks with a new one", old.Tag)
	}
	// An old rocket still flies, for BDS's lifetime of a rocket with no Flight, and old and new
	// ones meeting in a slot (hopper, chest, cursor, ground) never join.
	if life := old.RocketLifetime(rand.New(rand.NewPCG(1, 2))); life < 10 || life > 10+5+6 {
		t.Errorf("old rocket lifetime %d", life)
	}
	if _, joined := container.AddOne(old, item.New(itemname.FireworkRocket, 1, 0), 64); joined {
		t.Error("a new rocket joined an old one")
	}
	if two, joined := container.AddOne(old, item.FromNBT(saved(itemname.FireworkRocket)), 64); !joined || two.Count != 2 {
		t.Errorf("two old rockets: %d, %v", two.Count, joined)
	}
	if star := item.FromNBT(saved(itemname.FireworkStar)); star.Tag != nil {
		t.Errorf("old star got %v", star.Tag)
	}
}
