package sim

import (
	"context"
	"fmt"
	"io"
	"runtime/trace"
	"time"
)

// SlowTrace keeps an execution trace of the last seconds and writes it out when a region
// tick was slow, to see what the tick waited for.
type SlowTrace struct {
	over time.Duration
	out  io.Writer
	rec  *trace.FlightRecorder
	slow chan struct{}
	done chan error
}

const (
	// slowTraceAge is how much of the run the trace of a slow tick covers at least.
	slowTraceAge = time.Second
	// slowTraceBytes is about how much of the trace is kept in memory.
	slowTraceBytes = 256 << 20
)

// NewSlowTrace starts recording. The first measured tick that takes longer than over ends it
// and writes the trace to out; the tick has a "slowtick" log event with its length in
// microseconds.
func NewSlowTrace(out io.Writer, over time.Duration) (*SlowTrace, error) {
	s := &SlowTrace{
		over: over, out: out, slow: make(chan struct{}, 1), done: make(chan error, 1),
		rec: trace.NewFlightRecorder(trace.FlightRecorderConfig{MinAge: slowTraceAge, MaxBytes: slowTraceBytes}),
	}
	if err := s.rec.Start(); err != nil {
		return nil, fmt.Errorf("sim: slow tick trace: %w", err)
	}
	go func() {
		_, ok := <-s.slow
		if !ok {
			s.rec.Stop()
			s.done <- nil
			return
		}
		_, err := s.rec.WriteTo(s.out)
		s.rec.Stop()
		s.done <- err
	}()
	return s, nil
}

// observe marks a slow tick and has the trace written. It runs on the goroutine that ran the
// tick.
func (s *SlowTrace) observe(took time.Duration) {
	if s == nil || took < s.over {
		return
	}
	trace.Log(context.Background(), "slowtick", fmt.Sprint(took.Microseconds()))
	select {
	case s.slow <- struct{}{}:
	default:
	}
}

// Close ends the recording. It must run after the last tick.
func (s *SlowTrace) Close() error {
	close(s.slow)
	return <-s.done
}
