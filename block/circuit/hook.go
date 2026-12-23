package circuit

import "sync/atomic"

// hook is a function the engine gives the circuits. It may be replaced while regions tick.
type hook[F any] struct{ p atomic.Pointer[F] }

// set replaces the function.
func (h *hook[F]) set(fn F) { h.p.Store(&fn) }

// get is the function, the zero F when none was set.
func (h *hook[F]) get() (fn F) {
	if p := h.p.Load(); p != nil {
		fn = *p
	}
	return fn
}
