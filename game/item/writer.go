package item

import (
	"crypto/sha256"
	"log/slog"

	"github.com/helix-bedrock/protocol/nbt"
)

// Writer moves held items to disk on its own goroutine, in batches.
type Writer struct {
	store Store
	queue chan *Contents
	done  chan struct{}
	// log gets the errors of the store.
	log *slog.Logger
}

// NewWriter starts writing held items to store.
func NewWriter(store Store, log *slog.Logger) *Writer {
	w := &Writer{store: store, queue: make(chan *Contents, writerQueue), done: make(chan struct{}), log: log}
	go w.run()
	return w
}

// writerQueue is how many holders may wait to be written; more stay in memory.
const writerQueue = 1 << 14

// writerBatchBytes is about how much one commit of item contents writes.
const writerBatchBytes = 32 << 20

// Stop stops the writer; holders not written keep their items in memory and save them in
// place. A nil writer has nothing to stop.
func (w *Writer) Stop() {
	if w == nil {
		return
	}
	close(w.queue)
	<-w.done
}

// List is the items a holder holds, read from the writer's store if they are there. A nil
// writer has no store; ok is false when they cannot be read.
func (w *Writer) List(h *Contents) (items nbt.Raw, ok bool) {
	if w == nil {
		return h.list(nil)
	}
	return h.list(w.store)
}

// OffloadStack hands every big holder in the stack's tag to the writer; a nil writer takes
// none. Runs: anywhere.
func (w *Writer) OffloadStack(st Stack) {
	if w == nil {
		return
	}
	for _, h := range [...]*Contents{ContentsIn(st.Tag), PagesIn(st.Tag)} {
		w.offload(h)
	}
}

// offload hands the holder to the writer, unless it is stored or queued; a stored one read
// from a reference is given the writer to read it back with.
func (w *Writer) offload(h *Contents) {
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
func (w *Writer) run() {
	defer close(w.done)
	var batch []*Contents
	for h := range w.queue {
		batch = append(batch[:0], h)
		size := h.Size
	fill:
		for size < writerBatchBytes {
			select {
			case more, ok := <-w.queue:
				if !ok {
					break fill
				}
				batch = append(batch, more)
				size += more.Size
			default:
				break fill
			}
		}
		w.write(batch)
	}
}

// write commits a batch and drops the items of those written.
func (w *Writer) write(batch []*Contents) {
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
