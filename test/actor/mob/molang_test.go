package mob_test

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/mob/molang"
	"github.com/helix-bedrock/helix/internal/inside"
)

func TestMolangVanilla(t *testing.T) {
	for _, src := range []string{
		"query.last_hit_by_player ? 5 + (query.equipment_count * Math.Random(1,3)) : 0",
		"query.last_hit_by_player ? (query.is_baby ? 12 : 5) + (Math.die_roll(query.equipment_count,1,3)) : 0",
		"query.has_any_family('blaze', 'creeper') ? -90 : 0",
		"math.clamp(query.property('minecraft:creaking_swaying_ticks') + 1, 0, 6)",
		"2.0 - math.clamp(query.anger_level / 80 * 1.5, 0, 1.5)",
		"query.anger_level(this) >= 40", "!query.is_on_ground", "query.last_hit_by_player ? 5: 0",
		"Math.Min(query.player_level * 7, 100)", "query.had_component_group('has_nectar')",
		"!query.is_baby && query.last_hit_by_player ? Math.Random(1,3) : 0",
	} {
		if _, err := molang.Parse(src); err != nil {
			t.Errorf("%s: %v", src, err)
		}
	}
	e, _ := molang.Parse("1 + 2 * 3 >= 7 ? 4 : 5")
	if v := e.Eval(nil); v != 4 {
		t.Errorf("got %v", v)
	}
}

// TestMolangScoreboard checks query.scoreboard asks the runtime for the mob's score and is
// 0 without one.
func TestMolangScoreboard(t *testing.T) {
	e, err := molang.Parse("q.scoreboard('kills') + 1")
	if err != nil {
		t.Fatal(err)
	}
	rt := &mob.Runtime{}
	m, _ := mob.InsideMob(inside.Open(), mob.Bare{ID: 7, Runtime: rt})
	if v := m.EvalMolang(e); v != 1 {
		t.Errorf("no scoreboard: got %v, want 1", v)
	}
	rt.Scores = func(obj string, id int64) (int32, bool) { return 41, obj == "kills" && id == 7 }
	if v := m.EvalMolang(e); v != 42 {
		t.Errorf("with score: got %v, want 42", v)
	}
}

// TestMolangMath checks expressions with a fixed result.
func TestMolangMath(t *testing.T) {
	for src, want := range map[string]float32{
		"math.clamp(-3, -1, -2)":        -1,
		"math.clamp(0, -1, -2)":         -2,
		"math.clamp(5, 1, 3)":           3,
		"math.clamp(2, 1, 3)":           2,
		"math.sin(30)":                  0.5,
		"math.cos(60)":                  0.5,
		"math.asin(0.5)":                30,
		"math.asin(1.0004)":             90,
		"math.acos(-1.0004)":            180,
		"math.acos(0.5)":                60,
		"math.atan(1)":                  45,
		"math.atan2(1, -1)":             135,
		"math.exp(1)":                   math.E,
		"math.ln(math.exp(2))":          2,
		"math.sign(-3)":                 -1,
		"math.sign(0)":                  1,
		"math.copy_sign(3, -0.5)":       -3,
		"math.min_angle(270)":           -90,
		"math.min_angle(-540)":          -180,
		"math.hermite_blend(0.25)":      0.15625,
		"math.lerprotate(350, 10, 0.5)": 360,
		"math.inverse_lerp(2, 6, 3)":    0.25,
		"'a' == 'a'":                    1,
		"'a' == 'b'":                    0,
		"'a' != 'b'":                    1,
		"'a' == 0":                      0,
		"(1 ? 'a' : 'b') == 'a'":        1,
		"3 / 0.0000001":                 0,
		"1 / 0.00000011920928955078125": 1 << 23,
		"3 / -0.0000001":                0,
		"math.mod(7, 0)":                0,
		"math.mod(-7, 4)":               -3,
		"4 * 6 / 0":                     0,
	} {
		e, err := molang.Parse(src)
		if err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		if v := e.Eval(nil); math.Abs(float64(v-want)) > 1e-5 {
			t.Errorf("%s: got %v, want %v", src, v, want)
		}
	}
}

// TestMolangDivideConstant checks a value is divided by a fixed number through its inverse, and
// by anything else directly.
func TestMolangDivideConstant(t *testing.T) {
	v, d := float32(5), float32(49)
	inverse := 1 / d
	if v*inverse == v/d {
		t.Fatal("the numbers do not tell the two apart")
	}
	for src, want := range map[string]float32{
		"t.v = 5; return t.v / 49;":              v * inverse,
		"t.v = 5; return t.v / (7 * 7);":         v * inverse,
		"t.v = 5; t.d = 49; return t.v / t.d;":   v / d,
		"5 / 49":                                 v / d,
		"t.v = 5; return t.v / 0.0000001;":       0,
		"t.v = 5; return t.v / -math.floor(49);": -(v * inverse),
	} {
		e, err := molang.Parse(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := e.Eval(nil); got != want {
			t.Errorf("%s = %v, want %v", src, got, want)
		}
	}
}

// TestMolangRandom checks the numbers a draw gives.
func TestMolangRandom(t *testing.T) {
	for _, c := range []struct{ f, lo, hi, float, whole float32 }{
		{0, 1, 3, 1, 1}, {0.5, 1, 3, 2, 2}, {0.999, 1, 3, 2.998, 3}, {1, 1, 3, 3, 3},
		{0.5, 3, 1, 2, 2}, {0, 0.5, 2.5, 0.5, 0.5}, {0.4, 0.5, 2.5, 1.3, 1}, {1, 0.5, 2.5, 2.5, 2.5},
	} {
		if v := molang.Random(c.f, c.lo, c.hi); math.Abs(float64(v-c.float)) > 1e-5 {
			t.Errorf("random(%v, %v) at %v: got %v, want %v", c.lo, c.hi, c.f, v, c.float)
		}
		if v := molang.RandomInt(c.f, c.lo, c.hi); v != c.whole {
			t.Errorf("random_integer(%v, %v) at %v: got %v, want %v", c.lo, c.hi, c.f, v, c.whole)
		}
	}
}

// TestMolangStatements checks variables, ??, braces and return.
func TestMolangStatements(t *testing.T) {
	for src, want := range map[string]float32{
		"v.x = 2; t.y = 3; return v.x * t.y + 1;": 7,
		"v.x = 2; v.x;":  0,
		"v.a ?? 2":       2,
		"0 ? 5 : 6 ?? 7": 6,
		"v.a = 0; return (v.a ?? 2) + (v.b ?? 3);":                   3,
		"v.x = 1; v.x ? { v.x = 5; } : { v.x = 6; }; return v.x;":    5,
		"v.x = 0; v.x ? { return 5; } : { return 6; }; return 7;":    6,
		"v.x.a = 1; v.x.b = 2; v.y = v.x; return v.y.a + v.y.b * 2;": 5,
		"v.x = 'a'; return v.x == 'a';":                              1,
	} {
		e, err := molang.Parse(src)
		if err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		if v := e.Eval(nil); v != want {
			t.Errorf("%s: got %v, want %v", src, v, want)
		}
		if v := (&mob.Mob{}).EvalMolang(e); v != want {
			t.Errorf("%s: for a mob got %v, want %v", src, v, want)
		}
	}
	for _, src := range []string{"v.x = 1", "return 3; return 4;", "v.x = 1; return v.x", "1 = 2;", "1 2", "", "{ 1; ", "loop(3, {v.x = 1;});"} {
		if _, err := molang.Parse(src); err == nil {
			t.Errorf("%q parsed", src)
		}
	}
	// A variable stays with the mob, a temp does not.
	m := &mob.Mob{}
	for _, c := range []struct {
		src  string
		want float32
	}{{"v.x = 4; t.x = 5; return 0;", 0}, {"v.x + (t.x ?? 1)", 5}} {
		e, err := molang.Parse(c.src)
		if err != nil {
			t.Fatal(err)
		}
		if v := m.EvalMolang(e); v != c.want {
			t.Errorf("%s: got %v, want %v", c.src, v, c.want)
		}
	}
}
