package player

import (
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/server/skin"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// global is the global owner (RFC 0002): one goroutine at 20 TPS that never
// splits and owns the server-wide state. So far that is the player list.
// Everything else reaches it through run, and reads the list through a
// copy published after every change.
type global struct {
	mu sync.Mutex
	in []func()
	// spare is the list of the last round, used again for the next.
	spare []func()
	stop  chan struct{}
	done  chan struct{}
	once  sync.Once

	// Owned by the global goroutine.
	players map[uuid.UUID]*Player
	order   []*Player // in the order they joined

	// skins is the line of the players' skin changes.
	skins skinQueue

	list atomic.Pointer[[]*Player]

	// panicked is told of a panic in the loop, which it recovers.
	panicked func(v any, stack []byte)

	// tick runs on the global goroutine every tick after the queued work, if set before the
	// first player joins.
	tick func()
	// length is how long the world's tick is now, nil for world.TickDuration; the loop ticks
	// at it. Set on the global goroutine.
	length func() time.Duration
}

func newGlobal(panicked func(v any, stack []byte)) *global {
	g := &global{panicked: panicked, stop: make(chan struct{}), done: make(chan struct{}), players: map[uuid.UUID]*Player{}}
	g.list.Store(&[]*Player{})
	go g.loop()
	return g
}

// run queues fn for the global owner's next tick. Runs: anywhere.
func (g *global) run(fn func()) {
	g.mu.Lock()
	g.in = append(g.in, fn)
	g.mu.Unlock()
}

// call runs fn on the global owner and waits for it. Never from a region
// or the global owner itself.
func (g *global) call(fn func()) {
	done := make(chan struct{})
	g.run(func() { fn(); close(done) })
	select {
	case <-done:
	case <-g.done:
	}
}

// close runs what is queued and stops the global owner.
func (g *global) close() {
	g.once.Do(func() { close(g.stop) })
	<-g.done
}

// RunQueued runs what was queued for the Host while its clock is held (HoldClock), without a tick of it, and reports
// whether there was anything: a player who joins or leaves waits for that, and so does a server that stops. Only for who
// holds the clock.
func (s *Host) RunQueued() bool { return s.global.runQueued() }

// Closing reports whether the server stops and waits for the Host's clock: who holds it lets it go then. Runs: anywhere.
func (s *Host) Closing() bool {
	select {
	case <-s.global.stop:
		return true
	default:
		return false
	}
}

// HoldClock stops what the Host does beside the regions' ticks (sleeping, weather, the players' list) until release is
// called, once; tick runs one tick of it meanwhile, with what was queued for it, after the regions' (world.Tick), as /playback does. Hold the
// dimensions first, as a console command does. False once the server stops. Never from a region.
func (s *Host) HoldClock() (tick, release func(), ok bool) {
	in, out := make(chan struct{}), make(chan struct{})
	s.global.run(func() { close(in); <-out })
	select {
	case <-in:
		return func() {
			if s.global.runQueued(); s.global.tick != nil {
				s.global.tick()
			}
		}, func() { close(out) }, true
	case <-s.global.done:
		return nil, nil, false
	}
}

func (g *global) loop() {
	defer close(g.done)
	defer func() {
		if v := recover(); v != nil {
			g.panicked(v, debug.Stack())
		}
	}()
	length := world.TickDuration
	t := time.NewTicker(length)
	defer t.Stop()
	for {
		// The world's tick rate may change (Scheduler.SetTickLength): follow it.
		if g.length != nil {
			if l := g.length(); l != length && l > 0 {
				length = l
				t.Reset(length)
			}
		}
		stopping := false
		select {
		case <-g.stop:
			stopping = true
		case <-t.C:
		}
		if g.runQueued(); g.tick != nil && !stopping {
			g.tick()
		}
		if stopping {
			return
		}
	}
}

// runQueued runs what was queued for the global owner and reports whether there was anything. Global owner only.
func (g *global) runQueued() bool {
	g.mu.Lock()
	in := g.in
	g.in, g.spare = g.spare[:0], nil
	g.mu.Unlock()
	for i, fn := range in {
		fn()
		in[i] = nil
	}
	g.spare = in
	return len(in) > 0
}

// add puts p on the player list. Global owner only.
func (g *global) add(p *Player) {
	p.index = g.freeIndex(p)
	g.players[p.uuid] = p
	g.order = append(g.order, p)
	g.publish()
}

// remove takes p off the player list. Global owner only.
func (g *global) remove(p *Player) {
	if g.players[p.uuid] != p {
		return
	}
	delete(g.players, p.uuid)
	for i, o := range g.order {
		if o == p {
			g.order = append(g.order[:i:i], g.order[i+1:]...)
			break
		}
	}
	g.publish()
}

// join tells every other player on the list of p, as BDS broadcasts PlayerList before
// the joining player gets StartGame. Global owner only.
func (g *global) join(p *Player) {
	p.announced.Store(true)
	pk := &packet.PlayerList{Entries: []protocol.PlayerListEntry{p.listEntry()}}
	for _, o := range g.order {
		if o != p && !o.unlists(p.uuid) {
			o.sendNow(pk)
		}
	}
	g.joinMessage(p)
}

// leave takes p off the player list and tells everyone left. Global owner only.
func (g *global) leave(p *Player) {
	g.remove(p)
	if b := p.board.Load(); b != nil {
		p.s.unseeBoard(b)
	}
	pk := &packet.PlayerList{Entries: []protocol.PlayerListEntry{{ActionType: protocol.PlayerListActionRemove, UUID: p.uuid}}}
	for _, o := range g.order {
		o.sendNow(pk)
	}
	if p.announced.Load() {
		g.quitMessage(p)
	}
}

// listPackets are the whole player list, for a player joining. The skins of a full server are too
// much for one packet, so each has as many players as fit in most bytes of skins, and one at least.
// They leave out a player that is still loading its save, which has no unique ID yet: join sends
// that one's entry to everybody once it has. Runs: anywhere.
func (g *global) listPackets(most int) []*packet.PlayerList {
	var out []*packet.PlayerList
	size := 0
	for _, o := range g.online() {
		if !o.announced.Load() {
			continue
		}
		e := o.listEntry()
		n := skin.Size(&e.Skin)
		if len(out) == 0 || size+n > most {
			out, size = append(out, &packet.PlayerList{}), 0
		}
		size += n
		pk := out[len(out)-1]
		pk.Entries = append(pk.Entries, e)
	}
	return out
}

func (g *global) publish() {
	list := append([]*Player(nil), g.order...)
	g.list.Store(&list)
}

// online returns the players online, as of the global owner's last change.
// Runs: anywhere.
func (g *global) online() []*Player { return *g.list.Load() }
