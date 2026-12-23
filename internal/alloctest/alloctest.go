// Package alloctest measures for tests what a function allocates while other goroutines run. It
// imports nothing of the engine, so the tests inside any package can use it.
//
// API: internal (a tool of the engine's own tests).
package alloctest

import (
	"runtime/debug"
	"strconv"
	"testing"
)

const (
	// runs is how many calls one measurement averages over.
	runs = 100
	// goes is how many measurements are made before the least of them counts.
	goes = 10
)

// PerCall is how many allocations one call of fn makes, the least of a few measurements. Go
// counts the allocations of the whole program, so a dimension's ticks and workers show in one
// measurement now and then, while what fn allocates itself shows in every one.
func PerCall(fn func()) float64 {
	least := testing.AllocsPerRun(runs, fn)
	for range goes - 1 {
		if least == 0 {
			break
		}
		least = min(least, testing.AllocsPerRun(runs, fn))
	}
	return least
}

// raceSetting is the build setting go test -race leaves in a test's program.
const raceSetting = "-race"

// RaceDetector reports whether the race detector is on. sync.Pool then drops some of what is put
// back, so counting allocations means nothing.
func RaceDetector() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, set := range info.Settings {
		if set.Key == raceSetting {
			return set.Value == strconv.FormatBool(true)
		}
	}
	return false
}
