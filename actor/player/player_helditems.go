package player

import (
	"crypto/sha256"
	"log/slog"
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

// heldOffloadBytes is the size of contents at which they move to their own record: below
// it a reference and a record cost more than they save.
const heldOffloadBytes = 16 << 10

// ItemContents stores the items held inside items (a shulker box item's contents) on their
// own, keyed by the SHA-256 of their bytes (the world's hxdb.DB). Both run on any goroutine.
type ItemContents interface {
	// StoreItems stores records at once, in their own commit; sums[i] is list[i]'s SHA-256.
	StoreItems(list [][]byte, sums [][32]byte) error
	// LoadItems reads a record into dst[:0].
	LoadItems(sum [32]byte, dst []byte) ([]byte, error)
}

// heldItems is a big list of items held inside an item, kept under its tag's "Items" in
// place of the list. Copies of the tag share it; it is never changed but for moving its
// bytes to disk: once stored, raw is dropped and sum names the record. Its fields are read
// from any goroutine.
type heldItems struct {
	// size is the list's size in bytes, shown the list as a client is shown it.
	size  int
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
	from atomic.Pointer[heldWriter]
}

// newHeld is a holder of raw, a list, when it is big enough to go to disk, else nil.
func newHeld(raw nbt.Raw) *heldItems {
	if raw.Len() < heldOffloadBytes || !raw.IsList() {
		return nil
	}
	shown, err := shownRaw(raw)
	if err != nil {
		return nil
	}
	h := &heldItems{size: raw.Len(), shown: shown}
	h.raw.Store(&raw)
	return h
}

// newHeldPages is a holder of a book's pages, when big enough, else nil.
func newHeldPages(pages []any) *heldItems {
	raw, err := nbt.MarshalRaw(pages, nbt.LittleEndian)
	if err != nil || raw.Len() < heldOffloadBytes || !raw.IsList() {
		return nil
	}
	h := &heldItems{size: raw.Len(), pages: true}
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

// heldFromRef is a stored holder from a saved reference, or nil if m is not one.
func heldFromRef(m map[string]any) *heldItems {
	sum, size, shown, ok := hx.ItemsRef(m)
	if !ok {
		return nil
	}
	h := &heldItems{size: int(size), sum: sum}
	if shown != nil {
		if r, err := nbt.MarshalRaw(shown, nbt.LittleEndian); err == nil {
			h.shown = r
		}
	}
	h.stored.Store(true)
	return h
}

// saved is the tag entry the holder saves as: the reference once stored, else the list.
func (h *heldItems) saved() (string, any) {
	if h.stored.Load() && h.pages {
		return hx.PagesRefTag, hx.NewItemsRef(h.sum, int32(min(h.size, 1<<31-1)), nil) //nolint:gosec // capped
	}
	if h.stored.Load() {
		var shown any
		if !h.shown.IsZero() {
			shown = h.shown
		}
		return hx.ItemsRefTag, hx.NewItemsRef(h.sum, int32(min(h.size, 1<<31-1)), shown) //nolint:gosec // capped
	}
	if r := h.raw.Load(); r != nil {
		return h.listTag(), *r
	}
	return "", nil
}

// onDisk reports whether the contents are in their record, no longer in memory only.
func (h *heldItems) onDisk() bool { return h.stored.Load() }

// record is the name of the contents' record, their SHA-256; zero until they are stored.
func (h *heldItems) record() [32]byte {
	if !h.stored.Load() {
		return [32]byte{}
	}
	return h.sum
}

// listTag is the tag the holder stands in for.
func (h *heldItems) listTag() string {
	if h.pages {
		return nbtkey.Pages
	}
	return nbtkey.Items
}

// list is the held items, read from disk if they are there. Without a store, or on a read
// error, it reports false.
func (h *heldItems) list(store ItemContents) (nbt.Raw, bool) {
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

// savedTagOf is tag as saved: every holder in it turned into its list or its reference.
// The tag passed is not changed.
func savedTagOf(tag map[string]any) map[string]any {
	items, pages := tagHolder(tag), pagesHolder(tag)
	if items == nil && pages == nil {
		return tag
	}
	tag = maps.Clone(tag)
	for _, h := range [...]*heldItems{items, pages} {
		if h == nil {
			continue
		}
		delete(tag, h.listTag())
		if key, v := h.saved(); key != "" {
			tag[key] = v
		}
	}
	return tag
}

// tagHolder is the holder of items a tag keeps, or nil.
func tagHolder(tag map[string]any) *heldItems {
	h, _ := tag[nbtkey.Items].(*heldItems)
	return h
}

// pagesHolder is the holder of book pages a tag keeps, or nil.
func pagesHolder(tag map[string]any) *heldItems {
	h, _ := tag[nbtkey.Pages].(*heldItems)
	return h
}

// sameHeld reports whether two holders hold the same list: one holder, or both stored
// under one sum.
func sameHeld(a, b *heldItems) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || !a.stored.Load() || !b.stored.Load() {
		return false
	}
	return a.sum == b.sum && a.pages == b.pages
}

// pagesOf is a book's pages as a list, read from disk when they are there; a tag without a
// holder gives its pages as they are. ok is false when stored pages cannot be read.
func pagesOf(tag map[string]any) (any, bool) {
	h := pagesHolder(tag)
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

// withPages is tag with its stored pages read back as a list: a copy when it had a holder,
// else tag itself. Pages that cannot be read are left out.
func withPages(tag map[string]any) map[string]any {
	if pagesHolder(tag) == nil {
		return tag
	}
	tag = maps.Clone(tag)
	if v, ok := pagesOf(tag); ok {
		tag[nbtkey.Pages] = v
	} else {
		delete(tag, nbtkey.Pages)
	}
	return tag
}

// heldWriter moves held items to disk on its own goroutine, in batches.
type heldWriter struct {
	store ItemContents
	queue chan *heldItems
	done  chan struct{}
	// log gets the errors of the store.
	log *slog.Logger
}

// heldQueue is how many holders may wait to be written; more stay in memory.
const heldQueue = 1 << 14

// heldBatchBytes is about how much one commit of item contents writes.
const heldBatchBytes = 32 << 20

// newHeldWriter starts writing held items to store.
func newHeldWriter(store ItemContents, log *slog.Logger) *heldWriter {
	w := &heldWriter{store: store, queue: make(chan *heldItems, heldQueue), done: make(chan struct{}), log: log}
	go w.run()
	return w
}

// stop stops the writer; holders not written keep their items in memory and save them in
// place. A nil writer has nothing to stop.
func (w *heldWriter) stop() {
	if w == nil {
		return
	}
	close(w.queue)
	<-w.done
}

// list is the items a holder holds, read from the writer's store if they are there. A nil
// writer has no store; ok is false when they cannot be read.
func (w *heldWriter) list(h *heldItems) (items nbt.Raw, ok bool) {
	if w == nil {
		return h.list(nil)
	}
	return h.list(w.store)
}

// offloadStack hands every big holder in the stack's tag to the writer; a nil writer takes
// none. Runs: anywhere.
func (w *heldWriter) offloadStack(st ItemStack) {
	if w == nil {
		return
	}
	for _, h := range [...]*heldItems{tagHolder(st.Tag), pagesHolder(st.Tag)} {
		w.offload(h)
	}
}

// offload hands the holder to the writer, unless it is stored or queued; a stored one read
// from a reference is given the writer to read it back with.
func (w *heldWriter) offload(h *heldItems) {
	if h == nil {
		return
	}
	if h.stored.Load() {
		if h.from.Load() == nil {
			h.from.CompareAndSwap(nil, w)
		}
		return
	}
	if !h.queued.CompareAndSwap(false, true) {
		return
	}
	select {
	case w.queue <- h:
	default:
		h.queued.Store(false)
	}
}

// run writes holders as they come, a batch at a time.
func (w *heldWriter) run() {
	defer close(w.done)
	var batch []*heldItems
	for h := range w.queue {
		batch = append(batch[:0], h)
		size := h.size
	fill:
		for size < heldBatchBytes {
			select {
			case more, ok := <-w.queue:
				if !ok {
					break fill
				}
				batch = append(batch, more)
				size += more.size
			default:
				break fill
			}
		}
		w.write(batch)
	}
}

// write commits a batch and drops the items of those written.
func (w *heldWriter) write(batch []*heldItems) {
	list := make([][]byte, 0, len(batch))
	sums := make([][32]byte, 0, len(batch))
	kept := batch[:0]
	for _, h := range batch {
		r := h.raw.Load()
		if r == nil {
			continue
		}
		b := r.Bytes()
		h.sum = sha256.Sum256(b)
		list, sums = append(list, b), append(sums, h.sum)
		kept = append(kept, h)
	}
	if err := w.store.StoreItems(list, sums); err != nil {
		w.log.Error("store item contents", "err", err)
		for _, h := range kept {
			h.queued.Store(false)
		}
		return
	}
	for _, h := range kept {
		h.from.Store(w)
		h.stored.Store(true)
		h.raw.Store(nil)
	}
}
