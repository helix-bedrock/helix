package player

import (
	"errors"
	"io/fs"
	"path"
	"strings"
	"sync"

	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// Saved structures as BDS 1.26.70 keeps them, shared by structure blocks and /structure: a
// structure is found in memory first, then in the structure sources (behaviour packs'
// structures folders, in the order added), then in the world. Saving puts it in memory and,
// when asked, in the world; structures read from a source stay in memory only. A source's
// file is structures/<namespace>/<name>.mcstructure, and for the mystructure namespace also
// structures/<name>.mcstructure.

// StructureLimits are how big a structure may be. The zero value has no limit.
type StructureLimits struct {
	// MaxSize is the most blocks a structure spans on x and on z (y is held to the
	// dimension's height); 0 for no limit.
	MaxSize int32
}

// VanillaStructureLimits are BDS's: 64 blocks on x and z.
var VanillaStructureLimits = StructureLimits{MaxSize: 64}

// structureStore holds the structures in memory and where the others are found.
type structureStore struct {
	mu sync.Mutex
	// world is the world's store; nil keeps structures in memory only.
	world mcdb.WorldStore
	// sources are the structure sources, each the root of a behaviour pack.
	sources []fs.FS
	// memory holds structures by full name, as BDS's template cache does.
	memory map[string]*mcdb.StructureTemplate
	// limits are the size limits.
	limits StructureLimits
	// upgrades brings block states saved by older versions up to date, made on first use.
	upgrades func() *chunk.Upgrader
}

// newStructureStore is a store over a world with BDS's limits.
func newStructureStore(world mcdb.WorldStore) *structureStore {
	return &structureStore{
		world: world, memory: map[string]*mcdb.StructureTemplate{}, limits: VanillaStructureLimits,
		upgrades: sync.OnceValue(func() *chunk.Upgrader {
			u, _ := chunk.NewUpgrader()
			return u
		}),
	}
}

// upgrader is the block state upgrader for structures saved by older versions; nil if its
// tables would not load, which leaves such states unknown.
func (st *structureStore) upgrader() *chunk.Upgrader { return st.upgrades() }

// StructureLimits returns the size limits structures are held to. Runs: anywhere.
func (s *Host) StructureLimits() StructureLimits {
	s.structures.mu.Lock()
	defer s.structures.mu.Unlock()
	return s.structures.limits
}

// SetStructureLimits sets how big structures may be: VanillaStructureLimits by default, the
// zero value for no limit. Runs: anywhere.
func (s *Host) SetStructureLimits(l StructureLimits) {
	s.structures.mu.Lock()
	s.structures.limits = l
	s.structures.mu.Unlock()
}

// AddStructureSource adds a place structures are read from, after those added before: the
// root of a behaviour pack, holding a structures folder. Runs: anywhere.
func (s *Host) AddStructureSource(fsys fs.FS) {
	s.structures.mu.Lock()
	s.structures.sources = append(s.structures.sources, fsys)
	s.structures.mu.Unlock()
}

// errNoStructure is returned for a structure found nowhere.
var errNoStructure = errors.New("structure not found")

// Structure returns the structure with a name (given without a namespace, it is in
// mystructure), from memory, the sources or the world. Runs: anywhere.
func (s *Host) Structure(name string) (*mcdb.StructureTemplate, error) {
	full := mcdb.StructureName(name)
	st := s.structures
	st.mu.Lock()
	defer st.mu.Unlock()
	if t, ok := st.memory[full]; ok {
		return t, nil
	}
	ns, short, _ := strings.Cut(full, ":")
	for _, src := range st.sources {
		if t, ok := structureFile(src, ns, short); ok {
			st.memory[full] = t
			return t, nil
		}
	}
	if st.world == nil {
		return nil, errNoStructure
	}
	t, err := mcdb.LoadStructure(st.world, full)
	if errors.Is(err, mcdb.ErrNotFound) {
		return nil, errNoStructure
	}
	if err != nil {
		return nil, err
	}
	st.memory[full] = t
	return t, nil
}

// structureFolder is the folder of a pack's structures, structureExt the ending of their files.
const (
	structureFolder = "structures"
	structureExt    = ".mcstructure"
)

// structureFile reads a structure from a source, as BDS looks in a pack.
func structureFile(src fs.FS, ns, name string) (*mcdb.StructureTemplate, bool) {
	paths := []string{path.Join(structureFolder, ns, name+structureExt)}
	if ns == mcdb.StructureNamespace {
		paths = append(paths, path.Join(structureFolder, name+structureExt))
	}
	for _, p := range paths {
		raw, err := fs.ReadFile(src, p)
		if err != nil {
			continue
		}
		if t, err := mcdb.DecodeStructureTemplate(raw); err == nil {
			return t, true
		}
	}
	return nil, false
}

// SaveStructure keeps a structure under a name in memory and, with disk, in the world.
// Runs: anywhere.
func (s *Host) SaveStructure(name string, t *mcdb.StructureTemplate, disk bool) error {
	full := mcdb.StructureName(name)
	st := s.structures
	st.mu.Lock()
	defer st.mu.Unlock()
	st.memory[full] = t
	if !disk || st.world == nil {
		return nil
	}
	return mcdb.StoreStructure(st.world, full, t)
}

// DeleteStructure removes a structure from memory and the world; a source's file stays.
// False if it was in neither. Runs: anywhere.
func (s *Host) DeleteStructure(name string) (bool, error) {
	full := mcdb.StructureName(name)
	st := s.structures
	st.mu.Lock()
	defer st.mu.Unlock()
	_, had := st.memory[full]
	delete(st.memory, full)
	if st.world == nil {
		return had, nil
	}
	if _, err := st.world.LoadLevel(mcdb.StructureTemplateKey(full)); err == nil {
		had = true
	} else if !errors.Is(err, mcdb.ErrNotFound) {
		return had, err
	}
	return had, st.world.DeleteLevel(mcdb.StructureTemplateKey(full))
}

// StructureNames lists the structures in memory and the world, for /structure's name list.
// Runs: anywhere.
func (s *Host) StructureNames() []string {
	st := s.structures
	st.mu.Lock()
	defer st.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for n := range st.memory {
		seen[n] = true
		out = append(out, n)
	}
	if st.world != nil {
		names, _ := mcdb.StructureNames(st.world)
		for _, n := range names {
			if !seen[n] {
				out = append(out, n)
			}
		}
	}
	return out
}

// Template request types and response types, BDS's numbering.
const (
	templateExportFromSave = 1
	templateExportFromLoad = 2
	templateQuerySaved     = 3
	templateResponseExport = 1
	templateResponseQuery  = 2
)

// handleStructureTemplateRequest answers the editor's template requests as BDS: only for a
// player who may edit structures (no reach check), Save mode's export with the structure
// the box holds now (not stored), Load mode's export and the preview query with a stored
// structure, each the whole template; a failed request gets success false, an unallowed one
// nothing.
func handleStructureTemplateRequest(p *Player, pk *packet.StructureTemplateDataRequest) {
	if p.entity == nil || !p.mayEditStructures() {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	resp := &packet.StructureTemplateDataResponse{StructureName: pk.StructureName}
	if pk.RequestType == templateExportFromSave {
		// A failed export is answered with response type 0 and no template, as BDS.
		st := pk.Settings
		at := toCube(pk.Position).Add(toCube(st.Offset))
		size := [3]int32{st.Size[0], st.Size[1], st.Size[2]}
		if p.s.checkStructureBox(r, at, size) != nil {
			p.Send(resp)
			return
		}
		p.s.captureStructure(r, at, size, structure.Save{Entities: !st.IgnoreEntities, Blocks: !st.IgnoreBlocks}, func(t *mcdb.StructureTemplate) {
			if resp = templateResponse(resp, t); resp.Success {
				resp.ResponseType = templateResponseExport
			}
			p.Send(resp)
		})
		return
	}
	switch pk.RequestType {
	case templateExportFromLoad:
		resp.ResponseType = templateResponseExport
	case templateQuerySaved:
		resp.ResponseType = templateResponseQuery
	}
	t, _ := p.s.Structure(pk.StructureName)
	p.Send(templateResponse(resp, t))
}

// templateResponse fills a template response with a structure: success and the whole
// template, or failure for none.
func templateResponse(resp *packet.StructureTemplateDataResponse, t *mcdb.StructureTemplate) *packet.StructureTemplateDataResponse {
	if t != nil && t.Cells() > 0 {
		if m, err := t.Compound(); err == nil {
			resp.Success, resp.StructureTemplate = true, m
		}
	}
	return resp
}
