package player

import (
	"reflect"
	"testing"

	"github.com/helix-bedrock/helix/server/plugin"
)

// fillSystems gives every step a function that adds to ran, and returns zero values.
func fillSystems(s *Systems, ran *int) {
	v := reflect.ValueOf(s).Elem()
	for i := range v.NumField() {
		f := v.Field(i)
		if f.Kind() != reflect.Func {
			continue
		}
		f.Set(reflect.MakeFunc(f.Type(), func([]reflect.Value) []reflect.Value {
			*ran++
			out := make([]reflect.Value, f.Type().NumOut())
			for o := range out {
				out[o] = reflect.Zero(f.Type().Out(o))
			}
			return out
		}))
	}
}

// TestSystemsGoBack checks every step a plugin replaced is the one below it while the plugin
// is off, so a step added later cannot be forgotten.
func TestSystemsGoBack(t *testing.T) {
	var below, mine int
	var base, sys Systems
	fillSystems(&base, &below)
	fillSystems(&sys, &mine)
	owners := plugin.NewOwners(nil)
	systemsOver(owners.Get("p"), &sys, &base)
	call := func() {
		v := reflect.ValueOf(&sys).Elem()
		for i := range v.NumField() {
			f := v.Field(i)
			if f.Kind() != reflect.Func {
				continue
			}
			in := make([]reflect.Value, f.Type().NumIn())
			for a := range in {
				in[a] = reflect.Zero(f.Type().In(a))
			}
			b, m := below, mine
			f.Call(in)
			if on := owners.Get("p").Enabled(); on != (mine == m+1) || on == (below == b+1) {
				t.Errorf("%s: plugin on %v, its step ran %v", v.Type().Field(i).Name, on, mine != m)
			}
		}
	}
	call()
	owners.SetEnabled("p", false)
	call()
	owners.SetEnabled("p", true)
	call()
}

// TestSystemsMiddlePlugin checks a plugin in the middle of others that wrap it steps out.
func TestSystemsMiddlePlugin(t *testing.T) {
	s, err := NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Systems().MoveCost = func(*Player, *MoveInfo) float32 { return 1 }
	for name, add := range map[string]float32{"a": 10, "b": 100, "c": 1000} {
		sys := s.As(name).Systems()
		next := sys.MoveCost
		sys.MoveCost = func(p *Player, m *MoveInfo) float32 { return next(p, m) + add }
		sys.ItemLifetime = int32(add)
	}
	g, err := s.freezeGameplay()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range g.changes() {
		c.Run()
	}
	s.h.owners.OnChange(g.refreshPlugins)
	want := func(v float32) {
		t.Helper()
		if got := g.sys.MoveCost(nil, nil); got != v {
			t.Fatalf("got %v, want %v", got, v)
		}
	}
	want(1111)
	s.h.owners.SetEnabled("b", false)
	want(1011)
	s.h.owners.SetEnabled("a", false)
	s.h.owners.SetEnabled("c", false)
	want(1)
	if v := g.itemLifetime.Get(); v != itemLifetime {
		t.Fatalf("items vanish at %d", v)
	}
	s.h.owners.SetEnabled("b", true)
	want(101)
	if v := g.itemLifetime.Get(); v != 100 {
		t.Fatalf("items vanish at %d", v)
	}
	if n := testing.AllocsPerRun(100, func() { g.sys.MoveCost(nil, nil) }); n != 0 {
		t.Fatalf("%v allocations a call", n)
	}
}
