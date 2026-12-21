package sim

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/player"
	"github.com/helix-bedrock/protocol/packet"
)

// commandCase is a command line and the answer BDS 1.26.70 gave it: + or -, then the key
// without "commands." and its parameters, one per message. A line with no answer is only set-up.
type commandCase struct{ line, want string }

// runCommandCases joins an operator called Probe and runs the cases in order.
func runCommandCases(t *testing.T, cases []commandCase) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	w, err := Start(ctx, Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat latencies
	b, err := newBot(ctx, w.memory, "Probe", 1, &lat, packet.IDCommandOutput)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player online", func() bool { return len(w.Server.Players()) == 1 })
	p, _ := w.Host.FindName("Probe")
	done := make(chan struct{})
	p.Run(func(p *player.Player) { p.SetPermission(player.PermissionOperator); close(done) })
	<-done
	for i, c := range cases {
		time.Sleep(250 * time.Millisecond) // a player earns a command every 4 ticks
		if err := b.send(&packet.CommandRequest{CommandLine: c.line}); err != nil {
			t.Fatal(err)
		}
		var o *packet.CommandOutput
		eventually(t, "the answer to "+c.line, func() bool {
			got := b.Received(packet.IDCommandOutput)
			if len(got) <= i {
				return false
			}
			o, _ = got[i].(*packet.CommandOutput)
			return o != nil
		})
		lines := make([]string, 0, len(o.OutputMessages))
		for _, m := range o.OutputMessages {
			sign := "-"
			if m.Success {
				sign = "+"
			}
			s := sign + strings.TrimPrefix(m.Message, "commands.")
			if len(m.Parameters) > 0 {
				s += fmt.Sprintf(" %q", m.Parameters)
			}
			lines = append(lines, s)
		}
		if got := strings.Join(lines, " | "); c.want != "" && got != c.want {
			t.Errorf("/%s\n got %s\nwant %s", c.line, got, c.want)
		}
	}
}

// TestBlockCommands runs /setblock, /fill, /clone and the testfor commands against the answers
// a running BDS gave (block names as Helix writes them).
func TestBlockCommands(t *testing.T) {
	runCommandCases(t, []commandCase{
		{"tp @s 0 100 0", ""},
		{"setblock 5 100 5 stone", `+setblock.success`},
		{"setblock 5 100 5 stone", `-setblock.noChange`},
		{"setblock 5 100 5 dirt keep", `-setblock.noChange`},
		{"setblock 5 100 5 minecraft:dirt destroy", `+setblock.success`},
		{"setblock 5 100 5 air destroy", `+setblock.success`},
		{"setblock 5 100 5 air", `-setblock.noChange`},
		{"setblock 5 400 5 stone", `-setblock.noChange`},
		{"setblock 50000 0 5 stone", `-setblock.outOfWorld`},
		{"setblock 5 100 5 nosuchblock", `-generic.syntax ["k 5 100 5 " "nosuchblock" ""]`},
		{`setblock 5 100 5 oak_log ["pillar_axis"="x"]`, `+setblock.success`},
		{`testforblock 5 100 5 oak_log ["pillar_axis"="x"]`, `+testforblock.success ["5" "100" "5"]`},
		{`testforblock 5 100 5 oak_log ["pillar_axis"="y"]`, `-testforblock.failed.data ["5" "100" "5"]`},
		{`testforblock 5 100 5 oak_log`, `+testforblock.success ["5" "100" "5"]`},
		{`testforblock 5 100 5 stone`, `-testforblock.failed.tile ["5" "100" "5" "Oak Log" "Stone"]`},
		{`setblock 5 100 5 oak_log ["pillar_axis"="q"]`, `-blockstate.valueError ["pillar_axis" "minecraft:oak_log"]`},
		{`setblock 5 100 5 oak_log ["nosuch"="x"]`, `-blockstate.stateError ["nosuch" "minecraft:oak_log"]`},
		{`setblock 5 100 5 oak_log ["pillar_axis"=true]`, `-blockstate.valueError ["pillar_axis" "minecraft:oak_log"]`},
		{`setblock 5 100 5 oak_stairs ["upside_down_bit"=true,"weirdo_direction"=2]`, `+setblock.success`},
		{`testforblock 5 100 5 oak_stairs ["weirdo_direction"=2]`, `+testforblock.success ["5" "100" "5"]`},
		{"setblock 9 100 5 torch", `+setblock.success`},
		{"testforblock 9 100 5 air", `+testforblock.success ["9" "100" "5"]`},
		{"setblock 9 100 5 lever", `+setblock.success`},
		{"testforblock 9 100 5 lever", `+testforblock.success ["9" "100" "5"]`},
		{"setblock 9 100 5 stone_button", `+setblock.success`},
		{"testforblock 9 100 5 air", `+testforblock.success ["9" "100" "5"]`},
		{"setblock 20 100 5 grass_block", `+setblock.success`},
		{"setblock 20 101 5 wheat", `+setblock.success`},
		{"testforblock 20 101 5 wheat", `+testforblock.success ["20" "101" "5"]`},
		{"setblock 9 100 5 wooden_door", `+setblock.success`},
		{"testforblock 9 101 5 wooden_door", `+testforblock.success ["9" "101" "5"]`},
		{"fill 5 100 5 7 102 7 stone", `+fill.success ["27"]`},
		{"fill 5 100 5 7 102 7 stone", `-fill.success ["0"]`},
		{"fill 5 100 5 7 102 7 glass hollow", `+fill.success ["27"]`},
		{"fill 5 100 5 7 102 7 dirt outline", `+fill.success ["26"]`},
		{"fill 5 100 5 7 102 7 stone replace dirt", `+fill.success ["26"]`},
		{"fill 5 100 5 7 102 7 gold_block keep", `+fill.success ["1"]`},
		{"fill 5 100 5 7 102 7 dirt destroy", `+fill.success ["27"]`},
		{"fill 0 100 0 40 140 40 stone", `-fill.tooManyBlocks ["68921" "32768"]`},
		{"fill 5 310 5 5 330 5 stone", `-fill.outOfWorld`},
		{`fill 5 100 5 7 102 7 oak_log ["pillar_axis"="x"]`, `+fill.success ["27"]`},
		{`fill 5 100 5 7 102 7 stone replace oak_log ["pillar_axis"="y"]`, `-fill.success ["0"]`},
		{"fill 5 100 5 7 102 7 stone replace oak_log", `+fill.success ["27"]`},
		{"clone 5 100 5 7 102 7 10 100 10", `+clone.success ["27"]`},
		{"clone 5 100 5 7 102 7 6 100 6", `-clone.noOverlap`},
		{"clone 5 100 5 7 102 7 15 100 5 filtered normal gold_block", `-clone.failed`},
		{"clone 5 100 5 7 102 7 15 319 5", `-generic.outOfWorld`},
		{"testforblocks 5 100 5 7 102 7 10 100 10", `+compare.success ["27"]`},
		{"clone 5 100 5 7 102 7 6 100 6 masked move", `+clone.success ["27"]`},
		{"testforblock 5 100 5 air", `+testforblock.success ["5" "100" "5"]`},
		{"testforblock 8 102 8 stone", `+testforblock.success ["8" "102" "8"]`},
		{"testforblocks 5 100 5 7 102 7 10 100 10", `-compare.failed`},
		{"setblock 1 100 1 chest", `+setblock.success`},
		{"clone 1 100 1 1 100 1 2 100 1 replace move", `+clone.success ["1"]`},
		{"testforblock 2 100 1 chest", `+testforblock.success ["2" "100" "1"]`},
		{"testfor @s", `+testfor.success ["Probe"]`},
		{"testfor @e[type=cow]", `-generic.noTargetMatch`},
		{"execute positioned 1 100 1 run setblock ~~~ gold_block", `+setblock.success`},
		{"testforblock 1 100 1 gold_block", `+testforblock.success ["1" "100" "1"]`},
	})
}
