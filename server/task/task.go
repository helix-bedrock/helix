// Package task runs plugins' work later, once or again and again: on the server's tick, on a
// player's or a place's region tick, or on its own goroutine. Every task belongs to a plugin's
// Tasks and ends with them when the plugin is turned off. Package helix makes the Tasks
// (Plugin.Tasks).
//
// API: stable
package task

import (
	"container/heap"
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/helix-bedrock/helix/server/plugin"
)

// TickDuration is a server tick; world.TickDuration says the same, but this package knows
// nothing of the world.
const TickDuration = time.Second / 20

// Scheduler runs every plugin's tasks. Safe from any goroutine, except Tick.
type Scheduler struct {
	mu    sync.Mutex
	queue queue
	now   int64
	seq   uint64

	// due is Tick's own buffer.
	due []*Task
}

// New returns a Scheduler with nothing to do.
func New() *Scheduler { return &Scheduler{} }

// Tick runs what is due. Call it every server tick, from one goroutine, which is where tasks
// on the server's tick run. With nothing due it costs a lock, and it allocates nothing itself.
func (s *Scheduler) Tick() {
	s.mu.Lock()
	s.now++
	for len(s.queue) > 0 && s.queue[0].at <= s.now {
		t := s.queue[0]
		if t.every > 0 {
			t.at = s.now + t.every
			heap.Fix(&s.queue, 0)
		} else {
			heap.Pop(&s.queue)
		}
		s.due = append(s.due, t)
	}
	s.mu.Unlock()
	for i, t := range s.due {
		t.start()
		s.due[i] = nil
	}
	s.due = s.due[:0]
}

// Len is how many tasks wait to run.
func (s *Scheduler) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

// Sent is what became of handing a task to where it runs.
type Sent uint8

// What may become of it.
const (
	// Accepted: it runs there.
	Accepted Sent = iota
	// Full: not now, try again next tick.
	Full
	// Gone: never, such as for a player that left. The task ends.
	Gone
)

// Task is work to be done later. Safe from any goroutine.
type Task struct {
	s     *Scheduler
	tasks *Tasks
	run   *run
	// send hands the task to where it runs, and gone, if set, says that place is no more.
	send func() Sent
	gone func() bool

	cancelled atomic.Bool
	finished  atomic.Bool
	// waiting is true from being handed over until it ran: a repeating task never overlaps
	// itself, it skips.
	waiting atomic.Bool

	// The rest is the queue's, under Scheduler.mu. index is -1 outside it.
	at, every int64
	seq       uint64
	index     int
}

// Cancel stops the task from running again. One that is running goes on.
func (t *Task) Cancel() {
	if t == nil || t.cancelled.Swap(true) {
		return
	}
	t.s.mu.Lock()
	if t.index >= 0 {
		heap.Remove(&t.s.queue, t.index)
	}
	t.s.mu.Unlock()
}

// Over reports whether the task will not run again: it was cancelled or done, its plugin was
// turned off, or what it was for is gone.
func (t *Task) Over() bool {
	return t == nil || t.cancelled.Load() || t.finished.Load() || t.run.over.Load() || t.gone != nil && t.gone()
}

// start hands a due task over.
func (t *Task) start() {
	if t.Over() {
		t.Cancel()
		return
	}
	if !t.waiting.CompareAndSwap(false, true) {
		return
	}
	switch t.send() {
	case Accepted:
	case Full:
		t.waiting.Store(false)
		if t.every == 0 {
			t.s.put(t, 1)
		}
	case Gone:
		t.waiting.Store(false)
		t.Cancel()
	}
}

// put queues a task to run in some ticks. One cancelled meanwhile stays out.
func (s *Scheduler) put(t *Task, ticks int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.cancelled.Load() || t.run.over.Load() {
		return
	}
	s.seq++
	t.at, t.seq = s.now+ticks, s.seq
	heap.Push(&s.queue, t)
}

// Tasks are one plugin's tasks. Safe from any goroutine.
type Tasks struct {
	s     *Scheduler
	owner *plugin.Owner
	run   atomic.Pointer[run]
}

// run is one stretch of a plugin being on.
type run struct {
	over atomic.Bool
	ctx  context.Context
	stop context.CancelFunc
	// busy counts the goroutines of Async.
	mu   sync.Mutex
	busy sync.WaitGroup
}

// For returns owner's Tasks, which take nothing until Start.
func (s *Scheduler) For(owner *plugin.Owner) *Tasks {
	t := &Tasks{s: s, owner: owner}
	r := newRun()
	r.end()
	t.run.Store(r)
	return t
}

func newRun() *run {
	r := &run{}
	r.ctx, r.stop = context.WithCancel(context.Background())
	return r
}

func (r *run) end() {
	r.mu.Lock()
	r.over.Store(true)
	r.mu.Unlock()
	r.stop()
}

// Start lets tasks be added. The engine calls it as the plugin is turned on.
func (t *Tasks) Start() { t.run.Store(newRun()) }

// Stop ends every task and cancels the context of those in the background. The func it
// returns waits for these. The engine calls it as the plugin is turned off.
func (t *Tasks) Stop() (wait func()) {
	r := t.run.Load()
	r.end()
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	kept := t.s.queue[:0]
	for _, q := range t.s.queue {
		if q.run == r {
			q.index = -1
			continue
		}
		q.index = len(kept)
		kept = append(kept, q)
	}
	clear(t.s.queue[len(kept):])
	t.s.queue = kept
	heap.Init(&t.s.queue)
	return r.busy.Wait
}

// Run runs fn on the server's next tick, on the goroutine that owns what is server wide, such
// as the player list. It must be quick, and reach players and the world through On.
func (t *Tasks) Run(fn func()) *Task { return t.server().Run(once(fn)) }

// After runs fn as Run does, once d has passed.
func (t *Tasks) After(d time.Duration, fn func()) *Task { return t.server().After(d, once(fn)) }

// Every runs fn as Run does, every d, the first time once d has passed.
func (t *Tasks) Every(d time.Duration, fn func()) *Task { return t.server().Every(d, once(fn)) }

func once(fn func()) func(struct{}) {
	if fn == nil {
		return nil
	}
	return func(struct{}) { fn() }
}

func (t *Tasks) server() On[struct{}] {
	return To(t, func(call func(struct{})) Sent { call(struct{}{}); return Accepted })
}

// Async runs work in the background, each time on a new goroutine: for files, databases and
// the web. ctx is done when the plugin is turned off, and the work should end then.
func (t *Tasks) Async() On[context.Context] {
	return On[context.Context]{tasks: t, send: func(r *run, call func(context.Context)) Sent {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.over.Load() {
			return Gone
		}
		r.busy.Go(func() { call(r.ctx) })
		return Accepted
	}}
}

// On is a place tasks run, which gives them a V: a player on its region's tick, a region, or
// a context in the background.
type On[V any] struct {
	tasks *Tasks
	send  func(r *run, call func(V)) Sent
	gone  func() bool
}

// To is a place of your own: send hands over call, which must be called with a V there, once
// or never. It is called on the server's tick and must not wait.
func To[V any](t *Tasks, send func(call func(V)) Sent) On[V] {
	return On[V]{tasks: t, send: func(_ *run, call func(V)) Sent { return send(call) }}
}

// Until is the same place, whose tasks end once gone says so: a task handed over to a place
// that is no more may never run there. gone is called from any goroutine.
func (o On[V]) Until(gone func() bool) On[V] {
	o.gone = gone
	return o
}

// Run runs fn there as soon as it can: at the next server tick, then the place's own.
func (o On[V]) Run(fn func(V)) *Task { return o.add(1, 0, fn) }

// After runs fn there once d has passed, rounded up to whole ticks (20 a second).
func (o On[V]) After(d time.Duration, fn func(V)) *Task { return o.add(ticks(d), 0, fn) }

// Every runs fn there every d, rounded up to whole ticks, the first time once d has passed. A
// time that comes before the last one ran is skipped.
func (o On[V]) Every(d time.Duration, fn func(V)) *Task {
	n := ticks(d)
	return o.add(n, n, fn)
}

// ticks is d in ticks, at least one.
func ticks(d time.Duration) int64 {
	return max(1, int64((d+TickDuration-1)/TickDuration))
}

// add queues a task. Of a plugin that is off it is over at once.
func (o On[V]) add(delay, every int64, fn func(V)) *Task {
	t := &Task{s: o.tasks.s, tasks: o.tasks, run: o.tasks.run.Load(), every: every, gone: o.gone, index: -1}
	if fn == nil {
		t.cancelled.Store(true)
		return t
	}
	call := func(v V) { call(t, v, fn) }
	t.send = func() Sent { return o.send(t.run, call) }
	t.s.put(t, delay)
	return t
}

// call runs a task where it was sent.
func call[V any](t *Task, v V, fn func(V)) {
	defer t.waiting.Store(false)
	if t.Over() {
		return
	}
	if t.every == 0 {
		defer t.finished.Store(true)
	}
	start := time.Now()
	defer func() {
		r := recover()
		t.tasks.owner.Spent(time.Since(start), 1)
		if r != nil {
			t.tasks.owner.Panicked(plugin.WhatTask, r)
		}
	}()
	fn(v)
}

// queue is the tasks by when they are due, those due together in the order they were added.
type queue []*Task

func (q queue) Len() int { return len(q) }
func (q queue) Less(i, j int) bool {
	if q[i].at != q[j].at {
		return q[i].at < q[j].at
	}
	return q[i].seq < q[j].seq
}

func (q queue) Swap(i, j int) {
	q[i], q[j] = q[j], q[i]
	q[i].index, q[j].index = i, j
}

func (q *queue) Push(x any) {
	if t, ok := x.(*Task); ok {
		t.index = len(*q)
		*q = append(*q, t)
	}
}

func (q *queue) Pop() any {
	old := *q
	t := old[len(old)-1]
	old[len(old)-1] = nil
	*q = old[:len(old)-1]
	t.index = -1
	return t
}
