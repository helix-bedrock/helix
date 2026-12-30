package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"

	"github.com/helix-bedrock/helix/debug/sim"
)

const (
	// unknownCommit stands for the commit of a program built without version control.
	unknownCommit = "unknown"
	// vcsRevision and vcsModified are the build settings Go keeps the commit and its changes in.
	vcsRevision = "vcs.revision"
	vcsModified = "vcs.modified"
	// crowdView is the chunk radius the crowd's players ask for unless -view says otherwise.
	crowdView = 8
)

// crowdOptions are the flags of the crowd benchmark.
type crowdOptions struct {
	// kind is sim.CrowdShort or sim.CrowdFull, empty for no crowd run.
	kind string
	// steps replaces the kind's steps and history is the file the run is added to.
	steps, history string
	// noise is how much slower a run must be than the last to be called so.
	noise float64
	// conf holds what the flags change of the kind's configuration, zero for its own.
	conf sim.CrowdConfig
}

// flags registers the flags.
func (o *crowdOptions) flags() {
	flag.StringVar(&o.kind, "crowd", "", "run the crowd benchmark: short (50 players) or full (steps up to 400)")
	flag.StringVar(&o.steps, "crowdsteps", "", "comma-separated player counts in place of the crowd run's own")
	flag.StringVar(&o.conf.Mix, "mix", "", "share of each role in the crowd, such as explore=50,town=50 (empty: the roles' own)")
	flag.DurationVar(&o.conf.Settle, "settle", 0, "how long each crowd step runs before it is measured (0: the run's own)")
	flag.DurationVar(&o.conf.Hold, "hold", 0, "how long each crowd step is measured (0: the run's own)")
	flag.Float64Var(&o.conf.ForeignCores, "foreign", 0, "cores other programs may use before a crowd run is not valid (0: the run's own)")
	flag.StringVar(&o.conf.Profiles, "profiles", "", "folder for the profiles taken at the crowd's limit")
	flag.BoolVar(&o.conf.ProfileLast, "profilelast", false, "take the profiles after the last crowd step even when the limit is not reached")
	flag.StringVar(&o.conf.Commit, "commit", "", "commit measured (empty: the one the program was built from)")
	flag.StringVar(&o.history, "history", "", "file the crowd run is added to and compared with")
	flag.Float64Var(&o.noise, "noise", sim.DefaultNoise, "share by which a crowd run must be slower than the last valid one to be called slower")
}

// config is the kind's own configuration with what the flags changed.
func (o *crowdOptions) config() (sim.CrowdConfig, error) {
	if o.kind != sim.CrowdShort && o.kind != sim.CrowdFull {
		return sim.CrowdConfig{}, fmt.Errorf("no crowd run %q: %s or %s", o.kind, sim.CrowdShort, sim.CrowdFull)
	}
	c := sim.DefaultCrowd(o.kind == sim.CrowdShort)
	c.Mix, c.Profiles, c.ProfileLast, c.Commit = o.conf.Mix, o.conf.Profiles, o.conf.ProfileLast, o.conf.Commit
	if o.conf.Settle > 0 {
		c.Settle = o.conf.Settle
	}
	if o.conf.Hold > 0 {
		c.Hold = o.conf.Hold
	}
	if o.conf.ForeignCores > 0 {
		c.ForeignCores = o.conf.ForeignCores
	}
	if c.Commit == "" {
		c.Commit = builtFrom()
	}
	if o.steps != "" {
		steps, err := parseCounts(o.steps)
		if err != nil {
			return c, err
		}
		c.Steps = steps
	}
	return c, nil
}

// builtFrom is the commit the program was built from, with a + for changes on top.
func builtFrom() string {
	commit, changed := unknownCommit, ""
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case vcsRevision:
				commit = s.Value[:min(len(s.Value), 8)]
			case vcsModified:
				if modified, _ := strconv.ParseBool(s.Value); modified {
					changed = "+"
				}
			}
		}
	}
	return commit + changed
}

// runCrowd runs the crowd benchmark, prints its table and adds it to the history.
func runCrowd(o options) error {
	cc, err := o.crowd.config()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	o.conf.BotProcess = []string{self, botClient}
	if o.conf.BotView == 0 {
		o.conf.BotView = crowdView
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	rep, err := sim.RunCrowd(ctx, o.conf, cc, func(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) })
	if len(rep.Steps) > 0 {
		err = errors.Join(err, sim.WriteCrowd(os.Stdout, rep))
	}
	if err != nil || o.crowd.history == "" {
		return err
	}
	against, slower, err := rep.Remember(o.crowd.history, o.crowd.noise)
	switch {
	case err != nil:
		return err
	case len(rep.Invalid) > 0:
		fmt.Println("not compared: the run is not valid")
	case against == "":
		fmt.Println("nothing to compare with yet")
	case len(slower) == 0:
		fmt.Printf("no slower than %s\n", against)
	default:
		fmt.Printf("SLOWER than %s:\n", against)
		for _, s := range slower {
			fmt.Println("  " + s)
		}
	}
	return nil
}
