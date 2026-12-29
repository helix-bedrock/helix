package playback

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/playback/film"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// show plays a film where it was made, over the world, which stands still. Only the clients are shown it: no block and
// no entity of the world changes, so there is nothing to put back but what the clients see, whoever joins or leaves
// meanwhile and however wrong the film is.
type show struct {
	s    *session
	h    *world.Held
	film *film.Film
	// by asked for it. With keep the area is left as it is at the film's end: only then the world changes, at the end.
	by   *player.Player
	keep bool
	// blocks are the blocks of the film's palette, ok false for one there is no such block for today.
	blocks []paletteBlock
	air    uint32
	// regions own the chunks of the area.
	regions map[mcdb.ChunkPos]*world.Region
	// at is the tick shown, frame what of it is still to be shown (nil for nothing) and sets its blocks left.
	at    int
	frame *film.Frame
	sets  []film.Set
	// paused is whether it stands still.
	paused bool
	// veiled are the world's own entities the clients do not see meanwhile, actors those of the film they do, by film ID.
	veiled []*world.Entity
	actors map[int64]shownActor
}

// paletteBlock is what a block of a film is in this world.
type paletteBlock struct {
	id uint32
	ok bool
}

// shownActor is an entity of the film as the clients know it.
type shownActor struct {
	unique  int64
	runtime uint64
	at      [2]mgl32.Vec3
}

// setsPerTick is how many blocks are shown in a tick at most, so a film of a very different area does not flood the
// connections: the film waits until they are all there.
const setsPerTick = 8192

// Replay shows the recording saved as name where it was made and then what is there now again; with keep the area stays
// as it is at the recording's end. by is who asked. It is never called on a region.
func (r *Recorder) Replay(by *player.Player, name string, keep bool) (string, error) {
	if r.Active() {
		return "", ErrBusy
	}
	f, err := r.reels.read(name, film.Limits{Bytes: int64(r.conf.MemoryMB) << 20, Side: film.MaxSide, Heights: r.heights})
	if err != nil {
		return "", err
	}
	if err := r.begin(func(started chan<- error) { r.show(&show{film: f, by: by, keep: keep}, started) }); err != nil {
		return "", err
	}
	after := "then the area is again as it is now"
	if keep {
		after = "then the area stays as it is at the end"
	}
	return fmt.Sprintf("Playing %s, %d ticks; %s. /tick freeze, unfreeze and step work, /playback stop ends it and changes nothing.", name, f.Ticks(), after), nil
}

// heights are film.Limits.Heights: those of the open dimensions.
func (r *Recorder) heights(dimension int32) (low, height int32, ok bool) {
	for _, d := range r.dims {
		if int32(d.ID()) == dimension {
			low, height = heights(d)
			return low, height, true
		}
	}
	return 0, 0, false
}

// show holds the world and plays w until it ends.
func (r *Recorder) show(w *show, started chan<- error) {
	defer r.over()
	s, err := r.hold()
	if err != nil {
		started <- err
		return
	}
	w.s = s
	sched := r.dims[0].Scheduler()
	frozen := sched.Frozen()
	sched.Freeze()
	r.take(false)
	r.host.TapInput(r.tap)
	r.keep(r.unhandled())
	why := ""
	if err = guarded(w.open); err == nil {
		started <- nil
		err = guarded(func() (err error) {
			why, err = w.loop(sched.TickLength())
			return err
		})
		if err != nil {
			why = "The recording ended, nothing was changed: " + err.Error()
		}
		w.close()
	}
	r.letGo()
	s.control()
	if !frozen {
		sched.Unfreeze()
	}
	s.release()
	if why != "" {
		r.tell(why)
	} else if err != nil {
		started <- err
	}
}

// guarded runs fn, which reads a film that may come from anywhere. Whatever goes wrong in it is film.ErrBroken.
func guarded(fn func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("%w: %v", film.ErrBroken, v)
		}
	}()
	return fn()
}

// open readies the show: it changes nothing a client sees unless it can go on.
func (w *show) open() error {
	area := w.film.Area
	i := slices.IndexFunc(w.s.r.dims, func(d *world.Dimension) bool { return int32(d.ID()) == area.Dimension })
	if i < 0 {
		return film.ErrDimension
	}
	w.h = w.s.held[i]
	w.air = w.s.r.host.Registry().Blocks.Air()
	w.regions, w.actors = map[mcdb.ChunkPos]*world.Region{}, map[int64]shownActor{}
	var owner *world.Region
	for _, pos := range area.Chunks() {
		r, ok := w.h.RegionAt(pos)
		if !ok || !r.ChunkLoaded(pos) || w.keep && owner != nil && r != owner {
			return w.away()
		}
		w.regions[pos], owner = r, r
	}
	for _, state := range w.film.Palette {
		id, ok := w.s.r.host.SavedBlock(state)
		w.blocks = append(w.blocks, paletteBlock{id, ok})
	}
	if w.keep {
		if err := w.rehearse(); err != nil {
			return err
		}
	}
	var err error
	if w.frame, err = w.film.Frame(0); err != nil {
		return err
	}
	now := make([]uint32, area.CellCount())
	for i := range w.film.Chunks {
		c, err := w.film.Chunk(i)
		if err != nil {
			return err
		}
		pos := mcdb.ChunkPos{c.X, c.Z}
		readCells(w.regions[pos], w.air, area, pos, now)
		film.Cells(c.Runs, func(i int, block int32) {
			if b := w.blocks[block]; b.ok && b.id != now[i] {
				x, y, z, layer := area.Cell(i)
				w.sets = append(w.sets, film.Set{X: x + c.X*film.Width, Y: y, Z: z + c.Z*film.Width, Layer: layer, Block: block})
			}
		})
		w.frame.BlockEntities = append(w.frame.BlockEntities, c.BlockEntities...)
	}
	w.eachActor(func(e *world.Entity) {
		w.h.Veil(e)
		w.veiled = append(w.veiled, e)
	})
	return nil
}

// away is why the area cannot be shown: who asked is told where to go.
func (w *show) away() error {
	a := w.film.Area
	half := a.Side * film.Width / 2
	return fmt.Errorf("playback: its area is not all loaded: go to x %d z %d in the %s and try again; if it is not then, raise the view distance",
		a.ChunkX*film.Width+half, a.ChunkZ*film.Width+half, mcdb.Dimension(a.Dimension))
}

// eachActor calls fn for every entity of the world in the area but players.
func (w *show) eachActor(fn func(e *world.Entity)) {
	for _, r := range w.h.Regions() {
		for _, e := range r.AppendEntities(nil) {
			at := e.Position()
			if _, isPlayer := e.Owner().(*player.Player); !isPlayer && w.film.Area.Holds(at[0], at[1], at[2]) {
				fn(e)
			}
		}
	}
}

// loop shows the film at the world's pace until it ends, and returns what to tell the operators.
func (w *show) loop(length time.Duration) (string, error) {
	t := time.NewTicker(length)
	defer t.Stop()
	for {
		select {
		case q := <-w.s.r.asks:
			said, over, err := w.obey(q)
			q.reply <- answer{said: said, now: Status{At: w.at, Ticks: w.film.Ticks()}}
			if over || err != nil {
				return "", err
			}
			continue
		case <-t.C:
		}
		for _, h := range w.s.held {
			// Console commands may change the world: the clients see it at the end.
			if _, ok := h.Yield(); !ok || w.s.r.host.Closing() {
				return stops, nil
			}
			h.Settle()
		}
		w.s.r.host.RunQueued() // who joins or leaves, and a server that stops, wait for it
		if w.paused {
			continue
		}
		over, err := w.step()
		if err != nil {
			return "", err
		}
		if !over {
			continue
		}
		if !w.keep {
			return "The recording is over. The area is again as it was.", nil
		}
		if err := w.place(); err != nil {
			return "", err
		}
		return "The recording is over. The area stays as it is at its end.", nil
	}
}

// obey carries out q; over ends the show.
func (w *show) obey(q request) (said string, over bool, err error) {
	where := func(doing string) string { return fmt.Sprintf("%s at tick %d of %d.", doing, w.at, w.film.Ticks()) }
	if q.ticks < 0 {
		return "A saved recording only goes forward.", false, nil
	}
	if q.ticks > 0 {
		w.paused = true
		for to := min(w.at+q.ticks, w.film.Ticks()); err == nil && (w.at < to || w.frame != nil); {
			_, err = w.step()
		}
		return where("Standing still"), false, err
	}
	switch q.order {
	case Pause:
		w.paused = true
		return where("Standing still"), false, nil
	case Resume, Forward:
		w.paused = false
		return where("Going on"), false, nil
	case Stop:
		return "The saved recording is stopped. The area is again as it was.", true, nil
	case look:
		return "", false, nil
	}
	return "A saved recording is playing: only stop and /tick freeze, unfreeze and step work now.", false, nil
}

// step shows the next tick, or as much of it as goes in one; over is true after the last.
func (w *show) step() (over bool, err error) {
	if w.frame == nil {
		if w.at == w.film.Ticks() {
			return true, nil
		}
		w.at++
		if w.frame, err = w.film.Frame(w.at); err != nil {
			return false, err
		}
		w.sets = w.sets[:0]
		w.frame.EachSet(func(s film.Set) { w.sets = append(w.sets, s) })
	}
	n := min(len(w.sets), setsPerTick)
	for _, set := range w.sets[:n] {
		if b := w.blocks[set.Block]; b.ok {
			at := cube.Pos{int(set.X), int(set.Y), int(set.Z)}
			w.region(at).PaintBlock(at, uint8(set.Layer), b.id) //nolint:gosec // checked when the film was read
		}
	}
	if w.sets = w.sets[n:]; len(w.sets) == 0 {
		for _, data := range w.frame.BlockEntities {
			if at, be, ok := w.blockEntity(data); ok {
				w.region(at).PaintBlockEntity(at, be)
			}
		}
		for _, id := range w.frame.Gone {
			w.hide(id)
		}
		for i := range w.frame.Entities {
			w.actor(&w.frame.Entities[i])
		}
		w.frame = nil
	}
	w.h.Deliver()
	return false, nil
}

// region is the one with the block at pos.
func (w *show) region(pos cube.Pos) *world.Region {
	return w.regions[world.ChunkPos(int32(pos[0]), int32(pos[2]))] //nolint:gosec // in the area
}

// blockEntity is the live form of a saved block entity and where it is.
func (w *show) blockEntity(data map[string]any) (cube.Pos, world.BlockEntity, bool) {
	at, ok := film.Place(data)
	makes := w.region(at).Dimension().BlockEntityMaker()
	if !ok || makes == nil {
		return at, nil, false
	}
	be, ok := makes.Load(at, data)
	return at, be, ok
}

// send sends pks to everyone who has the middle of the area: whoever got an entity also gets what comes of it.
func (w *show) send(pks ...packet.Packet) {
	a := w.film.Area
	half := int(a.Side) * film.Width / 2
	middle := cube.Pos{int(a.ChunkX)*film.Width + half, int(a.Low), int(a.ChunkZ)*film.Width + half}
	for _, pk := range pks {
		w.region(middle).Broadcast(middle, pk, nil)
	}
}

// actor shows an entity of the film that came or changed.
func (w *show) actor(e *film.Entity) {
	at := [2]mgl32.Vec3{mgl32.Vec3(e.At), mgl32.Vec3(e.Turned)}
	a, known := w.actors[e.ID]
	if len(e.Saved) > 0 {
		w.hide(e.ID)
		if a, known = w.spawn(e.Saved); known {
			a.at = at
			w.actors[e.ID] = a
		}
	}
	if !known {
		return
	}
	if a.at != at {
		a.at = at
		w.actors[e.ID] = a
		w.send(&packet.MoveActorAbsolute{EntityRuntimeID: a.runtime, Position: at[0], Rotation: at[1]})
	}
	if len(e.Meta) == 0 {
		return
	}
	meta := protocol.EntityMetadata{}
	for _, m := range e.Meta {
		if key, v, err := m.Get(); err == nil {
			meta[key] = w.renamed(key, v)
		}
	}
	w.send(&packet.SetActorData{EntityRuntimeID: a.runtime, EntityMetadata: meta})
}

// spawn shows an entity saved as data, false if it cannot be.
func (w *show) spawn(data map[string]any) (a shownActor, ok bool) {
	at, _ := nbtnum.OnlyFloats(data[nbtkey.Pos])
	if len(at) != len(mgl32.Vec3{}) {
		return a, false
	}
	pks := w.s.r.host.Appearance(w.region(world.BlockAt(mgl32.Vec3(at))), data)
	for _, pk := range pks {
		switch pk := pk.(type) {
		case *packet.AddActor:
			a, ok = shownActor{unique: pk.EntityUniqueID, runtime: pk.EntityRuntimeID}, true
		case *packet.AddItemActor:
			a, ok = shownActor{unique: pk.EntityUniqueID, runtime: pk.EntityRuntimeID}, true
		case *packet.AddPainting:
			a, ok = shownActor{unique: pk.EntityUniqueID, runtime: pk.EntityRuntimeID}, true
		}
	}
	if ok {
		w.send(pks...)
	}
	return a, ok
}

// renamed is the metadata value v of key, with the ID of another entity of the film as the clients know it now.
func (w *show) renamed(key uint32, v any) any {
	switch key {
	case protocol.EntityDataKeyOwner, protocol.EntityDataKeyTarget, protocol.EntityDataKeyLeashHolder:
		if id, ok := v.(int64); ok {
			if a, ok := w.actors[id]; ok {
				return a.unique
			}
		}
	}
	return v
}

// hide has the clients forget an entity of the film.
func (w *show) hide(id int64) {
	if a, ok := w.actors[id]; ok {
		w.send(&packet.RemoveActor{EntityUniqueID: a.unique})
		delete(w.actors, id)
	}
}

// close shows the clients the world again.
func (w *show) close() {
	for id := range w.actors {
		w.hide(id)
	}
	w.h.Deliver()
	w.h.Repaint(w.film.Area.HasChunk)
	for _, e := range w.veiled {
		if !e.Removed() {
			w.h.Unveil(e)
		}
	}
	w.h.Deliver()
}

// rehearse makes everything that is to stay at the end once, without the world, so what is wrong with it is found
// before anything changes.
func (w *show) rehearse() error {
	end, err := w.film.End()
	if err != nil {
		return err
	}
	for _, data := range end.BlockEntities {
		if at, be, ok := w.blockEntity(data); ok {
			be.SaveData(at)
			be.NetworkData(at)
		}
	}
	for _, e := range end.Entities {
		at, _ := nbtnum.OnlyFloats(e.Saved[nbtkey.Pos])
		if len(at) != len(mgl32.Vec3{}) {
			return errors.Join(film.ErrBroken, errors.New("an entity is nowhere"))
		}
		w.s.r.host.Appearance(w.region(world.BlockAt(mgl32.Vec3(at))), e.Saved)
	}
	return nil
}
