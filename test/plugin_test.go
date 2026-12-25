package test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// calls collects what plugins did, in order.
type calls struct {
	mu   sync.Mutex
	list []string
}

func (c *calls) add(s string) {
	c.mu.Lock()
	c.list = append(c.list, s)
	c.mu.Unlock()
}

// take returns what was done since the last take.
func (c *calls) take() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.list
	c.list = nil
	return out
}

// testPlugin is a plugin as a server owner would write one.
type testPlugin struct {
	helix.Plugin
	info     helix.Info
	did      *calls
	setup    func(s *helix.Setup) error
	onEnable func() error
	// explosions counts the explosions the plugin was told of.
	explosions atomic.Int32
}

func (p *testPlugin) Info() helix.Info { return p.info }

func (p *testPlugin) Setup(s *helix.Setup) error {
	p.did.add("setup " + p.info.Name)
	err := player.OnExplosionStart(s.Player, func(e *player.ExplosionStartEvent) {
		p.explosions.Add(1)
		e.Cancel()
	}, player.Normal)
	if err != nil || p.setup == nil {
		return err
	}
	return p.setup(s)
}

func (p *testPlugin) Enable() error {
	p.did.add("enable " + p.info.Name)
	if p.onEnable != nil {
		return p.onEnable()
	}
	return nil
}

func (p *testPlugin) Disable() { p.did.add("disable " + p.info.Name) }

func newTestPlugin(did *calls, name string, needs ...string) *testPlugin {
	return &testPlugin{info: helix.Info{Name: name, Description: "A test.", Version: "1.0.0", Dependencies: needs}, did: did}
}

func testConfig(t testing.TB, plugins ...helix.AnyPlugin) helix.Config {
	t.Helper()
	conf := helix.DefaultConfig()
	conf.WorldsDir, conf.Log, conf.Plugins = t.TempDir(), slog.New(slog.DiscardHandler), plugins
	conf.WorldType, conf.OnlineMode, conf.NetherNet.Enabled = "flat", false, false
	conf.Transports = []network.Transport{network.NewMemory()}
	return conf
}

// runServer starts a server and returns it once its plugins were enabled, and what stops it. However long the start
// takes on a busy machine it is waited for: one that hangs runs into go test's own timeout, which prints where.
// No block gets a random tick unless the test turns them on: copper that ages or a plant that grows while a test
// looks at it would fail it now and then.
func runServer(t testing.TB, conf helix.Config) (s *helix.Server, stop func()) {
	t.Helper()
	s, err := helix.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	s.SetRandomTickSpeed(0)
	ctx, cancel := context.WithCancel(context.Background())
	var ended error // Run's error, once done is closed
	done := make(chan struct{})
	go func() {
		defer close(done)
		ended = s.Run(ctx)
	}()
	stop = sync.OnceFunc(func() {
		cancel()
		select {
		case <-done:
			if ended != nil {
				t.Error(ended)
			}
		case <-time.After(time.Minute):
			t.Error("the server did not stop")
		}
	})
	t.Cleanup(stop)
	select {
	case <-s.Plugins().Started():
	case <-done:
		t.Fatal("the server ended before its plugins were enabled")
	}
	return s, stop
}

// waitSquare waits until the n by n chunks from chunk 0,0 on are all loaded (squareLoaded): only then
// does a command find every block in them.
func waitSquare(t testing.TB, d *world.Dimension, n int32) {
	t.Helper()
	waitFor(t, "chunks", func() (ok bool) {
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) { ok = squareLoaded(r, n) })
		return ok
	})
}

// squareLoaded reports whether the n by n chunks from chunk 0,0 on are all loaded: they come in
// any order, and blocks put in one that is not there yet are lost.
func squareLoaded(r *world.Region, n int32) bool {
	for x := range n {
		for z := range n {
			if !r.ChunkLoaded(world.ChunkPos(x*16, z*16)) {
				return false
			}
		}
	}
	return true
}

func waitFor(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited too long for %s", what)
		}
	}
}

// explode sets off an explosion and waits for its listeners.
func explode(t *testing.T, s *helix.Server) {
	t.Helper()
	done := make(chan struct{})
	s.Host().Overworld().RunAt(mcdb.ChunkPos{}, func(r *world.Region) {
		defer close(done)
		s.Host().Explode(r, &player.Explosion{Pos: mgl32.Vec3{8, 200, 8}})
	})
	select {
	case <-done:
	case <-time.After(time.Minute):
		t.Fatal("the region did not run")
	}
}

// Plugins are set up and enabled after what they depend on, turned off and on again while the
// server runs, and turned off when it stops. A plugin that is off gets no events and has no
// commands.
func TestPlugins(t *testing.T) {
	did := &calls{}
	econ, shop := newTestPlugin(did, "Economy"), newTestPlugin(did, "Shop", "economy")
	spec := command.Spec{Name: "shop", Description: "Opens the shop.", Overloads: []command.Runnable{noRun{}}}
	shop.setup = func(s *helix.Setup) error { return player.RegisterCommand(s.Player, spec) }
	s, stop := runServer(t, testConfig(t, shop, econ))
	ps := s.Plugins()
	want := func(what string, list ...string) {
		t.Helper()
		if got := did.take(); !slices.Equal(got, list) {
			t.Errorf("%s: plugins did %q, want %q", what, got, list)
		}
	}
	heard := func(what string, e, sh int32) {
		t.Helper()
		explode(t, s)
		if a, b := econ.explosions.Swap(0), shop.explosions.Swap(0); a != e || b != sh {
			t.Errorf("%s: Economy and Shop heard %d and %d explosions, want %d and %d", what, a, b, e, sh)
		}
		if _, ok := s.Host().Commands().Command("shop"); ok != (sh > 0) {
			t.Errorf("%s: /shop there: %v", what, ok)
		}
	}
	want("start", "setup Economy", "setup Shop", "enable Economy", "enable Shop")
	heard("start", 1, 1)

	if err := ps.Disable("Shop"); err != nil {
		t.Fatal(err)
	}
	want("Shop off", "disable Shop")
	heard("Shop off", 1, 0)
	if err := ps.Enable("shop"); err != nil {
		t.Fatal(err)
	}
	want("Shop on", "enable Shop")
	heard("Shop on", 1, 1)

	if err := ps.Disable("Economy"); err != nil {
		t.Fatal(err)
	}
	want("Economy off", "disable Shop", "disable Economy")
	heard("Economy off", 0, 0)
	if err := ps.Enable("Shop"); !errors.Is(err, helix.ErrPluginNeeds) {
		t.Errorf("enabled Shop without Economy: %v", err)
	}
	if err := errors.Join(ps.Enable("Economy"), ps.Enable("Shop"), ps.Enable("Shop")); err != nil {
		t.Fatal(err)
	}
	want("both on", "enable Economy", "enable Shop")
	heard("both on", 1, 1)

	if err := ps.Enable("Nothing"); !errors.Is(err, helix.ErrNoPlugin) {
		t.Errorf("enabled a plugin there is not: %v", err)
	}
	if pl, ok := ps.Find("SHOP"); !ok || pl != helix.AnyPlugin(shop) || shop.Server() != s || shop.Name() != "Shop" || shop.Log() == nil {
		t.Error("Find did not give the plugin back with its server")
	}
	stop()
	want("stop", "disable Shop", "disable Economy")
}

type noRun struct{}

func (noRun) Run(command.Source, *command.Output) {}

// A plugin whose Enable fails or panics is off, as are those that need it; the rest run.
func TestPluginEnableFails(t *testing.T) {
	did := &calls{}
	bad, panics, needs, good := newTestPlugin(did, "Bad"), newTestPlugin(did, "Panics"), newTestPlugin(did, "Needs", "Bad"), newTestPlugin(did, "Good")
	bad.onEnable = func() error { return errors.New("no database") }
	panics.onEnable = func() error { panic("boom") }
	s, _ := runServer(t, testConfig(t, good, bad, panics, needs))
	explode(t, s)
	for _, p := range []*testPlugin{good, bad, panics, needs} {
		st, _ := s.Plugins().Status(p.info.Name)
		if on := p == good; (st.State == helix.PluginOn) != on || (p.explosions.Load() > 0) != on {
			t.Errorf("%s is %v and heard %d explosions", p.info.Name, st.State, p.explosions.Load())
		}
	}
}

// Plugins that cannot work stop the server from being made, and the error says why.
func TestPluginErrors(t *testing.T) {
	did := &calls{}
	noInfo := newTestPlugin(did, "NoInfo")
	noInfo.info.Description = ""
	setupPanics := newTestPlugin(did, "SetupPanics")
	setupPanics.setup = func(*helix.Setup) error { panic("boom") }
	var null *testPlugin
	for want, plugins := range map[string][]helix.AnyPlugin{
		`"Shop" needs plugin "Economy"`: {newTestPlugin(did, "Shop", "Economy")},
		"depends on itself":             {newTestPlugin(did, "A", "B"), newTestPlugin(did, "B", "A")},
		"two plugins":                   {newTestPlugin(did, "A"), newTestPlugin(did, "a")},
		"has characters":                {newTestPlugin(did, "Two Words")},
		"no Name":                       {newTestPlugin(did, "")},
		"no Description":                {noInfo},
		"the engine's own":              {newTestPlugin(did, "Minecraft")},
		"is nil":                        {nil},
		"Info panicked":                 {null},
		"Setup panicked":                {setupPanics},
	} {
		if _, err := helix.New(testConfig(t, plugins...)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want one with %q", err, want)
		}
	}
}

// A plugin that panics too often is turned off with those that need it. Without a limit it
// goes on.
func TestPluginPanicLimit(t *testing.T) {
	for _, limit := range []int{0, 3} {
		did := &calls{}
		bad, needs := newTestPlugin(did, "Bad"), newTestPlugin(did, "Needs", "Bad")
		bad.setup = func(s *helix.Setup) error {
			return player.OnExplosionStart(s.Player, func(*player.ExplosionStartEvent) { panic("boom") }, player.Last)
		}
		conf := testConfig(t, bad, needs)
		conf.PluginPanics = helix.PanicLimit{Count: limit}
		s, stop := runServer(t, conf)
		explode(t, s)
		explode(t, s)
		if st, _ := s.Plugins().Status("Bad"); st.State != helix.PluginOn || st.Panics != 2 {
			t.Errorf("limit %d: Bad is %v after %d panics", limit, st.State, st.Panics)
		}
		explode(t, s)
		if limit > 0 {
			waitFor(t, "both plugins to be off", func() bool {
				a, _ := s.Plugins().Status("Bad")
				b, _ := s.Plugins().Status("Needs")
				return a.State == helix.PluginOff && b.State == helix.PluginOff
			})
		} else if st, _ := s.Plugins().Status("Bad"); st.State != helix.PluginOn || st.Panics != 3 {
			t.Errorf("no limit: Bad is %v after %d panics", st.State, st.Panics)
		}
		stop()
	}
}

// greedyPlugin allocates when it hears of an explosion.
type greedyPlugin struct {
	helix.Plugin
	kept []byte
}

func (*greedyPlugin) Info() helix.Info { return helix.Info{Name: "Greedy", Description: "Allocates."} }

func (p *greedyPlugin) Setup(s *helix.Setup) error {
	return player.OnExplosionStart(s.Player, func(e *player.ExplosionStartEvent) {
		for range 64 {
			p.kept = make([]byte, 1<<20)
		}
		e.Cancel()
	}, player.Normal)
}

// What a plugin allocates and the time it takes are known, and nobody else's.
func TestPluginCosts(t *testing.T) {
	other := newTestPlugin(&calls{}, "Other")
	s, _ := runServer(t, testConfig(t, &greedyPlugin{}, other))
	for range 8 * plugin.SampleEvery {
		explode(t, s)
		if st, _ := s.Plugins().Status("Greedy"); st.Time > 0 {
			break
		}
	}
	// The profile has what was allocated before the last collections.
	runtime.GC()
	runtime.GC()
	allocs := s.Plugins().Allocs()
	if got := allocs["Greedy"].Bytes; got < 32<<20 {
		t.Errorf("Greedy allocated %d bytes, want 64 MB or more", got)
	}
	if got := allocs["Other"].Bytes; got > 8<<20 {
		t.Errorf("Other allocated %d bytes, want next to none", got)
	}
	if st, _ := s.Plugins().Status("Greedy"); st.Time <= 0 || st.Calls <= 0 {
		t.Errorf("Greedy took %v in %d calls", st.Time, st.Calls)
	}
}

// A plugin's tasks run on the server's tick and in the background, end with it, and are
// waited for when the server stops.
func TestPluginTasks(t *testing.T) {
	p := newTestPlugin(&calls{}, "Tasks")
	var ticks atomic.Int32
	var ended atomic.Bool
	started := make(chan struct{}, 2)
	p.onEnable = func() error {
		p.Tasks().Every(world.TickDuration, func() { ticks.Add(1) })
		p.Tasks().Async().Run(func(ctx context.Context) {
			started <- struct{}{}
			<-ctx.Done()
			ended.Store(true)
		})
		return nil
	}
	s, stop := runServer(t, testConfig(t, p))
	waitFor(t, "ticks", func() bool { return ticks.Load() > 2 })
	<-started
	if err := s.Plugins().Disable("Tasks"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the background task to end", ended.Load)
	time.Sleep(2 * world.TickDuration)
	n := ticks.Load()
	time.Sleep(4 * world.TickDuration)
	if got := ticks.Load(); got != n {
		t.Errorf("%d ticks while off", got-n)
	}
	ended.Store(false)
	if err := s.Plugins().Enable("Tasks"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ticks again", func() bool { return ticks.Load() > n })
	<-started
	stop()
	if !ended.Load() {
		t.Error("the server stopped without waiting for the background task")
	}
}

// consoleSource runs commands as the server's owner.
type consoleSource struct{}

func (consoleSource) Name() string                              { return "Console" }
func (consoleSource) Permission() command.Permission            { return command.Owner }
func (consoleSource) Position() mgl32.Vec3                      { return mgl32.Vec3{} }
func (consoleSource) Rotation() (yaw, pitch float32)            { return 0, 0 }
func (consoleSource) Targets(command.Selector) []command.Target { return nil }

// /plugins lists the plugins and turns them on and off.
func TestPluginsCommand(t *testing.T) {
	s, _ := runServer(t, testConfig(t, newTestPlugin(&calls{}, "Shop"), newTestPlugin(&calls{}, "BigShop")))
	run := func(line, want string) {
		t.Helper()
		out := s.Host().Commands().Execute(consoleSource{}, line)
		if len(out.Messages()) == 0 || !strings.Contains(fmt.Sprint(out.Messages()), want) {
			t.Errorf("/%s: %+v, want %q", line, out.Messages(), want)
		}
	}
	is := func(name string, want helix.PluginState) func() bool {
		return func() bool { st, _ := s.Plugins().Status(name); return st.State == want }
	}
	run("plugins", "Shop 1.0.0 (on): 0.0")
	run("plugins disable bigshop", "BigShop is being disabled")
	waitFor(t, "BigShop to be off", is("BigShop", helix.PluginOff))
	run("plugins", "BigShop 1.0.0 (off)")
	run("plugins enable BigShop", "BigShop is being enabled")
	waitFor(t, "BigShop to be on", is("BigShop", helix.PluginOn))
	run("plugins disable Nothing", "syntax")
	pk := s.Host().Commands().Packet(consoleSource{})
	var offered []string
	for _, e := range pk.Enums {
		if e.Type == "plugins_plugin" {
			for _, i := range e.ValueIndices {
				offered = append(offered, pk.EnumValues[i])
			}
		}
	}
	// Helix's own plugins come first.
	if want := []string{"chat", "Shop", "BigShop"}; !slices.Equal(offered, want) {
		t.Errorf("/plugins offers %v, want %v", offered, want)
	}
}

// Helix's own plugins are on every server, listed and turned off like any other, and a
// server's plugin of the same name takes their place.
func TestBuiltinPlugins(t *testing.T) {
	s, _ := runServer(t, testConfig(t, newTestPlugin(&calls{}, "Shop")))
	st, ok := s.Plugins().Status("chat")
	if !ok || st.State != helix.PluginOn {
		t.Fatalf("chat is %+v, want on", st)
	}
	if err := s.Plugins().Disable("chat"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "chat to be off", func() bool { st, _ := s.Plugins().Status("chat"); return st.State == helix.PluginOff })

	own := newTestPlugin(&calls{}, "Chat")
	s, _ = runServer(t, testConfig(t, own))
	list := s.Plugins().List()
	if len(list) != 1 || list[0].Name != "Chat" {
		t.Fatalf("plugins are %+v, want only the server's Chat", list)
	}
}
