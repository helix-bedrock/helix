package world

import (
	"testing"
	"time"
)

// TestPhaseRecord checks the phase record: the last tick's parts, means over the ticks
// recorded, and the window dropping the oldest tick without allocating.
func TestPhaseRecord(t *testing.T) {
	var rec phaseRecord
	if got := rec.times(); got.Ticks != 0 || got.MeanTotal != 0 || got.LastTotal != 0 {
		t.Fatalf("empty record: %+v", got)
	}
	var took [PhaseCount]time.Duration
	took[PhaseEntities], took[PhaseCircuits] = 4*time.Millisecond, 2*time.Millisecond
	rec.add(&took)
	took[PhaseEntities], took[PhaseCircuits] = 2*time.Millisecond, 0
	rec.add(&took)
	got := rec.times()
	if got.Ticks != 2 || got.Last[PhaseEntities] != 2*time.Millisecond || got.LastTotal != 2*time.Millisecond {
		t.Errorf("last tick: %+v", got)
	}
	if got.Mean[PhaseEntities] != 3*time.Millisecond || got.Mean[PhaseCircuits] != time.Millisecond || got.MeanTotal != 4*time.Millisecond {
		t.Errorf("means: entities %v, circuits %v, total %v", got.Mean[PhaseEntities], got.Mean[PhaseCircuits], got.MeanTotal)
	}
	// A full window of 1 ms ticks pushes the two first ticks out.
	took = [PhaseCount]time.Duration{}
	took[PhaseBlocks] = time.Millisecond
	for range phaseWindow {
		rec.add(&took)
	}
	got = rec.times()
	if got.Ticks != phaseWindow || got.Mean[PhaseEntities] != 0 || got.Mean[PhaseBlocks] != time.Millisecond || got.MeanTotal != time.Millisecond {
		t.Errorf("after a full window: ticks %d, entities %v, blocks %v, total %v", got.Ticks, got.Mean[PhaseEntities], got.Mean[PhaseBlocks], got.MeanTotal)
	}
	if n := testing.AllocsPerRun(100, func() { rec.add(&took); _ = rec.times() }); n != 0 {
		t.Errorf("recording allocates %v times", n)
	}
}

// TestPhaseTimesWatch checks a region records its phases only while asked: the first call
// starts the record, and it is dropped after phaseWatchTicks ticks without a call.
func TestPhaseTimesWatch(t *testing.T) {
	r := &Region{}
	if got := r.PhaseTimes(); got.Ticks != 0 || r.phaseRec == nil {
		t.Fatalf("first call: %+v, record on %v", got, r.phaseRec != nil)
	}
	r.phases.took[PhaseSave] = time.Millisecond
	for range 3 {
		r.ticks++
		r.recordPhases()
	}
	if got := r.PhaseTimes(); got.Ticks != 3 || got.Last[PhaseSave] != time.Millisecond {
		t.Errorf("after 3 ticks: %+v", got)
	}
	for range phaseWatchTicks + 1 {
		r.ticks++
		if r.phaseRec != nil {
			r.recordPhases()
		}
	}
	if r.phaseRec != nil {
		t.Error("the record is still kept after nobody asked")
	}
}
