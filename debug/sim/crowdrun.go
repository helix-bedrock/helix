package sim

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"slices"
	"strings"
	"time"
)

const (
	// dieEvery is how often the players whose role is to die are killed.
	dieEvery = 30 * time.Second
	// feltShare is how much of the players' time their regions' ticks must account for at least.
	feltShare = 0.9
	// blockRate and mutexShare are how finely the block and mutex profiles sample while they are
	// taken: one event per so many nanoseconds blocked, one in so many contentions.
	blockRate  = 10_000
	mutexShare = 100
	// CrowdShort is the kind of run for regular use: one step.
	CrowdShort = "short"
	// CrowdFull is the kind of run with every step.
	CrowdFull = "full"
	// cpuProfile names the CPU profile; the other profiles are the runtime's own, by their names.
	cpuProfile = "cpu"
	// noReason is what a list of reasons says when it has none.
	noReason = "none"
	// profileSuffix ends the name of every profile file.
	profileSuffix = ".pprof"
)

// runtimeProfileNames are the runtime's profiles a run writes beside the CPU one.
var runtimeProfileNames = []string{"heap", "block", "mutex"}

// CrowdConfig is how the crowd benchmark runs. DefaultCrowd fills it in.
type CrowdConfig struct {
	// Kind names the run in the history; only runs of one kind are compared.
	Kind string
	// Steps are how many players are in the world at each step.
	Steps []int
	// Settle is how long a step runs after its last player joined before it is measured, Hold
	// how long it is measured.
	Settle, Hold time.Duration
	// Mix is each role's share, such as "explore=50,town=50"; empty for the roles' own.
	Mix string
	// MinTPS and MaxDelay are the limit: the step where the slowest region falls under the one,
	// or the 95th percentile of the answer delay passes the other.
	MinTPS   float64
	MaxDelay time.Duration
	// ForeignCores is how many cores other programs may take before a step is not valid.
	ForeignCores float64
	// LateShare is the share of the bots' ticks that may run late before a step is not valid.
	LateShare float64
	// Profiles is the folder for the profiles taken at the limit, empty for none, and ProfileFor
	// how long the CPU profile runs. ProfileLast takes them after the last step in any case.
	Profiles    string
	ProfileFor  time.Duration
	ProfileLast bool
	// Commit names the code measured.
	Commit string
}

// DefaultCrowd is the full run, or with short the one for regular use: one step of 50 players.
func DefaultCrowd(short bool) CrowdConfig {
	c := CrowdConfig{
		Kind: CrowdFull, Steps: []int{25, 50, 100, 200, 400}, Settle: 40 * time.Second, Hold: 150 * time.Second,
		MinTPS: 19.5, MaxDelay: 100 * time.Millisecond, ForeignCores: 1.5, LateShare: 0.02, ProfileFor: 20 * time.Second,
	}
	if short {
		c.Kind, c.Steps = CrowdShort, []int{50}
	}
	return c
}

// CrowdStep is what one step measured.
type CrowdStep struct {
	// Players is how many should be there, Online how many were at the end.
	Players, Online int
	// JoinAll is how long all the step's new players took to join, together.
	JoinAll time.Duration
	Rates   Rates
	// Joins are each player's time to join, Views the times until a view was full and Answers
	// the delays from an action to its answer; ViewShare how much of the views was there.
	Joins, Views, Answers Delays
	ViewShare             float64
	// ChunksASecond is how many chunks all players got a second, KBPerPlayer how many kilobytes
	// each got a second.
	ChunksASecond, KBPerPlayer float64
	// Cores, BotCores and ForeignCores are what the server, the bots and all other programs used.
	Cores, BotCores, ForeignCores float64
	// MemoryMB is the server's memory, HeapMB what lives in its heap; GCShare the collector's
	// share of its CPU time.
	MemoryMB, HeapMB, GCShare float64
	// LateShare is the share of the bots' ticks that ran late, Refused the item requests refused.
	LateShare float64
	Refused   int64
	// Deeds is what the players did, by the deed's name.
	Deeds map[string]int64
	// Limit says why this step is the limit, Invalid why its numbers do not count.
	Limit, Invalid []string
}

// CrowdReport is a whole run.
type CrowdReport struct {
	Kind, Commit, Mix string
	Time              time.Time
	View              int32
	Cores             int
	MemoryLimitMB     int64
	Steps             []CrowdStep
	// Limit is the players of the step that reached the limit, 0 when none did.
	Limit int
	// Invalid is why the run does not count, empty for a valid one.
	Invalid []string
}

// crowdRun is a run under way.
type crowdRun struct {
	conf  CrowdConfig
	host  crowdHost
	bots  *remoteCrowd
	roles []crowdRole
	say   func(format string, args ...any)
	// joined is how many players were let in, lost how many of them ended on an error.
	joined, lost int
}

// RunCrowd runs the crowd benchmark, telling say how it goes. It ends after the step that reaches
// the limit.
func RunCrowd(ctx context.Context, conf Config, cc CrowdConfig, say func(format string, args ...any)) (rep CrowdReport, err error) {
	if len(conf.BotProcess) == 0 {
		return rep, errors.New("sim: the crowd's players need a process of their own")
	}
	roles, err := parseMix(cc.Mix)
	if err != nil {
		return rep, err
	}
	d := &deeds{}
	w, err := Start(ctx, crowdConfig(conf, d), 0)
	if err != nil {
		return rep, err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	r := &crowdRun{conf: cc, say: say, roles: roles}
	r.host = crowdHost{w: w, town: town{floor: int(w.Surface())}, roles: roles, seats: deal(roles, MaxBots), deeds: d}
	back := func(name string) {
		// Not on the goroutine that respawns the player, which the command waits for.
		go func() { _ = r.host.equip(name) }()
	}
	d.back.Store(&back)
	if err := r.host.prepare(ctx); err != nil {
		return rep, err
	}
	if r.bots, err = w.startCrowdProcess(ctx, conf.BotProcess, r.host.town, cc.Mix); err != nil {
		return rep, err
	}
	defer r.bots.close()
	rep = CrowdReport{Kind: cc.Kind, Commit: cc.Commit, Mix: cc.Mix, Time: time.Now().UTC(), View: w.view, Cores: cores(conf.Cores)}
	if limit := debug.SetMemoryLimit(-1); limit != math.MaxInt64 {
		rep.MemoryLimitMB = limit >> 20
	}
	return rep, r.steps(ctx, &rep)
}

// steps runs the steps up to the limit into rep.
func (r *crowdRun) steps(ctx context.Context, rep *CrowdReport) error {
	for i, n := range r.conf.Steps {
		step, err := r.step(ctx, n)
		if err != nil {
			return fmt.Errorf("sim: crowd of %d: %w", n, err)
		}
		rep.Steps = append(rep.Steps, step)
		r.say("%s", step.line())
		for _, why := range step.Invalid {
			rep.Invalid = append(rep.Invalid, fmt.Sprintf("%d players: %s", n, why))
		}
		limit := len(step.Limit) > 0
		if limit || r.conf.ProfileLast && i == len(r.conf.Steps)-1 {
			if err := r.profile(n); err != nil {
				return err
			}
		}
		if limit {
			rep.Limit = n
			break
		}
	}
	return nil
}

// step lets players in up to n, waits until they have settled, and measures.
func (r *crowdRun) step(ctx context.Context, n int) (CrowdStep, error) {
	s := CrowdStep{Players: n}
	if err := r.host.refill(ctx); err != nil {
		return s, err
	}
	start := time.Now()
	joined, err := r.bots.tell(fmt.Sprintf("%s %d", crowdJoin, n))
	if err != nil {
		return s, err
	}
	s.JoinAll, s.Joins = time.Since(start), joined.Joins
	r.say("%d players in after %s, lost %d %s", joined.Players, s.JoinAll.Round(time.Millisecond), joined.Lost, joined.LostWhy)
	if err := r.host.settle(ctx, r.joined, n); err != nil {
		return s, err
	}
	r.joined = n
	if err := r.play(ctx, r.conf.Settle); err != nil {
		return s, err
	}
	settled, err := r.bots.tell(crowdSettled)
	if err != nil {
		return s, err
	}
	if err := r.measure(ctx, &s); err != nil {
		return s, err
	}
	// The views of this step's players filled while they settled, or not until now.
	if s.Views.N < settled.Views.N {
		s.Views = settled.Views
	}
	r.judge(&s)
	return s, nil
}

// play lets the crowd play for d and kills the players whose role is to die, each dieEvery.
func (r *crowdRun) play(ctx context.Context, d time.Duration) error {
	end := time.Now().Add(d)
	for {
		left := time.Until(end)
		if left <= 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(left, dieEvery)):
		}
		if left < dieEvery {
			continue
		}
		for i := range r.joined {
			if r.roles[r.host.seats[i].role].proof == deedRespawn {
				// One that is dead already has nothing to die of.
				_ = r.host.command("/kill " + botName(i))
			}
		}
	}
}

// usage is a reading of everything a step compares.
type usage struct {
	at              time.Time
	self, bots, all time.Duration
	memory          uint64
	process         process
	deeds           [deedCount]int64
}

// use reads what the server, the bots and the computer have used so far.
func (r *crowdRun) use() (u usage, err error) {
	u = usage{at: time.Now(), process: readProcess(), deeds: r.host.deeds.counted()}
	if u.self, u.memory, err = processUse(os.Getpid()); err != nil {
		return u, err
	}
	if u.bots, _, err = processUse(r.bots.cmd.Process.Pid); err != nil {
		return u, err
	}
	u.all, err = machineBusy()
	return u, err
}

// measure lets the crowd play for the hold time and fills in the step's numbers.
func (r *crowdRun) measure(ctx context.Context, s *CrowdStep) error {
	before, err := r.use()
	if err != nil {
		return err
	}
	watch := watchRegions(r.host.w.Host.Dimensions(), r.conf.Hold)
	err = r.play(ctx, r.conf.Hold)
	s.Rates = watch.end()
	if err != nil {
		return err
	}
	after, err := r.use()
	if err != nil {
		return err
	}
	l, err := r.bots.tell(crowdMeasured)
	if err != nil {
		return err
	}
	s.usage(before, after)
	s.looks(l, after.at.Sub(before.at))
	for i, n := range l.Walked {
		s.Deeds[deedWalk.String()] += n
		s.Deeds[walkedBy(&r.roles[i])] = n
	}
	if l.Lost > r.lost {
		s.Invalid = append(s.Invalid, fmt.Sprintf("%d players lost their connection, the first of all: %s", l.Lost-r.lost, l.LostWhy))
		r.lost = l.Lost
	}
	return nil
}

// walkedBy names the deed of a role's walking.
func walkedBy(role *crowdRole) string { return deedWalk.String() + " " + role.name }

// usage fills in what was used between two readings.
func (s *CrowdStep) usage(before, after usage) {
	took := after.at.Sub(before.at)
	share := func(d time.Duration) float64 { return float64(d) / float64(took) }
	self, bots := after.self-before.self, after.bots-before.bots
	s.Cores, s.BotCores, s.ForeignCores = share(self), share(bots), max(share(after.all-before.all-self-bots), 0)
	p := after.process.since(before.process)
	s.MemoryMB, s.HeapMB = float64(after.memory)/(1<<20), float64(p.heap)/(1<<20)
	if self > 0 {
		s.GCShare = p.gcCPU / self.Seconds()
	}
	s.Deeds = map[string]int64{}
	for d := range deedCount {
		s.Deeds[d.String()] = after.deeds[d] - before.deeds[d]
	}
}

// looks fills in what the bots saw in took.
func (s *CrowdStep) looks(l crowdLook, took time.Duration) {
	s.Online, s.Views, s.Answers, s.ViewShare = l.Players, l.Views, l.Answers, l.ViewShare
	s.LateShare, s.Refused = l.LateShare, l.Refused
	s.ChunksASecond = float64(l.Chunks) / took.Seconds()
	s.KBPerPlayer = float64(l.Bytes) / 1024 / took.Seconds() / float64(max(l.Players, 1))
}

// judge says whether the step reached the limit and whether its numbers count.
func (r *crowdRun) judge(s *CrowdStep) {
	c := &r.conf
	if s.Rates.Slowest < c.MinTPS {
		s.Limit = append(s.Limit, fmt.Sprintf("slowest region %.2f TPS", s.Rates.Slowest))
	}
	if s.Answers.P95 > c.MaxDelay {
		s.Limit = append(s.Limit, fmt.Sprintf("answers take %s (p95)", ms(s.Answers.P95)))
	}
	if s.ForeignCores > c.ForeignCores {
		s.Invalid = append(s.Invalid, fmt.Sprintf("other programs used %.1f cores", s.ForeignCores))
	}
	if s.LateShare > c.LateShare {
		s.Invalid = append(s.Invalid, fmt.Sprintf("the bots were short of CPU: %.1f%% of their ticks late", s.LateShare*100))
	}
	if want := feltShare * float64(s.Online) * float64(c.Hold); float64(s.Rates.Felt) < want {
		s.Invalid = append(s.Invalid, fmt.Sprintf("only %s of the players' time was in a region that ticked", s.Rates.Felt.Round(time.Second)))
	}
	if s.Answers.N == 0 {
		s.Invalid = append(s.Invalid, "no action was answered")
	}
	players := make([]int, len(r.roles))
	for i := range s.Players {
		players[r.host.seats[i].role]++
	}
	for i := range r.roles {
		role := &r.roles[i]
		did := s.Deeds[role.proof.String()]
		if role.proof == deedWalk {
			did = s.Deeds[walkedBy(role)]
		}
		if want := role.least * float64(players[i]) * c.Hold.Minutes(); float64(did) < math.Floor(want) {
			s.Invalid = append(s.Invalid, fmt.Sprintf("role %s did too little: %d %s, at least %.0f expected", role.name, did, role.proof, want))
		}
	}
}

// profile writes CPU, heap, block and mutex profiles of the crowd still playing.
func (r *crowdRun) profile(n int) error {
	if r.conf.Profiles == "" {
		return nil
	}
	if err := os.MkdirAll(r.conf.Profiles, 0o750); err != nil {
		return err
	}
	base := filepath.Join(r.conf.Profiles, fmt.Sprintf("%s-%s-%d-", time.Now().UTC().Format("0102-1504"), r.conf.Kind, n))
	runtime.SetBlockProfileRate(blockRate)
	was := runtime.SetMutexProfileFraction(mutexShare)
	defer func() {
		runtime.SetBlockProfileRate(0)
		runtime.SetMutexProfileFraction(was)
	}()
	end, err := StartCPUProfile(base + cpuProfile + profileSuffix)
	if err != nil {
		return err
	}
	time.Sleep(r.conf.ProfileFor)
	end()
	for _, name := range runtimeProfileNames {
		f, err := os.Create(base + name + profileSuffix) //nolint:gosec // the folder is the operator's own flag
		if err != nil {
			return err
		}
		if err := errors.Join(pprof.Lookup(name).WriteTo(f, 0), f.Close()); err != nil {
			return err
		}
	}
	r.say("profiles: %s*%s", base, profileSuffix)
	return nil
}

// StartCPUProfile starts a CPU profile into path; the func it returns ends it.
func StartCPUProfile(path string) (func(), error) {
	f, err := os.Create(path) //nolint:gosec // the person running the tool picks the file
	if err != nil {
		return nil, err
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		pprof.StopCPUProfile()
		_ = f.Close()
	}, nil
}

// line is the step in one line, for whoever watches the run.
func (s *CrowdStep) line() string {
	did := make([]string, 0, len(s.Deeds))
	for name, n := range s.Deeds {
		did = append(did, fmt.Sprintf("%s=%d", name, n))
	}
	slices.Sort(did)
	return fmt.Sprintf("%d players: %s, item requests refused=%d; limit: %s; not valid: %s", s.Players, strings.Join(did, " "), s.Refused, orNone(s.Limit), orNone(s.Invalid))
}

// orNone joins reasons, noReason for none.
func orNone(why []string) string {
	if len(why) == 0 {
		return noReason
	}
	return strings.Join(why, "; ")
}
