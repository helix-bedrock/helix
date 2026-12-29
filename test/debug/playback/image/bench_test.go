package image_test

import (
	"testing"

	"github.com/helix-bedrock/helix/debug/playback/image"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// BenchmarkTake copies a world with every scene in it and a player: "first" as a recording starts, "next" as it does
// after every playback-copy-distance, with the ticks between two copies left out of the time.
func BenchmarkTake(b *testing.B) {
	w, err := sim.Start(b.Context(), sim.Config{}, 0)
	if err != nil {
		b.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			b.Error(err)
		}
	}()
	bots, err := w.JoinBots(b.Context(), 1, packet.GameTypeCreative)
	if err != nil {
		b.Fatal(err)
	}
	defer bots.Close()
	for _, lines := range scenes() {
		for _, line := range lines {
			w.Server.RunCommandAndWait(line)
		}
	}
	dims := w.Host.Dimensions()
	held, roots := make([]*world.Held, 0, len(dims)), make([]any, 0, len(dims)+1)
	for _, d := range dims {
		h, ok := d.Hold()
		if !ok {
			b.Fatal("the dimension closed")
		}
		defer h.Release()
		held, roots = append(held, h), append(roots, d)
	}
	hostTick, release, ok := w.Host.HoldClock()
	if !ok {
		b.Fatal("the server stopped")
	}
	defer release()
	roots = append(roots, w.Host)
	quiet := func() {
		for _, h := range held {
			h.Quiet()
		}
	}
	take := func(b *testing.B, prev *image.Image) *image.Image {
		var img *image.Image
		var err error
		w.Host.Still(func() { img, err = image.Take(image.WorldRules(0), prev, roots...) })
		if err != nil {
			b.Fatal(err)
		}
		return img
	}
	quiet()
	for i, ty := range take(b, nil).Types() {
		if i < 40 {
			b.Logf("%-70s x%-8d %d kB", ty.Type, ty.Count, ty.Bytes>>10)
		}
	}
	b.Run("first", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			b.ReportMetric(float64(take(b, nil).Size()>>10), "kB")
		}
	})
	b.Run("next", func(b *testing.B) {
		b.ReportAllocs()
		img := take(b, nil)
		for b.Loop() {
			b.StopTimer()
			for range 20 {
				world.Tick(held...)
				hostTick()
				quiet()
			}
			b.StartTimer()
			img = take(b, img)
		}
		b.ReportMetric(float64(img.Own()>>10), "own-kB")
	})
}
