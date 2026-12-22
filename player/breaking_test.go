package player

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// crackEvent is one crack LevelEvent a watcher was sent: its event and block.
type crackEvent struct {
	// event is levelEventStartCracking, levelEventStopCracking or levelEventUpdateCracking.
	event int32
	// pos is the block the event is about.
	pos cube.Pos
}

// crackEvents returns the crack LevelEvents in l, in the order they were sent.
func (l *packetLog) crackEvents() []crackEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []crackEvent
	for _, pk := range l.pks {
		e, ok := pk.(*packet.LevelEvent)
		if !ok || e.EventType < levelEventStartCracking || e.EventType > levelEventUpdateCracking {
			continue
		}
		out = append(out, crackEvent{event: e.EventType, pos: cube.Pos{int(e.Position[0]), int(e.Position[1]), int(e.Position[2])}})
	}
	return out
}

// reset forgets the packets logged so far.
func (l *packetLog) reset() {
	l.mu.Lock()
	l.pks = l.pks[:0]
	l.mu.Unlock()
}

// TestCrackFollowsBreaking sweeps a survival player's breaking over several blocks, as
// holding the button and moving the cursor quickly does, and checks what a player nearby
// is sent: the crack runs on one block at a time, each block left is stopped once, and
// none keeps cracking after the abort.
func TestCrackFollowsBreaking(t *testing.T) {
	t.Parallel()
	p, d := apiWorld(t, func(*Setup) {})
	dirt, ok := p.s.reg.Blocks.Block("minecraft:dirt")
	if !ok {
		t.Fatal("no dirt")
	}
	log := &packetLog{}
	watcher := d.AddViewer(log.add, func() {})
	t.Cleanup(watcher.Close)
	watcher.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-watcher.Ready():
	case <-time.After(time.Minute):
		t.Fatal("watcher never got its chunks")
	}
	a, b, c := cube.Pos{3, 0, 4}, cube.Pos{4, 0, 4}, cube.Pos{5, 0, 4}
	runIn(t, d, func(r *world.Region) {
		for _, pos := range []cube.Pos{a, b, c} {
			r.SetBlock(pos, 0, dirt)
		}
	})
	act := func(action int32, pos cube.Pos) protocol.PlayerBlockAction {
		return protocol.PlayerBlockAction{Action: action, BlockPos: protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])}, Face: 1}
	}
	// sent runs each input's actions on the player's region and returns the crack
	// events the watcher was sent for them.
	sent := func(inputs ...[]protocol.PlayerBlockAction) []crackEvent {
		t.Helper()
		log.reset()
		runIn(t, d, func(*world.Region) {
			for _, in := range inputs {
				p.handleBlockActions(in)
			}
		})
		var got []crackEvent
		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			got = log.crackEvents()
		}
		return got
	}
	// still returns the blocks a sequence of events leaves cracking, each stop ending the
	// crack at its block, and how many stops each block got.
	still := func(events []crackEvent) (map[cube.Pos]bool, map[cube.Pos]int) {
		on, stops := map[cube.Pos]bool{}, map[cube.Pos]int{}
		for _, e := range events {
			switch e.event {
			case levelEventStartCracking:
				on[e.pos] = true
			case levelEventStopCracking:
				delete(on, e.pos)
				stops[e.pos]++
			}
		}
		return on, stops
	}

	// Start A, continue B, continue C (the cursor sweeping), then abort on C.
	events := sent(
		[]protocol.PlayerBlockAction{act(protocol.PlayerActionStartBreak, a)},
		[]protocol.PlayerBlockAction{act(protocol.PlayerActionContinueDestroyBlock, b)},
		[]protocol.PlayerBlockAction{act(protocol.PlayerActionContinueDestroyBlock, c)},
	)
	on, stops := still(events)
	if len(on) != 1 || !on[c] {
		t.Errorf("after the sweep cracking %v, want only %v; events %v", on, c, events)
	}
	if stops[a] != 1 || stops[b] != 1 {
		t.Errorf("stops %v, want one each for %v and %v; events %v", stops, a, b, events)
	}
	events = sent([]protocol.PlayerBlockAction{act(protocol.PlayerActionAbortBreak, c)})
	if _, stops = still(events); stops[c] != 1 || len(stops) != 1 {
		t.Errorf("abort sent stops %v, want one for %v", stops, c)
	}
	if p.brk.cracking {
		t.Error("still cracking after the abort")
	}

	// Start A, then start B with no abort between: A's crack stops.
	events = sent(
		[]protocol.PlayerBlockAction{act(protocol.PlayerActionStartBreak, a)},
		[]protocol.PlayerBlockAction{act(protocol.PlayerActionStartBreak, b)},
	)
	if on, stops = still(events); len(on) != 1 || !on[b] || stops[a] != 1 {
		t.Errorf("start A then B: cracking %v, stops %v; events %v", on, stops, events)
	}

	// A stop-break with the crack on B stops it there, not only at zero.
	events = sent([]protocol.PlayerBlockAction{act(protocol.PlayerActionStopBreak, cube.Pos{})})
	if _, stops = still(events); stops[b] != 1 {
		t.Errorf("stop-break sent stops %v, want one for %v", stops, b)
	}
}
