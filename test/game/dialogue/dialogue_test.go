package dialogue_test

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/helix-bedrock/helix/game/dialogue"
)

// scenes is a scene file of a pack: s1 with all a scene may have, s2 with texts of the raw kind.
const scenes = `{"format_version": "1.17", "minecraft:npc_dialogue": {"scenes": [
	{"scene_tag": "s1", "npc_name": "Bob", "text": "Hello", "on_open_commands": ["/say open"],
	 "on_close_commands": ["/say close"], "buttons": [{"name": "One", "commands": ["/say <1>", "/say 2"]}]},
	{"scene_tag": "s2", "text": {"rawtext": [{"text": "Raw"}]}}]}}`

// packOf is a pack with the files named.
func packOf(files map[string]string) fs.FS {
	p := fstest.MapFS{}
	for name, text := range files {
		p[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return p
}

// TestLoad reads the scenes of two packs: the topmost pack has the word, and a broken file is told of and
// takes no other with it.
func TestLoad(t *testing.T) {
	t.Parallel()
	top := packOf(map[string]string{
		"dialogue/a.json":   `{"format_version": "1.17", "minecraft:npc_dialogue": {"scenes": [{"scene_tag": "s2", "text": "top"}]}}`,
		"dialogue/bad.json": `{`,
	})
	l, problems := dialogue.Load([]fs.FS{top, packOf(map[string]string{"dialogue/d.json": scenes})})
	if len(problems) != 1 {
		t.Errorf("problems %v, want that of bad.json", problems)
	}
	s1, ok := l.Find("s1")
	if !ok || s1.Tag != "s1" || s1.NPCName != "Bob" || s1.Text != "Hello" {
		t.Fatalf("s1 is %+v, %v", s1, ok)
	}
	modes := make([]dialogue.Mode, 0, len(s1.Actions))
	for _, a := range s1.Actions {
		modes = append(modes, a.Mode)
	}
	if len(modes) != 3 || modes[0] != dialogue.ModeButton {
		t.Errorf("s1 has actions of the modes %v, want its button first of three", modes)
	}
	if s2, ok := l.Find("s2"); !ok || s2.Text != "top" {
		t.Errorf("s2 is %+v, %v, want that of the topmost pack", s2, ok)
	}
	for _, tag := range []string{"", "S1", "nosuch"} {
		if _, ok := l.Find(tag); ok {
			t.Errorf("a scene %q was found", tag)
		}
	}
}

// TestRawText keeps a raw text as the JSON clients read it from.
func TestRawText(t *testing.T) {
	t.Parallel()
	l, _ := dialogue.Load([]fs.FS{packOf(map[string]string{"dialogue/d.json": scenes})})
	s2, ok := l.Find("s2")
	if want := `{"rawtext":[{"text":"Raw"}]}` + "\n"; !ok || string(s2.Text) != want {
		t.Errorf("the text of s2 is %q, want %q", s2.Text, want)
	}
}

// TestActionsText writes actions the two ways BDS does, and reads its own writing again.
func TestActionsText(t *testing.T) {
	t.Parallel()
	const typed = `[{"button_name":"Go","data":[],"mode":0,"text":"\n  /say <go> \r\n","type":1}]`
	l := dialogue.TypedActions(typed)
	if len(l) != 1 || len(l[0].Commands) != 1 || l[0].Commands[0].Line != "/say <go>" {
		t.Fatalf("typed actions are %+v", l)
	}
	if p := l.Packet(); !strings.HasPrefix(p, `[{"button_name":"Go","data":[{"cmd_line":"/say <go>","cmd_ver":`) || strings.Count(p, "\n") != 1 {
		t.Errorf("on one line: %q", p)
	}
	data := l.Data()
	if !strings.HasPrefix(data, "[\n   {\n      \"button_name\" : \"Go\",\n      \"data\" : [\n         {\n") {
		t.Errorf("over several lines: %q", data)
	}
	if again := dialogue.SavedActions(data).Data(); again != data {
		t.Errorf("read again it is %q, want %q", again, data)
	}
	for _, text := range []string{"", "notjson", "[]"} {
		if got := dialogue.TypedActions(text); got.Data() != "" || got.Packet() != "" {
			t.Errorf("%q gives %+v, want nothing", text, got)
		}
	}
}

// TestTypedActions reads what clients send for an NPC as recorded from BDS 1.26.70: the text of an action is
// its commands, an object without all it needs does nothing, and an unreadable command takes its action along.
func TestTypedActions(t *testing.T) {
	t.Parallel()
	const idle = `[{"button_name":"","data":[],"mode":1,"text":"","type":1}]` + "\n"
	for typed, want := range map[string]string{
		`[{"button_name":"U","data":null,"mode":0,"text":"https://example.com","type":0}]`: `[{"button_name":"U","mode":0,"text":"https://example.com","type":0}]` + "\n",
		`[{"button_name":"N","mode":0,"text":"","type":1}]`:                                `[{"button_name":"N","data":[],"mode":0,"text":"","type":1}]` + "\n",
		`[{"button_name":"T","mode":0,"text":"/say t","type":7}]`:                          idle,
		`[{"button_name":"F","mode":0.0,"text":"f","type":1}]`:                             idle,
		`[{"button_name":"1"}]`: idle,
		`[null]`:                idle,
		`[1,2]`:                 "",
		`[{"button_name":"V","data":[{"cmd_line":"/say v"}],"mode":0,"text":"/say v","type":1}]`: "",
		`{"button_name":"1"}`: "",
	} {
		if got := dialogue.TypedActions(typed).Packet(); got != want {
			t.Errorf("%s is read as %q, want %q", typed, got, want)
		}
	}
	const saved = `[{"button_name":"S","data":[{"cmd_line":"/say s","cmd_ver":45}],"mode":0,"text":"other","type":1}]`
	if l := dialogue.SavedActions(saved); len(l) != 1 || len(l[0].Commands) != 1 || l[0].Commands[0].Version != 45 {
		t.Errorf("saved actions are %+v, want the command and its version kept", l)
	}
}
