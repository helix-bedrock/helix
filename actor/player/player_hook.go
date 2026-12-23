package player

import (
	"time"

	"github.com/helix-bedrock/helix/server/plugin"
)

// vanillaOwner is who vanilla registers as. Its handlers are never off and are not guarded
// here: a panic in them is the engine's own (Player.guard).
const vanillaOwner = "minecraft"

// hookState is where a player is in the plugin handlers around its packets and movement.
type hookState struct {
	// depth is how many wraps are inside their next. It tells a panic in the plugin from one
	// in what the plugin wraps, which is not the plugin's.
	depth int
	// timing is how many measured handlers run now, and spent the time their next took,
	// which is not the plugin's either.
	timing int
	spent  time.Duration
}

// hook is a plugin's handler of a packet, a movement or a think step.
type hook struct {
	owner *plugin.Owner
	what  string
}

// callHook runs a plugin's handler: its panic is counted and the player goes on. Nothing is
// allocated.
func callHook[V any](h *hook, p *Player, v V, fn func(p *Player, v V)) {
	before := p.hook
	var start time.Time
	if plugin.Sampled() {
		p.hook.timing++
		p.hook.spent = 0
		start = time.Now()
	}
	defer func() {
		if p.hook.depth != before.depth {
			return
		}
		r := recover()
		if !start.IsZero() {
			h.owner.Spent(time.Since(start)-p.hook.spent, plugin.SampleEvery)
		}
		p.hook = before
		if r != nil {
			h.owner.Panicked(h.what, r)
		}
	}()
	fn(p, v)
}

// callNext runs what a wrap wraps.
func callNext[V any](p *Player, v V, inner func(p *Player, v V)) {
	if inner == nil {
		return
	}
	before := p.hook.spent
	var start time.Time
	if p.hook.timing > 0 {
		start = time.Now()
	}
	p.hook.depth++
	inner(p, v)
	p.hook.depth--
	if !start.IsZero() {
		p.hook.spent = before + time.Since(start)
	}
}

// replaceHook is fn as owner's replacement of inner, which runs again while the plugin is off.
func replaceHook[V any](owner *plugin.Owner, what string, fn, inner func(p *Player, v V)) func(p *Player, v V) {
	if fn == nil || owner.Name() == vanillaOwner {
		return fn
	}
	h := &hook{owner: owner, what: what}
	return func(p *Player, v V) {
		if owner.Enabled() {
			callHook(h, p, v, fn)
		} else if inner != nil {
			inner(p, v)
		}
	}
}
