//go:build race

package alloctest

// RaceDetector says the race detector is on. sync.Pool then drops some of what is put back, so
// counting allocations means nothing.
const RaceDetector = true
