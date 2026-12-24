package command_test

import (
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol"
)

// testSource is a source at 10 64 -5 that finds one player, "Steve".
type testSource struct {
	perm command.Permission
	got  []command.Selector
}

type namedTarget string

func (n namedTarget) Name() string { return string(n) }

func (s *testSource) Name() string                   { return "tester" }
func (s *testSource) Permission() command.Permission { return s.perm }
func (s *testSource) Position() mgl32.Vec3           { return mgl32.Vec3{10, 64, -5} }
func (s *testSource) Rotation() (yaw, pitch float32) { return 0, 0 }
func (s *testSource) Targets(sel command.Selector) []command.Target {
	s.got = append(s.got, sel)
	if sel.Kind != "" || strings.EqualFold(sel.Name, "steve") {
		return []command.Target{namedTarget("Steve")}
	}
	return nil
}

// mode is a plugin's enum.
type mode string

func (mode) Type() string                    { return "TestMode" }
func (mode) Options(command.Source) []string { return []string{"easy", "hard"} }

// warp is a dynamic enum.
type warp string

func (warp) Type() string { return "Warp" }
func (warp) Dynamic()     {}

// team is a dynamic enum whose words start with a #.
type team string

func (team) Type() string   { return "Team" }
func (team) Dynamic()       {}
func (team) Prefix() string { return "#" }

type setTime struct {
	Set    command.Literal `cmd:"set"`
	Amount int
}

func (c setTime) Run(_ command.Source, out *command.Output) { out.Printf("set %d", c.Amount) }

type giveCmd struct {
	Player command.Targets
	Item   command.Item `cmd:"itemName"`
	Amount command.Optional[int32]
}

func (c giveCmd) Run(_ command.Source, out *command.Output) {
	out.Printf("%s %s %d %v", c.Player.List[0].Name(), c.Item, c.Amount.Value, c.Amount.Set)
}

type tpCmd struct {
	To command.Position `cmd:"destination"`
}

func (c tpCmd) Run(src command.Source, out *command.Output) { out.Printf("%v", c.To.Resolve(src)) }

type modeCmd struct{ Mode mode }

func (c modeCmd) Run(_ command.Source, out *command.Output) { out.Print(string(c.Mode)) }

func testManager(t *testing.T) *command.Manager {
	t.Helper()
	m := command.NewManager(nil)
	m.SetEnumOptions("Item", []string{"apple", "minecraft:apple"})
	for _, s := range []command.Spec{
		{Name: "time", Overloads: []command.Runnable{setTime{}}, Permission: command.GameDirectors},
		{Name: "give", Overloads: []command.Runnable{giveCmd{}}},
		{Name: "tp", Aliases: []string{"teleport"}, Overloads: []command.Runnable{tpCmd{}}},
		{Name: "mode", Overloads: []command.Runnable{modeCmd{}}},
	} {
		if err := m.Add("test", s); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

// first is the first line of an output.
func first(o *command.Output) command.Message {
	if m := o.Messages(); len(m) > 0 {
		return m[0]
	}
	return command.Message{}
}

func TestExecute(t *testing.T) {
	m := testManager(t)
	op := &testSource{perm: command.Owner}
	cases := map[string]string{
		"/time set 100":                "set 100",
		"give Steve apple":             "Steve apple 0 false",
		"give @a[r=5] apple 12":        "Steve apple 12 true",
		"tp 1 2 3":                     "[1.5 2 3.5]",
		"tp -5 -5 -5":                  "[-4.5 -5 -4.5]",
		"tp 5.0 64 5.":                 "[5 64 5]",
		"tp 0 64 -0":                   "[0.5 64 0.5]",
		"tp ~1 5 3":                    "[11 5 3.5]",
		"tp ^ ^ ^2":                    "[10 64 -3]",
		"teleport ~1 ~ ~-1":            "[11 64 -6]",
		"tp ~~1~":                      "[10 65 -5]",
		"mode HARD":                    "hard",
		`give "Steve" minecraft:apple`: "Steve minecraft:apple 0 false",
	}
	for line, want := range cases {
		if got := first(m.Execute(op, line)); !got.Success || got.Text != want {
			t.Errorf("%q: %+v, want %q", line, got, want)
		}
	}
	found := false
	for _, sel := range op.got {
		found = found || sel.Kind == "a" && len(sel.Args) == 1 && sel.Args[0] == (command.SelectorArg{Key: "r", Value: "5"})
	}
	if !found {
		t.Errorf("selectors %+v", op.got)
	}
}

func TestExecuteErrors(t *testing.T) {
	m := testManager(t)
	cases := []struct {
		perm   command.Permission
		line   string
		key    string
		params []string
	}{
		{command.Any, "time set 1", command.KeyPermission, []string{"time"}},
		{command.Owner, "nope a b", command.KeySyntax, []string{"", "nope", " a b"}},
		{command.Owner, "time set x", command.KeySyntax, []string{"time set ", "x", ""}},
		{command.Owner, "time set 99999999999", command.KeyNum, []string{"99999999999"}},
		{command.Owner, "time sett 1", command.KeySyntax, []string{"time ", "sett", " 1"}},
		{command.Owner, "time set 1 2", command.KeySyntax, []string{"ime set 1 ", "2", ""}},
		{command.Owner, "give Alex apple", command.KeyNoTarget, nil},
		{command.Owner, "give Steve pear", command.KeySyntax, []string{"ive Steve ", "pear", ""}},
		{command.Owner, "tp 1 2", command.KeySyntax, []string{"tp 1 2", "", ""}},
		{command.Owner, "tp ^1 2 3", command.KeySyntax, []string{"tp ^1 ", "2", " 3"}},
	}
	for _, c := range cases {
		got := first(m.Execute(&testSource{perm: c.perm}, c.line))
		if got.Success || got.Text != c.key || strings.Join(got.Params, "|") != strings.Join(c.params, "|") {
			t.Errorf("%q: %+v, want %s %q", c.line, got, c.key, c.params)
		}
	}
}

// TestPermissionBeforeTargets checks that a command a source may not run is refused before anyone looks
// for who it means, but not before it reads right.
func TestPermissionBeforeTargets(t *testing.T) {
	m := testManager(t)
	if err := m.Add("test", command.Spec{Name: "take", Permission: command.Admin, Overloads: []command.Runnable{giveCmd{}}}); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]string{"take Alex apple": command.KeyPermission, "take Alex pear": command.KeySyntax} {
		if got := first(m.Execute(&testSource{perm: command.Any}, line)); got.Success || got.Text != want {
			t.Errorf("%q: %+v, want %s", line, got, want)
		}
	}
}

func TestBuilderAndReplace(t *testing.T) {
	m := testManager(t)
	c, err := command.NewBuilder("warp", "Goes to a warp.").Alias("w").Overload(func(_ command.Source, a command.Args, out *command.Output) {
		out.Printf("%s %d %v", a.String("name"), a.Int("times"), a.Has("times"))
	}, command.Lit("go"), command.Param("name", warp("")), command.Opt("times", 0)).Build()
	if err != nil {
		t.Fatal(err)
	}
	m.Register("plugin", c)
	m.SetEnumOptions("Warp", []string{"spawn", "shop"})
	if got := first(m.Execute(&testSource{}, "w go shop")); got.Text != "shop 0 false" {
		t.Fatalf("warp: %+v", got)
	}
	// Replacing tp also takes its alias away.
	if err := m.Add("plugin", command.Spec{Name: "tp", Overloads: []command.Runnable{modeCmd{}}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Command("teleport"); ok {
		t.Error("old alias kept")
	}
	if !slicesEqual(m.DynamicEnums(), []string{"Warp"}) {
		t.Errorf("dynamic %v", m.DynamicEnums())
	}
}

func TestPacket(t *testing.T) {
	m := testManager(t)
	pk := m.Packet(&testSource{perm: command.Any})
	names := map[string]protocol.Command{}
	for _, c := range pk.Commands {
		names[c.Name] = c
	}
	if c, ok := names["time"]; !ok || c.PermissionLevel == byte(command.Any) {
		t.Errorf("a visitor is told of every command and the level it needs, got %+v", c)
	}
	give := names["give"].Overloads[0].Parameters
	item := give[1]
	if item.Name != "itemName" || item.Type&protocol.CommandArgEnum == 0 || pk.Enums[item.Type&0xffff].Type != "Item" {
		t.Fatalf("item param %+v", item)
	}
	if !give[2].Optional || give[0].Type != protocol.CommandArgValid|protocol.CommandArgTypeTarget {
		t.Errorf("give params %+v", give)
	}
	tp := names["tp"]
	if tp.AliasesOffset == ^uint32(0) || pk.Enums[tp.AliasesOffset].Type != "tpCommandAliases" {
		t.Errorf("aliases %+v", tp)
	}
}

func TestPanicRecovered(t *testing.T) {
	m := command.NewManager(nil)
	c, _ := command.NewBuilder("boom", "").Overload(func(command.Source, command.Args, *command.Output) { panic("x") }).Build()
	m.Register("plugin", c)
	if got := first(m.Execute(&testSource{}, "boom")); got.Text != command.KeyException {
		t.Fatalf("%+v", got)
	}
}

func slicesEqual(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }

// scaleCmd takes one plain number.
type scaleCmd struct{ By float32 }

// Run prints the number.
func (c scaleCmd) Run(_ command.Source, out *command.Output) { out.Printf("%v", c.By) }

// TestNumbersFinite checks that NaN, infinity and numbers past a 32-bit float are refused,
// as BDS reads command numbers as such floats, so no position or time becomes one.
func TestNumbersFinite(t *testing.T) {
	m := testManager(t)
	if err := m.Add("test", command.Spec{Name: "scale", Overloads: []command.Runnable{scaleCmd{}}}); err != nil {
		t.Fatal(err)
	}
	huge := "1" + strings.Repeat("0", 40)
	for _, line := range []string{"scale NaN", "scale inf", "scale -Infinity", "scale " + huge, "tp " + huge + " 0 0", "tp ~" + huge + " 0 0"} {
		if got := first(m.Execute(&testSource{perm: command.Owner}, line)); got.Success {
			t.Errorf("%q ran: %+v", line, got)
		}
	}
	if got := first(m.Execute(&testSource{perm: command.Owner}, "scale 2.5")); !got.Success || got.Text != "2.5" {
		t.Errorf("scale 2.5: %+v", got)
	}
}

// TestDynamicWords checks which words a soft enum takes, with and without a prefix: those of a
// string argument, so no number.
func TestDynamicWords(t *testing.T) {
	c, err := command.NewBuilder("go", "Goes there.").Overload(func(_ command.Source, a command.Args, out *command.Output) {
		out.Printf("warp %s", a.String("to"))
	}, command.Param("to", warp(""))).Overload(func(_ command.Source, a command.Args, out *command.Output) {
		out.Printf("team %s", a.String("to"))
	}, command.Param("to", team(""))).Build()
	if err != nil {
		t.Fatal(err)
	}
	m := command.NewManager(nil)
	m.Register("plugin", c)
	for line, want := range map[string]string{
		"5a": "warp 5a", ".5": "warp .5", `"5"`: "warp 5", "a:b": "warp a:b", "*": "warp *", "#a": "team #a",
		"5": "", "-5": "", "5.5": "", "@s": "", "~": "", "a/b": "", "#5": "", "#": "", "a!": "",
	} {
		if got := first(m.Execute(&testSource{}, "go "+line)); got.Success != (want != "") || want != "" && got.Text != want {
			t.Errorf("%s: got %+v, want %q", line, got, want)
		}
	}
}
