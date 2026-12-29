package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/server/config"
)

// limitedSettings are the settings with limits: their default as a new file has it, the lowest and
// highest value, and values just outside.
var limitedSettings = map[config.Key]struct{ standard, lowest, highest, below, above string }{
	config.KeyLevelSaveInterval:      {"30s", "1s", "1h", "999ms", "61m"},
	config.KeySaveAllTimeout:         {"1m", "1s", "10m", "0s", "601s"},
	config.KeyConnectTimeout:         {"45s", "30s", "5m", "29s", "301s"},
	config.KeySignInTimeout:          {"1m", "5s", "10m", "4s", "11m"},
	config.KeySubChunkRate:           {"16384", "1024", "1048576", "1023", "1048577"},
	config.KeySkinKilobytes:          {"2048", "128", "10240", "127", "10241"},
	config.KeySkinInterval:           {"1s", "100ms", "1h", "99ms", "61m"},
	config.KeySkinRate:               {"512", "32", "1048576", "31", "1048577"},
	config.KeyPluginStopWait:         {"5s", "0s", "5m", "-1s", "6m"},
	config.KeySprintTimeout:          {"2m", "1s", "1h", "0s", "2h"},
	config.KeyOverrunLogInterval:     {"5s", "1s", "1h", "0s", "2h"},
	config.KeyPacketLimitLogInterval: {"10s", "1s", "1h", "0s", "2h"},
}

// load reads a settings file with one line into the default configuration.
func load(t *testing.T, key config.Key, value string) (helix.Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "server.properties")
	if err := os.WriteFile(path, []byte(string(key)+"="+value+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := helix.DefaultConfig()
	return c, c.LoadProperties(path)
}

// TestLimits checks each setting's default in a new file, that an empty value keeps it and that
// values outside its limits stop the start.
func TestLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.properties")
	c := helix.DefaultConfig()
	if err := c.LoadProperties(path); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for key, s := range limitedSettings {
		if !strings.Contains(string(written), "\n"+string(key)+"="+s.standard+"\n") {
			t.Errorf("a new file has no %s=%s", key, s.standard)
		}
		for _, value := range []string{s.lowest, s.standard, s.highest, ""} {
			if _, err := load(t, key, value); err != nil {
				t.Errorf("%s=%s: %v", key, value, err)
			}
		}
		for _, value := range []string{s.below, s.above, "soon"} {
			if _, err := load(t, key, value); err == nil {
				t.Errorf("%s=%s was accepted", key, value)
			}
		}
	}
}

// TestSettingsReachConfig checks that each setting changes its own field.
func TestSettingsReachConfig(t *testing.T) {
	const want = 77 * time.Second
	for key, field := range map[config.Key]func(helix.Config) time.Duration{
		config.KeyLevelSaveInterval:      func(c helix.Config) time.Duration { return c.LevelSaveInterval },
		config.KeySaveAllTimeout:         func(c helix.Config) time.Duration { return c.SaveAllTimeout },
		config.KeyConnectTimeout:         func(c helix.Config) time.Duration { return c.NetherNet.ConnectTimeout },
		config.KeySignInTimeout:          func(c helix.Config) time.Duration { return c.NetherNet.SignInTimeout },
		config.KeyPluginStopWait:         func(c helix.Config) time.Duration { return c.PluginStopWait },
		config.KeySprintTimeout:          func(c helix.Config) time.Duration { return c.SprintTimeout },
		config.KeyOverrunLogInterval:     func(c helix.Config) time.Duration { return c.OverrunLogInterval },
		config.KeyPacketLimitLogInterval: func(c helix.Config) time.Duration { return c.Network.PacketLimits.LogInterval },
	} {
		if c, err := load(t, key, want.String()); err != nil || field(c) != want {
			t.Errorf("%s: %v, %v", key, field(c), err)
		}
	}
	if c, err := load(t, config.KeyAllowList, "true"); err != nil || !c.Allowlist {
		t.Errorf("%s: %v, %v", config.KeyAllowList, c.Allowlist, err)
	}
	if c, err := load(t, config.KeySubChunkRate, "2048"); err != nil || c.SubChunkRate != 2048 {
		t.Errorf("%s: %d, %v", config.KeySubChunkRate, c.SubChunkRate, err)
	}
}
