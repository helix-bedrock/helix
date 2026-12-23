package player

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/entityname"
)

// playerDefinition is the player's vanilla entity definition as JSON. Finding it decodes the
// definitions of every entity, and several parts of a server's setup read it, so it is looked
// up once and kept; callers only read it. Runs: anywhere.
var playerDefinition = sync.OnceValues(func() (json.RawMessage, error) {
	defs, err := data.Entities()
	if err != nil {
		return nil, err
	}
	def, ok := defs[entityname.Player]
	if !ok {
		return nil, fmt.Errorf("player: no definition of %s", entityname.Player)
	}
	// A copy, so the other definitions are not kept in memory with it.
	return bytes.Clone(def), nil
})
