package playback

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/playback/film"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// errAway is returned when a chunk to film is not loaded all the time.
var errAway = errors.New("a part of the area was not loaded all the time: stay near its middle, raise the view distance, or lower playback-area")

// filmer makes a film of an area while a recording runs again: what a client would see of it, tick by tick.
type filmer struct {
	host *player.Host
	h    *world.Held
	film *film.Film
	// most is how many bytes the film may take.
	most int64
	// palette is the place of each block in the film's palette.
	palette map[uint32]int32
	chunks  []*filmedChunk
	// actors are the entities the film shows, by unique ID.
	actors map[int64]filmedActor
	// air is the block of a cell without one.
	air uint32
	// cells is room for the cells of one chunk.
	cells []uint32
}

// filmedChunk is a chunk of the area as the film has it by now.
type filmedChunk struct {
	pos mcdb.ChunkPos
	r   *world.Region
	// version is the chunk's version then (world.Region.ChunkVersion).
	version       uint64
	cells         []uint32
	blockEntities map[cube.Pos]map[string]any
}

// filmedActor is an entity as the film has it by now.
type filmedActor struct {
	// look are the packets that show it, without what the other fields and its motion say.
	look       []packet.Packet
	at, turned mgl32.Vec3
	meta       protocol.EntityMetadata
}

// newFilmer starts a film of area with the world as it is now.
func newFilmer(host *player.Host, h *world.Held, area film.Area, most int64) (*filmer, error) {
	m := &filmer{
		host: host, h: h, film: &film.Film{Area: area}, most: most, air: host.Registry().Blocks.Air(),
		palette: map[uint32]int32{}, actors: map[int64]filmedActor{}, cells: make([]uint32, area.CellCount()),
	}
	start := &film.Frame{}
	for _, pos := range area.Chunks() {
		r, ok := h.RegionAt(pos)
		if !ok {
			return nil, errAway
		}
		c := &filmedChunk{pos: pos, r: r, cells: make([]uint32, area.CellCount()), blockEntities: map[cube.Pos]map[string]any{}}
		if c.version, ok = r.ChunkVersion(pos); !ok {
			return nil, errAway
		}
		readCells(r, m.air, area, pos, c.cells)
		saved := film.Chunk{X: pos[0], Z: pos[1]}
		for _, block := range c.cells {
			saved.Runs = film.AddCell(saved.Runs, m.block(block))
		}
		m.eachBlockEntity(c, func(at cube.Pos, data map[string]any) {
			c.blockEntities[at] = data
			saved.BlockEntities = append(saved.BlockEntities, data)
		})
		if err := m.film.AddChunk(&saved); err != nil {
			return nil, err
		}
		m.chunks = append(m.chunks, c)
	}
	m.addActors(start)
	return m, m.add(start)
}

// block is the place of block in the film's palette.
func (m *filmer) block(block uint32) int32 {
	i, ok := m.palette[block]
	if !ok {
		i = int32(len(m.film.Palette)) //nolint:gosec // as many as there are block states
		m.palette[block] = i
		m.film.Palette = append(m.film.Palette, m.host.BlockState(block))
	}
	return i
}

// readCells reads the blocks of the chunk at pos into cells, in the order of film.Area.Cell. air is the block where
// there is none.
func readCells(r *world.Region, air uint32, area film.Area, pos mcdb.ChunkPos, cells []uint32) {
	var cache world.ChunkCache
	corner := cube.Pos{int(pos[0]) * film.Width, 0, int(pos[1]) * film.Width}
	i := 0
	for layer := range uint8(film.Layers) {
		for y := int(area.Low); y < int(area.Low+area.Height); y += film.Width {
			corner[1] = y
			storage, _ := r.CachedLayer(&cache, corner, layer)
			for dy := range byte(film.Width) {
				for x := range byte(film.Width) {
					for z := range byte(film.Width) {
						cells[i] = air
						if storage != nil {
							cells[i] = storage.At(x, dy, z)
						}
						i++
					}
				}
			}
		}
	}
}

// eachBlockEntity calls fn for the block entities of c, each as it is saved with its place.
func (m *filmer) eachBlockEntity(c *filmedChunk, fn func(at cube.Pos, data map[string]any)) {
	area := m.film.Area
	lo := cube.Pos{int(c.pos[0]) * film.Width, int(area.Low), int(c.pos[1]) * film.Width}
	hi := lo.Add(cube.Pos{film.Width - 1, int(area.Height) - 1, film.Width - 1})
	c.r.BlockEntitiesIn(lo, hi, func(at cube.Pos, be world.BlockEntity) {
		data := maps.Clone(be.SaveData(at))
		if data == nil {
			return
		}
		data[nbtkey.X], data[nbtkey.Y], data[nbtkey.Z] = int32(at[0]), int32(at[1]), int32(at[2]) //nolint:gosec // block coordinates fit int32
		fn(at, data)
	})
}

// tick adds what the tick that just ran changed. After anything but a tick, such as a copy put back, all has every
// chunk looked at, whatever its version says.
func (m *filmer) tick(all bool) error {
	fr := &film.Frame{}
	for _, c := range m.chunks {
		version, ok := c.r.ChunkVersion(c.pos)
		if !ok {
			return errAway
		}
		if version != c.version || all {
			c.version = version
			m.addChunk(fr, c)
		}
	}
	m.addActors(fr)
	return m.add(fr)
}

// addChunk adds what is different in c.
func (m *filmer) addChunk(fr *film.Frame, c *filmedChunk) {
	readCells(c.r, m.air, m.film.Area, c.pos, m.cells)
	set := map[cube.Pos]bool{}
	for i, block := range m.cells {
		if block == c.cells[i] {
			continue
		}
		c.cells[i] = block
		x, y, z, layer := m.film.Area.Cell(i)
		x, z = x+c.pos[0]*film.Width, z+c.pos[1]*film.Width
		fr.AddSet(film.Set{X: x, Y: y, Z: z, Layer: layer, Block: m.block(block)})
		set[cube.Pos{int(x), int(y), int(z)}] = true
	}
	was := c.blockEntities
	c.blockEntities = make(map[cube.Pos]map[string]any, len(was))
	m.eachBlockEntity(c, func(at cube.Pos, data map[string]any) {
		c.blockEntities[at] = data
		// A client forgets the block entity of a block that is set.
		if set[at] || !reflect.DeepEqual(was[at], data) {
			fr.BlockEntities = append(fr.BlockEntities, data)
		}
	})
}

// eachActor calls fn for every entity of the area that is saved with the world: all but players.
func (m *filmer) eachActor(fn func(r *world.Region, e *world.Entity)) {
	for _, r := range m.h.Regions() {
		for _, e := range r.AppendEntities(nil) {
			at := e.Position()
			if _, isPlayer := e.Owner().(*player.Player); !isPlayer && !e.Removed() && m.film.Area.Holds(at[0], at[1], at[2]) {
				fn(r, e)
			}
		}
	}
}

// addActors adds the entities that came, changed and left.
func (m *filmer) addActors(fr *film.Frame) {
	left := maps.Clone(m.actors)
	m.eachActor(func(r *world.Region, e *world.Entity) {
		id := e.UniqueID()
		was, known := m.actors[id]
		now := filmedActor{at: e.Position(), turned: turned(e.Rotation())}
		now.look, now.meta = appearance(r.SpawnPackets(e))
		out := film.Entity{ID: id, At: now.at[:], Turned: now.turned[:]}
		if !known || goneKey(was.meta, now.meta) || !reflect.DeepEqual(was.look, now.look) {
			data, ok := m.saved(e)
			if !ok {
				return // it is not saved, or not here: the film goes without it
			}
			out.Saved, was.meta = data, nil
		}
		delete(left, id)
		for _, key := range slices.Sorted(maps.Keys(now.meta)) {
			if v := now.meta[key]; was.meta == nil || !reflect.DeepEqual(was.meta[key], v) {
				out.Meta = append(out.Meta, film.MetaOf(key, v))
			}
		}
		if len(out.Saved) > 0 || len(out.Meta) > 0 || was.at != now.at || was.turned != now.turned {
			fr.Entities = append(fr.Entities, out)
		}
		m.actors[id] = now
	})
	for _, id := range slices.Sorted(maps.Keys(left)) {
		fr.Gone = append(fr.Gone, id)
		delete(m.actors, id)
	}
}

// saved is e as it is saved, with its unique ID; false for an entity that is not, or whose save is not in the area.
func (m *filmer) saved(e *world.Entity) (map[string]any, bool) {
	saved, ok := e.Saved()
	if !ok {
		return nil, false
	}
	at, ok := saved.Data[nbtkey.Pos].([]float32)
	if !ok || len(at) != len(mgl32.Vec3{}) || !m.film.Area.Holds(at[0], at[1], at[2]) {
		return nil, false
	}
	data := maps.Clone(saved.Data)
	data[nbtkey.UniqueID] = saved.ID
	return data, true
}

// add adds fr to the film.
func (m *filmer) add(fr *film.Frame) error {
	if err := m.film.AddFrame(fr); err != nil {
		return err
	}
	if m.film.Size() > m.most {
		return film.ErrTooLarge
	}
	return nil
}

// finish adds the area as it is now as the film's end and returns the film.
func (m *filmer) finish() (*film.Film, error) {
	end := &film.Frame{}
	for _, c := range m.chunks {
		m.eachBlockEntity(c, func(_ cube.Pos, data map[string]any) { end.BlockEntities = append(end.BlockEntities, data) })
	}
	m.eachActor(func(_ *world.Region, e *world.Entity) {
		if data, ok := m.saved(e); ok {
			at, turned := e.Position(), turned(e.Rotation())
			end.Entities = append(end.Entities, film.Entity{ID: e.UniqueID(), Saved: data, At: at[:], Turned: turned[:]})
		}
	})
	return m.film, m.film.SetEnd(end)
}

// turned is a rotation as a film keeps it (film.Entity.Turned) and MoveActorAbsolute sends it.
func turned(rot world.Rotation) mgl32.Vec3 { return mgl32.Vec3{rot.Pitch, rot.Yaw, rot.HeadYaw} }

// goneKey reports whether was has a key now has not.
func goneKey(was, now protocol.EntityMetadata) bool {
	for key := range was {
		if _, ok := now[key]; !ok {
			return true
		}
	}
	return false
}

// appearance splits the packets that show an entity in its metadata and in what else a client sees of it but its place,
// motion, health and seat.
func appearance(pks []packet.Packet) ([]packet.Packet, protocol.EntityMetadata) {
	var meta protocol.EntityMetadata
	out := make([]packet.Packet, 0, len(pks))
	for _, pk := range pks {
		switch pk := pk.(type) {
		case *packet.AddActor:
			meta = pk.EntityMetadata
			out = append(out, &packet.AddActor{EntityType: pk.EntityType, EntityProperties: pk.EntityProperties})
		case *packet.AddItemActor:
			meta = pk.EntityMetadata
			out = append(out, &packet.AddItemActor{Item: pk.Item, FromFishing: pk.FromFishing})
		case *packet.SetActorData: // the same metadata again
		default:
			out = append(out, pk)
		}
	}
	return out, maps.Clone(meta)
}

// save films the area round the player who asked while the whole recording runs again, and then brings the world back to
// where it was. The film is nil if there is none, and said tells why.
func (s *session) save(by *player.Player) (said string, made *film.Film) {
	at, live, paused := s.at, s.live, s.paused
	s.watch()
	made, err := s.film(by)
	// The spawn packets made for the film are not what the clients got, so they get everything anew, also at the end.
	if !s.restore(s.before(at)) {
		s.paused = true
		return s.where("It is not saved, and the world could not be brought back to where it was. Standing still"), nil
	}
	for s.at < at && s.again() {
	}
	s.paused, s.rest = paused, 0
	if live && s.at == len(s.steps) {
		s.control()
		s.live = true
		s.r.take(true)
	}
	if err != nil {
		return "It is not saved: " + err.Error() + ".", nil
	}
	return fmt.Sprintf("Saved %d ticks of %d by %d chunks", made.Ticks(), made.Area.Side, made.Area.Side), made
}

// film runs the recording from its start and films the area round by.
func (s *session) film(by *player.Player) (*film.Film, error) {
	if !s.restore(0) {
		return nil, errors.New("the world could not be brought back to the start")
	}
	st := by.State()
	i := slices.IndexFunc(s.held, func(h *world.Held) bool { return h.Holds(st.Region) })
	if i < 0 {
		return nil, errAway
	}
	h, middle := s.held[i], world.BlockAt(st.Position)
	low, height := heights(s.r.dims[i])
	area := film.AreaRound(int32(s.r.dims[i].ID()), world.ChunkPos(int32(middle[0]), int32(middle[2])), int32(s.r.conf.Side), low, height) //nolint:gosec // small, and block coordinates fit int32
	m, err := newFilmer(s.r.host, h, area, int64(s.r.conf.MemoryMB)<<20)
	if err != nil {
		return nil, err
	}
	for s.at < len(s.steps) {
		outside := s.steps[s.at].outside
		if !s.again() {
			return nil, errors.New("the recording could not be run again")
		}
		if err := m.tick(outside); err != nil {
			return nil, err
		}
	}
	return m.finish()
}

// heights are the lowest block of a dimension and how many it is high.
func heights(d *world.Dimension) (low, height int32) {
	r := d.Range()
	return int32(r[0]), int32(r[1] - r[0] + 1) //nolint:gosec // a few hundred blocks
}
