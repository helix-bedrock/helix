package player

import (
	"testing"
)

// TestTuningEveryOff stops a timer at 0 instead of dividing by it.
func TestTuningEveryOff(t *testing.T) {
	if everyTicks(10, 0) || everyTicks(10, -1) || everyTicks(10, 0.5) || !everyTicks(10, 10) {
		t.Error("everyTicks")
	}
	if timerDone(100, 0) || !timerDone(80, 80) || timerDone(79, 80) {
		t.Error("timerDone")
	}
}
