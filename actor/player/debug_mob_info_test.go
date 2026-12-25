package player

import (
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/debug/view"
)

// TestMobInfoTextLimit checks that a tab's text keeps the header and mobInfoLines lines and
// counts the rest in a "+N more" line.
func TestMobInfoTextLimit(t *testing.T) {
	var txt mobInfoText
	txt.reset()
	txt.line()
	txt.b = append(txt.b, "header"...)
	for range mobInfoLines + 5 {
		if txt.label("Line") {
			txt.b = append(txt.b, 'x')
		}
	}
	txt.finish()
	lines := strings.Split(string(txt.b), "\n")
	if len(lines) != mobInfoLines+2 || txt.lines != len(lines) {
		t.Fatalf("got %d lines (counted %d), want %d", len(lines), txt.lines, mobInfoLines+2)
	}
	if last := lines[len(lines)-1]; last != mobInfoSub+"+5 more" {
		t.Fatalf("last line %q", last)
	}
}

// TestMobInfoWords checks the flags tab's packing: names joined on lines of at most
// mobInfoLineWidth bytes, the ones past the last line counted one by one.
func TestMobInfoWords(t *testing.T) {
	var txt mobInfoText
	txt.reset()
	txt.words([]string{"sneaking", "baby", "tamed", "sitting", "has collision", "has gravity", "breathing"}, mobInfoYes)
	got := string(txt.b)
	want := mobInfoYes + "sneaking, baby, tamed, sitting\n" + mobInfoYes + "has collision, has gravity, breathing"
	if got != want || txt.lines != 2 {
		t.Fatalf("got %q (%d lines), want %q", got, txt.lines, want)
	}
	txt.reset()
	many := make([]string, 0, 200)
	for range 200 {
		many = append(many, "flag")
	}
	txt.words(many, mobInfoYes)
	if txt.lines != mobInfoLines+1 || txt.over == 0 {
		t.Fatalf("got %d lines, %d over", txt.lines, txt.over)
	}
	perLine := (mobInfoLineWidth + 2) / len("flag, ")
	if shown := strings.Count(string(txt.b), "flag"); shown+txt.over != 200 || shown < perLine {
		t.Fatalf("shown %d + over %d != 200", shown, txt.over)
	}
}

// TestMobInfoTabs checks that every tab name is found and an unknown one is not.
func TestMobInfoTabs(t *testing.T) {
	for i, name := range MobInfoTabs() {
		if tab, ok := mobInfoTabNamed(name); !ok || int(tab) != i {
			t.Fatalf("tab %q: got %d, %v", name, tab, ok)
		}
	}
	if _, ok := mobInfoTabNamed("nope"); ok {
		t.Fatal("unknown tab found")
	}
}

// TestRayBoxDistance checks the look ray's distance to a box, and misses.
func TestRayBoxDistance(t *testing.T) {
	lo, hi := mgl32.Vec3{4, 0, -0.5}, mgl32.Vec3{5, 2, 0.5}
	if d, ok := view.RayBox(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{1, 0, 0}, lo, hi, 16); !ok || d != 4 {
		t.Fatalf("hit: got %v, %v", d, ok)
	}
	if _, ok := view.RayBox(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{1, 0, 0}, lo, hi, 3); ok {
		t.Fatal("hit past reach")
	}
	if _, ok := view.RayBox(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{-1, 0, 0}, lo, hi, 16); ok {
		t.Fatal("hit behind")
	}
}

// TestBlockRay checks the walk visits every block the ray crosses, in order, up to its reach.
func TestBlockRay(t *testing.T) {
	r := view.NewBlockRay(mgl32.Vec3{0.5, 0.5, 0.5}, mgl32.Vec3{1, 0, 0}, 3)
	for want := 0; want <= 3; want++ {
		pos, at, ok := r.Advance()
		if !ok || pos[0] != want || pos[1] != 0 || pos[2] != 0 {
			t.Fatalf("step %d: %v %v %v", want, pos, at, ok)
		}
	}
	if _, _, ok := r.Advance(); ok {
		t.Fatal("past reach")
	}
	// A diagonal ray steps one axis at a time, never skipping a corner block.
	d := mgl32.Vec3{1, 1, 0}.Normalize()
	r = view.NewBlockRay(mgl32.Vec3{0.5, 0.2, 0.5}, d, 2)
	prev, _, _ := r.Advance()
	for {
		pos, _, ok := r.Advance()
		if !ok {
			break
		}
		if diff := pos[0] - prev[0] + pos[1] - prev[1]; diff != 1 {
			t.Fatalf("skipped from %v to %v", prev, pos)
		}
		prev = pos
	}
}
