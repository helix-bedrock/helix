package commandblock_test

import (
	"maps"
	"testing"

	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/block/commandblock"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// cartRuns gives the cart one tick for each letter of rail, '1' on a powered activator rail and '0' off it,
// and returns the ticks it ran in as '1's.
func (w *testWorld) cartRuns(r *world.Region, c *commandblock.Cart, rail string) string {
	out := make([]byte, len(rail))
	for i := range rail {
		c.LastExecution = r.CurrentTick() - 1
		before := len(w.ran)
		c.Tick(r, rail[i] == '1', w.rules, func(name, text string) (uint32, command.Message) {
			return w.RunCommand(r, cube.Pos{}, name, text)
		})
		out[i] = '0'
		if len(w.ran) > before {
			out[i] = '1'
		}
	}
	return string(out)
}

// TestCartRate checks when a command block minecart runs, as measured on BDS 1.26.70: once every delay+1
// ticks, at once or after the delay, and with the wait standing still off the rail.
func TestCartRate(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	w.run(func(r *world.Region) {
		for _, c := range []struct {
			delay      int32
			first      bool
			rail, want string
		}{
			{0, true, "1111", "1111"},
			{0, false, "1111", "1111"},
			{1, true, "11111", "10101"},
			{3, true, "111111111", "100010001"},
			{3, false, "111111111", "000100010"},
			{3, true, "1100111", "1000001"},
			{3, true, "0000", "0000"},
		} {
			cart := commandblock.NewCart()
			cart.Edit(commandblock.Edit{Command: "say hi", TrackOutput: true, TickDelay: c.delay, ExecuteOnFirstTick: c.first})
			if got := w.cartRuns(r, cart, c.rail); got != c.want {
				t.Errorf("delay %d first %v on %s ran %s, want %s", c.delay, c.first, c.rail, got, c.want)
			}
		}
	})
}

// TestCartRulesOff checks that a cart runs nothing while the commandblocksenabled rule is off.
func TestCartRulesOff(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	w.rules.CommandBlocksEnabled = false
	w.run(func(r *world.Region) {
		cart := commandblock.NewCart()
		cart.Edit(commandblock.Edit{Command: "say hi", ExecuteOnFirstTick: true})
		if got := w.cartRuns(r, cart, "111"); got != "000" {
			t.Errorf("ran %s", got)
		}
	})
}

// TestCartEdit checks that a command that does not read says so at once, and that turning the output off
// keeps nothing.
func TestCartEdit(t *testing.T) {
	t.Parallel()
	cart := commandblock.NewCart()
	e := commandblock.Edit{Command: " bogus ", Name: "Bob", TrackOutput: true, Problem: &command.Message{Text: messagekey.CommandsGenericSyntax, Params: []string{"", "bogus", ""}}}
	cart.Edit(e)
	if cart.Command != "bogus" || cart.CustomName != "Bob" || cart.LastOutput != messagekey.CommandsGenericSyntax || !cart.TakeChange() {
		t.Errorf("edited to %+v", cart.Base)
	}
	e.TrackOutput = false
	cart.Edit(e)
	if cart.LastOutput != "" {
		t.Errorf("kept the output %q", cart.LastOutput)
	}
}

// TestCartSaves checks that a cart comes back as it was saved, running and in the middle of its wait.
func TestCartSaves(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	w.run(func(r *world.Region) {
		cart := commandblock.NewCart()
		cart.Edit(commandblock.Edit{Command: "say hi", Name: "Bob", TrackOutput: true, TickDelay: 7, ExecuteOnFirstTick: true})
		w.cartRuns(r, cart, "111")
		saved := map[string]any{}
		cart.Save(saved)
		again := map[string]any{}
		back := commandblock.LoadCart(saved)
		back.Save(again)
		if saved["CurrentTickCount"] != int32(5) || saved["Ticking"] != uint8(1) || saved["Version"] != version || saved["TickDelay"] != int32(7) {
			t.Errorf("saved %v", saved)
		}
		if !back.Ticking() || !maps.EqualFunc(saved, again, func(a, b any) bool {
			_, list := a.([]any)
			return list || a == b
		}) {
			t.Errorf("saved %v, came back as %v", saved, again)
		}
	})
}
