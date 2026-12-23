package main

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"strings"

	"github.com/helix-bedrock/helix-data/commandword"

	"github.com/helix-bedrock/helix"
)

// maxConsoleLine is the longest console line read, in bytes; longer lines are skipped.
const maxConsoleLine = 64 << 10

// readConsole runs each line typed on the server console as a command of the server's owner
// (the Owner command level: /op, /deop, /permission and every other command) and logs what
// the command answers. "stop" while the server is still starting calls shutdown. It returns when
// in ends or ctx is done; a server with no console (in closed) simply has none.
func readConsole(ctx context.Context, log *slog.Logger, srv *helix.Server, in io.Reader, shutdown func()) {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 4096), maxConsoleLine)
	for sc.Scan() {
		if ctx.Err() != nil {
			return
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		out := srv.RunCommandAndWait(line)
		if out == nil && line == commandword.Stop {
			log.Info("Stopping the server")
			shutdown()
			return
		}
		if out == nil {
			log.Warn("The server is still starting; try the command again", "command", line)
			continue
		}
		for _, m := range out.Messages() {
			level := slog.LevelInfo
			if !m.Success {
				level = slog.LevelWarn
			}
			if m.Translate {
				log.Log(ctx, level, "Command", "command", line, "key", m.Text, "params", m.Params)
			} else {
				log.Log(ctx, level, "Command", "command", line, "text", m.Text)
			}
		}
	}
	if err := sc.Err(); err != nil {
		log.Warn("The console stopped reading", "err", err)
	}
}
