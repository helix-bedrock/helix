package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/world"
)

// TestParseTickTime checks the times /tick step and /tick sprint take: ticks, seconds and
// days, with decimals, and nothing outside 1 to world.MaxTickRun ticks.
func TestParseTickTime(t *testing.T) {
	good := map[string]int64{"1": 1, "20": 20, "20t": 20, "5s": 100, "1d": 24000, "0.5d": 12000, "1.5s": 30, "0.05s": 1, "1000000": world.MaxTickRun}
	for text, want := range good {
		if got, ok := parseTickTime(text); !ok || got != want {
			t.Errorf("parseTickTime(%q) = %d, %v; want %d", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "0", "-5", "t", "s", "5m", "abc", "0.01s", "1000001", "50d", "NaN", "Inf", "1e99"} {
		if got, ok := parseTickTime(text); ok {
			t.Errorf("parseTickTime(%q) = %d, want refused", text, got)
		}
	}
}

// TestTickWords checks what /tick says: the state line per mode, the sprint report, and the
// words the menu page hands to /tick.
func TestTickWords(t *testing.T) {
	if got := tickStateSays(world.TickState{Mode: world.TickStepping, Left: 3}); got != "frozen, stepping (3 ticks left)" {
		t.Errorf("stepping: %q", got)
	}
	if got := tickStateSays(world.TickState{Mode: world.TickSprinting, Left: 7, Resume: world.TickFrozen}); got != "sprinting (7 ticks left, then frozen)" {
		t.Errorf("sprinting: %q", got)
	}
	got := tickSprintSays(world.SprintResult{Ticks: 200, Ran: 200, Took: 100 * time.Millisecond, Complete: true, Frozen: true})
	for _, want := range []string{"Sprint done", "200 of 200 ticks", "2000 ticks a second", "0.50 ms a tick", "frozen again"} {
		if !strings.Contains(got, want) {
			t.Errorf("sprint report %q lacks %q", got, want)
		}
	}
	if got := debugTickArgs([]string{"step"}, "5s"); !slices.Equal(got, []string{"step", "5s"}) {
		t.Errorf("step with a value: %v", got)
	}
	if got := debugTickArgs([]string{"step", "stop"}, "5s"); !slices.Equal(got, []string{"step", "stop"}) {
		t.Errorf("step stop with a value: %v", got)
	}
	if got := debugTickArgs([]string{"freeze"}, "5"); !slices.Equal(got, []string{"freeze"}) {
		t.Errorf("freeze with a value: %v", got)
	}
	if len(debugTickActions) != len(debugTickActionTitles) {
		t.Error("the ticks page's actions and titles differ in number")
	}
}
