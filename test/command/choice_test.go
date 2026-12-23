package command_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// offered are the options a client has for each argument of a command's overload.
func offered(t *testing.T, pk *packet.AvailableCommands, name string, overload int) (out [][]string) {
	t.Helper()
	for _, c := range pk.Commands {
		if c.Name != name {
			continue
		}
		for _, p := range c.Overloads[overload].Parameters {
			var options []string
			if p.Type&protocol.CommandArgEnum != 0 {
				for _, i := range pk.Enums[p.Type&0xffff].ValueIndices {
					options = append(options, pk.EnumValues[i])
				}
			}
			out = append(out, options)
		}
	}
	return out
}

// Choices reach the client as suggestions, also when lists share a name, and only they run.
func TestChoice(t *testing.T) {
	m := command.NewManager(nil)
	var got []string
	run := func(_ command.Source, a command.Args, _ *command.Output) {
		got = append(got, a.String("mode"), a.String("home"))
	}
	c, err := command.NewBuilder("clock", "").
		Overload(run, command.Lit("set"), command.Choice("mode", "day", "night")).
		Overload(run, command.Lit("go"), command.ChoiceFunc("home", func(src command.Source) []string { return []string{src.Name()} }).AsOptional()).
		Overload(run, command.Lit("all"), command.Choice("mode", "on", "off")).
		Build()
	if err != nil {
		t.Fatal(err)
	}
	m.Register("a", c)
	other, err := command.NewBuilder("other", "").Overload(run, command.Param("word", sameName(""))).Build()
	if err != nil {
		t.Fatal(err)
	}
	m.Register("b", other)

	pk := m.Packet(&testSource{})
	for i, want := range [][][]string{{{"set"}, {"day", "night"}}, {{"go"}, {"tester"}}, {{"all"}, {"on", "off"}}} {
		if o := offered(t, pk, "clock", i); !slices.EqualFunc(o, want, slices.Equal) {
			t.Errorf("overload %d offers %v, want %v", i, o, want)
		}
	}
	if o := offered(t, pk, "other", 0); !slices.EqualFunc(o, [][]string{{"x", "y"}}, slices.Equal) {
		t.Errorf("a list named as a word offers %v", o)
	}
	names := map[string]bool{}
	for _, e := range pk.Enums {
		if names[e.Type] {
			t.Errorf("two lists are named %s", e.Type)
		}
		names[e.Type] = true
	}
	for _, line := range []string{"clock set night", "clock go tester", "clock go"} {
		if out := m.Execute(&testSource{}, line); out.Failed() {
			t.Errorf("%s: %+v", line, out.Messages())
		}
	}
	if want := []string{"night", "", "", "tester", "", ""}; !slices.Equal(got, want) {
		t.Errorf("read %q, want %q", got, want)
	}
	if out := m.Execute(&testSource{}, "clock set on"); !out.Failed() {
		t.Error("a word of another list was taken")
	}
}

// sameName is a list with the name of a command's word.
type sameName string

func (sameName) Type() string                    { return "set" }
func (sameName) Options(command.Source) []string { return []string{"x", "y"} }
