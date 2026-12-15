package plugin

import (
	"math"
	"runtime"
	"strings"
)

// Source is where a plugin's code is, for finding what it allocated.
type Source struct {
	// Package is the plugin's package path, "" for code found by Type only.
	Package string
	// Type is the plugin's struct as function names have it: its package and name, such as
	// "example.com/shop.(*Shop)".
	Type string
}

// Allocs is what a plugin's code allocated since the server started, estimated from Go's heap
// profile (a sample of one allocation per runtime.MemProfileRate bytes, up to the last garbage
// collections). What the engine allocated for a call of the plugin counts as the plugin's.
type Allocs struct {
	Objects, Bytes int64
}

// MeasureAllocs credits everything the heap profile has to the innermost source on its stack,
// by index in sources. It costs nothing until called, then walks the whole profile.
func MeasureAllocs(sources []Source) []Allocs {
	out := make([]Allocs, len(sources))
	f := finder{sources: sources, known: map[uintptr]int{}}
	for _, r := range memProfile() {
		i := f.find(r.Stack())
		if i < 0 || r.AllocObjects == 0 {
			continue
		}
		objects, bytes := unsample(r.AllocObjects, r.AllocBytes)
		out[i].Objects += objects
		out[i].Bytes += bytes
	}
	return out
}

// memProfile is the heap profile with everything allocated since the start, freed or not.
func memProfile() []runtime.MemProfileRecord {
	var records []runtime.MemProfileRecord
	// Records may be added between asking how many there are and reading them.
	const spare, tries = 64, 10
	n, _ := runtime.MemProfile(nil, true)
	for range tries {
		records = make([]runtime.MemProfileRecord, n+spare)
		var ok bool
		if n, ok = runtime.MemProfile(records, true); ok {
			return records[:n]
		}
	}
	return nil
}

// unsample is how much was really allocated, from how much of it was sampled: small objects
// are seen more rarely than large ones.
func unsample(objects, bytes int64) (realObjects, realBytes int64) {
	rate := runtime.MemProfileRate
	if rate <= 1 {
		return objects, bytes
	}
	size := float64(bytes) / float64(objects)
	scale := 1 / (1 - math.Exp(-size/float64(rate)))
	return int64(float64(objects) * scale), int64(float64(bytes) * scale)
}

// finder finds the source code addresses belong to.
type finder struct {
	sources []Source
	known   map[uintptr]int
}

// find is the innermost source on a stack, -1 for none.
func (f *finder) find(stack []uintptr) int {
	for _, pc := range stack {
		i, ok := f.known[pc]
		if !ok {
			i = f.sourceOf(pc)
			f.known[pc] = i
		}
		if i >= 0 {
			return i
		}
	}
	return -1
}

// sourceOf is the source of one address, which inlining may give several functions.
func (f *finder) sourceOf(pc uintptr) int {
	frames := runtime.CallersFrames([]uintptr{pc})
	for {
		frame, more := frames.Next()
		if i := f.match(frame.Function); i >= 0 {
			return i
		}
		if !more {
			return -1
		}
	}
}

// match is the source of a function: the one with its type, else the one with its package.
func (f *finder) match(function string) int {
	if function == "" {
		return -1
	}
	best, length := -1, 0
	for i, s := range f.sources {
		if s.Type != "" && strings.HasPrefix(function, s.Type+".") {
			return i
		}
		if s.Package != "" && len(s.Package) > length &&
			(strings.HasPrefix(function, s.Package+".") || strings.HasPrefix(function, s.Package+"/")) {
			best, length = i, len(s.Package)
		}
	}
	return best
}
