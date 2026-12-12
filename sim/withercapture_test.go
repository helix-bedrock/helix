package sim

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/player"
	"github.com/helix-bedrock/protocol/login"
)

// TestWitherCapture records the wither scene of Internal-Tools/bds-oracle/scenes/wither
// (rejoin.sh) on Helix, in the capture tool's format, so witherdump prints Helix and BDS
// alike: helix-j1.bin sees the wither summoned 4 up and 10 ahead and stays 40 seconds,
// then helix-j2.bin joins 12 seconds later and stays 15. It runs only with
// HELIX_WITHER_CAPTURE set to the folder to write to, as it takes about 70 seconds.
func TestWitherCapture(t *testing.T) {
	dir := os.Getenv("HELIX_WITHER_CAPTURE")
	if dir == "" {
		t.Skip("set HELIX_WITHER_CAPTURE to a folder to record the wither scene")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	w, err := Start(ctx, Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat latencies
	join := func(name string, seed uint64) (*Bot, func()) {
		f, err := os.Create(filepath.Join(dir, "helix-"+name+".bin"))
		if err != nil {
			t.Fatal(err)
		}
		out := bufio.NewWriter(f)
		b, err := joinCapturing(ctx, w.memory, login.IdentityData{Identity: uuid.NewString(), DisplayName: name}, uuid.NewString(), seed, &lat, out)
		if err != nil {
			t.Fatal(err)
		}
		return b, func() {
			_ = b.Close()
			time.Sleep(100 * time.Millisecond) // the reader's last write
			if err := out.Flush(); err != nil {
				t.Error(err)
			}
			if err := f.Close(); err != nil {
				t.Error(err)
			}
		}
	}
	j1, done1 := join("j1", 1)
	time.Sleep(4 * time.Second)
	onPlayer(ctx, t, w, j1, func(p *player.Player) {
		p.SetGameMode(player.GameModeCreative)
		if _, ok := p.Host().SpawnMob(p.Dimension(), entityname.Wither, p.Position().Add(mgl32.Vec3{0, 4, 10}), 0); !ok {
			t.Error("no wither")
		}
	})
	time.Sleep(36 * time.Second)
	done1()
	time.Sleep(12 * time.Second)
	_, done2 := join("j2", 2)
	time.Sleep(15 * time.Second)
	done2()
}
