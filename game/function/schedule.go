package function

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/world/mcdb"
)

// Timed is a function that runs at a time.
type Timed struct {
	// Function is the function's name.
	Function string
	// At is the world's tick it runs at.
	At int64
	// key is the level key it is saved under.
	key string
}

// Waiting is a function that runs once an area is loaded and ticking.
type Waiting struct {
	// Function is the function's name.
	Function string
	// Dimension is the area's.
	Dimension mcdb.Dimension
	// Area is the area.
	Area Area
	// Origin is who asked for it, as whom it runs.
	Origin Origin
	// key is the level key it is saved under.
	key string
}

// Area is what a Waiting waits for.
type Area struct {
	// Kind is whether it is a box, a circle or a ticking area.
	Kind AreaKind
	// Lo and Hi are the first and last chunks of a box or circle.
	Lo, Hi mcdb.ChunkPos
	// Name is the ticking area's.
	Name string
}

// AreaKind is the shape of an Area, with BDS's numbers.
type AreaKind uint8

// The kinds of Area.
const (
	// Box is the chunks between two blocks.
	Box AreaKind = iota
	// Circle is the chunks within a radius of a block's: a square, as BDS bounds it.
	Circle
	// TickingArea is a ticking area's chunks, whenever one of that name is there.
	TickingArea
)

// Schedule is the functions /schedule set to run later, saved with the world; LoadSchedule makes one.
// Its methods may be called from anywhere.
type Schedule struct {
	// mu guards all that follows.
	mu sync.Mutex
	// timed are in the order they were added.
	timed []Timed
	// waiting are in the order they were added. The list itself never changes: a new one takes its place.
	waiting []Waiting
	// published is waiting, for those who look without waiting for mu.
	published atomic.Pointer[[]Waiting]
	// soonest is the earliest time of timed, math.MaxInt64 for none.
	soonest atomic.Int64
	// taken are the level keys in use, those of other systems' requests too.
	taken map[string]bool
	// next is the number the next key of a prefix gets, if it is free.
	next map[string]int
	// changed has the keys to write (true) or delete (false) at the next Save.
	changed map[string]bool
}

// AddTimed has a function run at a time; replace drops the times it was set to before.
func (s *Schedule) AddTimed(name string, at int64, replace bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if replace {
		s.timed = s.dropTimed(func(t Timed) bool { return t.Function == name })
	}
	s.timed = append(s.timed, Timed{Function: name, At: at, key: s.newKey(mcdb.LevelPrefixDelayedAction(mcdb.Overworld))})
	s.publish()
}

// AddWaiting has a function run once an area is loaded.
func (s *Schedule) AddWaiting(w Waiting) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.key = s.newKey(mcdb.LevelPrefixChunkLoadedRequest(w.Dimension))
	s.waiting = append(slices.Clone(s.waiting), w)
	s.publish()
}

// Clear takes away all a function was set to run at and for, and returns how many that were.
func (s *Schedule) Clear(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.timed)
	s.timed = s.dropTimed(func(t Timed) bool { return t.Function == name })
	dropped := before - len(s.timed) + s.dropWaiting(func(w Waiting) bool { return w.Function == name })
	s.publish()
	return dropped
}

// ClearWaiting takes away the functions waiting for an area drop reports true for, and returns how
// many that were.
func (s *Schedule) ClearWaiting(drop func(Waiting) bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.publish()
	return s.dropWaiting(drop)
}

// DueBy reports whether a function's time has come at a tick. It costs next to nothing.
func (s *Schedule) DueBy(tick int64) bool { return s.soonest.Load() <= tick }

// Due takes out the functions whose time has come at a tick, the earliest first.
func (s *Schedule) Due(tick int64) []Timed {
	s.mu.Lock()
	defer s.mu.Unlock()
	var due []Timed
	s.timed = s.dropTimed(func(t Timed) bool {
		if t.At > tick {
			return false
		}
		due = append(due, t)
		return true
	})
	s.publish()
	slices.SortStableFunc(due, func(a, b Timed) int { return cmp.Compare(a.At, b.At) })
	return due
}

// Waiting are the functions waiting for an area, in the order they were added. The caller must not
// change the list. It costs next to nothing.
func (s *Schedule) Waiting() []Waiting { return *s.published.Load() }

// publish shows a change to those who look without waiting for mu. Runs: under mu.
func (s *Schedule) publish() {
	waiting, soonest := s.waiting, int64(math.MaxInt64)
	for _, t := range s.timed {
		soonest = min(soonest, t.At)
	}
	s.published.Store(&waiting)
	s.soonest.Store(soonest)
}

// Dirty reports whether there is anything to Save.
func (s *Schedule) Dirty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.changed) > 0
}

// Take takes out one that waits, false when it is gone already.
func (s *Schedule) Take(w Waiting) bool {
	return s.ClearWaiting(func(o Waiting) bool { return o.key == w.key }) > 0
}

// dropTimed is the timed functions without those drop reports true for. Runs: under mu.
func (s *Schedule) dropTimed(drop func(Timed) bool) []Timed {
	return slices.DeleteFunc(s.timed, func(t Timed) bool {
		gone := drop(t)
		if gone {
			s.free(t.key)
		}
		return gone
	})
}

// dropWaiting takes out the waiting functions drop reports true for and counts them. Runs: under mu.
func (s *Schedule) dropWaiting(drop func(Waiting) bool) int {
	before := len(s.waiting)
	s.waiting = slices.DeleteFunc(slices.Clone(s.waiting), func(w Waiting) bool {
		gone := drop(w)
		if gone {
			s.free(w.key)
		}
		return gone
	})
	return before - len(s.waiting)
}

// newKey is the next level key with a prefix that nothing is saved under, marked to be written. Runs:
// under mu.
func (s *Schedule) newKey(prefix string) string {
	if s.next == nil {
		s.next = map[string]int{}
	}
	for {
		key := prefix + fmt.Sprintf(keyNumber, s.next[prefix])
		s.next[prefix]++
		if !s.taken[key] {
			s.take(key)
			s.mark(key, true)
			return key
		}
	}
}

// take records that a level key is in use. Runs: under mu.
func (s *Schedule) take(key string) {
	if s.taken == nil {
		s.taken = map[string]bool{}
	}
	s.taken[key] = true
}

// free gives a level key back, to be deleted. Runs: under mu.
func (s *Schedule) free(key string) {
	delete(s.taken, key)
	s.mark(key, false)
}

// mark has a level key written or deleted at the next Save. Runs: under mu.
func (s *Schedule) mark(key string, write bool) {
	if s.changed == nil {
		s.changed = map[string]bool{}
	}
	s.changed[key] = write
}

// LoadSchedule reads what the world saved with read, which calls fn for each level key starting with
// a prefix. What cannot be read is left out, stays in the world and is told in the error.
func LoadSchedule(read func(prefix string, fn func(key string, value []byte) bool) error) (*Schedule, error) {
	s := &Schedule{}
	defer s.publish()
	if read == nil {
		return s, nil
	}
	var errs []error
	each := func(prefix string, add func(key string, value []byte) error) {
		errs = append(errs, read(prefix, func(key string, value []byte) bool {
			s.take(key)
			if err := add(key, value); err != nil {
				errs = append(errs, fmt.Errorf("function: %s: %w", key, err))
			}
			return true
		}))
	}
	for _, dim := range []mcdb.Dimension{mcdb.Overworld, mcdb.Nether, mcdb.End} {
		each(mcdb.LevelPrefixDelayedAction(dim), func(key string, value []byte) error {
			t, ok, err := decodeTimed(value)
			if ok {
				t.key = key
				s.timed = append(s.timed, t)
			}
			return err
		})
		each(mcdb.LevelPrefixChunkLoadedRequest(dim), func(key string, value []byte) error {
			w, ok, err := decodeWaiting(value)
			if ok {
				w.Dimension, w.key = dim, key
				s.waiting = append(s.waiting, w)
			}
			return err
		})
	}
	slices.SortStableFunc(s.waiting, func(a, b Waiting) int { return strings.Compare(a.key, b.key) })
	return s, errors.Join(errs...)
}

// ownKeys are the level keys of the functions that wait. Runs: under mu.
func (s *Schedule) ownKeys() []string {
	keys := make([]string, 0, len(s.timed)+len(s.waiting))
	for _, t := range s.timed {
		keys = append(keys, t.key)
	}
	for _, w := range s.waiting {
		keys = append(keys, w.key)
	}
	return keys
}

// Rewinding notes which functions the world's store may have, before the schedule is put back to what it was earlier.
// Call done after that: the next Save then writes every function that waits and deletes the noted ones that do not.
func (s *Schedule) Rewinding() (done func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored := slices.AppendSeq(s.ownKeys(), maps.Keys(s.changed))
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, key := range stored {
			if !s.taken[key] {
				s.mark(key, false)
			}
		}
		for _, key := range s.ownKeys() {
			s.mark(key, true)
		}
	}
}

// Save writes what was added and deletes what is gone since the last Save, with the world's level
// key functions. What failed stays to be saved again.
func (s *Schedule) Save(store func(key string, value []byte) error, del func(key string) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	values := map[string]func() ([]byte, error){}
	for _, t := range s.timed {
		values[t.key] = t.encode
	}
	for _, w := range s.waiting {
		values[w.key] = w.encode
	}
	var errs []error
	for key, write := range s.changed {
		var err error
		if encode := values[key]; write && encode != nil {
			var v []byte
			if v, err = encode(); err == nil {
				err = store(key, v)
			}
		} else {
			err = del(key)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("function: save %s: %w", key, err))
			continue
		}
		delete(s.changed, key)
	}
	return errors.Join(errs...)
}
