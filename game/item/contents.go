package item

import (
	"maps"
	"sync/atomic"

	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/hx"
	"github.com/helix-bedrock/world/nbtkey"
)

// A box of full books is about a megabyte of items held inside one item. Kept in the item,
// every dropped box, every box in a player's inventory and every save of either holds that
// megabyte: a few thousand boxes on the ground took gigabytes and every autosave wrote them
// all again. Big contents therefore move into the world's item contents records (hx.ItemsFile,
// keyed by their SHA-256, so equal contents are stored once) and the item keeps a reference:
// Helix's own rule, beyond BDS, which keeps them in the item. Nothing needs them while the
// item only lies, moves or is shown: the client is shown them without book pages, kept with
// the reference. They are read back only when they are taken out (a box placed).
//
// A book's pages go the same way (a full book is about 38 KB of text, a crafted one up to
// 1.6 MB): the tag keeps a holder under "pages", saved as hx.PagesRefTag. They are read back
// only where the pages are used: the book sent to its holder's own slots (where the client
// reads it), edited, or shown on a lectern.

// OffloadBytes is the size of contents at which they move to their own record: below
// it a reference and a record cost more than they save.
const OffloadBytes = 16 << 10

// Store stores the items held inside items (a shulker box item's contents) on their
// own, keyed by the SHA-256 of their bytes (the world's hxdb.DB). Both run on any goroutine.
type Store interface {
	// StoreItems stores records at once, in their own commit; sums[i] is list[i]'s SHA-256.
	StoreItems(list [][]byte, sums [][32]byte) error
	// LoadItems reads a record into dst[:0].
	LoadItems(sum [32]byte, dst []byte) ([]byte, error)
}

// Contents is a big list of items held inside an item, kept under its tag's "Items" in
// place of the list. Copies of the tag share it; it is never changed but for moving its
// bytes to disk: once stored, raw is dropped and sum names the record. Its fields are read
// from any goroutine.
type Contents struct {
	// size is the list's size in bytes, shown the list as a client is shown it.
	Size  int
	shown nbt.Raw
	// raw is the list while it is in memory, nil once stored.
	raw atomic.Pointer[nbt.Raw]
	// stored is set, after sum, once the record is committed.
	stored atomic.Bool
	sum    [32]byte
	// queued is set once the holder is handed to the writer.
	queued atomic.Bool
	// pages is set for a book's pages, saved under hx.PagesRefTag; else they are items.
	pages bool
	// from is the writer that stored the list, which reads it back.
	from atomic.Pointer[Writer]
}

// OnDisk reports whether the contents are in their record, no longer in memory only.
func (h *Contents) OnDisk() bool { return h.stored.Load() }

// Record is the name of the contents' record, their SHA-256; zero until they are stored.
func (h *Contents) Record() [32]byte {
	if !h.stored.Load() {
		return [32]byte{}
	}
	return h.sum
}

// newContents is a holder of raw, a list, when it is big enough to go to disk, else nil.
func newContents(raw nbt.Raw) *Contents {
	if raw.Len() < OffloadBytes || !raw.IsList() {
		return nil
	}
	shown, err := shownRaw(raw)
	if err != nil {
		return nil
	}
	h := &Contents{Size: raw.Len(), shown: shown}
	h.raw.Store(&raw)
	return h
}

// newPages is a holder of a book's pages, when big enough, else nil.
func newPages(pages []any) *Contents {
	raw, err := nbt.MarshalRaw(pages, nbt.LittleEndian)
	if err != nil || raw.Len() < OffloadBytes || !raw.IsList() {
		return nil
	}
	h := &Contents{Size: raw.Len(), pages: true}
	h.raw.Store(&raw)
	return h
}

// shownRaw is a list without book pages, as a client is shown it, packed.
func shownRaw(raw nbt.Raw) (nbt.Raw, error) {
	v, err := raw.ValueWithout(isPagesTag)
	if err != nil {
		return nbt.Raw{}, err
	}
	return nbt.MarshalRaw(v, nbt.LittleEndian)
}

// ContentsFromRef is a stored holder from a saved reference, or nil if m is not one.
func ContentsFromRef(m map[string]any) *Contents {
	sum, size, shown, ok := hx.ItemsRef(m)
	if !ok {
		return nil
	}
	h := &Contents{Size: int(size), sum: sum}
	if shown != nil {
		if r, err := nbt.MarshalRaw(shown, nbt.LittleEndian); err == nil {
			h.shown = r
		}
	}
	h.stored.Store(true)
	return h
}

// Saved is the tag entry the holder saves as: the reference once stored, else the list.
func (h *Contents) Saved() (string, any) {
	if h.stored.Load() && h.pages {
		return hx.PagesRefTag, hx.NewItemsRef(h.sum, int32(min(h.Size, 1<<31-1)), nil) //nolint:gosec // capped
	}
	if h.stored.Load() {
		var shown any
		if !h.shown.IsZero() {
			shown = h.shown
		}
		return hx.ItemsRefTag, hx.NewItemsRef(h.sum, int32(min(h.Size, 1<<31-1)), shown) //nolint:gosec // capped
	}
	if r := h.raw.Load(); r != nil {
		return h.listTag(), *r
	}
	return "", nil
}

// listTag is the tag the holder stands in for.
func (h *Contents) listTag() string {
	if h.pages {
		return nbtkey.Pages
	}
	return nbtkey.Items
}

// list is the held items, read from disk if they are there. Without a store, or on a read
// error, it reports false.
func (h *Contents) list(store Store) (nbt.Raw, bool) {
	if r := h.raw.Load(); r != nil {
		return *r, true
	}
	if !h.stored.Load() {
		return nbt.Raw{}, false
	}
	if store == nil {
		if w := h.from.Load(); w != nil {
			store = w.store
		}
	}
	if store == nil {
		return nbt.Raw{}, false
	}
	b, err := store.LoadItems(h.sum, nil)
	if err != nil {
		return nbt.Raw{}, false
	}
	return nbt.RawList(b, nbt.LittleEndian), true
}

// ContentsIn is the holder of items a tag keeps, or nil.
func ContentsIn(tag map[string]any) *Contents {
	h, _ := tag[nbtkey.Items].(*Contents)
	return h
}

// PagesIn is the holder of book pages a tag keeps, or nil.
func PagesIn(tag map[string]any) *Contents {
	h, _ := tag[nbtkey.Pages].(*Contents)
	return h
}

// sameContents reports whether two holders hold the same list: one holder, or both stored
// under one sum.
func sameContents(a, b *Contents) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || !a.stored.Load() || !b.stored.Load() {
		return false
	}
	return a.sum == b.sum && a.pages == b.pages
}

// Pages is a book's pages as a list, read from disk when they are there; a tag without a
// holder gives its pages as they are. ok is false when stored pages cannot be read.
func Pages(tag map[string]any) (any, bool) {
	h := PagesIn(tag)
	if h == nil {
		return tag[nbtkey.Pages], true
	}
	r, ok := h.list(nil)
	if !ok {
		return nil, false
	}
	v, err := r.Value()
	if err != nil {
		return nil, false
	}
	return v, true
}

// WithPages is tag with its stored pages read back as a list: a copy when it had a holder,
// else tag itself. Pages that cannot be read are left out.
func WithPages(tag map[string]any) map[string]any {
	if PagesIn(tag) == nil {
		return tag
	}
	tag = maps.Clone(tag)
	if v, ok := Pages(tag); ok {
		tag[nbtkey.Pages] = v
	} else {
		delete(tag, nbtkey.Pages)
	}
	return tag
}

// Items inside an item (a shulker box item's "Items") are kept as one nbt.Raw, in the disk
// encoding, from the moment the item is read: Helix's own rule, for memory. A box of full books
// is about a megabyte of text; as maps and strings it takes half as much again and gives the
// collector millions of pointers to scan, and every chunk save encoded it again. As a Raw it is
// one pointer-free byte slice about its size on disk, a save copies its bytes, and copies of
// the tag share it (it is never changed). What reads the items decodes it (Compounds); the
// client gets it decoded without book pages (ShownItems).

// packItems is the tag with its item list turned into a Raw, or a holder when it is big,
// and a saved reference to stored items turned into a holder. The tag is
// returned as it was when it has neither. A book's pages are kept the same way when big
// (packPages). The tag passed is not changed.
func packItems(tag map[string]any) map[string]any {
	return packPages(packContents(tag))
}

// packPages is the tag with big book pages, or a saved reference to stored pages, turned
// into a holder. The tag passed is not changed.
func packPages(tag map[string]any) map[string]any {
	if ref, ok := tag[hx.PagesRefTag].(map[string]any); ok {
		h := ContentsFromRef(ref)
		if h == nil {
			return tag
		}
		h.pages = true
		tag = maps.Clone(tag)
		delete(tag, hx.PagesRefTag)
		tag[nbtkey.Pages] = h
		return tag
	}
	list, ok := tag[nbtkey.Pages].([]any)
	if !ok {
		return tag
	}
	h := newPages(list)
	if h == nil {
		return tag
	}
	tag = maps.Clone(tag)
	tag[nbtkey.Pages] = h
	return tag
}

// packContents is packItems for a box's items.
func packContents(tag map[string]any) map[string]any {
	if ref, ok := tag[hx.ItemsRefTag].(map[string]any); ok {
		h := ContentsFromRef(ref)
		if h == nil {
			return tag
		}
		tag = maps.Clone(tag)
		delete(tag, hx.ItemsRefTag)
		tag[nbtkey.Items] = h
		return tag
	}
	list, ok := tag[nbtkey.Items].([]any)
	if !ok {
		return tag
	}
	tag = maps.Clone(tag)
	tag[nbtkey.Items] = PackItems(list)
	return tag
}

// PackItems is a list of saved items as an item's tag keeps it: a holder when big, else a
// Raw, or the list itself if it cannot be encoded.
func PackItems(list []any) any {
	raw, err := nbt.MarshalRaw(list, nbt.LittleEndian)
	if err != nil {
		return list
	}
	if h := newContents(raw); h != nil {
		return h
	}
	return raw
}

// Unpacked is v decoded when it is a Raw, else v.
func Unpacked(v any) any {
	if h, ok := v.(*Contents); ok {
		r, inMemory := h.list(nil)
		if !inMemory {
			return nil
		}
		v = r
	}
	if r, ok := v.(nbt.Raw); ok {
		out, err := r.Value()
		if err != nil {
			return nil
		}
		return out
	}
	return v
}
