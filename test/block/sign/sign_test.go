// Package sign_test tests what signs hold and how they are placed.
package sign_test

import (
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/sign"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestEditTextOnly checks an edit from the client changes only a side's text and
// owner, never its colour or glow.
func TestEditTextOnly(t *testing.T) {
	side := sign.NewSide()
	side.Edit(map[string]any{sign.TextTag: "hello", nbtkey.SignTextColor: int32(-1), nbtkey.IgnoreLighting: uint8(1)}, "42")
	want := sign.NewSide()
	want.Text, want.Owner = "hello", "42"
	if side != want {
		t.Fatalf("edited side %+v, want %+v", side, want)
	}
}

// TestSaved writes on a hanging sign, colours it, makes it glow, waxes it and loads what it saves.
func TestSaved(t *testing.T) {
	e := sign.New(true)
	if e.Front.Glow(true) || e.Front.Dye(1) {
		t.Error("an empty side takes ink or dye")
	}
	e.Front.Text, e.Waxed = "hello", true
	if !e.Front.Glow(true) || e.Front.Glow(true) || !e.Front.Dye(1) || e.Front.Dye(1) {
		t.Error("ink and dye do not each work once")
	}
	saved := e.SaveData(cube.Pos{1, 2, 3})
	again := sign.LoadEntity(saved)
	if again.Sign != e.Sign || !again.Hanging {
		t.Errorf("loaded %+v, want %+v", again, e)
	}
	if got := again.SaveData(cube.Pos{1, 2, 3}); !reflect.DeepEqual(got, saved) {
		t.Errorf("saved again %v, want %v", got, saved)
	}
}

// TestBackFaces places wall and hanging signs and looks at them from the south and the north.
func TestBackFaces(t *testing.T) {
	south, north := mgl32.Vec3{0.5, 0, 3}, mgl32.Vec3{0.5, 0, -3}
	for _, c := range []struct {
		name   string
		states map[string]any
	}{
		{blockname.WallSign, sign.WallStates(cube.FaceSouth)},
		{blockname.StandingSign, sign.StandingStates(180)},
		{blockname.OakHangingSign, sign.HangingStates(180, cube.FaceEast, false)},
	} {
		if sign.BackFaces(c.name, c.states, cube.Pos{}, south) || !sign.BackFaces(c.name, c.states, cube.Pos{}, north) {
			t.Errorf("%s %v does not face its placer in the south", c.name, c.states)
		}
	}
	if got := sign.HangingStates(180, cube.FaceDown, false)[statename.FacingDirection]; got != int32(cube.FaceNorth) {
		t.Errorf("a sign hung by someone looking north faces %v", got)
	}
}

// TestTable checks that every sign item places a standing and a wall sign that exist and are
// picked as that item again, and that hanging signs are picked as themselves.
func TestTable(t *testing.T) {
	signs, err := sign.Load()
	if err != nil {
		t.Fatal(err)
	}
	reg := regtest.Vanilla(t)
	placing := 0
	reg.Items.Each(func(i registry.ItemType) {
		pair, places := signs.Placed(i.Name)
		if places {
			placing++
			for _, name := range []string{pair.Standing, pair.Wall} {
				if _, ok := reg.Blocks.Block(name); !ok || signs.Item(name) != i.Name {
					t.Errorf("%s places %q, which is picked as %q", i.Name, name, signs.Item(name))
				}
			}
		}
		if want := blockfamily.HangingSign.Has(i.Name); want && signs.Item(i.Name) != i.Name {
			t.Errorf("%s is picked as %q", i.Name, signs.Item(i.Name))
		} else if places && want {
			t.Errorf("%s places a sign that does not hang", i.Name)
		}
	})
	if placing == 0 {
		t.Error("no item places a sign")
	}
	for item, want := range map[string]sign.Pair{
		itemname.OakSign:     {Standing: blockname.StandingSign, Wall: blockname.WallSign},
		itemname.DarkOakSign: {Standing: blockname.DarkoakStandingSign, Wall: blockname.DarkoakWallSign},
	} {
		if got, _ := signs.Placed(item); got != want {
			t.Errorf("%s places %+v, want %+v", item, got, want)
		}
	}
}
