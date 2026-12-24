// Package village is BDS 1.26.60's villages: the points of interest (beds, bells and job
// sites) villagers claim, the per-dimension manager that finds them around villagers and
// groups them into villages, and the claims, job loss and the trade lock. It knows no block
// or mob by name: the engine (the player package's Host) answers which block is which POI
// (Env) and does what a claim does to a mob (Dweller).
//
// API: advanced (may change with Minecraft versions).
package village

import (
	"maps"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/identifier"
)

// Kind is a POI's type: BDS's POIType, in the order the goals number them.
type Kind = behavior.POIKind

// The kinds.
const (
	Bed     = behavior.POIBed
	Meeting = behavior.POIMeetingArea
	Job     = behavior.POIJobSite
	kinds   = 3
)

// Def is one kind of POI block: BDS's POI definition (1.26.60 ctor; beds and bells).
type Def struct {
	// Name is the POI's name: "villager" for beds and bells, the profession for a job site.
	// A villager with a preferred profession only takes job sites of that name.
	Name string
	Kind Kind
	// Capacity is how many dwellers may own one.
	Capacity int32
	// Weight is the job site's weight in the random pick of an unemployed villager.
	Weight int32
	// Radius is how near counts as there; UseBox makes the goals aim at the block's
	// box instead (beds).
	Radius float32
	UseBox bool
	// Sound is the work sound, "" for none.
	Sound string
	// InitEvent runs on the dweller that claims it; EndEvent on one that loses it
	// while not locked into its profession.
	InitEvent, EndEvent string
}

// Table maps block names to their POI. Read-only once the server runs; change it at boot.
type Table struct {
	byBlock map[string]*Def
	// jobLost is the EndEvent of the game's job sites.
	jobLost string
}

// kindNames are the kinds by their names in the game data.
var kindNames = map[string]Kind{data.POIBed: Bed, data.POIMeeting: Meeting, data.POIJob: Job}

// Vanilla is the game's POI table, empty when its data cannot be read.
func Vanilla() (*Table, error) {
	t := &Table{byBlock: map[string]*Def{}}
	types, err := data.ReadPOITypes()
	if err != nil {
		return t, err
	}
	for _, p := range types {
		d := &Def{
			Name: p.Name, Kind: kindNames[p.Kind], Capacity: p.Capacity, Weight: p.Weight, Radius: p.Radius, UseBox: p.UseBox,
			Sound: p.Sound, InitEvent: p.InitEvent, EndEvent: p.EndEvent,
		}
		for _, block := range p.Blocks {
			t.byBlock[block] = d
		}
		if d.Kind == Job {
			t.jobLost = d.EndEvent
		}
	}
	return t, nil
}

// Clone returns a copy whose rows can be changed without touching t.
func (t *Table) Clone() *Table {
	return &Table{byBlock: maps.Clone(t.byBlock), jobLost: t.jobLost}
}

// Set makes a block a POI; nil takes the block out of the table.
func (t *Table) Set(block string, d *Def) {
	block = identifier.Full(block)
	if d == nil {
		delete(t.byBlock, block)
		return
	}
	t.byBlock[block] = d
}

// Lookup is the POI of a block name.
func (t *Table) Lookup(block string) (*Def, bool) {
	d, ok := t.byBlock[identifier.Full(block)]
	return d, ok
}

// find is a POI of the table with the name and kind, nil for none.
func (t *Table) find(name string, kind Kind) *Def {
	for _, d := range t.byBlock {
		if d.Name == name && d.Kind == kind {
			return d
		}
	}
	return nil
}
