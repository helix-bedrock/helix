//go:build race

package player

// raceEnabled says the race detector is on. sync.Pool then drops some of what is put back, so
// counting allocations means nothing.
const raceEnabled = true
