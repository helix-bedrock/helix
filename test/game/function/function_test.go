package function_test

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/function"
	"github.com/helix-bedrock/world/mcdb"
)

// errBad is what the test's check says of a line starting with bad.
var errBad = errors.New("bad line")

// check refuses lines starting with bad.
func check(line string) error {
	if strings.HasPrefix(line, "bad") {
		return errBad
	}
	return nil
}

// file is a file of a test pack.
func file(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }

// TestLoad checks what BDS 1.26.70 takes for a function and what it leaves out.
func TestLoad(t *testing.T) {
	t.Parallel()
	top := fstest.MapFS{
		"functions/a.mcfunction":        file("\xEF\xBB\xBF# comment\r\n\r\n \tsay a \r\nsay b"),
		"functions/deep/er.mcfunction":  file("say deep\n"),
		"functions/broken.mcfunction":   file("say fine\nbad one\n"),
		"functions/empty.mcfunction":    file(""),
		"functions/comments.mcfunction": file("# only\n"),
		"functions/readme.txt":          file("bad"),
		"functions/tick.json":           file(`{"values":["a","nosuch"]}`),
	}
	below := fstest.MapFS{
		"functions/a.mcfunction":      file("say below"),
		"functions/broken.mcfunction": file("say below"),
		"functions/B.mcfunction":      file("say B"),
		"functions/tick.json":         file(`{"values":["B"]}`),
	}
	l, problems := function.Load([]fs.FS{top, below, fstest.MapFS{}}, check)
	if len(problems) != 3 {
		t.Errorf("problems %v, want the broken one, the empty one and the unknown tick function", problems)
	}
	if want := []string{"B", "a", "comments", "deep/er"}; !slices.Equal(l.Names(), want) {
		t.Errorf("names %v, want %v", l.Names(), want)
	}
	a, ok := l.Find("a")
	if !ok || !slices.Equal(a.Lines, []string{"say a ", "say b"}) {
		t.Errorf("a is %+v", a)
	}
	if _, ok := l.Find("A"); ok {
		t.Error("found a by a name in capitals")
	}
	if tick := l.Tick(); len(tick) != 2 || tick[0].Name != "a" || tick[1].Name != "B" {
		t.Errorf("tick functions %v", tick)
	}
}

// store is level keys in memory.
type store map[string][]byte

// each calls fn for the keys with a prefix.
func (s store) each(prefix string, fn func(key string, value []byte) bool) error {
	for k, v := range s {
		if strings.HasPrefix(k, prefix) && !fn(k, v) {
			break
		}
	}
	return nil
}

// put keeps a value.
func (s store) put(key string, value []byte) error { s[key] = value; return nil }

// del drops one.
func (s store) del(key string) error { delete(s, key); return nil }

// TestScheduleSaved checks that what is scheduled is there again after the world was saved, and gone
// from the world once it ran or was cleared.
func TestScheduleSaved(t *testing.T) {
	t.Parallel()
	world := store{}
	s, err := function.LoadSchedule(world.each)
	if err != nil {
		t.Fatal(err)
	}
	s.AddTimed("a", 50, true)
	s.AddTimed("a", 30, false)
	s.AddTimed("b", 40, true)
	box := function.Waiting{
		Function: "a", Dimension: mcdb.Nether, Area: function.Area{Kind: function.Box, Lo: mcdb.ChunkPos{-2, 3}, Hi: mcdb.ChunkPos{4, 5}},
		Origin: function.Origin{Executor: -77, Placed: true, Dimension: mcdb.End, Position: mgl32.Vec3{1.5, 2, -3}, Yaw: 90, Pitch: -10, Asker: -5},
	}
	s.AddWaiting(box)
	s.AddWaiting(function.Waiting{Function: "b", Area: function.Area{Kind: function.TickingArea, Name: "Spot"}, Origin: function.Origin{Executor: -5, Asker: -5}})
	save := func(s *function.Schedule) *function.Schedule {
		t.Helper()
		if !s.Dirty() {
			t.Error("nothing to save")
		}
		if err := s.Save(world.put, world.del); err != nil {
			t.Fatal(err)
		}
		if s.Dirty() {
			t.Error("still something to save")
		}
		again, err := function.LoadSchedule(world.each)
		if err != nil {
			t.Fatal(err)
		}
		return again
	}
	s = save(s)
	if len(world) != 5 {
		t.Errorf("%d level keys, want 5", len(world))
	}
	waiting := s.Waiting()
	if len(waiting) != 2 {
		t.Fatalf("%d waiting, want 2", len(waiting))
	}
	for _, w := range waiting {
		switch {
		case w.Area.Kind == function.Box && (w.Area != box.Area || w.Origin != box.Origin || w.Dimension != box.Dimension):
			t.Errorf("box came back as %+v", w)
		case w.Area.Kind == function.TickingArea && (w.Area.Name != "Spot" || w.Origin.Executor != -5 || w.Origin.Placed):
			t.Errorf("ticking area came back as %+v", w)
		}
	}
	if s.DueBy(29) || !s.DueBy(30) {
		t.Error("due at another time than the earliest")
	}
	if due := s.Due(45); len(due) != 2 || due[0].Function != "a" || due[1].Function != "b" {
		t.Errorf("due %+v, want a then b", due)
	}
	if !s.Take(waiting[1]) || s.Take(waiting[1]) {
		t.Error("one that waits is taken once")
	}
	s = save(s)
	if n := s.Clear("a") + s.Clear("b"); n != 2 {
		t.Errorf("%d cleared, want the one time and the one area left", n)
	}
	save(s)
	if len(world) != 0 {
		t.Errorf("%d level keys left", len(world))
	}
}

// TestReplace checks that a new time takes the place of those before only when asked.
func TestReplace(t *testing.T) {
	t.Parallel()
	s, err := function.LoadSchedule(nil)
	if err != nil {
		t.Fatal(err)
	}
	s.AddTimed("a", 10, true)
	s.AddTimed("a", 20, false)
	s.AddTimed("a", 30, true)
	if due := s.Due(100); len(due) != 1 || due[0].At != 30 {
		t.Errorf("due %+v, want the last alone", due)
	}
}
