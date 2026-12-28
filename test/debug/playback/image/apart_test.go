package image_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/debug/playback/image"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
)

// TestImageBesideSaves copies a world and puts it back over and over while level.dat is saved and the clocks are told all
// the time, as the server does every so often on a goroutine of its own. The race detector says whether they meet; the
// settings of the world change in between, so there is always something to put back.
func TestImageBesideSaves(t *testing.T) {
	const rounds = 5
	w, err := sim.Start(t.Context(), sim.Config{Cores: 1, LevelSaveInterval: time.Millisecond}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	w.Dim.Scheduler().Freeze()
	h, ok := w.Dim.Hold()
	if !ok {
		t.Fatal("the dimension closed")
	}
	defer h.Release()
	tick, release, ok := w.Host.HoldClock()
	if !ok {
		t.Fatal("the server stopped")
	}
	defer release()
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Microsecond):
				w.Host.SyncClocks()
			}
		}
	}()
	defer func() { close(stop); <-stopped }()
	was := w.Host.Difficulty()
	for range rounds {
		h.Quiet()
		var img *image.Image
		w.Host.Still(func() { img, err = image.Take(image.WorldRules(0), nil, w.Dim, w.Host) })
		if err != nil {
			t.Fatal(err)
		}
		w.Host.SetDifficulty(was + 1)
		world.Tick(h)
		if tick != nil {
			tick()
		}
		h.Quiet()
		w.Host.Still(func() { err = img.Restore() })
		if err != nil {
			t.Fatal(err)
		}
		if now := w.Host.Difficulty(); now != was {
			t.Fatalf("difficulty %v after putting back a world with %v", now, was)
		}
	}
}
