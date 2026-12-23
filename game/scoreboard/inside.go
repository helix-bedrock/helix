package scoreboard

import "github.com/helix-bedrock/helix/internal/inside"

// Inside is the private state of a Board that the tests in test/ look at. The Board's lock
// is not held while it is used.
type Inside struct {
	// LastID is the last identity number given.
	LastID int64
	// Criteria are the criteria other than dummy a world file brought.
	Criteria *[]Criterion
	// Display is what each slot shows.
	Display map[Slot]Display
	// AddLost adds an objective without checking its criteria, as a broken world file has it.
	AddLost func(Objective)
}

// Inside gives the engine's own tests the Board's private state. A Key that is not valid
// gets an empty Inside.
func (b *Board) Inside(k inside.Key) Inside {
	if !k.Valid() {
		return Inside{}
	}
	return Inside{LastID: b.lastID, Criteria: &b.criteria, Display: b.display, AddLost: func(o Objective) {
		b.byName[o.Name] = &objective{Objective: o, scores: map[ID]int32{}}
		b.objectives = append(b.objectives, b.byName[o.Name])
	}}
}
