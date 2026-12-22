package world

import (
	"math"
	"testing"

	"github.com/helix-bedrock/world/cube"
)

// pop takes the first tick out of the queue.
func (q *tickQueue) pop() scheduledTick {
	var one [1]scheduledTick
	t := q.due(one[:0], math.MaxInt64, 1)[0]
	q.drop(t)
	return t
}

// TestTickQueueStaleIndex checks that a tick taken out is not found again, even when its slot
// is reused for another tick, and that the entries it leaves in the index are dropped before
// they outgrow the queue.
func TestTickQueueStaleIndex(t *testing.T) {
	var q tickQueue
	a, b := cube.Pos{1, 2, 3}, cube.Pos{4, 5, 6}
	q.push(a, 1, 1, 10, 0)
	q.push(b, 1, 1, 20, 0)
	if got := q.pop(); got.pos != a {
		t.Fatalf("popped %v, want %v", got.pos, a)
	}
	if q.waits(a, 1) {
		t.Fatal("tick taken out still found")
	}
	c := cube.Pos{7, 8, 9}
	q.push(c, 1, 1, 30, 0) // takes a's slot
	if q.waits(a, 1) {
		t.Fatal("tick taken out found through its reused slot")
	}
	if !q.waits(c, 1) {
		t.Fatal("new tick not found")
	}
	if q.waits(c, 2) {
		t.Fatal("tick found under another block type")
	}
	for i := range 100_000 {
		at := q.timeOf(q.ticks[0])
		q.pop()
		q.push(cube.Pos{i & 15, i >> 8 & 255, i >> 4 & 15}, 1, 1, at+5, 0)
	}
	if n, limit := len(q.index), 2*(len(q.data)-len(q.free))+staleTicks; n > limit {
		t.Fatalf("index holds %d entries for %d ticks, want at most %d", n, len(q.ticks), limit)
	}
	for len(q.ticks) > 0 {
		q.pop()
	}
	if q.waits(c, 1) {
		t.Fatal("tick found in an empty queue")
	}
}
