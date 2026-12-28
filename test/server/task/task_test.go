package task_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/task"
)

func newTasks(name string) (*task.Scheduler, *task.Tasks, *plugin.Owners) {
	s, owners := task.New(), plugin.NewOwners(nil)
	t := s.For(owners.Get(name))
	t.Start()
	return s, t, owners
}

// Tasks run on the tick they are due, in the order they were added, and repeat until cancelled.
func TestTiming(t *testing.T) {
	s, tasks, _ := newTasks("a")
	var got []string
	tick := 0
	note := func(name string) func() { return func() { got = append(got, fmt.Sprint(name, tick)) } }
	tasks.After(3*task.TickDuration, note("after"))
	every := tasks.Every(2*task.TickDuration, note("every"))
	one := tasks.Run(note("run"))
	tasks.Run(note("second"))
	tasks.After(task.TickDuration+1, note("up"))
	tasks.Run(nil)
	tasks.After(task.TickDuration, note("cancelled")).Cancel()
	for tick = 1; tick <= 7; tick++ {
		s.Tick()
		if tick == 5 {
			every.Cancel()
		}
	}
	want := []string{"run1", "second1", "every2", "up2", "after3", "every4"}
	if !slices.Equal(got, want) {
		t.Errorf("ran %v, want %v", got, want)
	}
	if !one.Over() || !every.Over() || s.Len() != 0 {
		t.Errorf("tasks not over, %d wait", s.Len())
	}
}

// A plugin that is turned off has its tasks ended for good, also those handed over but not
// run yet; another's go on. It can add tasks again once it is on.
func TestStop(t *testing.T) {
	s, a, owners := newTasks("a")
	b := s.For(owners.Get("b"))
	b.Start()
	var runs, others int
	var held func(int)
	place := task.To(a, func(call func(int)) task.Sent { held = call; return task.Accepted })
	a.Every(task.TickDuration, func() { runs++ })
	place.Run(func(int) { runs++ })
	b.Every(task.TickDuration, func() { others++ })
	s.Tick()
	if runs != 1 || held == nil {
		t.Fatalf("%d runs before the stop, want 1", runs)
	}
	a.Stop()
	if off := a.Run(func() { runs++ }); !off.Over() {
		t.Error("a plugin that is off added a task")
	}
	a.Start()
	held(0)
	s.Tick()
	if runs != 1 || others != 2 || s.Len() != 1 {
		t.Errorf("%d runs and %d of the other, %d wait; want 1, 2 and 1", runs, others, s.Len())
	}
	a.Run(func() { runs++ })
	s.Tick()
	if runs != 2 {
		t.Error("no task after being turned on again")
	}
}

// A place may be full, when the task tries again, or gone, when it ends. A repeating task that
// did not run yet is not sent again.
func TestPlaces(t *testing.T) {
	s, tasks, _ := newTasks("a")
	answer, gone, sent, ran := task.Full, false, 0, 0
	var calls []func(int)
	place := task.To(tasks, func(call func(int)) task.Sent {
		sent++
		if answer == task.Accepted {
			calls = append(calls, call)
		}
		return answer
	}).Until(func() bool { return gone })
	place.Run(func(v int) { ran += v })
	s.Tick()
	s.Tick()
	answer = task.Accepted
	s.Tick()
	calls[0](1)
	if sent != 3 || ran != 1 {
		t.Errorf("sent %d times and ran %d, want 3 and 1", sent, ran)
	}
	sent, calls = 0, nil
	again := place.Every(task.TickDuration, func(int) { ran++ })
	s.Tick()
	s.Tick()
	if sent != 1 {
		t.Errorf("sent %d times before it ran, want 1", sent)
	}
	calls[0](1)
	s.Tick() // Sent, but the place goes before it runs.
	gone = true
	s.Tick()
	if !again.Over() || s.Len() != 0 {
		t.Error("the task goes on though its place is gone")
	}
}

// A panic in a task is counted for its plugin, and the scheduler and the task go on.
func TestPanic(t *testing.T) {
	s, tasks, owners := newTasks("a")
	ran := 0
	tasks.Every(task.TickDuration, func() { ran++; panic("boom") })
	s.Tick()
	s.Tick()
	if st := owners.Get("a").Stats(); ran != 2 || st.Panics != 2 || st.Calls != 2 {
		t.Errorf("ran %d times, stats %+v", ran, st)
	}
}

// Background tasks are told when their plugin is turned off, and Stop can wait for them.
func TestAsync(t *testing.T) {
	s, tasks, _ := newTasks("a")
	started, ended := make(chan struct{}), false
	tasks.Async().Run(func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		ended = true
	})
	s.Tick()
	select {
	case <-started:
	case <-time.After(testwait.Limit):
		t.Fatal("not started")
	}
	tasks.Stop()()
	if !ended {
		t.Error("Stop did not wait")
	}
}

// BenchmarkTick is a tick that runs 1000 tasks of 50 plugins: 0 allocs/op.
func BenchmarkTick(b *testing.B) {
	s, owners, n := task.New(), plugin.NewOwners(nil), 0
	for i := range 50 {
		t := s.For(owners.Get(fmt.Sprint(i)))
		t.Start()
		for range 20 {
			t.Every(task.TickDuration, func() { n++ })
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		s.Tick()
	}
}
