package mob

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
)

// near reports a and b within 1e-4 of each other.
func near(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-4 }

// TestScaledBox checks that, as in BDS, a baby's box is its definition box times its scale
// while the actor data keeps the unscaled size.
func TestScaledBox(t *testing.T) {
	m := &Mob{typ: entityname.Cow, scale: 0.5, eye: eyeRatioOf(entityname.Cow)}
	m.setSize(0.9, 1.3)
	if w, h := m.Size(); !near(w, 0.45) || !near(h, 0.65) {
		t.Errorf("box %v x %v, want 0.45 x 0.65", w, h)
	}
	if w, h := m.SyncedSize(); w != 0.9 || h != 1.3 {
		t.Errorf("synced %v x %v, want 0.9 x 1.3", w, h)
	}
	m.scale = 1
	m.rescale()
	if w, h := m.Size(); w != 0.9 || h != 1.3 {
		t.Errorf("grown box %v x %v, want 0.9 x 1.3", w, h)
	}
}

// TestEyes checks BDS's eye points: nine tenths up over the box centre for the base mob,
// and ahead of the centre along the head's yaw for an animal.
func TestEyes(t *testing.T) {
	z := &Mob{typ: entityname.Zombie, eye: eyeRatioOf(entityname.Zombie)}
	z.setSize(0.6, 1.9)
	if e := z.Eyes(); !near(e.Y, 1.71) || e.X != 0 || e.Z != 0 {
		t.Errorf("zombie eyes %v, want (0, 1.71, 0)", e)
	}
	if h := z.EyeHeight(); !near(h, 1.71) {
		t.Errorf("zombie eye height %v, want 1.71", h)
	}
	f := &Mob{typ: entityname.Fox, eye: eyeRatioOf(entityname.Fox)}
	f.setSize(0.6, 0.7)
	if e := f.Eyes(); !near(e.Y, 0.63) || !near(e.Z, 0.51) || !near(e.X, 0) {
		t.Errorf("fox eyes at yaw 0 %v, want (0, 0.63, 0.51)", e)
	}
	f.headYaw = 90
	if e := f.Eyes(); !near(e.X, -0.51) || !near(e.Z, 0) {
		t.Errorf("fox eyes at yaw 90 %v, want (-0.51, 0.63, 0)", e)
	}
}

// TestOwnEyes checks the eyes of classes with their own ratios: a ghast's in front of its box
// centre, a nautilus's behind it.
func TestOwnEyes(t *testing.T) {
	for typ, want := range map[string][2]float32{
		entityname.Ghast: {2.6, 2}, entityname.Nautilus: {1.2, -2.4}, entityname.Creaking: {3.4, 0},
	} {
		m := &Mob{typ: typ, eye: eyeRatioOf(typ)}
		m.setSize(4, 4)
		if e := m.Eyes(); !near(e.Y, want[0]) || !near(e.Z, want[1]) || !near(e.X, 0) {
			t.Errorf("%s eyes %v, want y %v z %v", typ, e, want[0], want[1])
		}
	}
}

// TestHead checks the head points: ahead of the box centre along the head's yaw for an animal,
// over it for the base mob and a guardian.
func TestHead(t *testing.T) {
	for typ, want := range map[string][2]float32{
		entityname.Cow: {1.7, 1.7}, entityname.Panda: {1.9, 1.7}, entityname.Zombie: {1.7, 0},
		entityname.Guardian: {1.7, 0}, entityname.Creeper: {1.7, 0}, entityname.Breeze: {1.4, 0},
		entityname.EnderDragon: {0.5, -0.875},
	} {
		m := &Mob{typ: typ, head: headRatioOf(typ), headYaw: 90}
		m.setSize(2, 2)
		if x, y, z := m.headPos(); !near(y, want[0]) || !near(x, -want[1]) || !near(z, 0) {
			t.Errorf("%s head (%v, %v, %v), want y %v, %v ahead", typ, x, y, z, want[0], want[1])
		}
		if h := m.Head(); !near(h.Y, want[0]) || !near(h.X, -want[1]) {
			t.Errorf("%s Head %v, want y %v, %v ahead", typ, h, want[0], want[1])
		}
	}
}

// TestShulkerBox checks that a shulker's box grows out of its face as the shell opens.
func TestShulkerBox(t *testing.T) {
	m := &Mob{typ: entityname.Shulker}
	m.setSize(1, 1)
	m.fitShulkerBox()
	if b := m.body.Box; !near(b.Max.Y-b.Min.Y, 0.9798) || !near(b.Max.X-b.Min.X, 0.9998) {
		t.Errorf("shut box %v", b)
	}
	m.shulker.peek = 1
	m.fitShulkerBox()
	if b := m.body.Box; !near(b.Max.Y, 1.9799) || !near(b.Min.Y, 0.0001) {
		t.Errorf("open box on a floor %v, want y 0.0001 to 1.9799", b)
	}
	m.shulker.face = 5
	m.fitShulkerBox()
	if b := m.body.Box; !near(b.Min.X, -1.4999) || !near(b.Max.Y, 0.9799) {
		t.Errorf("open box on a wall %v, want x from -1.4999, top 0.9799", b)
	}
	if w, _ := m.SyncedSize(); w != 1 {
		t.Errorf("synced width %v, want 1", w)
	}
}
