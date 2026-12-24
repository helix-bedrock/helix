package player

import (
	"maps"

	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Structure block modes, BDS's numbering, also the index into structureTypes.
const (
	StructureModeData int32 = iota
	StructureModeSave
	StructureModeLoad
	StructureModeCorner
	StructureModeInvalid
	StructureModeExport
)

// ContainerStructureEditor is a structure block's editor screen, with no slots.
const ContainerStructureEditor = ContainerHorse + 1

// structureTypes are the structure_block_type values by mode.
var structureTypes = [...]string{statename.ValueData, statename.ValueSave, statename.ValueLoad, statename.ValueCorner, statename.ValueInvalid, statename.ValueExport}

// Reach for the editor's update, as BDS: from the player's position to the block's corner.
const (
	structureReachCreative = 14.0
	structureReachOther    = 8.7
)

// StructureBlock is a structure block's block entity. Its fields are what BDS keeps; set
// them only on the owner of the chunk, then call Changed. Get one with StructureBlockAt.
type StructureBlock struct {
	s     *Host
	chunk world.ChunkHandle
	// saved keeps the saved keys Helix does not read, written back as they were.
	saved map[string]any
	// Mode is the mode, a StructureMode constant.
	Mode int32
	// Name is the structure's name as typed; FilteredName the profanity-filtered one, empty
	// when the client sent none.
	Name, FilteredName string
	// DataField is Data mode's text; nothing runs it, as in BDS.
	DataField string
	// Offset is where the structure's corner is from the block; Size its size.
	Offset, Size [3]int32
	// IgnoreEntities leaves entities out of saving and loading, IncludePlayers puts players
	// in a save, RemoveBlocks leaves blocks out, KeepStructureVoid keeps structure voids as
	// blocks on save.
	IgnoreEntities, IncludePlayers, RemoveBlocks, KeepStructureVoid bool
	// ShowBoundingBox draws the outline on clients (never in Corner mode).
	ShowBoundingBox bool
	// Rotation is quarter turns clockwise (0 to 3); Mirror 0 none, 1 x (flips north and
	// south), 2 z (flips east and west), 3 both.
	Rotation, Mirror uint8
	// AnimationMode is 0 none, 1 layer by layer, 2 block by block; AnimationSeconds how long a
	// load takes with one.
	AnimationMode    uint8
	AnimationSeconds float32
	// Integrity is the percent (0 to 100) of blocks a load places, picked with Seed (0 random).
	Integrity float32
	Seed      int64
	// RedstoneSaveMode is where a save run by redstone goes: 0 memory only, 1 the world.
	RedstoneSaveMode int32
	// LastTouched is the unique ID of the player who last edited it, -1 for none.
	LastTouched int64
	// Waterlogged is the last update's waterlogged setting: not saved, as BDS.
	Waterlogged bool
	// powered latches redstone, so only the rising edge runs the mode; saved as isPowered.
	powered bool
}

// newStructureBlock is a fresh structure block as BDS constructs one.
func (s *Host) newStructureBlock() *StructureBlock {
	return &StructureBlock{
		s: s, Mode: StructureModeSave, Offset: [3]int32{0, -1, 0}, Size: [3]int32{5, 5, 5},
		ShowBoundingBox: true, Integrity: 100, LastTouched: -1,
	}
}

// StructureBlockAt returns the structure block entity at pos. Runs: owner of the chunk.
func StructureBlockAt(r *world.Region, pos cube.Pos) (*StructureBlock, bool) {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil, false
	}
	sb, ok := be.(*StructureBlock)
	return sb, ok
}

// BindBlockEntity keeps the chunk the block is in.
func (sb *StructureBlock) BindBlockEntity(h world.ChunkHandle) { sb.chunk = h }

// BlockEntityPlaced sets the block's structure_block_type to the block entity's mode: BDS
// makes a new structure block in Save mode whatever state was placed, and the state follows.
func (sb *StructureBlock) BlockEntityPlaced(r *world.Region, pos cube.Pos) {
	sb.s.setStructureType(r, pos, sb.Mode)
}

// KeepBlockEntity keeps the settings when only the mode state changes.
func (sb *StructureBlock) KeepBlockEntity(block uint32) bool {
	return sb.s.reg.Blocks.Name(block) == blockname.StructureBlock
}

// Changed saves the chunk, sets the mode's block state and tells clients. Runs: owner.
func (sb *StructureBlock) Changed(r *world.Region, pos cube.Pos) {
	sb.chunk.Changed()
	sb.s.setStructureType(r, pos, sb.Mode)
	r.SendBlockEntity(pos)
}

// setStructureType sets the block's structure_block_type to the mode's, as BDS does when the
// mode changes.
func (s *Host) setStructureType(r *world.Region, pos cube.Pos, mode int32) {
	if mode < 0 || int(mode) >= len(structureTypes) {
		return
	}
	blocks := s.reg.Blocks
	b, ok := r.Block(pos, 0)
	if !ok || blocks.Name(b) != blockname.StructureBlock {
		return
	}
	states := maps.Clone(blocks.States(b))
	states[statename.StructureBlockType] = structureTypes[mode]
	if next, ok := blocks.StateID(blockname.StructureBlock, states); ok && next != b {
		r.SetBlock(pos, 0, next)
	}
}

// loadStructureBlock brings back a saved structure block as BDS reads one: keys it does not
// find keep the fresh block's values, integrity is held to 0 to 100, and an old
// animationTicks becomes seconds.
func (s *Host) loadStructureBlock(saved map[string]any) *StructureBlock {
	sb := s.newStructureBlock()
	sb.saved = maps.Clone(saved)
	sb.Mode, _ = saved[nbtkey.StructureMode].(int32)
	sb.RedstoneSaveMode, _ = saved[nbtkey.StructureRedstoneSaveMode].(int32)
	for i, axis := range [...]string{nbtkey.X, nbtkey.Y, nbtkey.Z} {
		sb.Offset[i], _ = saved[axis+nbtkey.StructureOffset].(int32)
		if v, ok := saved[axis+nbtkey.StructureSize].(int32); ok {
			sb.Size[i] = v
		}
	}
	sb.Name, _ = saved[nbtkey.StructureName].(string)
	sb.FilteredName, _ = saved[nbtkey.StructureFilteredName].(string)
	sb.DataField, _ = saved[nbtkey.StructureDataField].(string)
	for key, field := range map[string]*bool{
		nbtkey.StructureIgnoreEntities: &sb.IgnoreEntities, nbtkey.StructureIncludePlayers: &sb.IncludePlayers,
		nbtkey.StructureRemoveBlocks: &sb.RemoveBlocks, nbtkey.StructureKeepVoid: &sb.KeepStructureVoid,
	} {
		if v, ok := saved[key].(uint8); ok {
			*field = v != 0
		}
	}
	if v, ok := saved[nbtkey.StructureLastTouched].(int64); ok {
		sb.LastTouched = v
	}
	if v, ok := saved[nbtkey.StructureIsPowered].(uint8); ok {
		sb.powered = v != 0
	}
	if v, ok := saved[nbtkey.StructureShowBoundingBox].(uint8); ok {
		sb.ShowBoundingBox = v != 0
	}
	sb.Rotation, _ = saved[nbtkey.StructureRotation].(uint8)
	sb.Mirror, _ = saved[nbtkey.StructureMirror].(uint8)
	sb.AnimationMode, _ = saved[nbtkey.StructureAnimationMode].(uint8)
	if v, ok := saved[nbtkey.StructureAnimationSeconds].(float32); ok {
		sb.AnimationSeconds = v
	} else if t, ok := saved[nbtkey.StructureAnimationTicks].(int32); ok {
		sb.AnimationSeconds = float32(t) / 20
	}
	if v, ok := saved[nbtkey.StructureIntegrity].(float32); ok {
		sb.Integrity = min(max(v, 0), 100)
	}
	sb.Seed, _ = saved[nbtkey.StructureSeed].(int64)
	for _, k := range structureBlockKeys {
		delete(sb.saved, k)
	}
	return sb
}

// structureBlockKeys are the keys the block entity reads and writes itself.
var structureBlockKeys = [...]string{
	nbtkey.StructureMode, nbtkey.StructureRedstoneSaveMode, nbtkey.StructureIsPowered, nbtkey.X + nbtkey.StructureOffset, nbtkey.Y + nbtkey.StructureOffset, nbtkey.Z + nbtkey.StructureOffset,
	nbtkey.X + nbtkey.StructureSize, nbtkey.Y + nbtkey.StructureSize, nbtkey.Z + nbtkey.StructureSize, nbtkey.StructureName, nbtkey.StructureFilteredName,
	nbtkey.StructureDataField, nbtkey.StructureIgnoreEntities, nbtkey.StructureIncludePlayers, nbtkey.StructureRemoveBlocks, nbtkey.StructureKeepVoid,
	nbtkey.StructureLastTouched, nbtkey.StructureShowBoundingBox, nbtkey.StructureRotation, nbtkey.StructureMirror, nbtkey.StructureAnimationMode,
	nbtkey.StructureAnimationSeconds, nbtkey.StructureAnimationTicks, nbtkey.StructureIntegrity, nbtkey.StructureSeed,
}

// SaveData is the block as BDS saves it, in its order; clients get the same.
func (sb *StructureBlock) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(sb.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityStructureBlock
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[nbtkey.StructureMode] = sb.Mode
	m[nbtkey.StructureRedstoneSaveMode] = sb.RedstoneSaveMode
	m[nbtkey.StructureIsPowered] = nbtnum.Bool(sb.powered)
	for i, axis := range [...]string{nbtkey.X, nbtkey.Y, nbtkey.Z} {
		m[axis+nbtkey.StructureOffset] = sb.Offset[i]
		m[axis+nbtkey.StructureSize] = sb.Size[i]
	}
	m[nbtkey.StructureName] = sb.Name
	if sb.FilteredName != "" {
		m[nbtkey.StructureFilteredName] = sb.FilteredName
	}
	m[nbtkey.StructureDataField] = sb.DataField
	m[nbtkey.StructureIgnoreEntities] = nbtnum.Bool(sb.IgnoreEntities)
	m[nbtkey.StructureIncludePlayers] = nbtnum.Bool(sb.IncludePlayers)
	m[nbtkey.StructureRemoveBlocks] = nbtnum.Bool(sb.RemoveBlocks)
	m[nbtkey.StructureKeepVoid] = nbtnum.Bool(sb.KeepStructureVoid)
	m[nbtkey.StructureLastTouched] = sb.LastTouched
	m[nbtkey.StructureShowBoundingBox] = nbtnum.Bool(sb.ShowBoundingBox && sb.Mode != StructureModeCorner)
	m[nbtkey.StructureRotation] = sb.Rotation
	m[nbtkey.StructureMirror] = sb.Mirror
	m[nbtkey.StructureAnimationMode] = sb.AnimationMode
	m[nbtkey.StructureAnimationSeconds] = sb.AnimationSeconds
	m[nbtkey.StructureIntegrity] = sb.Integrity
	m[nbtkey.StructureSeed] = sb.Seed
	return m
}

// NetworkData is the save: BDS sends clients the same compound.
func (sb *StructureBlock) NetworkData(pos cube.Pos) map[string]any { return sb.SaveData(pos) }

// mayEditStructures is BDS's operator block check for the structure editor: a player who
// builds instantly, has a command permission level above any and has operator commands.
func (p *Player) mayEditStructures() bool {
	a := &p.abilities
	return a.Flag(AbilityInstantBuild) && a.CommandPermission != CommandPermissionAny && a.Flag(AbilityOperatorCommands)
}

// useStructureBlock is the structure block's use, as BDS 1.26.70: the click is always taken,
// so nothing is resent and the held item is not placed, and a player who may edit structures
// gets the editor: the next window ID and ContainerOpen of the structure editor type at the
// block. BDS opens it on every click, even over an open window, and keeps no window for it;
// the client's ContainerClose is answered as for any window. ContainerOpenEvent may stop it.
func (p *Player) useStructureBlock(r *world.Region, u *BlockUse) bool {
	if _, ok := StructureBlockAt(r, u.Pos); !ok || !p.mayEditStructures() {
		return true
	}
	o := windowOpening{kind: ContainerStructureEditor, window: byte(protocol.ContainerTypeStructureEditor), pos: u.Pos, entity: -1}
	if !p.mayOpen(r, &o) {
		return true
	}
	if p.window.open {
		// The client has no screen up when it clicks a block: what the server still has
		// open was closed without a ContainerClose.
		p.leaveWindow(r, false)
	}
	p.window.nextID()
	p.send(&packet.ContainerOpen{
		WindowID: p.window.id, ContainerType: o.window,
		ContainerPosition: blockPos(u.Pos), ContainerEntityUniqueID: o.entity,
	})
	p.flush()
	return true
}

// inStructureReach is BDS's reach check for the editor: the block's corner within 14 blocks
// of a creative player's position, 8.7 of anyone else's.
func (p *Player) inStructureReach(pos cube.Pos) bool {
	reach := float32(structureReachOther)
	if p.creative() {
		reach = structureReachCreative
	}
	return p.Position().Sub(blockVec(pos)).Len() <= reach
}

// handleStructureBlockUpdate is the editor's update, as BDS: a player who may edit, in
// reach, at a structure block, sets its settings (size and offset held to the limits) and
// runs Save or Load at once when asked. Anything else is ignored without a reply, as BDS.
func handleStructureBlockUpdate(p *Player, pk *packet.StructureBlockUpdate) {
	if p.entity == nil || !p.mayEditStructures() {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	pos := toCube(pk.Position)
	if !p.inStructureReach(pos) {
		return
	}
	sb, ok := StructureBlockAt(r, pos)
	if !ok {
		return
	}
	st := pk.Settings
	sb.Name, sb.DataField = pk.StructureName, pk.DataField
	sb.FilteredName = ""
	if v, ok := pk.FilteredStructureName.Value(); ok {
		sb.FilteredName = v
	}
	sb.IncludePlayers, sb.ShowBoundingBox = pk.IncludePlayers, pk.ShowBoundingBox
	sb.Mode = pk.StructureBlockType
	sb.RedstoneSaveMode = int32(pk.RedstoneSaveMode)
	sb.KeepStructureVoid, sb.Waterlogged = pk.KeepStructureVoid, pk.Waterlogged
	sb.IgnoreEntities, sb.RemoveBlocks = st.IgnoreEntities, st.IgnoreBlocks
	sb.Rotation, sb.Mirror = st.Rotation, st.Mirror
	sb.AnimationMode, sb.AnimationSeconds = st.AnimationMode, st.AnimationDuration
	sb.Integrity, sb.Seed = st.Integrity, int64(st.Seed)
	sb.LastTouched = p.uniqueID // the client names one too, but who edits is known here
	sb.Offset = [3]int32{st.Offset[0], st.Offset[1], st.Offset[2]}
	sb.Size = [3]int32{st.Size[0], st.Size[1], st.Size[2]}
	p.s.clampStructureBox(r, pos, &sb.Offset, &sb.Size)
	sb.Changed(r, pos)
	if pk.ShouldTrigger {
		sb.run(r, pos, true)
		sb.powered = false
	}
}

// clampStructureBox holds a structure block's box to BDS's limits: x and z sizes 1 to the
// limit (64 unless changed with SetStructureLimits), the y offset inside the dimension's
// heights and the y size to what fits above it. X and z offsets are free, as BDS.
func (s *Host) clampStructureBox(r *world.Region, pos cube.Pos, offset, size *[3]int32) {
	lo, hi := int32(r.Dimension().Range()[0]), int32(r.Dimension().Range()[1])+1 //nolint:gosec // heights fit int32
	y := int32(pos[1])                                                           //nolint:gosec // heights fit int32
	offset[1] = min(max(offset[1], lo-y), hi-1-y)
	limit := s.StructureLimits().MaxSize
	for _, i := range [...]int{0, 2} {
		size[i] = max(size[i], 1)
		if limit > 0 {
			size[i] = min(size[i], limit)
		}
	}
	size[1] = min(max(size[1], 1), hi-offset[1]-y, hi-lo)
}

// PowerStructureBlock is redstone reaching (on) or leaving a structure block: the rising
// edge runs its mode, as BDS. Runs: owner of the region.
func (s *Host) PowerStructureBlock(r *world.Region, pos cube.Pos, on bool) {
	sb, ok := StructureBlockAt(r, pos)
	if !ok {
		return
	}
	if !on {
		sb.powered = false
		return
	}
	if sb.powered {
		return
	}
	sb.powered = true
	sb.run(r, pos, sb.RedstoneSaveMode == 1)
}

// run is the block's mode at work: Save stores the structure (in the world when disk, else
// only in memory), Load places it; Data and Corner do nothing, as BDS.
func (sb *StructureBlock) run(r *world.Region, pos cube.Pos, disk bool) {
	switch sb.Mode {
	case StructureModeSave:
		sb.s.structureBlockSave(r, pos, sb, disk)
	case StructureModeLoad:
		sb.s.structureBlockLoad(r, pos, sb)
	}
}

// turnStructureBlock turns a structure block placed by a structure: its own rotation and
// mirror, and the box it saves or loads. Like BDS, only a saving block swaps its size; a
// loading one swaps it by its rotation.
func turnStructureBlock(t structure.Turn, sb *StructureBlock) {
	size := sb.Size
	if sb.Mode == StructureModeLoad {
		size = structure.Turn{Rotation: sb.Rotation}.PlacedSize(size)
	}
	o := sb.Offset
	x0, y0, z0 := t.Corner(o[0], o[1], o[2])
	x1, y1, z1 := t.Corner(o[0]+size[0], o[1]+size[1], o[2]+size[2])
	sb.Offset = [3]int32{min(x0, x1), min(y0, y1), min(z0, z1)}
	if sb.Mode == StructureModeSave {
		sb.Size[0], sb.Size[2] = max(x0, x1)-sb.Offset[0], max(z0, z1)-sb.Offset[2]
	}
	sb.Rotation, sb.Mirror = t.Turned(sb.Rotation), t.Mirrored(sb.Mirror)
}
