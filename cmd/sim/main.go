// Command sim runs load test scenarios on the real server and prints what they cost: region
// tick times, the parts of the tick, allocations and garbage collector CPU. Each count runs
// on a fresh server in a temporary folder, with no network.
//
//	go run ./cmd/sim -list
//	go run ./cmd/sim -scenario tnt -n 0,100,1000
//	go run ./cmd/sim -scenario all -n 0,1000 -cores 4 -json results.json
//
// With -crowd it runs the crowd benchmark instead: survival players of many kinds on real terrain,
// step by step until the server falls behind.
//
//	sim -crowd short
//	sim -crowd full -history crowd.jsonl -profiles profiles
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	_ "net/http/pprof" //nolint:gosec // served only with -pprof, on the address given
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
)

// botClient, as the first argument, makes this process the bots of a run with -botproc.
const botClient = "-botclient"

func main() {
	if len(os.Args) > 1 && os.Args[1] == botClient {
		serve, args := sim.ServeBots, os.Args[2:]
		if len(args) > 0 && args[0] == sim.CrowdProcess {
			serve, args = sim.ServeCrowd, args[1:]
		}
		if err := serve(context.Background(), args, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "sim: bots:", err)
			os.Exit(1) //nolint:forbidigo // the run reads the exit status, and ServeBots has cleaned up
		}
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "sim:", err)
		os.Exit(1) //nolint:forbidigo // scripts read the tool's exit status, and run has cleaned up
	}
}

// options are the command line flags.
type options struct {
	scenario, counts, jsonPath string
	ticksPath, slowTrace       string
	slowOver                   time.Duration
	list, botProc              bool
	logLevel, memProfile       string
	cpuProfile, pprofAddr      string
	size                       int
	conf                       sim.Config
	crowd                      crowdOptions
}

// parseFlags reads the command line.
func parseFlags() options {
	var o options
	flag.StringVar(&o.scenario, "scenario", "idle", "scenario name, or all")
	flag.StringVar(&o.counts, "n", "0,100,1000", "comma-separated unit counts; each runs on a fresh server")
	flag.StringVar(&o.jsonPath, "json", "", "also write the reports as JSON to this file")
	flag.StringVar(&o.ticksPath, "ticks", "", "write every measured region tick as CSV to this file: region, start and length in us, entities, then each phase")
	flag.StringVar(&o.slowTrace, "slowtrace", "", "write the execution trace around the first tick longer than -slow to this file")
	flag.DurationVar(&o.slowOver, "slow", world.TickDuration, "how long a tick must take for -slowtrace")
	flag.BoolVar(&o.botProc, "botproc", false, "run the bots in a process of their own, so heap and CPU are the server's alone")
	flag.BoolVar(&o.list, "list", false, "list the scenarios and exit")
	flag.IntVar(&o.size, "size", 0, "side in blocks of the loaded square (0: the scenario's own)")
	flag.IntVar(&o.conf.Cores, "cores", 0, "tick cores (0: one per CPU)")
	flag.StringVar(&o.conf.WorldType, "world", "", "world type (empty: flat)")
	flag.DurationVar(&o.conf.Warmup, "warmup", sim.DefaultWarmup, "how long the load runs before measuring")
	flag.DurationVar(&o.conf.Measure, "measure", sim.DefaultMeasure, "how long the load is measured")
	flag.Func("view", "chunk radius the bots ask for (0: 4)", func(s string) error {
		n, err := strconv.ParseInt(s, 10, 32)
		o.conf.BotView = int32(n)
		return err
	})
	flag.StringVar(&o.logLevel, "log", "error", "server log level: debug, info, warn or error")
	flag.StringVar(&o.cpuProfile, "cpuprofile", "", "write a CPU profile of the whole run (every count, server start included) to this path")
	flag.StringVar(&o.memProfile, "memprofile", "", "write a heap profile at the end of each run to this path, with scenario and n added")
	flag.StringVar(&o.pprofAddr, "pprof", "", "serve net/http/pprof on this address (such as localhost:6061) while running, for heap profiles mid-run")
	o.crowd.flags()
	flag.Parse()
	if o.memProfile != "" {
		o.conf.HeapProfile = heapProfile(o.memProfile)
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(o.logLevel)); err == nil {
		o.conf.Log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	}
	return o
}

func run() error {
	o := parseFlags()
	if o.list {
		return listScenarios(os.Stdout)
	}
	if o.pprofAddr != "" {
		go servePprof(o.pprofAddr)
	}
	if o.crowd.kind != "" {
		return runCrowd(o)
	}
	scenarios, err := pick(o.scenario, o.size)
	if err != nil {
		return err
	}
	counts, err := parseCounts(o.counts)
	if err != nil {
		return err
	}
	if o.botProc {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		o.conf.BotProcess = []string{self, botClient}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if o.cpuProfile != "" {
		end, err := sim.StartCPUProfile(o.cpuProfile)
		if err != nil {
			return err
		}
		defer end()
	}
	if o.ticksPath != "" {
		f, err := os.Create(o.ticksPath)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		o.conf.Ticks = f
	}
	if o.slowTrace != "" {
		f, err := os.Create(o.slowTrace)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		st, err := sim.NewSlowTrace(f, o.slowOver)
		if err != nil {
			return err
		}
		defer func() { _ = st.Close() }()
		o.conf.SlowTrace = st
	}
	var all []sim.Report
	for _, sc := range scenarios {
		fmt.Fprintf(os.Stderr, "running %s for n=%s...\n", sc.Name, o.counts)
		reps, err := sim.Sweep(ctx, o.conf, sc, counts)
		all = append(all, reps...)
		if err != nil {
			return errors.Join(err, writeResults(all, o.jsonPath))
		}
	}
	return writeResults(all, o.jsonPath)
}

// heapProfile writes a heap profile per run to path with the scenario and count added.
func heapProfile(path string) func(sc sim.Scenario, n int) error {
	return func(sc sim.Scenario, n int) error {
		ext := filepath.Ext(path)
		f, err := os.Create(fmt.Sprintf("%s-%s-%d%s", strings.TrimSuffix(path, ext), sc.Name, n, ext))
		if err != nil {
			return err
		}
		// Twice: a sync.Pool lets go of what it holds only at the second collection, and what
		// is only in a pool is not needed.
		runtime.GC()
		runtime.GC()
		if err := pprof.WriteHeapProfile(f); err != nil {
			_ = f.Close()
			return err
		}
		return f.Close()
	}
}

// listScenarios prints every scenario's name and what it is.
func listScenarios(out io.Writer) error {
	for _, sc := range sim.Scenarios() {
		if _, err := fmt.Fprintf(out, "%-10s %s\n", sc.Name, sc.About); err != nil {
			return err
		}
	}
	return nil
}

// pick is the scenarios named, all of them for "all", with the area size set when size
// is not 0.
func pick(name string, size int) ([]sim.Scenario, error) {
	var out []sim.Scenario
	if name == "all" {
		out = sim.Scenarios()
	} else {
		sc, ok := sim.Find(name)
		if !ok {
			return nil, fmt.Errorf("no scenario %q (try -list)", name)
		}
		out = []sim.Scenario{sc}
	}
	if size > 0 {
		for i := range out {
			out[i].Size = int32(size) //nolint:gosec // a flag
		}
	}
	return out, nil
}

// parseCounts reads "0,100,1000".
func parseCounts(s string) ([]int, error) {
	parts := strings.Split(s, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 0 {
			return nil, fmt.Errorf("bad count %q in -n", p)
		}
		out = append(out, n)
	}
	return out, nil
}

// writeResults prints the table and, if asked, writes the JSON file.
func writeResults(reps []sim.Report, jsonPath string) error {
	if len(reps) == 0 {
		return nil
	}
	if err := sim.WriteTable(os.Stdout, reps); err != nil {
		return err
	}
	if jsonPath == "" {
		return nil
	}
	data, err := json.MarshalIndent(reps, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(jsonPath, data, 0o600)
}

// servePprof serves net/http/pprof's handlers on addr until the process exits.
func servePprof(addr string) {
	srv := &http.Server{Addr: addr, ReadHeaderTimeout: time.Minute}
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, "sim: profiler stopped:", err)
	}
}
