package command_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol"
)

// chainWord is a chained test command's first word, sent as one enum per word list.
type chainWord string

// Type is the list's name.
func (chainWord) Type() string { return "Option_Test" }

// Options are the words.
func (chainWord) Options(command.Source) []string { return []string{"as", "if"} }

// chainAs is "/chain as|if <who> <chain>": it notes the selector and runs the rest.
type chainAs struct {
	// Sub is the first word.
	Sub chainWord
	// Who is the selector, left unresolved.
	Who command.Targets
	// Chain is the rest.
	Chain command.Chain
}

// Run notes the selector and runs the rest.
func (c chainAs) Run(src command.Source, out *command.Output) {
	out.Print("as " + c.Who.Selector.String())
	if c.Chain.Next != nil {
		c.Chain.Next.Run(src, out)
	}
}

// chainRun is "/chain run <command>": it runs the command.
type chainRun struct {
	// Run_ is the word "run".
	Run_ command.Literal `cmd:"run"`
	// Command is the command to run.
	Command command.CommandLine
}

// Run runs the command.
func (c chainRun) Run(src command.Source, out *command.Output) { out.Append(c.Command.Run(src)) }

// TestChain reads a chained command: the rest of the line against the same overloads,
// selectors left unresolved, and a command line checked as it is read and run later.
func TestChain(t *testing.T) {
	m := command.NewManager(nil)
	if err := m.Add("minecraft", command.Spec{Name: "time", Overloads: []command.Runnable{setTime{}}}); err != nil {
		t.Fatal(err)
	}
	if err := m.Add("minecraft", command.Spec{Name: "chain", Overloads: []command.Runnable{chainAs{}, chainRun{}}}); err != nil {
		t.Fatal(err)
	}
	src := &testSource{perm: command.Owner}
	out := m.Execute(src, "/chain as @e[type=cow] if nobody run time set 5")
	lines := make([]string, 0, len(out.Messages()))
	for _, msg := range out.Messages() {
		lines = append(lines, msg.Text)
	}
	if want := []string{"as @e[type=cow]", "as nobody", "set 5"}; !slices.Equal(lines, want) || out.Successes() != 3 {
		t.Errorf("chain ran %v (%d successes), want %v", lines, out.Successes(), want)
	}
	if len(src.got) != 0 {
		t.Errorf("a chained command's selectors were resolved while reading: %v", src.got)
	}

	// The command after run is checked with the rest of the line: an error points into it.
	out = m.Execute(src, "/chain as @a run time set x")
	if msg := out.Messages(); len(msg) != 1 || msg[0].Text != command.KeySyntax || !slices.Equal(msg[0].Params, []string{" time set ", "x", ""}) {
		t.Errorf("bad number after run: %+v", msg)
	}
	out = m.Execute(src, "/chain as @a run nothing")
	if msg := out.Messages(); len(msg) != 1 || msg[0].Text != command.KeySyntax || msg[0].Params[1] != "nothing" {
		t.Errorf("unknown command after run: %+v", msg)
	}
	out = m.Execute(src, "/chain as @a")
	if msg := out.Messages(); len(msg) != 1 || msg[0].Text != command.KeySyntax {
		t.Errorf("chain left out: %+v", msg)
	}
	// A command the source may not run is unknown after run too.
	if err := m.Add("minecraft", command.Spec{Name: "secret", Permission: command.Admin, Overloads: []command.Runnable{setTime{}}}); err != nil {
		t.Fatal(err)
	}
	out = m.Execute(&testSource{perm: command.GameDirectors}, "/chain run secret set 1")
	if msg := out.Messages(); len(msg) != 1 || msg[0].Text != command.KeySyntax {
		t.Errorf("command above the source's level after run: %+v", msg)
	}
}

// TestChainPacket sends a chained command as BDS sends /execute: chaining overloads, the
// chained argument pointing at the command's subcommand set, and each first word in it.
func TestChainPacket(t *testing.T) {
	m := command.NewManager(nil)
	if err := m.Add("minecraft", command.Spec{Name: "chain", Overloads: []command.Runnable{chainAs{}, chainRun{}}}); err != nil {
		t.Fatal(err)
	}
	pk := m.Packet(&testSource{perm: command.Owner})
	if len(pk.Commands) != 1 || !slices.Equal(pk.Commands[0].ChainedSubcommandOffsets, []uint32{0}) {
		t.Fatalf("commands: %+v", pk.Commands)
	}
	if !slices.Equal(pk.ChainedSubcommandValues, []string{"as", "if", "run"}) || len(pk.ChainedSubcommands) != 1 {
		t.Fatalf("chained words %v, sets %+v", pk.ChainedSubcommandValues, pk.ChainedSubcommands)
	}
	set := pk.ChainedSubcommands[0]
	if set.Name != "ChainChainedOption_0" || len(set.Values) != 3 {
		t.Fatalf("set: %+v", set)
	}
	for i, v := range set.Values {
		if v.Index != uint32(i) || !strings.HasPrefix(pk.Enums[v.Value].Type, map[int]string{0: "Option_Test", 1: "Option_Test", 2: "run"}[i]) {
			t.Errorf("word %d: %+v (enum %q)", i, v, pk.Enums[v.Value].Type)
		}
	}
	as, run := pk.Commands[0].Overloads[0], pk.Commands[0].Overloads[1]
	if !as.Chaining || !run.Chaining {
		t.Error("overloads not chaining")
	}
	if p := as.Parameters[2]; p.Type != protocol.CommandArgValid|protocol.CommandArgTypeChainedCommand || p.Options != protocol.ParamOptionAsChainedCommand {
		t.Errorf("chained argument: %+v", p)
	}
	if p := run.Parameters[1]; p.Type != protocol.CommandArgValid|command.ArgTypeCommandLine || p.Options != protocol.ParamOptionHasSemanticConstraint {
		t.Errorf("command argument: %+v", p)
	}
}
