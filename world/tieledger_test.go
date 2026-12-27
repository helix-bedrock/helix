package world

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// tieLedgerKeeps is how many of the last moves and stores a tieLedger shows.
const tieLedgerKeeps = 400

// tieLedger counts the diamonds the store has after each thing it takes, so a wrong count is seen
// at the store that made it and not only by a copy of the files taken at that moment. It keeps the last
// moves and stores to tell which move was stored on one side.
type tieLedger struct {
	mu      sync.Mutex
	want    int
	chunks  map[mcdb.ChunkPos]*ledgerChunk
	players map[mcdb.PlayerIDs]int
	last    []string
	// wrong is the first wrong count, with what led to it; empty for none.
	wrong string
}

// ledgerChunk is the diamonds in the boxes and the dropped items of a stored chunk.
type ledgerChunk struct {
	boxes map[cube.Pos]int
	drops map[int64]int
}

func newTieLedger(want int) *tieLedger {
	return &tieLedger{want: want, chunks: map[mcdb.ChunkPos]*ledgerChunk{}, players: map[mcdb.PlayerIDs]int{}}
}

// note keeps a line about a move.
func (l *tieLedger) note(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.add(fmt.Sprintf(format, args...))
}

func (l *tieLedger) add(line string) {
	if len(l.last) == tieLedgerKeeps {
		l.last = slices.Delete(l.last, 0, 1)
	}
	l.last = append(l.last, line)
}

// stored takes what the store took and counts.
func (l *tieLedger) stored(columns []mcdb.LinkedColumn, players []mcdb.LinkedPlayer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var line strings.Builder
	line.WriteString("stored")
	for _, sc := range columns {
		old := l.chunks[sc.Pos]
		if old == nil {
			old = &ledgerChunk{}
		}
		c := &ledgerChunk{boxes: old.boxes, drops: map[int64]int{}}
		if !sc.Column.KeepBlockEntities {
			c.boxes = map[cube.Pos]int{}
			for _, pos := range sc.Column.KeepBlockEntitiesAt {
				c.boxes[pos] = old.boxes[pos]
			}
			for _, be := range sc.Column.BlockEntities {
				c.boxes[be.Pos] = gemsIn(be.Data)
			}
		}
		for _, e := range sc.Column.Entities {
			n, _ := e.Data["n"].(int32)
			c.drops[e.ID] = int(n)
		}
		l.chunks[sc.Pos] = c
		fmt.Fprintf(&line, " chunk %v boxes %v items %v;", sc.Pos, c.boxes, c.drops)
	}
	for _, p := range players {
		n, _ := p.Data["diamonds"].(int32)
		l.players[p.IDs] = int(n)
		fmt.Fprintf(&line, " player %s: %d;", p.IDs.MsaID, n)
	}
	sum := 0
	for _, c := range l.chunks {
		for _, n := range c.boxes {
			sum += n
		}
		for _, n := range c.drops {
			sum += n
		}
	}
	for _, n := range l.players {
		sum += n
	}
	fmt.Fprintf(&line, " = %d", sum)
	l.add(line.String())
	if sum != l.want && len(l.players) == tiePlayers && l.wrong == "" {
		l.wrong = strings.Join(l.last, "\n")
	}
}

// recent returns the last moves and stores.
func (l *tieLedger) recent() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.last, "\n")
}

// found returns the first wrong count, with the moves and stores before it; empty for none.
func (l *tieLedger) found() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.wrong
}
