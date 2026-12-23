package player

import "github.com/helix-bedrock/helix/server/plugin"

// The functions below put one plugin's function over the one it replaced: the plugin's runs
// while it is on, what is below while it is off. A plugin set up later may keep and call the
// result, so it goes on working whichever of them is turned off. There is one per number of
// arguments and results, as calling through reflection would allocate on every call.

// keepFunc reports whether a function needs nothing below it: it was not changed, or one of the
// two is missing.
func keepFunc[F any](fn, below F) bool {
	var none F
	return plugin.SameFunc(fn, below) || plugin.SameFunc(fn, none) || plugin.SameFunc(below, none)
}

func over1[F ~func(A), A any](by *plugin.Owner, fn, below F) F {
	if keepFunc(fn, below) {
		return fn
	}
	return func(a A) {
		if by.Enabled() {
			fn(a)
			return
		}
		below(a)
	}
}

func over2[F ~func(A, B), A, B any](by *plugin.Owner, fn, below F) F {
	if keepFunc(fn, below) {
		return fn
	}
	return func(a A, b B) {
		if by.Enabled() {
			fn(a, b)
			return
		}
		below(a, b)
	}
}

func over3[F ~func(A, B, C), A, B, C any](by *plugin.Owner, fn, below F) F {
	if keepFunc(fn, below) {
		return fn
	}
	return func(a A, b B, c C) {
		if by.Enabled() {
			fn(a, b, c)
			return
		}
		below(a, b, c)
	}
}

func over1r[F ~func(A) R, A, R any](by *plugin.Owner, fn, below F) F {
	if keepFunc(fn, below) {
		return fn
	}
	return func(a A) R {
		if by.Enabled() {
			return fn(a)
		}
		return below(a)
	}
}

func over2r[F ~func(A, B) R, A, B, R any](by *plugin.Owner, fn, below F) F {
	if keepFunc(fn, below) {
		return fn
	}
	return func(a A, b B) R {
		if by.Enabled() {
			return fn(a, b)
		}
		return below(a, b)
	}
}

func over3r[F ~func(A, B, C) R, A, B, C, R any](by *plugin.Owner, fn, below F) F {
	if keepFunc(fn, below) {
		return fn
	}
	return func(a A, b B, c C) R {
		if by.Enabled() {
			return fn(a, b, c)
		}
		return below(a, b, c)
	}
}

func over4r[F ~func(A, B, C, D) R, A, B, C, D, R any](by *plugin.Owner, fn, below F) F {
	if keepFunc(fn, below) {
		return fn
	}
	return func(a A, b B, c C, d D) R {
		if by.Enabled() {
			return fn(a, b, c, d)
		}
		return below(a, b, c, d)
	}
}

func over1rr[F ~func(A) (R, S), A, R, S any](by *plugin.Owner, fn, below F) F {
	if keepFunc(fn, below) {
		return fn
	}
	return func(a A) (R, S) {
		if by.Enabled() {
			return fn(a)
		}
		return below(a)
	}
}

func over2rr[F ~func(A, B) (R, S), A, B, R, S any](by *plugin.Owner, fn, below F) F {
	if keepFunc(fn, below) {
		return fn
	}
	return func(a A, b B) (R, S) {
		if by.Enabled() {
			return fn(a, b)
		}
		return below(a, b)
	}
}

func over3rr[F ~func(A, B, C) (R, S), A, B, C, R, S any](by *plugin.Owner, fn, below F) F {
	if keepFunc(fn, below) {
		return fn
	}
	return func(a A, b B, c C) (R, S) {
		if by.Enabled() {
			return fn(a, b, c)
		}
		return below(a, b, c)
	}
}
