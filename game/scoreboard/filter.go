package scoreboard

import (
	"math"
	"strconv"
	"strings"
)

// Range is an inclusive range of scores, as a selector's scores argument takes it.
type Range struct {
	// Min and Max are the lowest and highest scores in it.
	Min, Max int32
}

// Contains reports whether a score is in the range.
func (r Range) Contains(v int32) bool { return v >= r.Min && v <= r.Max }

// ParseRange reads a range as typed: "5", "1..5", "1.." (no top) or "..5" (no bottom).
func ParseRange(s string) (Range, bool) {
	s = strings.TrimSpace(s)
	lo, hi, dots := strings.Cut(s, "..")
	if !dots {
		v, err := strconv.ParseInt(s, 10, 32)
		if err != nil {
			return Range{}, false
		}
		return Range{Min: int32(v), Max: int32(v)}, true
	}
	r := Range{Min: math.MinInt32, Max: math.MaxInt32}
	if lo == "" && hi == "" {
		return Range{}, false
	}
	if lo != "" {
		v, err := strconv.ParseInt(lo, 10, 32)
		if err != nil {
			return Range{}, false
		}
		r.Min = int32(v)
	}
	if hi != "" {
		v, err := strconv.ParseInt(hi, 10, 32)
		if err != nil {
			return Range{}, false
		}
		r.Max = int32(v)
	}
	return r, true
}

// Filter is one objective=range test of a selector's scores argument.
type Filter struct {
	// Objective is the objective's name.
	Objective string
	// Range is the scores that pass.
	Range Range
	// Negated is a range typed with "!": the scores outside it pass.
	Negated bool
}

// ParseFilters reads a selector's scores value, "{a=1..5,b=!2}". split splits the body
// on its top-level commas. ok is false when it is not written that way.
func ParseFilters(value string, split func(string) []string) (filters []Filter, ok bool) {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "{") || !strings.HasSuffix(value, "}") {
		return nil, false
	}
	body := strings.TrimSpace(value[1 : len(value)-1])
	if body == "" {
		return nil, true
	}
	for _, part := range split(body) {
		key, rng, found := strings.Cut(part, "=")
		if !found {
			return nil, false
		}
		f := Filter{Objective: strings.Trim(strings.TrimSpace(key), "\"")}
		rng = strings.TrimSpace(rng)
		if strings.HasPrefix(rng, "!") {
			f.Negated, rng = true, rng[1:]
		}
		r, good := ParseRange(rng)
		if !good || f.Objective == "" {
			return nil, false
		}
		f.Range = r
		filters = append(filters, f)
	}
	return filters, true
}

// Matches reports whether a key passes every filter. A missing objective or score fails a
// filter, negated or not, as BDS does.
func (b *Board) Matches(k Key, filters []Filter) bool {
	for _, f := range filters {
		v, ok := b.Score(f.Objective, k)
		if !ok || f.Range.Contains(v) == f.Negated {
			return false
		}
	}
	return true
}
