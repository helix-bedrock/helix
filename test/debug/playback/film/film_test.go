package film_test

import (
	"bytes"
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/debug/playback/film"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// low and height are those of the only dimension there is here.
const low, height = -64, 16

// limits are more than any film here has.
func limits() film.Limits {
	return film.Limits{Bytes: 1 << 20, Side: 2, Heights: func(d int32) (int32, int32, bool) { return low, height, d == 0 }}
}

// made is a film with one of everything, its first tick changed by change.
func made(t *testing.T, change func(f *film.Film, fr *film.Frame)) []byte {
	t.Helper()
	f := &film.Film{
		Area:    film.AreaRound(0, mcdb.ChunkPos{-5, 3}, 1, low, height),
		Palette: []map[string]any{{nbtkey.BlockName: blockname.Air}, {nbtkey.BlockName: blockname.Stone}},
	}
	start := &film.Frame{Entities: []film.Entity{{ID: -9, At: []float32{-79.5, 1e9, 49}, Turned: []float32{0, 0, 90}, Meta: []film.Meta{
		film.MetaOf(0, int64(1)<<40), film.MetaOf(4, "name"), film.MetaOf(48, protocol.BlockPos{1, -2, 3}), film.MetaOf(56, mgl32.Vec3{0, 0.5, 1}),
	}}}}
	next := &film.Frame{Gone: []int64{-9}}
	next.AddSet(film.Set{X: -80, Y: -60, Z: 48, Layer: 1, Block: 1})
	if err := f.SetEnd(&film.Frame{}); err != nil {
		t.Fatal(err)
	}
	change(f, next)
	for _, pos := range f.Area.Chunks() {
		if err := f.AddChunk(&film.Chunk{X: pos[0], Z: pos[1], Runs: []int32{7, 1, int32(f.Area.CellCount()) - 7, 0}}); err != nil { //nolint:gosec // small
			t.Fatal(err)
		}
	}
	for _, fr := range []*film.Frame{start, next} {
		if err := f.AddFrame(fr); err != nil {
			t.Fatal(err)
		}
	}
	var b bytes.Buffer
	if err := f.Write(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// same changes nothing.
func same(*film.Film, *film.Frame) {}

// TestFilmComesBack writes a film and reads it.
func TestFilmComesBack(t *testing.T) {
	f, err := film.Read(bytes.NewReader(made(t, same)), limits())
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.Chunk(0)
	if err != nil || f.Ticks() != 1 || c.X != -5 || c.Z != 3 {
		t.Fatalf("chunk %+v, %v", c, err)
	}
	stone := 0
	film.Cells(c.Runs, func(_ int, block int32) { stone += int(block) })
	if stone != 7 {
		t.Errorf("%d stone", stone)
	}
	start, err := f.Frame(0)
	if err != nil {
		t.Fatal(err)
	}
	want := map[uint32]any{0: int64(1) << 40, 4: "name", 48: protocol.BlockPos{1, -2, 3}, 56: mgl32.Vec3{0, 0.5, 1}}
	for _, m := range start.Entities[0].Meta {
		if key, v, err := m.Get(); err != nil || v != want[key] {
			t.Errorf("metadata %d: %v %T, %v", key, v, v, err)
		}
	}
	next, err := f.Frame(1)
	if err != nil {
		t.Fatal(err)
	}
	next.EachSet(func(s film.Set) {
		if s != (film.Set{X: -80, Y: -60, Z: 48, Layer: 1, Block: 1}) {
			t.Errorf("set %+v", s)
		}
	})
	if !reflect.DeepEqual(next.Gone, []int64{-9}) || next.Empty() {
		t.Errorf("came back as %+v", next)
	}
}

// TestBadFilms reads films that cannot be right: each is refused with the reason, and none crashes.
func TestBadFilms(t *testing.T) {
	entity := func(x, yaw float32) film.Entity {
		return film.Entity{At: []float32{x, 0, 49}, Turned: []float32{0, yaw, 0}}
	}
	endless := float32(math.Inf(1)) // the NBT code makes 0 of what is no number
	for name, tc := range map[string]struct {
		change func(f *film.Film, fr *film.Frame)
		want   error
	}{
		"block not in the palette": {func(_ *film.Film, fr *film.Frame) { fr.AddSet(film.Set{X: -80, Y: -60, Z: 48, Block: 2}) }, film.ErrBroken},
		"block outside":            {func(_ *film.Film, fr *film.Frame) { fr.AddSet(film.Set{X: 0, Y: -60, Z: 48}) }, film.ErrBroken},
		"block too high":           {func(_ *film.Film, fr *film.Frame) { fr.AddSet(film.Set{X: -80, Y: low + height, Z: 48}) }, film.ErrBroken},
		"third layer":              {func(_ *film.Film, fr *film.Frame) { fr.AddSet(film.Set{X: -80, Y: -60, Z: 48, Layer: 2}) }, film.ErrBroken},
		"half a set":               {func(_ *film.Film, fr *film.Frame) { fr.Sets = fr.Sets[1:] }, film.ErrBroken},
		"block entity nowhere":     {func(_ *film.Film, fr *film.Frame) { fr.BlockEntities = []map[string]any{{nbtkey.X: int32(-80)}} }, film.ErrBroken},
		"entity outside":           {func(_ *film.Film, fr *film.Frame) { fr.Entities = []film.Entity{entity(5, 0)} }, film.ErrBroken},
		"entity endlessly far":     {func(_ *film.Film, fr *film.Frame) { fr.Entities = []film.Entity{entity(endless, 0)} }, film.ErrBroken},
		"entity turned endlessly":  {func(_ *film.Film, fr *film.Frame) { fr.Entities = []film.Entity{entity(-79, endless)} }, film.ErrBroken},
		"entity without a place":   {func(_ *film.Film, fr *film.Frame) { fr.Entities = []film.Entity{{ID: 1}} }, film.ErrBroken},
		"entity saved outside": {func(_ *film.Film, fr *film.Frame) {
			e := entity(-79, 0)
			e.Saved = map[string]any{nbtkey.Pos: []float32{5, 0, 49}}
			fr.Entities = []film.Entity{e}
		}, film.ErrBroken},
		"metadata of no kind": {func(_ *film.Film, fr *film.Frame) {
			e := entity(-79, 0)
			e.Meta = []film.Meta{film.MetaOf(1, []int32{1, 2})}
			fr.Entities = []film.Entity{e}
		}, film.ErrBroken},
		"no end":            {func(f *film.Film, _ *film.Frame) { f.Last = []byte{1} }, film.ErrBroken},
		"wide":              {func(f *film.Film, _ *film.Frame) { f.Area.Side = 3 }, film.ErrTooLarge},
		"no side":           {func(f *film.Film, _ *film.Frame) { f.Area.Side = 0 }, film.ErrBroken},
		"other height":      {func(f *film.Film, _ *film.Frame) { f.Area.Height++ }, film.ErrBroken},
		"no such dimension": {func(f *film.Film, _ *film.Frame) { f.Area.Dimension = 9 }, film.ErrDimension},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := film.Read(bytes.NewReader(made(t, tc.change)), limits()); !errors.Is(err, tc.want) {
				t.Errorf("%v, not %v", err, tc.want)
			}
		})
	}
}

// TestDamagedFilm reads a film cut short and changed at every byte, and one over each limit.
func TestDamagedFilm(t *testing.T) {
	whole := made(t, same)
	for i := range whole {
		if _, err := film.Read(bytes.NewReader(whole[:i]), limits()); err == nil {
			t.Fatalf("cut at %d of %d it is taken", i, len(whole))
		}
		bad := bytes.Clone(whole)
		bad[i] ^= 0x55
		_, _ = film.Read(bytes.NewReader(bad), limits()) // it may be right by luck, but must not crash
	}
	small := limits()
	small.Bytes = 10
	if _, err := film.Read(bytes.NewReader(whole), small); !errors.Is(err, film.ErrTooLarge) {
		t.Errorf("over the limit: %v", err)
	}
}
