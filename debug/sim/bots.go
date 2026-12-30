package sim

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/login"
)

const (
	// joinAtOnce is how many bots log in at the same time.
	joinAtOnce = 32
	// botSeed seeds bot i's random source with botSeed + i.
	botSeed = 1000
)

// BotFunc is what bot i does on its tick: it may move the bot (Bot.MoveTo) and returns the
// block actions to send with this tick's input. It runs on the bot's own goroutine.
type BotFunc func(w *World, b *Bot, i, tick int) []protocol.PlayerBlockAction

// Bots are the bots of a run and the goroutines driving them.
type Bots struct {
	// List is the bots, bot i at index i.
	List []*Bot
	lat  Latencies
	stop chan struct{}
	wg   sync.WaitGroup
	// joined is how long the logins took, all bots together.
	joined time.Duration
}

// JoinBots logs n bots in and gives them the game mode.
func (w *World) JoinBots(ctx context.Context, n int, mode int32) (*Bots, error) {
	bs, err := w.login(ctx, n)
	if err != nil {
		return nil, err
	}
	return bs, w.setGameMode(ctx, n, mode)
}

// botPrefix leads every bot's player name.
const botPrefix = "bot"

// botName is bot i's player name.
func botName(i int) string { return botPrefix + strconv.Itoa(i) }

// login logs n bots in, joinAtOnce at a time.
func (w *World) login(ctx context.Context, n int) (*Bots, error) {
	bs := &Bots{List: make([]*Bot, n), stop: make(chan struct{})}
	start := time.Now()
	sem := make(chan struct{}, joinAtOnce)
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			b, err := w.loginBot(ctx, i, &bs.lat)
			if err != nil {
				errs <- err
				return
			}
			bs.List[i] = b
		}()
	}
	wg.Wait()
	close(errs)
	if err := <-errs; err != nil {
		bs.Close()
		return nil, err
	}
	bs.joined = time.Since(start)
	return bs, nil
}

// loginBot logs bot i in.
func (w *World) loginBot(ctx context.Context, i int, lat *Latencies) (*Bot, error) {
	c, err := w.dial()
	if err != nil {
		return nil, fmt.Errorf("sim: dial: %w", err)
	}
	id := login.IdentityData{Identity: uuid.NewString(), DisplayName: botName(i)}
	return joinOver(ctx, c, id, uuid.NewString(), uint64(botSeed+i), lat, nil, w.view, nil) //nolint:gosec // small
}

// setGameMode gives the player of each of the first n bots the game mode, on the owner of its entity.
func (w *World) setGameMode(ctx context.Context, n int, mode int32) error {
	return w.setGameModes(ctx, 0, n, mode)
}

// setGameModes is setGameMode for the bots from to to.
func (w *World) setGameModes(ctx context.Context, from, to int, mode int32) error {
	for i := from; i < to; i++ {
		p, ok := w.Host.FindName(botName(i))
		if !ok {
			return fmt.Errorf("sim: %s is not online", botName(i))
		}
		if err := w.Do(ctx, ChunkOf(p.State().Position), func(*world.Region) { p.SetGameMode(mode) }); err != nil {
			return err
		}
	}
	return nil
}

// Drive starts one goroutine per bot sending its input every 50 ms, as a client does.
func (bs *Bots) Drive(w *World, fn BotFunc) {
	for i, b := range bs.List {
		bs.wg.Add(1)
		go bs.run(w, b, i, fn)
	}
}

// run is bot i's client tick loop.
func (bs *Bots) run(w *World, b *Bot, i int, fn BotFunc) {
	defer bs.wg.Done()
	t := time.NewTicker(world.TickDuration)
	defer t.Stop()
	for tick := 0; ; tick++ {
		last := b.Pos
		var actions []protocol.PlayerBlockAction
		if fn != nil {
			actions = fn(w, b, i, tick)
		}
		if b.Input(last, actions) != nil {
			return
		}
		select {
		case <-bs.stop:
			return
		case <-t.C:
		}
	}
}

// moves is the movement packets all bots received so far.
func (bs *Bots) moves() int64 {
	var n int64
	for _, b := range bs.List {
		n += b.moves.Load()
	}
	return n
}

// Close stops the bots and disconnects them.
func (bs *Bots) Close() {
	select {
	case <-bs.stop:
	default:
		close(bs.stop)
	}
	bs.wg.Wait()
	for _, b := range bs.List {
		if b != nil {
			_ = b.Close()
		}
	}
}

// spotOf is bot i's place on a grid over the area, cell blocks apart, at the ground.
func (w *World) spotOf(i, cell int) mgl32.Vec3 {
	x0, z0, _, _ := w.Area()
	perRow := max(int(w.size)/cell, 1)
	x, z := i%perRow, i/perRow%perRow
	return mgl32.Vec3{float32(x0) + float32(x*cell) + float32(cell)/2, w.Surface(), float32(z0) + float32(z*cell) + float32(cell)/2}
}

// creative is the game mode bots get when a scenario asks for it.
const creative = player.GameModeCreative

// The methods below take a nil *Bots, for runs without bots.

// movesSoFar is moves, 0 without bots.
func (bs *Bots) movesSoFar() int64 {
	if bs == nil {
		return 0
	}
	return bs.moves()
}

// measure starts or stops keeping action delays.
func (bs *Bots) measure(on bool) {
	if bs != nil {
		bs.lat.setOn(on)
	}
}

// closeIfAny closes the bots, if there are any.
func (bs *Bots) closeIfAny() {
	if bs != nil {
		bs.Close()
	}
}

// addTo fills in the bot numbers of a report: moves were received while measuring.
func (bs *Bots) addTo(r *Report, moves int64) {
	if bs == nil {
		return
	}
	r.Bots, r.JoinTime = len(bs.List), bs.joined
	r.ActionMedian, r.ActionP99, r.ActionWorst, r.Actions = bs.lat.spread()
	r.MovesPerBot = float64(moves) / float64(len(bs.List)) / r.Measured.Seconds()
}
