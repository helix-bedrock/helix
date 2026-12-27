package world

import (
	"errors"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/hxdb"
	"github.com/helix-bedrock/world/mcdb"
)

// What a gatedStore does with one kind of store.
const (
	gateOpen    int32 = iota
	gateRefuses       // nothing gets in
	gateLies          // it is stored, and an error returned all the same
	gateModes
)

// gatedStore is a Helix world whose disk can be made to refuse chunks, players and both
// together, each on its own.
type gatedStore struct {
	// slow is how long the load of a chunk takes longer.
	slow atomic.Int64
	*hxdb.DB
	column, player, linked atomic.Int32
	stores                 atomic.Int32
	// stored, if set, is told of all the store took, before a copy of the files can show it.
	stored func(columns []mcdb.LinkedColumn, players []mcdb.LinkedPlayer)
	// mu is held to copy the files while nothing writes them.
	mu sync.RWMutex
}

func (s *gatedStore) gate(mode *atomic.Int32, columns []mcdb.LinkedColumn, players []mcdb.LinkedPlayer, store func() error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	s.stores.Add(1)
	m := mode.Load()
	if m == gateRefuses {
		return errors.New("disk full")
	}
	if err := store(); err != nil {
		return err
	}
	if s.stored != nil {
		s.stored(columns, players)
	}
	if m == gateOpen {
		return nil
	}
	return errors.New("disk full afterwards")
}

func (s *gatedStore) all(mode int32) {
	s.column.Store(mode)
	s.player.Store(mode)
	s.linked.Store(mode)
}

func (s *gatedStore) StoreColumn(pos mcdb.ChunkPos, dim mcdb.Dimension, col *chunk.Column) error {
	return s.gate(&s.column, []mcdb.LinkedColumn{{Pos: pos, Dim: dim, Column: col}}, nil, func() error { return s.DB.StoreColumn(pos, dim, col) })
}

func (s *gatedStore) StorePlayer(ids mcdb.PlayerIDs, data map[string]any) error {
	return s.gate(&s.player, nil, []mcdb.LinkedPlayer{{IDs: ids, Data: data}}, func() error { return s.DB.StorePlayer(ids, data) })
}

func (s *gatedStore) StoreLinked(columns []mcdb.LinkedColumn, players []mcdb.LinkedPlayer) error {
	return s.gate(&s.linked, columns, players, func() error { return s.DB.StoreLinked(columns, players) })
}

// Reads may commit what waits first, so they wait for a copy too.

func (s *gatedStore) LoadColumn(pos mcdb.ChunkPos, dim mcdb.Dimension) (*chunk.Column, error) {
	time.Sleep(time.Duration(s.slow.Load()))
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.DB.LoadColumn(pos, dim)
}

func (s *gatedStore) EachBlockEntity(pos mcdb.ChunkPos, dim mcdb.Dimension, fn func(pos cube.Pos, raw []byte) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.DB.EachBlockEntity(pos, dim, fn)
}

func (s *gatedStore) LoadTerrain(pos mcdb.ChunkPos, dim mcdb.Dimension) (*chunk.Column, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.DB.LoadTerrain(pos, dim)
}

func (s *gatedStore) EachBlockEntityView(pos mcdb.ChunkPos, dim mcdb.Dimension, skip func(name string) bool, fn func(pos cube.Pos, raw []byte) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.DB.EachBlockEntityView(pos, dim, skip, fn)
}

func (s *gatedStore) LoadBlockEntity(chunkPos mcdb.ChunkPos, dim mcdb.Dimension, pos cube.Pos) (map[string]any, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.DB.LoadBlockEntity(chunkPos, dim, pos)
}

func (s *gatedStore) LoadPlayer(ids mcdb.PlayerIDs) (map[string]any, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.DB.LoadPlayer(ids)
}

func (s *gatedStore) Flush() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.DB.Flush()
}

// gemBoxes makes gemBox block entities.
type gemBoxes struct{}

// Load returns the saved box.
func (gemBoxes) Load(_ cube.Pos, saved map[string]any) (BlockEntity, bool) {
	return &gemBox{n: gemsIn(saved)}, true
}

// New makes none.
func (gemBoxes) New(uint32) BlockEntity { return nil }

// gemBox is a chest with n diamonds in its first slot.
type gemBox struct{ n int }

// SaveData returns the chest as it is saved.
func (b *gemBox) SaveData(pos cube.Pos) map[string]any {
	items := []any{}
	if b.n > 0 {
		items = append(items, map[string]any{"Slot": uint8(0), "Name": "minecraft:diamond", "Count": uint8(b.n)})
	}
	return map[string]any{"id": "Chest", "x": int32(pos[0]), "y": int32(pos[1]), "z": int32(pos[2]), "Items": items}
}

// NetworkData returns the same.
func (b *gemBox) NetworkData(pos cube.Pos) map[string]any { return b.SaveData(pos) }

func gemsIn(saved map[string]any) int {
	n := 0
	items, _ := saved["Items"].([]any)
	for _, it := range items {
		m, _ := it.(map[string]any)
		c, _ := m["Count"].(uint8)
		n += int(c)
	}
	return n
}

// gemPlace is where one of the test's chests is.
type gemPlace struct {
	dim int // 0 the overworld, 1 the End
	pos cube.Pos
}

func (p gemPlace) chunk() mcdb.ChunkPos {
	return mcdb.ChunkPos{int32(p.pos[0] >> 4), int32(p.pos[2] >> 4)}
}

// gemPlaces are the chests: the first two are the halves of one over a chunk border.
var gemPlaces = []gemPlace{{0, cube.Pos{15, 5, 3}}, {0, cube.Pos{16, 5, 3}}, {0, cube.Pos{20, 5, 40}}, {1, cube.Pos{100, 60, 100}}}

const (
	gemPlayers = 3
	// gemsEach is how many diamonds each player starts with.
	gemsEach = 20
)

// gemWorld is a world of two dimensions where players move diamonds in and out of chests, and
// what each of them should have.
type gemWorld struct {
	t     *testing.T
	reg   *registry.Registry
	dir   string
	store *gatedStore
	saves *PlayerSaves
	dims  [2]*Dimension
	// chests and players are the diamonds in each.
	chests  []int
	players [gemPlayers]int
}

func newGemWorld(t *testing.T) *gemWorld {
	w := &gemWorld{t: t, reg: vanillaRegistry(t), dir: t.TempDir(), chests: make([]int, len(gemPlaces))}
	w.open()
	for i := range w.players {
		w.players[i] = gemsEach
		w.savePlayer(i)
	}
	return w
}

func (w *gemWorld) open() {
	w.t.Helper()
	w.store = &gatedStore{DB: w.openFiles(w.dir)}
	w.saves = NewPlayerSaves(w.store, nil)
	for i, dim := range []mcdb.Dimension{mcdb.Overworld, mcdb.End} {
		conf := DefaultConfig()
		conf.Dim, conf.Store, conf.Blocks, conf.Biomes, conf.PlayerSaves, conf.SaveDelayTicks = dim, w.store, w.reg.Blocks, w.reg.Biomes, w.saves, -1
		d, err := New(conf)
		if err != nil {
			w.t.Fatal(err)
		}
		d.SetBlockEntities(gemBoxes{})
		w.dims[i] = d
	}
}

func (w *gemWorld) openFiles(dir string) *hxdb.DB {
	w.t.Helper()
	db, err := hxdb.Config{Blocks: w.reg.Blocks, FlushInterval: -1}.Open(dir)
	if err != nil {
		w.t.Fatal(err)
	}
	return db
}

// close closes everything in the server's order and returns the dimensions' and the player
// saves' errors.
func (w *gemWorld) close() error {
	w.t.Helper()
	err := errors.Join(w.dims[0].Close(), w.dims[1].Close(), w.saves.Close())
	if dbErr := w.store.Close(); dbErr != nil {
		w.t.Fatal(dbErr)
	}
	return err
}

func gemPlayer(i int) mcdb.PlayerIDs {
	return mcdb.PlayerIDs{MsaID: string(rune('a' + i)), SelfSignedID: "self " + string(rune('a'+i))}
}

func (w *gemWorld) playerData(i int) map[string]any {
	return map[string]any{"diamonds": int32(w.players[i])}
}

// savePlayer saves the player alone, as the auto-save and leaving do.
func (w *gemWorld) savePlayer(i int) {
	w.t.Helper()
	if err := w.saves.StorePlayer(gemPlayer(i), w.playerData(i)); err != nil {
		w.t.Error(err)
	}
}

// move puts n diamonds of the player in the chest at place, or takes them out if n is negative,
// as far as there are any.
func (w *gemWorld) move(r *Region, player, place, n int) {
	n = max(min(n, w.players[player], 60-w.chests[place]), -w.chests[place])
	w.players[player] -= n
	w.chests[place] += n
	r.SetBlockEntity(gemPlaces[place].pos, &gemBox{n: w.chests[place]})
}

// link saves the player with the chests at places, at the end of a tick's moves.
func (w *gemWorld) link(r *Region, player int, places ...int) {
	var saves []*chunkSave
	for _, p := range places {
		c := r.chunks[gemPlaces[p].chunk()]
		if c == nil {
			w.t.Error("the region does not hold the chest")
			return
		}
		if !slices.ContainsFunc(saves, func(s *chunkSave) bool { return s.c == c }) {
			saves = append(saves, r.snapshot(c, false))
		}
	}
	r.storeSaves(saves, []mcdb.LinkedPlayer{{IDs: gemPlayer(player), Data: w.playerData(player)}}, nil)
}

// trade has a player move diamonds in and out of the chests at places, all of one dimension.
func (w *gemWorld) trade(player int, n int, places ...int) {
	w.t.Helper()
	p := gemPlaces[places[0]]
	if len(places) > 1 {
		// RunAt holds only its own chunk.
		defer w.dims[p.dim].KeepLoaded(Radius(16, 3, 1), true).Release()
		for _, place := range places {
			runAt(w.t, w.dims[p.dim], gemPlaces[place].chunk(), func(*Region) {})
		}
	}
	runAt(w.t, w.dims[p.dim], p.chunk(), func(r *Region) {
		for _, place := range places {
			w.move(r, player, place, n)
		}
		w.link(r, player, places...)
	})
}

// check compares what the running server gives for every player and chest with what they have.
func (w *gemWorld) check(when string) {
	w.t.Helper()
	for i, want := range w.players {
		data, ok, err := w.saves.LoadPlayer(gemPlayer(i))
		if err != nil || !ok || data["diamonds"] != int32(want) {
			w.t.Errorf("%s: player %d loads %v, %v, %v, want %d diamonds", when, i, data, ok, err, want)
		}
	}
	for i, p := range gemPlaces {
		runAt(w.t, w.dims[p.dim], p.chunk(), func(r *Region) {
			be, _ := r.BlockEntity(p.pos)
			if b, _ := be.(*gemBox); w.chests[i] > 0 && (b == nil || b.n != w.chests[i]) {
				w.t.Errorf("%s: chest %d holds %+v, want %d diamonds", when, i, be, w.chests[i])
			}
		})
	}
}

// copyFiles copies the world's files as they are now, as a crash would leave them.
func copyFiles(t *testing.T, store *gatedStore, from string) string {
	t.Helper()
	dir := t.TempDir()
	store.mu.Lock()
	err := filepath.WalkDir(from, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.Name() == ".lock" {
			return err
		}
		to := filepath.Join(dir, strings.TrimPrefix(path, from))
		if e.IsDir() {
			return os.MkdirAll(to, 0o750)
		}
		b, err := os.ReadFile(path) //nolint:gosec // the test's own files
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o600)
	})
	store.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// onDisk opens a copy of the files as they are now, as after a crash, and returns the diamonds
// in each chest and on each player.
func (w *gemWorld) onDisk() (chests []int, players [gemPlayers]int) {
	w.t.Helper()
	dir := copyFiles(w.t, w.store, w.dir)
	db := w.openFiles(dir)
	defer func() { _ = db.Close() }()
	chests = make([]int, len(gemPlaces))
	for i, p := range gemPlaces {
		col, err := db.LoadColumn(p.chunk(), []mcdb.Dimension{mcdb.Overworld, mcdb.End}[p.dim])
		if errors.Is(err, mcdb.ErrNotFound) {
			continue
		}
		if err != nil {
			w.t.Fatal(err)
		}
		for _, be := range col.BlockEntities {
			if be.Pos == p.pos {
				chests[i] = gemsIn(be.Data)
			}
		}
	}
	for i := range players {
		data, _, err := db.LoadPlayer(gemPlayer(i))
		if err != nil {
			w.t.Fatal(err)
		}
		n, _ := data["diamonds"].(int32)
		players[i] = int(n)
	}
	return chests, players
}

// checkCrash fails the test unless a crash now would leave every diamond once.
func (w *gemWorld) checkCrash(when string) {
	w.t.Helper()
	chests, players := w.onDisk()
	n := 0
	for _, c := range chests {
		n += c
	}
	for _, p := range players {
		n += p
	}
	if n != gemPlayers*gemsEach {
		w.t.Errorf("%s: a crash leaves %d diamonds of %d: chests %v, players %v; the server has %v and %v", when, n, gemPlayers*gemsEach, chests, players, w.chests, w.players)
	}
}

// checkClosed fails the test unless the closed world's files hold what everybody had.
func (w *gemWorld) checkClosed() {
	w.t.Helper()
	chests, players := w.onDisk()
	for i, want := range w.chests {
		if chests[i] != want {
			w.t.Errorf("closed: chest %d holds %d diamonds, want %d", i, chests[i], want)
		}
	}
	if players != w.players {
		w.t.Errorf("closed: the players have %v diamonds, want %v", players, w.players)
	}
}

// TestPlayerSavesNeverSplit has players trade with chests in several chunks and two dimensions
// while the disk refuses this and that. At any moment a crash must leave every diamond exactly
// once, the server must give everybody their newest data, and closing must save all of it.
func TestPlayerSavesNeverSplit(t *testing.T) {
	w := newGemWorld(t)
	if err := w.store.Flush(); err != nil {
		t.Fatal(err)
	}
	seed := rand.Uint64()
	rng := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // a test
	t.Logf("seed %d", seed)
	var holds []*Ticket
	for step := range 100 {
		switch rng.IntN(6) {
		case 0:
			w.store.all(gateOpen)
		case 1:
			w.store.column.Store(rng.Int32N(gateModes))
			w.store.player.Store(rng.Int32N(gateModes))
			w.store.linked.Store(rng.Int32N(gateModes))
		}
		switch p, n := rng.IntN(gemPlayers), rng.IntN(31)-15; rng.IntN(8) {
		case 0, 1:
			w.trade(p, n, 0, 1)
		case 2, 3, 4:
			w.trade(p, n, rng.IntN(len(gemPlaces)))
		case 5:
			w.savePlayer(p)
		case 6:
			_ = w.saves.Flush()
		case 7:
			if len(holds) > 0 {
				holds[0].Release()
				holds = holds[1:]
			} else {
				holds = append(holds, w.dims[0].KeepLoaded(Radius(16, 3, 1), true))
			}
		}
		if rng.IntN(3) == 0 {
			_ = w.store.Flush()
		}
		if step%5 == 0 {
			w.checkCrash("while running")
		}
		if step%20 == 0 {
			w.check("while running")
		}
	}
	w.store.all(gateOpen)
	w.check("the disk works again")
	if err := w.close(); err != nil {
		t.Error(err)
	}
	if n := len(w.saves.players) + len(w.saves.chunks); n > 0 {
		t.Errorf("%d players and chunks are still kept", n)
	}
	w.checkClosed()
	w.open()
	w.check("opened again")
	if err := w.close(); err != nil {
		t.Error(err)
	}
}

// TestPlayerLeavesWhileRefused saves a leaving player while the disk refuses it: joining again
// finds the newest data, which reaches the disk once it works, at the latest as the server closes.
func TestPlayerLeavesWhileRefused(t *testing.T) {
	w := newGemWorld(t)
	w.trade(0, 5, 0)
	waitFor(t, "the first save", func() bool { c, p := w.onDisk(); return c[0] == 5 && p[0] == gemsEach-5 })
	w.store.all(gateRefuses)
	// Into both halves over the border, then into another dimension, then gone.
	w.trade(0, 3, 0, 1)
	w.trade(0, 4, 3)
	w.savePlayer(0)
	// This one touched no chest.
	w.savePlayer(1)
	w.check("refused")
	if w.saves.Flush() == nil {
		t.Error("Flush gave no error while the disk refuses")
	}
	w.checkCrash("refused")
	if _, p := w.onDisk(); p[0] != gemsEach-5 {
		t.Errorf("player 0 has %d diamonds on the refusing disk, want the older %d", p[0], gemsEach-5)
	}
	for range 200 {
		w.savePlayer(0)
		w.savePlayer(1)
	}
	if p, c := len(w.saves.players), len(w.saves.chunks); p != 2 || c != 3 {
		t.Errorf("%d players and %d chunks are kept, want 2 and 3", p, c)
	}
	w.store.all(gateOpen)
	if err := w.close(); err != nil {
		t.Error(err)
	}
	w.checkClosed()
}

// TestTiedPlayerNotStoredAlone has the store refuse only chunks and players together: the
// player's own save must not get there ahead of the chest.
func TestTiedPlayerNotStoredAlone(t *testing.T) {
	w := newGemWorld(t)
	w.trade(0, 10, 0)
	waitFor(t, "the first save", func() bool { c, _ := w.onDisk(); return c[0] == 10 })
	w.store.linked.Store(gateRefuses)
	w.trade(0, -10, 0)
	w.savePlayer(0)
	if err := w.store.Flush(); err != nil {
		t.Fatal(err)
	}
	w.checkCrash("saved alone")
	w.check("saved alone")
	w.store.all(gateOpen)
	if err := w.close(); err != nil {
		t.Error(err)
	}
	w.checkClosed()
}

// TestCloseWhileRefused closes a server whose disk refuses everything to the end: that is an
// error, what is on disk stays whole, and nothing is stored once the store may be closed.
func TestCloseWhileRefused(t *testing.T) {
	w := newGemWorld(t)
	w.trade(0, 9, 0, 1)
	waitFor(t, "the first save", func() bool { c, _ := w.onDisk(); return c[0] == 9 && c[1] == 9 })
	w.store.all(gateRefuses)
	w.trade(0, -9, 0)
	w.trade(1, 6, 1)
	w.trade(1, 6, 3)
	if w.close() == nil {
		t.Error("closing gave no error")
	}
	w.checkCrash("closed")
	stores := w.store.stores.Load()
	w.saves.retry()
	if w.saves.StorePlayer(gemPlayer(2), w.playerData(2)) == nil {
		t.Error("a refused store after Close gave no error")
	}
	if n := w.store.stores.Load() - stores; n != 1 {
		t.Errorf("the store was asked %d times after Close, want only the direct one", n)
	}
}

// heldGenerator makes chunks of air, and holds up the one asked for once next is set: began closes
// when a worker makes it, which ends once goOn closes.
type heldGenerator struct {
	next atomic.Pointer[lateWrite]
}

func (g *heldGenerator) Generate(mcdb.ChunkPos, *chunk.Chunk) error {
	if l := g.next.Swap(nil); l != nil {
		close(l.began)
		<-l.goOn
	}
	return nil
}

// TestMadeChunkNotStoredOverSave has a worker make a chunk only to show it, as the store does not have it, while a
// region that has it loaded saves it with the chest beside it and a player: the chunk as made must not
// go over that save.
func TestMadeChunkNotStoredOverSave(t *testing.T) {
	w := newGemWorld(t)
	d, gen, l := w.dims[0], &heldGenerator{}, &lateWrite{began: make(chan struct{}), goOn: make(chan struct{})}
	d.conf.Generator = gen
	w.store.column.Store(gateRefuses) // the region has the chunk before the store does
	hold := d.KeepLoaded(Radius(16, 3, 1), true)
	defer hold.Release()
	for _, p := range []int{0, 1} {
		runAt(t, d, gemPlaces[p].chunk(), func(*Region) {})
	}
	gen.next.Store(l)
	pos, shown := gemPlaces[0].chunk(), make(chan struct{})
	d.pool.do(pos, prioView, func() {
		defer close(shown)
		d.loadView(pos)
	})
	<-l.began
	w.store.column.Store(gateOpen)
	w.trade(0, 7, 0, 1)
	inStore := func() int {
		col, err := w.store.DB.LoadColumn(pos, mcdb.Overworld)
		if err != nil || len(col.BlockEntities) == 0 {
			return 0
		}
		return gemsIn(col.BlockEntities[0].Data)
	}
	waitFor(t, "the trade in the store", func() bool { return inStore() == 7 })
	close(l.goOn)
	<-shown
	if n := inStore(); n != 7 {
		t.Errorf("the store has %d of the chest's 7 diamonds", n)
	}
	w.store.all(gateOpen)
	if err := w.close(); err != nil {
		t.Error(err)
	}
}

// TestOlderSaveNotStoredOverRefusedOne has the store take a chunk's save and answer an error all the
// same, and a worker come with an older save of the chunk only then: it must not go over the newer.
func TestOlderSaveNotStoredOverRefusedOne(t *testing.T) {
	const gems = 7
	w := newGemWorld(t)
	d, at := w.dims[0], gemPlaces[0]
	defer d.KeepLoaded(Radius(16, 3, 1), true).Release()
	// All in one turn of the region, which would save the chunk again meanwhile.
	runAt(t, d, at.chunk(), func(r *Region) {
		c, chest := r.chunks[at.chunk()], &gemBox{}
		r.SetBlockEntity(at.pos, chest)
		older := r.snapshot(c, false)
		chest.n = gems
		c.itemsMoved = true
		newer := r.snapshot(c, false)
		w.store.all(gateLies)
		d.storeChunk(newer)
		w.store.all(gateOpen)
		d.storeChunk(older)
		col, err := w.store.DB.LoadColumn(at.chunk(), mcdb.Overworld)
		if err != nil {
			t.Error(err)
			return
		}
		if n := gemsIn(col.BlockEntities[0].Data); n != gems {
			t.Errorf("the store has %d of the chest's %d diamonds", n, gems)
		}
	})
	if err := w.close(); err != nil {
		t.Error(err)
	}
}
