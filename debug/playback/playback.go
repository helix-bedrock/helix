// Package playback records the running world tick by tick and plays the recording forward and backward: what
// /playback does. It copies the memory of the world every so often (debug/playback/image) and keeps what players sent
// in between, so any tick is reached by putting back the copy before it and running the ticks since again.
//
// While a recording exists its Recorder ticks the world itself, one region after the other, so that every run comes
// out the same.
//
// API: internal (a tool for test servers).
package playback

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/playback/film"
	"github.com/helix-bedrock/helix/debug/playback/image"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// Config limits a recording.
type Config struct {
	// Length is how much world time one may hold, Distance the world time between two copies of the world in it.
	Length, Distance time.Duration
	// MemoryMB is the most memory its copies may take, and one saved recording unpacked.
	MemoryMB int
	// Side is how many chunks wide the area is that is saved round a player.
	Side int
	// Dir is the folder of the saved recordings, and SavedMB how much room they may take in it together.
	Dir     string
	SavedMB int
}

// DefaultConfig is a minute of recording with a copy every second, of which 10 by 10 chunks are saved.
func DefaultConfig() Config {
	return Config{Length: time.Minute, Distance: time.Second, MemoryMB: 1024, Side: 10, SavedMB: 512}
}

// ErrNoRecording is returned when an order needs a recording and there is none, ErrBusy when there must be none,
// ErrStopping when the server stops.
var (
	ErrNoRecording = errors.New("playback: nothing is recorded")
	ErrBusy        = errors.New("playback: there is a recording now; /playback stop ends it")
	ErrStopping    = errors.New("playback: the server is stopping")
)

// Order is what a Recorder is told to do.
type Order int

// The orders. Record starts a recording, or goes on with the one there is from the tick shown, players acting again.
// Rewind goes to its first tick and stands there. Forward and Backward play it in that direction. Pause and Resume
// stop and go on, whether it plays or records. Stop ends the recording: the world goes on from the tick shown.
const (
	Record Order = iota
	Rewind
	Forward
	Backward
	Pause
	Resume
	Stop
	// look only asks where the recording is (Status).
	look
	// save makes a film of the recording (Save).
	save
)

// Status is where a recording is.
type Status struct {
	// At is the tick the world is at, Ticks how many the recording has.
	At, Ticks int
	// Live is whether it is still being recorded.
	Live bool
	// Differs is the first tick that came out differently when it was run again, 0 for none.
	Differs int
	// Slowest is the longest a recorded tick took, a copy of the world that came with it included.
	Slowest time.Duration
}

// step is one tick of a recording: what the players sent before it, and the world after it as one number.
type step struct {
	input []input
	sum   uint64
	// outside is set for a step that is no tick: something that is not recorded, such as a console command, changed the
	// world between two ticks. The copy at its end has what it did; only putting that back repeats it.
	outside bool
}

// input is a packet a player sent.
type input struct {
	p  *player.Player
	pk packet.Packet
}

// still is a copy of the world as it was after a tick.
type still struct {
	tick int
	img  *image.Image
}

// request is an order on its way to the recorder's goroutine. ticks, when not 0, moves the recording by so many ticks
// instead.
type request struct {
	order Order
	ticks int
	// by is who wants it saved, round where they are.
	by    *player.Player
	reply chan answer
}

// answer is what came of a request.
type answer struct {
	said string
	now  Status
	// film is the recording to save, nil if there is none.
	film *film.Film
}

// Recorder records one world, plays the recording, and saves and shows recordings. It does one of these at a time.
type Recorder struct {
	host *player.Host
	dims []*world.Dimension
	conf Config
	// keeps says which packets of players never belong to the world, such as the orders to the recorder themselves.
	keeps func(p *player.Player, pk packet.Packet) bool
	// reels are the saved recordings.
	reels reels

	mu sync.Mutex
	// asks brings orders to the running recording, nil while there is none, and done is closed when it ended.
	asks chan request
	done chan struct{}
	// arrived is what players sent since the last tick; live is whether it counts.
	arrived []input
	live    bool
}

// New makes a recorder of the dimensions of host. keeps is asked of every packet while a recording exists: one it
// reports true for never reaches the world.
func New(host *player.Host, conf Config, keeps func(p *player.Player, pk packet.Packet) bool, dims ...*world.Dimension) *Recorder {
	return &Recorder{host: host, conf: conf, keeps: keeps, dims: dims, reels: reels{dir: conf.Dir, most: int64(conf.SavedMB) << 20}}
}

// Active reports whether there is a recording, or a saved one is shown.
func (r *Recorder) Active() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asks != nil
}

// Do carries out an order and returns what to tell who gave it. It waits for the world, so it is never called on a
// region.
func (r *Recorder) Do(o Order) (string, error) {
	a, err := r.ask(request{order: o})
	return a.said, err
}

// Status returns where the recording is. It is never called on a region.
func (r *Recorder) Status() (Status, error) {
	a, err := r.ask(request{order: look})
	return a.now, err
}

// Step moves the recording by n ticks, backward for a negative n: one that is recorded stops being so then, and is
// shown. It is never called on a region.
func (r *Recorder) Step(n int) (string, error) {
	a, err := r.ask(request{ticks: n})
	return a.said, err
}

// Save saves the recording as name: the area round by, from its start to its end. The world stands still meanwhile and is
// then where it was. It is never called on a region.
func (r *Recorder) Save(by *player.Player, name string) (string, error) {
	if err := r.reels.free(name); err != nil {
		return "", err
	}
	a, err := r.ask(request{order: save, by: by})
	if err != nil || a.film == nil {
		return a.said, err
	}
	if err := r.reels.write(name, a.film); err != nil {
		return "", err
	}
	return a.said + " as " + name + ". Players are not in it. /playback replay shows it.", nil
}

// Delete deletes the recording saved as name. Runs: anywhere.
func (r *Recorder) Delete(name string) (string, error) {
	if err := r.reels.remove(name); err != nil {
		return "", err
	}
	return name + " is deleted.", nil
}

// begin has run hold the world on a goroutine of its own, taking orders until it returns, and waits until it began.
func (r *Recorder) begin(run func(started chan<- error)) error {
	r.mu.Lock()
	if r.asks != nil {
		r.mu.Unlock()
		return ErrBusy
	}
	r.asks, r.done = make(chan request), make(chan struct{})
	r.mu.Unlock()
	started := make(chan error, 1)
	go run(started)
	return <-started
}

// over ends what begin began.
func (r *Recorder) over() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asks, r.arrived = nil, nil
	close(r.done)
}

// ask hands q to the recording, starting one for Record.
func (r *Recorder) ask(q request) (answer, error) {
	q.reply = make(chan answer, 1)
	r.mu.Lock()
	asks, done := r.asks, r.done
	r.mu.Unlock()
	if asks == nil {
		if q.ticks != 0 || q.order != Record {
			return answer{}, ErrNoRecording
		}
		if err := r.begin(r.run); err != nil {
			return answer{}, err
		}
		return answer{said: fmt.Sprintf("Recording, for at most %v.", r.conf.Length)}, nil
	}
	select {
	case asks <- q:
		a := <-q.reply
		if q.order == Stop && q.ticks == 0 {
			<-done // the world runs by itself again
		}
		return a, nil
	case <-done:
		return answer{}, ErrNoRecording
	}
}

// tap takes the packets of the players while a recording exists (player.InputTap).
func (r *Recorder) tap(p *player.Player, pk packet.Packet) bool {
	if r.keeps(p, pk) {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.live {
		r.arrived = append(r.arrived, input{p, pk})
	}
	return true
}

// take returns what players sent since the last call and whether it counts from now on.
func (r *Recorder) take(live bool) []input {
	r.mu.Lock()
	defer r.mu.Unlock()
	in := r.arrived
	r.arrived, r.live = nil, live
	return in
}

// hold holds the world: every dimension and what the Host does beside them. release lets it go.
func (r *Recorder) hold() (*session, error) {
	s := &session{r: r}
	for _, d := range r.dims {
		h, ok := d.Hold()
		if !ok {
			s.release()
			return nil, ErrStopping
		}
		s.held = append(s.held, h)
	}
	tick, letGo, ok := r.host.HoldClock()
	if !ok {
		s.release()
		return nil, ErrStopping
	}
	s.hostTick, s.letGo = tick, letGo
	return s, nil
}

// run holds the world and records and plays until the recording ends.
func (r *Recorder) run(started chan<- error) {
	defer r.over()
	s, err := r.hold()
	if err != nil {
		started <- err
		return
	}
	s.live = true
	sched := r.dims[0].Scheduler()
	frozen := sched.Frozen()
	length := sched.TickLength()
	s.every = max(1, int(r.conf.Distance/length))
	s.most = max(1, int(r.conf.Length/length))
	r.take(true)
	r.host.TapInput(r.tap)
	r.keep(r.unhandled())
	begin := time.Now()
	world.KeepUnsaved(s.held...)
	s.unsaved = true
	s.crowd, s.online = world.CrowdOf(s.held...), slices.Clone(r.host.Online())
	if err := s.copy(false); err != nil {
		r.letGo()
		started <- err
		s.release()
		return
	}
	s.slowest = time.Since(begin)
	started <- nil
	why := s.loop(length)
	r.letGo()
	s.control()
	sched.Freeze()
	if !frozen {
		sched.Unfreeze()
	}
	s.release()
	if why != "" {
		r.tell(why)
	}
}

// unhandled takes what the players sent before the recording out of the world's hands: the first tick has it.
func (r *Recorder) unhandled() []input {
	var in []input
	for _, p := range r.host.Online() {
		for _, pk := range p.Unhandled() {
			in = append(in, input{p, pk})
		}
	}
	return in
}

// keep puts in before what arrived since.
func (r *Recorder) keep(in []input) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.arrived = append(in, r.arrived...)
}

// letGo gives the world what players send again, and what arrived since the last tick.
func (r *Recorder) letGo() {
	r.host.TapInput(nil)
	for _, in := range r.take(false) {
		in.p.Feed(in.pk)
	}
}

// name is who the operators are told speaks.
const name = "playback"

// tell says text to every operator online.
func (r *Recorder) tell(text string) { r.host.TellOperators(name, nil, text) }

// session is a recording and where in it the world is. Its goroutine owns it.
type session struct {
	r        *Recorder
	held     []*world.Held
	hostTick func()
	letGo    func()
	// unsaved is whether the store gets nothing meanwhile (world.KeepUnsaved).
	unsaved bool
	crowd   world.Crowd
	online  []*player.Player
	// every is the ticks between two copies, most how many ticks a recording may have.
	every, most int
	// steps are the ticks recorded, copies the copies in their order, at the ticks run since the first of them.
	steps  []step
	copies []still
	size   int64
	at     int
	// live is whether the world is being recorded, players acting; otherwise the recording is shown. back is the
	// direction it plays in, paused whether it stands still.
	live, back, paused bool
	// rest is how many ticks the copy shown still stands before the one before it, playing backward.
	rest int
	// differs is the first tick that was run again and came out differently, 0 for none.
	differs int
	// slowest is the longest a recorded tick took (Status.Slowest).
	slowest time.Duration
}

// release lets the world go.
func (s *session) release() {
	if s.unsaved {
		world.SaveAgain(s.held...)
	}
	if s.letGo != nil {
		s.letGo()
	}
	for _, h := range s.held {
		h.Release()
	}
}

// quiet waits until nothing is under way outside the regions.
func (s *session) quiet() {
	for _, h := range s.held {
		h.Quiet()
	}
}

// sum is the state of every dimension as one number.
func (s *session) sum() uint64 {
	var sum uint64
	for _, h := range s.held {
		sum += h.Sum()
	}
	return sum
}

// stops is why a recording ends when the server stops.
const stops = "The recording ended: the server stops."

// loop runs the world at its pace until the recording ends, and returns why if nobody asked for it.
func (s *session) loop(length time.Duration) string {
	t := time.NewTicker(length)
	defer t.Stop()
	for {
		select {
		case q := <-s.r.asks:
			var made *film.Film
			said, over := "", false
			if q.order == save && q.ticks == 0 {
				said, made = s.save(q.by)
			} else {
				said, over = s.obey(q)
			}
			q.reply <- answer{said, Status{At: s.at, Ticks: len(s.steps), Live: s.live, Differs: s.differs, Slowest: s.slowest}, made}
			if over {
				return ""
			}
			continue
		case <-t.C:
		}
		outside := false
		for _, h := range s.held {
			came, ok := h.Yield()
			if !ok || s.r.host.Closing() {
				return stops
			}
			outside = outside || came
		}
		// The ticks do this too; while there are none, who leaves and a server that stops would wait for good.
		if s.paused && s.r.host.RunQueued() {
			outside = true
		}
		if !s.same() {
			return "The recording ended: somebody joined or left. That cannot be recorded yet."
		}
		if outside {
			if err := s.interrupted(); err != nil {
				return s.full(err)
			}
		}
		if s.paused {
			s.show()
			continue
		}
		if err := s.advance(); err != nil {
			return s.full(err)
		}
	}
}

// same reports whether the players and the parts of the world are those the recording began with.
func (s *session) same() bool {
	return world.CrowdOf(s.held...) == s.crowd && slices.Equal(s.r.host.Online(), s.online)
}

// full says why a recording cannot go on.
func (s *session) full(err error) string {
	if errors.Is(err, image.ErrTooLarge) {
		return fmt.Sprintf("The recording ended after %d ticks: it takes more than %d MB (playback-memory).", len(s.steps), s.r.conf.MemoryMB)
	}
	return "The recording ended: " + err.Error()
}

// obey carries out q; over ends the recording.
func (s *session) obey(q request) (said string, over bool) {
	if q.ticks != 0 {
		return s.move(q.ticks), false
	}
	switch q.order {
	case Record:
		if s.live {
			return "It is recording already.", false
		}
		s.cut()
		s.control()
		s.live, s.paused = true, false
		s.r.take(true)
		return fmt.Sprintf("Recording again from tick %d. What came after it is gone.", s.at), false
	case Rewind:
		s.watch()
		s.back, s.paused = false, true
		// Also when no tick was recorded yet: something may have changed the world since the first copy.
		if !s.restore(0) {
			return s.where("It cannot go back: somebody is busy with the world, or its players or loaded parts are others now. Standing still"), false
		}
		return fmt.Sprintf("Back at the start; the recording has %d ticks. /playback forward runs it, /playback record goes on from here.", len(s.steps)), false
	case Forward, Backward:
		s.watch()
		s.back, s.paused, s.rest = q.order == Backward, false, 0
		if s.back {
			return fmt.Sprintf("Playing backward from tick %d of %d.", s.at, len(s.steps)), false
		}
		return fmt.Sprintf("Playing forward from tick %d of %d.", s.at, len(s.steps)), false
	case Pause:
		s.paused = true
		return s.where("Standing still"), false
	case Resume:
		s.paused = false
		return s.where("Going on"), false
	case look:
		return "", false
	}
	return fmt.Sprintf("The recording is over. The world goes on from tick %d of %d. The slowest recorded tick took %v.", s.at, len(s.steps), s.slowest.Round(time.Millisecond)), true
}

// where says at which tick the recording is.
func (s *session) where(doing string) string {
	return fmt.Sprintf("%s at tick %d of %d.", doing, s.at, len(s.steps))
}

// move is Step.
func (s *session) move(n int) string {
	s.paused = true
	if n < 0 {
		s.watch()
	}
	if s.live {
		for range n {
			if s.advance() != nil || !s.live {
				break
			}
		}
		return s.where("Standing still")
	}
	s.seek(s.at + n)
	return s.where("Standing still")
}

// watch ends the players' part: from now on the recording is shown.
func (s *session) watch() {
	if s.live {
		s.live = false
		s.r.take(false)
	}
}

// control tells every client where the world is and lets its player act in it.
func (s *session) control() {
	for _, p := range s.r.host.Online() {
		p.Resync(true)
	}
}

// advance runs one tick of the recording, or goes one copy back.
func (s *session) advance() error {
	switch {
	case s.live && len(s.steps) >= s.most:
		s.watch()
		s.paused = true
		s.r.tell(fmt.Sprintf("The recording is full (%d ticks, playback-length) and the world stands still. /playback rewind, backwards, or stop.", len(s.steps)))
		return nil
	case s.live:
		begin := time.Now()
		defer func() { s.slowest = max(s.slowest, time.Since(begin)) }()
		in := s.r.take(true)
		s.tick(in)
		s.steps = append(s.steps, step{input: in, sum: s.sum()})
		if s.at%s.every == 0 {
			return s.copy(false)
		}
		return nil
	case s.back:
		// One copy at a time, at the speed it was recorded.
		if s.rest > 0 {
			s.rest--
			s.show()
			return nil
		}
		if was := s.at; was > 0 {
			s.restore(s.before(was - 1))
			s.rest = was - s.at
		}
		if s.at == 0 {
			s.paused = true
			s.r.tell("The recording is back at its start.")
		}
		return nil
	case s.at == len(s.steps):
		s.paused = true
		s.r.tell("The recording is at its end. /playback record goes on from here, /playback stop ends it.")
		return nil
	}
	s.again()
	return nil
}

// tick runs the next tick with what the players sent before it.
func (s *session) tick(in []input) {
	for _, i := range in {
		i.p.Feed(i.pk)
	}
	world.Tick(s.held...)
	s.hostTick()
	s.quiet()
	s.at++
}

// again runs the next tick of the recording once more and compares it with the first time, false if the world could not
// be brought to it.
func (s *session) again() bool {
	st := s.steps[s.at]
	if st.outside {
		return s.restore(s.before(s.at + 1))
	}
	s.tick(st.input)
	if s.differs == 0 && s.sum() != st.sum {
		s.differs = s.at
		s.r.tell(fmt.Sprintf("§eTick %d came out differently than the first time: something in it is not repeated exactly yet.", s.at))
	}
	return true
}

// seek brings the world to a tick of the recording, the nearest there is.
func (s *session) seek(to int) {
	to = max(0, min(to, len(s.steps)))
	if i := s.before(to); (to < s.at || s.copies[i].tick > s.at) && !s.restore(i) {
		return
	}
	for s.at < to && s.again() {
	}
}

// before returns the last copy at tick or before it.
func (s *session) before(tick int) int {
	for i := len(s.copies) - 1; i > 0; i-- {
		if s.copies[i].tick <= tick {
			return i
		}
	}
	return 0
}

// restore puts copy i back, false if it could not.
func (s *session) restore(i int) bool {
	c := s.copies[i]
	s.quiet()
	back := false
	var err error
	saveAgain := s.r.host.Rewinding()
	s.r.host.Still(func() {
		back = s.same() && world.Rewind(func() bool { err = c.img.Restore(); return err == nil }, s.crowd, s.held...)
	})
	if err != nil {
		s.r.tell("The world could not be put back, something is busy with it. Try again.")
		s.paused = true
		return false
	}
	if !back {
		return false // the next round of loop finds out and ends the recording
	}
	saveAgain()
	s.at = c.tick
	for _, p := range s.r.host.Online() {
		p.Resync(false)
	}
	s.show()
	return true
}

// show sends the clients what they do not have yet of the world standing still.
func (s *session) show() {
	for _, h := range s.held {
		h.Show()
	}
}

// interrupted deals with something not recorded having changed the world: it becomes a step of its own, which ends with
// a copy of the world, so going back before it undoes it. While the recording is shown it is dropped, as whatever is
// played next puts another copy back.
func (s *session) interrupted() error {
	if !s.live {
		s.r.tell("A console command ran while the recording is shown; the recording does not have what it did.")
		return nil
	}
	s.quiet()
	s.steps = append(s.steps, step{sum: s.sum(), outside: true})
	s.at++
	return s.copy(true)
}

// copy adds a copy of the world as it is. Unless it must, it goes without one while something is busy with the world.
func (s *session) copy(must bool) error {
	var prev *image.Image
	if n := len(s.copies); n > 0 {
		prev = s.copies[n-1].img
	}
	roots := make([]any, 0, len(s.r.dims)+1)
	for _, d := range s.r.dims {
		roots = append(roots, d)
	}
	roots = append(roots, s.r.host)
	left := int64(s.r.conf.MemoryMB) << 20
	var img *image.Image
	var err error
	s.r.host.Still(func() {
		img, err = image.Take(image.WorldRules(left), prev, roots...)
	})
	if errors.Is(err, image.ErrBusy) && prev != nil && !must {
		return nil // the next copy is not far, and running on from the last one gives the same
	}
	if err != nil {
		return err
	}
	if s.size += img.Own(); s.size > left {
		return image.ErrTooLarge
	}
	s.copies = append(s.copies, still{s.at, img})
	return nil
}

// cut drops what was recorded after the tick shown.
func (s *session) cut() {
	s.steps = s.steps[:s.at]
	for n := len(s.copies); n > 1 && s.copies[n-1].tick > s.at; n-- {
		s.size -= s.copies[n-1].img.Own()
		s.copies = s.copies[:n-1]
	}
	s.differs = 0
}

// Ordered returns the words of a command a player typed, without its slash, if it is one of names.
func Ordered(pk packet.Packet, names ...string) ([]string, bool) {
	c, ok := pk.(*packet.CommandRequest)
	if !ok {
		return nil, false
	}
	words := strings.Fields(strings.TrimPrefix(c.CommandLine, "/"))
	if len(words) == 0 {
		return nil, false
	}
	for _, n := range names {
		if strings.EqualFold(words[0], n) {
			return words, true
		}
	}
	return nil, false
}
