package vanilla_test

import (
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/command/vanilla"
)

// execTestSource is a source at 10.5 64.25 -3.75 facing yaw 30, pitch 10, with no world.
type execTestSource struct{}

// Name is the source's name in messages.
func (execTestSource) Name() string { return "tester" }

// Permission is the owner's level.
func (execTestSource) Permission() command.Permission { return command.Owner }

// Position is where the source is.
func (execTestSource) Position() mgl32.Vec3 { return mgl32.Vec3{10.5, 64.25, -3.75} }

// Rotation is where the source looks.
func (execTestSource) Rotation() (yaw, pitch float32) { return 30, 10 }

// Targets finds nothing: the source has no world.
func (execTestSource) Targets(command.Selector) []command.Target { return nil }

// recordStep is the end of a test chain: it keeps every context it is handed.
type recordStep struct{ got *[]*player.ContextSource }

// Run does nothing: a record step only ends chains.
func (recordStep) Run(command.Source, *command.Output) {}

// Step keeps the context.
func (r recordStep) Step(_ *vanilla.ExecuteRun, c *player.ContextSource) {
	*r.got = append(*r.got, c)
}

// chainOf links subcommands, the last handing its context to rec.
func chainOf(rec recordStep, steps ...func(next command.Chain) vanilla.ExecuteStep) vanilla.ExecuteStep {
	var next vanilla.ExecuteStep = rec
	for i := len(steps) - 1; i >= 0; i-- {
		next = steps[i](command.Chain{Next: next})
	}
	return next
}

// TestExecuteContext runs chains of positioned, align, rotated and facing and checks the
// context each leaves.
func TestExecuteContext(t *testing.T) {
	var got []*player.ContextSource
	rec := recordStep{got: &got}
	run := func(s vanilla.ExecuteStep) (*player.ContextSource, *command.Output) {
		got = got[:0]
		out := &command.Output{}
		vanilla.StartExecute(s, execTestSource{}, out)
		if len(got) != 1 {
			t.Fatalf("%d contexts reached the end, %+v", len(got), out.Messages())
		}
		return got[0], out
	}
	rel := func(v float64) command.Coord { return command.Coord{Relative: true, Value: v} }

	// positioned ~1 ~ ~-2, then align xz.
	c, _ := run(chainOf(rec,
		func(n command.Chain) vanilla.ExecuteStep {
			return vanilla.ExecutePositioned{Position: command.Position{X: rel(1), Y: rel(0), Z: rel(-2)}, ChainedCommand: n}
		},
		func(n command.Chain) vanilla.ExecuteStep { return vanilla.ExecuteAlign{Axes: "zx", ChainedCommand: n} },
	))
	if want := (mgl32.Vec3{11, 64.25, -6}); c.Position() != want || c.PositionEntity() != nil {
		t.Errorf("positioned + align: %v, want %v", c.Position(), want)
	}

	// rotated ~10 -5 keeps nothing of the old pitch; rotated as nobody ends nothing.
	c, _ = run(chainOf(rec, func(n command.Chain) vanilla.ExecuteStep {
		return vanilla.ExecuteRotated{Yaw: command.RelativeFloat{Value: 10, Relative: true}, Pitch: command.RelativeFloat{Value: -5}, ChainedCommand: n}
	}))
	if yaw, pitch := c.Rotation(); yaw != 40 || pitch != -5 {
		t.Errorf("rotated: %v %v, want 40 -5", yaw, pitch)
	}

	// facing a point straight along +x from the position: yaw -90, pitch 0; straight up: pitch -90.
	c, _ = run(chainOf(rec, func(n command.Chain) vanilla.ExecuteStep {
		return vanilla.ExecuteFacing{Position: command.Position{X: rel(5), Y: rel(0), Z: rel(0)}, ChainedCommand: n}
	}))
	if yaw, pitch := c.Rotation(); math.Abs(float64(yaw+90)) > 1e-4 || pitch != 0 {
		t.Errorf("facing +x: %v %v", yaw, pitch)
	}
	if yaw, pitch := vanilla.FacingAngles(mgl32.Vec3{}, mgl32.Vec3{0, 3, 0}); yaw != -90 || math.Abs(float64(pitch+90)) > 1e-4 {
		t.Errorf("facing up: %v %v", yaw, pitch)
	}
	if yaw, pitch := vanilla.FacingAngles(mgl32.Vec3{1, 1, 1}, mgl32.Vec3{1, 1, 1}); yaw != -90 || pitch != 0 {
		t.Errorf("facing itself: %v %v", yaw, pitch)
	}

	// anchored without an entity keeps the position.
	c, _ = run(chainOf(rec, func(n command.Chain) vanilla.ExecuteStep {
		return vanilla.ExecuteAnchored{Anchored: "eyes", ChainedCommand: n}
	}))
	if c.Position() != (execTestSource{}).Position() {
		t.Errorf("anchored with no entity moved to %v", c.Position())
	}

	// A ^ position after rotated 0 0 is forward along +z.
	c, _ = run(chainOf(rec,
		func(n command.Chain) vanilla.ExecuteStep {
			return vanilla.ExecuteRotated{Yaw: command.RelativeFloat{}, Pitch: command.RelativeFloat{}, ChainedCommand: n}
		},
		func(n command.Chain) vanilla.ExecuteStep {
			return vanilla.ExecutePositioned{Position: command.Position{X: command.Coord{Local: true}, Y: command.Coord{Local: true}, Z: command.Coord{Local: true, Value: 2}}, ChainedCommand: n}
		},
	))
	if d := c.Position().Sub(mgl32.Vec3{10.5, 64.25, -1.75}); d.Len() > 1e-4 {
		t.Errorf("^ ^ ^2 facing south: %v", c.Position())
	}
}

// TestExecuteAlignAxes keeps BDS's rule: each of x, y and z at most once, nothing else.
func TestExecuteAlignAxes(t *testing.T) {
	var got []*player.ContextSource
	rec := recordStep{got: &got}
	for axes, ok := range map[string]bool{"xyz": true, "zx": true, "y": true, "": true, "xx": false, "q": false, "xyzx": false, "X": false} {
		got = got[:0]
		out := &command.Output{}
		vanilla.StartExecute(vanilla.ExecuteAlign{Axes: axes, ChainedCommand: command.Chain{Next: rec}}, execTestSource{}, out)
		failed := slices.ContainsFunc(out.Messages(), func(m command.Message) bool { return m.Text == "commands.execute.align.invalidInput" })
		if ok == failed || ok != (len(got) == 1) {
			t.Errorf("align %q: failed %v, ran %d", axes, failed, len(got))
		}
	}
}

// TestExecuteConditionLines checks the lines an if or unless ends with.
func TestExecuteConditionLines(t *testing.T) {
	line := func(word string, pass bool, count int, withCount bool) command.Message {
		out := &command.Output{}
		x := &vanilla.ExecuteRun{Out: out}
		x.Condition(nil, word, "entity", pass, count, withCount, command.Optional[command.Chain]{})
		m := out.Messages()
		if len(m) != 1 {
			t.Fatalf("%d lines", len(m))
		}
		return m[0]
	}
	if m := line("if", true, 0, false); !m.Success || m.Text != "commands.execute.trueCondition" {
		t.Errorf("if passed: %+v", m)
	}
	if m := line("unless", true, 0, false); m.Success || m.Text != "commands.execute.falseCondition" || !slices.Equal(m.Params, []string{"unless", "entity"}) {
		t.Errorf("unless failed: %+v", m)
	}
	if m := line("if", true, 4, true); !m.Success || m.Text != "commands.execute.trueConditionWithCount" || !slices.Equal(m.Params, []string{"4"}) {
		t.Errorf("if passed with count: %+v", m)
	}
}
