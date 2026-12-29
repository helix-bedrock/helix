// Command helix runs a Helix server with the default configuration.
package main

import (
	"context"
	"flag"
	"io"
	"log/slog"
	"net/http"
	_ "net/http/pprof" //nolint:gosec // served only with -pprof, on the address given
	"os"
	"os/signal"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/debug/memwatch"
	"github.com/helix-bedrock/world/convert"
)

func main() {
	settings := flag.String("config", "server.properties", "the server settings file, in BDS's server.properties format; written with the defaults if missing")
	debug := flag.Bool("debug", false, "log every packet players send, and other details")
	trace := flag.String("trace", "", "log these packets whole, both ways, comma-separated, such as Interact,ItemStackRequest,ItemStackResponse")
	logFile := flag.String("log-file", "", "also write the log to this file, so nothing scrolls away")
	testcmds := flag.Bool("testcmds", false, "let anyone use /gm and /itemtest and show a countdown over dropped items, for in-game testing")
	publicIP := flag.String("public-ip", "", "BDS's server-public-ip: this network's public IP, so players outside it can join; forward TCP 19132 and the UDP ports on the router")
	udpPort := flag.Uint("udp-port", 0, "carry every connection over this one UDP port, so one forwarded port is enough; not something BDS can do")
	portMappings := flag.String("port-mappings", "", "BDS's server-port-mappings: public:local single UDP ports")
	nethernetID := flag.String("nethernet-id", "", "BDS's nethernet-id, a UUID: sign in to Microsoft's signaling service as this")
	applicationID := flag.String("application-id", "", "BDS's application-id: your Azure application, which signs in with AppCertificate.pfx")
	applicationTenantID := flag.String("application-tenant-id", "", "BDS's application-tenant-id: your Azure application's tenant")
	lan := flag.Bool("lan", true, "answer players looking for games on this network")
	udpPorts := flag.String("udp-ports", "", "BDS's server-udp-ports: each connection takes its own UDP port from these, such as 19133-19200 or 19133-19200:29133-29200 for public:local; forward them on the router")
	cpuProfile := flag.String("cpuprofile", "", "write a CPU profile to this file until the server stops, to find what makes ticks slow")
	pprofAddr := flag.String("pprof", "", "serve Go's profiler (goroutines, heap, CPU) on this address, such as localhost:6060, to see where a stuck server waits")
	exportBDS := flag.String("export-bds", "", "write the world into a new BDS world in this folder, then exit without starting the server; the server must not be running")
	memwatchDir := flag.String("memwatch-dir", "memwatch", "the memory watchdog warns in the log when the heap or goroutines keep growing and writes heap and goroutine profiles here; empty turns it off")
	tickDistance := flag.Int("tick-distance", int(helix.DefaultConfig().TickDistance), "radius in chunks kept loaded and ticked around each player, BDS's tick-distance")
	flag.Parse()
	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	var out io.Writer = os.Stderr
	if *logFile != "" {
		f, err := os.Create(*logFile)
		if err != nil {
			slog.Error("cannot open the log file", "err", err)
			return
		}
		defer func() { _ = f.Close() }()
		out = io.MultiWriter(os.Stderr, f)
	}
	log := slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: level}))
	if *cpuProfile != "" {
		stopProfile, err := startProfile(*cpuProfile)
		if err != nil {
			log.Error("cannot start the CPU profile", "err", err)
			return
		}
		defer stopProfile(log)
	}
	if *pprofAddr != "" {
		go servePprof(log, *pprofAddr)
	}
	// Ctrl-C, and on Windows Ctrl-Break and closing the window (SIGTERM), stop the server:
	// everyone is told it shut down and the world is saved. A second one kills it at once.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		stop()
	}()

	if *memwatchDir != "" {
		go memwatch.Run(ctx, memwatch.Config{Log: log.With("part", "memwatch"), Dir: *memwatchDir})
	}

	conf := helix.DefaultConfig()
	conf.Log = log
	if *trace != "" {
		conf.TracePackets = strings.Split(*trace, ",")
	}
	if err := conf.LoadProperties(*settings); err != nil {
		log.Error("cannot start", "err", err)
		return
	}
	if *exportBDS != "" {
		exportWorld(log, conf, *exportBDS)
		return
	}
	conf.NetherNet.PublicIP = *publicIP
	conf.NetherNet.UDPPort = uint16(*udpPort) //nolint:gosec // a port number
	conf.NetherNet.UDPPorts = *udpPorts
	conf.NetherNet.PortMappings = *portMappings
	conf.NetherNet.LAN = *lan
	conf.NetherNet.SignInID = *nethernetID
	conf.NetherNet.ApplicationID = *applicationID
	conf.NetherNet.ApplicationTenantID = *applicationTenantID
	// The flag wins over the settings file only when given.
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "tick-distance" {
			conf.TickDistance = int32(*tickDistance) //nolint:gosec // a small setting, checked by helix.New
		}
	})
	var testServer atomic.Pointer[helix.Server]
	conf.Setup = func(s *helix.Setup) error {
		if err := registerToolCommands(s.As(toolOwner).Player, &testServer); err != nil {
			return err
		}
		if *testcmds {
			conf.Playback.Dir = filepath.Join(conf.WorldsDir, conf.LevelName, playbackFolder)
			return setUpTestCommands(s, &testServer, conf.Playback)
		}
		return nil
	}
	srv, err := helix.New(conf)
	if err != nil {
		log.Error("cannot start", "err", err)
		return
	}
	testServer.Store(srv)
	// What is typed on the console runs as the server's owner.
	go readConsole(ctx, log.With("part", "console"), srv, os.Stdin, stop)
	if err := srv.Run(ctx); err != nil {
		log.Error("server stopped", "err", err)
	}
}

// exportWorld writes the configured world into a new BDS world in dst.
func exportWorld(log *slog.Logger, conf helix.Config, dst string) {
	dir := filepath.Join(conf.WorldsDir, conf.LevelName)
	log.Info("Exporting the world to BDS's format", "from", dir, "to", dst)
	err := helix.ExportBDSWorld(dir, dst, func(p convert.Progress) {
		log.Info("Exporting world", "phase", p.Phase, "chunks", p.Chunks, "MB", p.Bytes>>20, "time", p.Elapsed.Round(time.Second))
	})
	if err != nil {
		log.Error("export failed", "err", err)
		return
	}
	log.Info("World exported; it opens in BDS", "dir", dst)
}

// startProfile starts a CPU profile written to path; the returned func ends it once the server
// has stopped, so stop the server with Ctrl-C to keep the profile.
func startProfile(path string) (func(*slog.Logger), error) {
	f, err := os.Create(path) //nolint:gosec // the path is the operator's own flag
	if err != nil {
		return nil, err
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func(log *slog.Logger) {
		pprof.StopCPUProfile()
		if err := f.Close(); err != nil {
			log.Error("cannot write the CPU profile", "err", err)
			return
		}
		log.Info("CPU profile written", "file", path)
	}, nil
}

// servePprof serves net/http/pprof's handlers on addr until the process exits.
func servePprof(log *slog.Logger, addr string) {
	srv := &http.Server{Addr: addr, ReadHeaderTimeout: time.Minute}
	log.Info("profiler listening", "addr", "http://"+addr+"/debug/pprof/")
	if err := srv.ListenAndServe(); err != nil {
		log.Error("profiler stopped", "err", err)
	}
}
