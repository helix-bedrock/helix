package network

import (
	"context"
	"log/slog"
	"sync"
	"time"
	"unicode/utf8"
)

// LimitLogs returns log with repeated lines held back: of each message at info level or above, burst
// lines are written every window, and the next window's first says how many were left out. Long
// values are cut. What strangers send decides how often those lines come and what is in them.
func LimitLogs(log *slog.Logger, burst int, window time.Duration) *slog.Logger {
	return slog.New(&limitHandler{h: log.Handler(), s: &logCounts{burst: burst, window: window, seen: map[string]*logCount{}}})
}

// The limits the network's own logs run under.
const (
	logBurst  = 20
	logWindow = 10 * time.Second
	// maxLogValue is the longest value logged.
	maxLogValue = 512
	// maxLogMessages is how many messages are counted apart.
	maxLogMessages = 256
)

type logCounts struct {
	burst  int
	window time.Duration
	mu     sync.Mutex
	seen   map[string]*logCount
}

type logCount struct {
	start      time.Time
	n, dropped int
}

// allow reports whether a line may be written, and how many like it were not before it.
func (s *logCounts) allow(msg string, now time.Time) (bool, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.seen[msg]
	if !ok {
		if len(s.seen) >= maxLogMessages {
			msg = ""
			c = s.seen[msg]
		}
		if c == nil {
			c = &logCount{start: now}
			s.seen[msg] = c
		}
	}
	dropped := 0
	if now.Sub(c.start) >= s.window {
		dropped = c.dropped
		*c = logCount{start: now}
	}
	if c.n++; c.n > s.burst {
		c.dropped++
		return false, 0
	}
	return true, dropped
}

type limitHandler struct {
	h slog.Handler
	s *logCounts
}

func (l *limitHandler) Enabled(ctx context.Context, lv slog.Level) bool { return l.h.Enabled(ctx, lv) }

func (l *limitHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level < slog.LevelInfo {
		return l.h.Handle(ctx, r)
	}
	ok, dropped := l.s.allow(r.Message, r.Time)
	if !ok {
		return nil
	}
	out := slog.NewRecord(r.Time, r.Level, cutLog(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(cutAttr(a))
		return true
	})
	if dropped > 0 {
		out.AddAttrs(slog.Int("left_out", dropped))
	}
	return l.h.Handle(ctx, out)
}

func (l *limitHandler) WithAttrs(as []slog.Attr) slog.Handler {
	cut := make([]slog.Attr, len(as))
	for i, a := range as {
		cut[i] = cutAttr(a)
	}
	return &limitHandler{h: l.h.WithAttrs(cut), s: l.s}
}

func (l *limitHandler) WithGroup(name string) slog.Handler {
	return &limitHandler{h: l.h.WithGroup(name), s: l.s}
}

// cutAttr cuts an attribute's text. A stack is the server's own and stays whole.
func cutAttr(a slog.Attr) slog.Attr {
	v := a.Value.Resolve()
	if a.Key == "stack" {
		return a
	}
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, cutLog(v.String()))
	case slog.KindAny:
		if err, ok := v.Any().(error); ok {
			return slog.String(a.Key, cutLog(err.Error()))
		}
	}
	return a
}

func cutLog(s string) string {
	if len(s) <= maxLogValue {
		return s
	}
	n := maxLogValue
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "..."
}
