package raid

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
)

// groupFile is where the data keeps the mobs of a wave, by its number.
const groupFile = "vanilla/spawn_groups/raid_group_%d.json"

// Herd is mobs of one kind that come together in a wave.
type Herd struct {
	// Type is the mob's identifier.
	Type string
	// Min and Max bound how many there are.
	Min, Max int32
	// Event is the definition event each starts with.
	Event string
}

// Groups are the herds of each wave, by the wave's number from 0.
type Groups [][]Herd

// herdRule is one condition of a spawn group: what comes and how many.
type herdRule struct {
	// Herd is how many and what each starts with.
	Herd struct {
		// Min and Max are the herd's size.
		Min int32 `json:"min_size"`
		Max int32 `json:"max_size"`
		// Event is what each mob starts with.
		Event string `json:"event"`
	} `json:"minecraft:herd"`
	// Types are the mobs it may be; a raid's herds name one each.
	Types []struct {
		// Type is the mob's identifier.
		Type string `json:"entity_type"`
	} `json:"minecraft:permute_type"`
}

// groupDoc is a spawn group file.
type groupDoc struct {
	// Group is its only content.
	Group struct {
		// Conditions are its herds.
		Conditions []herdRule `json:"conditions"`
	} `json:"minecraft:spawn_groups"`
}

// LoadGroups reads the waves' mobs from the game data: one file per wave, as many as there
// are.
func LoadGroups(files fs.ReadFileFS) (Groups, error) {
	var out Groups
	for n := range math.MaxUint8 {
		name := fmt.Sprintf(groupFile, n)
		raw, err := files.ReadFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("raid: read %s: %w", name, err)
		}
		var doc groupDoc
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("raid: %s: %w", name, err)
		}
		herds := make([]Herd, 0, len(doc.Group.Conditions))
		for i, c := range doc.Group.Conditions {
			if len(c.Types) != 1 || c.Types[0].Type == "" || c.Herd.Min < 1 || c.Herd.Max < c.Herd.Min {
				return nil, fmt.Errorf("raid: %s: condition %d is no herd of one mob", name, i)
			}
			herds = append(herds, Herd{Type: c.Types[0].Type, Min: c.Herd.Min, Max: c.Herd.Max, Event: c.Herd.Event})
		}
		out = append(out, herds)
	}
	if len(out) == 0 {
		return nil, errors.New("raid: no spawn groups in the data")
	}
	return out, nil
}

// Wave are the herds of a wave, nil for one the data does not have.
func (g Groups) Wave(n uint8) []Herd {
	if int(n) >= len(g) {
		return nil
	}
	return g[n]
}
