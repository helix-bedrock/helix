package sim

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/helix-bedrock/protocol/conn"
	"github.com/helix-bedrock/protocol/login"
)

// CrowdProcess is the word after a run's bot program that makes it the crowd's players: what
// follows are the arguments of ServeCrowd.
const CrowdProcess = "crowd"

// What the run tells the crowd's process, a line each. It answers each with one line of JSON.
const (
	// crowdJoin, with a number, lets players in until so many are there. The answer is a crowdLook.
	crowdJoin = "join"
	// crowdSettled and crowdMeasured ask what happened since the last answer: after the players
	// settled and after a step was measured.
	crowdSettled  = "settled"
	crowdMeasured = "measured"
)

// Delays is how many delays there were and how they spread.
type Delays struct {
	N                       int
	Median, P95, P99, Worst time.Duration
}

// take is the spread of the delays kept so far, which are then forgotten.
func (l *Latencies) take() Delays {
	l.mu.Lock()
	took := l.took
	l.took = nil
	l.mu.Unlock()
	if len(took) == 0 {
		return Delays{}
	}
	slices.Sort(took)
	at := func(share int) time.Duration { return took[len(took)*share/100] }
	return Delays{N: len(took), Median: at(50), P95: at(95), P99: at(99), Worst: took[len(took)-1]}
}

// crowdLook is what the crowd's process saw since the last look.
type crowdLook struct {
	// Players are in the world now; Lost is how many ended on an error since the start, LostWhy
	// the first of those errors.
	Players, Lost int
	LostWhy       string
	// Chunks and Bytes are what the server sent, Refused the item requests it turned down or
	// never answered.
	Chunks, Bytes, Refused int64
	// LateShare is the share of client ticks that ran late: the bots are short of CPU.
	LateShare float64
	// ViewShare is how much of the players' views was there, on average.
	ViewShare float64
	// Answers are the delays from a click or request to its answer, Joins from dialling to being
	// in the world, Views from being put in a place to a full view.
	Answers, Joins, Views Delays
	// Walked is how many blocks the players of each role walked.
	Walked []int64
}

// crowdClients are the crowd's players in their own process.
type crowdClients struct {
	atlas   *atlas
	town    town
	roles   []crowdRole
	seats   []seat
	view    int32
	dial    func() (conn.Transport, error)
	count   crowdCounts
	playing atomic.Int64
	wg      sync.WaitGroup

	mu      sync.Mutex
	joined  int
	lost    int
	lostWhy string
}

// ServeCrowd is the crowd's players' process: args are the server's address, the view radius, the
// Y of the town's floor and the mix. It ends when in closes.
func ServeCrowd(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) != 4 {
		return errors.New("sim: a crowd process is started by a run, not by hand")
	}
	view, err := strconv.ParseInt(args[1], 10, 32)
	if err != nil {
		return err
	}
	floor, err := strconv.Atoi(args[2])
	if err != nil {
		return err
	}
	roles, err := parseMix(args[3])
	if err != nil {
		return err
	}
	a, err := newAtlas(slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	cc := &crowdClients{
		atlas: a, town: town{floor: floor}, roles: roles, seats: deal(roles, MaxBots), view: int32(view),
		dial: func() (conn.Transport, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, "tcp", args[0])
			if err != nil {
				return nil, err
			}
			return newTCPConn(c), nil
		},
	}
	cc.count.walked = make([]atomic.Int64, len(roles))
	for _, l := range []*Latencies{&cc.count.answers, &cc.count.joins, &cc.count.views} {
		l.setOn(true)
	}
	defer cc.wg.Wait()
	defer cancel()
	enc, lines := json.NewEncoder(out), bufio.NewScanner(in)
	for lines.Scan() {
		word, arg, _ := strings.Cut(lines.Text(), " ")
		if word == crowdJoin {
			n, err := strconv.Atoi(arg)
			if err != nil {
				return err
			}
			cc.join(ctx, min(n, MaxBots))
		}
		if err := enc.Encode(cc.look()); err != nil {
			return err
		}
	}
	return lines.Err()
}

// join lets players in until n were let in, joinAtOnce at a time, each playing from then on.
func (cc *crowdClients) join(ctx context.Context, n int) {
	sem := make(chan struct{}, joinAtOnce)
	var in sync.WaitGroup
	for i := cc.joined; i < n; i++ {
		c := &crowdPlayer{
			i: i, seat: cc.seats[i], role: &cc.roles[cc.seats[i].role], atlas: cc.atlas, town: cc.town, count: &cc.count,
			id: login.IdentityData{Identity: uuid.NewString(), DisplayName: botName(i)}, self: uuid.NewString(),
			view: cc.view, dial: cc.dial, request: 1,
		}
		sem <- struct{}{}
		in.Add(1)
		cc.wg.Add(1)
		go func() {
			defer cc.wg.Done()
			err := c.join(ctx)
			in.Done()
			<-sem
			if err == nil {
				cc.playing.Add(1)
				err = c.run(ctx)
				cc.playing.Add(-1)
			}
			if err != nil && ctx.Err() == nil {
				cc.lose(fmt.Errorf("%s (%s): %w", c.id.DisplayName, c.role.name, err))
			}
		}()
	}
	in.Wait()
	cc.joined = max(cc.joined, n)
}

// lose counts a player that ended on an error.
func (cc *crowdClients) lose(err error) {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	if cc.lost++; cc.lost == 1 {
		cc.lostWhy = err.Error()
	}
}

// look is what happened since the last look.
func (cc *crowdClients) look() crowdLook {
	n := &cc.count
	share := func(part, of *atomic.Int64) float64 {
		p, o := part.Swap(0), of.Swap(0)
		return float64(p) / float64(max(o, 1))
	}
	l := crowdLook{
		Players: int(cc.playing.Load()), Chunks: n.chunks.Swap(0), Bytes: n.bytes.Swap(0), Refused: n.refused.Swap(0),
		LateShare: share(&n.late, &n.ticks), ViewShare: share(&n.viewHas, &n.viewOf),
		Answers: n.answers.take(), Joins: n.joins.take(), Views: n.views.take(), Walked: make([]int64, len(cc.roles)),
	}
	for i := range l.Walked {
		l.Walked[i] = n.walked[i].Swap(0) / walkedUnit
	}
	cc.mu.Lock()
	l.Lost, l.LostWhy = cc.lost, cc.lostWhy
	cc.mu.Unlock()
	return l
}

// remoteCrowd is the crowd's process as the run sees it.
type remoteCrowd struct {
	remoteBots
	out *bufio.Reader
}

// startCrowdProcess starts the crowd's process, with nobody in the world yet.
func (w *World) startCrowdProcess(ctx context.Context, process []string, t town, mix string) (*remoteCrowd, error) {
	args := slices.Concat(process[1:], []string{CrowdProcess, w.bots.Addr().String(), strconv.Itoa(int(w.view)), strconv.Itoa(t.floor), mix})
	cmd := exec.CommandContext(ctx, process[0], args...) //nolint:gosec // the run's own program
	cmd.Stderr, cmd.Env = os.Stderr, slices.DeleteFunc(os.Environ(), serverOnly)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("sim: crowd process: %w", err)
	}
	return &remoteCrowd{remoteBots: remoteBots{cmd: cmd, in: in}, out: bufio.NewReader(out)}, nil
}

// tell sends one line and reads the answer.
func (rc *remoteCrowd) tell(line string) (l crowdLook, err error) {
	if _, err := fmt.Fprintln(rc.in, line); err != nil {
		return l, err
	}
	answer, err := rc.out.ReadBytes('\n')
	if err != nil {
		return l, fmt.Errorf("sim: crowd process: %w", err)
	}
	return l, json.Unmarshal(answer, &l)
}
