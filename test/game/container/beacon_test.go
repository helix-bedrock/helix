package container_test

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/effect"
)

// TestBeaconLayers counts whole layers only, and tells one that is not loaded from one that is not full.
func TestBeaconLayers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		// full is how many layers are built, missing whether the one below is not loaded.
		full    int
		missing bool
		levels  int32
		loaded  bool
	}{
		{0, false, 0, true}, {2, false, 2, true}, {2, true, 2, false}, {6, false, container.BeaconLayers, true},
	} {
		levels, loaded := container.CountBeaconLayers(func(_, dy, _ int) (string, bool) {
			if -dy <= c.full {
				return blockname.IronBlock, true
			}
			return blockname.Stone, !c.missing
		})
		if levels != c.levels || loaded != c.loaded {
			t.Errorf("%d built: %d, loaded %v", c.full, levels, loaded)
		}
	}
}

// TestBeaconSwitches checks when a beacon turns on and off and when it is full for the first time.
func TestBeaconSwitches(t *testing.T) {
	t.Parallel()
	var b container.Beacon
	for i, c := range []struct {
		levels         int32
		switched, full bool
	}{
		{0, false, false}, {1, true, false}, {container.BeaconLayers, false, true}, {0, true, false}, {container.BeaconLayers, true, false},
	} {
		if switched, full := b.SetLevels(c.levels); switched != c.switched || full != c.full {
			t.Errorf("step %d: switched %v, full %v", i, switched, full)
		}
	}
}

// TestBeaconEffects pays beacons and checks which payments pass, what they choose and what is given.
func TestBeaconEffects(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name               string
		levels             int32
		primary, secondary int32
		may                bool
		given              []int32
		amplifier          int32
	}{
		{name: "no layer", primary: effect.Speed},
		{name: "one layer", levels: 1, primary: effect.Speed, may: true, given: []int32{effect.Speed}},
		{name: "tier not open", levels: 1, primary: effect.Strength},
		{name: "in no tier", levels: 1, primary: effect.Poison, may: true},
		{name: "unknown", levels: container.BeaconLayers, primary: effect.Last + 1},
		{name: "secondary too early", levels: 3, primary: effect.Speed, secondary: effect.Speed},
		{name: "twice", levels: container.BeaconLayers, primary: effect.Speed, secondary: effect.Speed, may: true, given: []int32{effect.Speed}, amplifier: 1},
		{name: "regeneration too", levels: container.BeaconLayers, primary: effect.Haste, secondary: effect.Regeneration, may: true, given: []int32{effect.Haste, effect.Regeneration}},
		{name: "another secondary", levels: container.BeaconLayers, primary: effect.Haste, secondary: effect.Speed, may: true, given: []int32{effect.Haste}},
	} {
		var b container.Beacon
		b.SetLevels(c.levels)
		if may := b.MayChoose(c.primary, c.secondary); may != c.may {
			t.Errorf("%s: may choose %v", c.name, may)
		}
		if !c.may {
			continue
		}
		b.Choose(c.primary, c.secondary)
		saved := map[string]any{}
		b.Save(saved)
		var again container.Beacon
		again.Load(saved)
		again.SetLevels(c.levels)
		given := again.AppendGiven(nil)
		ids := make([]int32, 0, len(given))
		for i, e := range given {
			ids = append(ids, e.ID)
			if !e.Ambient || e.Duration <= 0 || i == 0 && e.Amplifier != c.amplifier || i > 0 && e.Amplifier != 0 {
				t.Errorf("%s: gives %+v", c.name, e)
			}
		}
		if !slices.Equal(ids, c.given) || len(saved) != 0 {
			t.Errorf("%s: gives %v, want %v; left over %v", c.name, ids, c.given, saved)
		}
	}
}

// TestBeaconReach checks that a beacon reaches across, a little down and without end up.
func TestBeaconReach(t *testing.T) {
	t.Parallel()
	var b container.Beacon
	b.SetLevels(1)
	at := mgl32.Vec3{0, 64, 0}
	for _, c := range []struct {
		p    mgl32.Vec3
		want bool
	}{
		{mgl32.Vec3{b.Reach() - 1, 64, 0}, true}, {mgl32.Vec3{b.Reach() + 1, 64, 0}, false},
		{mgl32.Vec3{0, 64 - b.Reach(), 0}, false}, {mgl32.Vec3{0, 300, 0}, true},
	} {
		if got := b.InReach(c.p, at); got != c.want {
			t.Errorf("%v in reach: %v", c.p, got)
		}
	}
}

// TestBeaconBeam checks what stops a beam: opaque blocks but bedrock.
func TestBeaconBeam(t *testing.T) {
	t.Parallel()
	const opaque, clear = 15, 0
	if !container.StopsBeam(blockname.Stone, opaque) || container.StopsBeam(blockname.Bedrock, opaque) || container.StopsBeam(blockname.Glass, clear) {
		t.Error("the wrong blocks stop the beam")
	}
}
