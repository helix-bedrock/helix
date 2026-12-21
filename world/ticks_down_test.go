package world

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/helix-bedrock/world/cube"
)

// plainDown is the textbook sift-down tickQueue.down replaced: the tick is tested against
// both children at each level. TestTickQueueDownLayout checks down against it.
func plainDown(q *tickQueue, i int) {
	n := len(q.ticks)
	t := q.ticks[i]
	start := i
	for {
		l, small := 2*i+1, -1
		if l < n && q.ticks[l].before(&t) {
			small = l
		}
		if r := l + 1; r < n && q.ticks[r].before(&t) && (small < 0 || q.ticks[r].before(&q.ticks[l])) {
			small = r
		}
		if small < 0 {
			break
		}
		q.place(i, q.ticks[small])
		i = small
	}
	if i != start {
		q.place(i, t)
	}
}

// TestTickQueueDownLayout checks that down leaves the heap and the slot index exactly as the
// plain sift-down does, for any entry put at any position: save writes the heap in its order,
// so the layout is part of what a world file holds.
func TestTickQueueDownLayout(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for round := range 400 {
		var q tickQueue
		size := 1 + rng.IntN(600)
		for i := range size {
			q.push(cube.Pos{i & 15, i >> 8, i >> 4 & 15}, 1, 1, int64(rng.IntN(40)), int32(rng.IntN(3))-1)
		}
		for range 20 {
			i := rng.IntN(len(q.ticks))
			e := q.ticks[i]
			// seq stays: it is unique in a real queue, so before is a total order.
			e.time, e.priority = int64(rng.IntN(48))-4, int32(rng.IntN(3))-1
			q.ticks[i] = e
			want := tickQueue{ticks: slices.Clone(q.ticks), slots: slices.Clone(q.slots)}
			plainDown(&want, i)
			q.down(i)
			if !slices.Equal(q.ticks, want.ticks) || !slices.Equal(q.slots, want.slots) {
				t.Fatalf("round %d: down(%d) of %d ticks left another layout than the plain sift", round, i, len(q.ticks))
			}
			// Back to a valid heap for the next change, as removeAt does.
			q.up(i)
			heapify(&q)
		}
	}
}

// heapify rebuilds q's heap after a test broke it in more than one place.
func heapify(q *tickQueue) {
	for i := len(q.ticks)/2 - 1; i >= 0; i-- {
		plainDown(q, i)
	}
}
