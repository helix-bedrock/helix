package player

import (
	"testing"

	"github.com/helix-bedrock/helix/block/spawner"
)

// teachTrials gives a host the trial spawner configs, which it needs to make block entities.
func teachTrials(t testing.TB, h *Host) {
	t.Helper()
	trials, err := spawner.LoadConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if h.game == nil {
		h.game = &gameplay{gameTables: &gameTables{}}
	}
	h.game.trials = trials
}

// trialHost is a host that knows the trial spawner configs and nothing else.
func trialHost(t testing.TB) *Host {
	t.Helper()
	h := (&Host{}).putOn(&Server{})
	teachTrials(t, h)
	return h
}
