package network_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/protocol/packet"
)

func TestGuard(t *testing.T) {
	g, now := network.NewGuard(network.GuardConfig{Pending: 5, PerAddress: 2, Burst: 3, PerSecond: 1}), time.Unix(100, 0)
	a := &net.UDPAddr{IP: net.ParseIP("2001:db8::1")}
	same := &net.UDPAddr{IP: net.ParseIP("2001:db8::2")}
	d1, ok1 := g.Enter(a, now)
	_, ok2 := g.Enter(same, now)
	_, ok3 := g.Enter(a, now)
	if !ok1 || !ok2 || ok3 {
		t.Fatal("per address limit", ok1, ok2, ok3)
	}
	d1()
	d1()
	d, ok := g.Enter(a, now)
	if !ok {
		t.Fatal("place not given back")
	}
	d()
	if _, ok := g.Enter(a, now); ok {
		t.Fatal("burst not limited")
	}
	if _, ok := g.Enter(a, now.Add(time.Second)); !ok {
		t.Fatal("credit not earned back")
	}
	local := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}
	for range 3 {
		if _, ok := g.Enter(local, now); !ok {
			t.Fatal("loopback limited")
		}
	}
	if _, ok := g.Enter(local, now); ok {
		t.Fatal("total not limited")
	}
}

// TestPacketLimits checks that a client catching up after a long hang is never over a limit, and
// that a flood is.
func TestPacketLimits(t *testing.T) {
	conf := network.DefaultPacketLimits()
	count := network.InsideLimits(inside.Open(), conf)
	for i := range 20 * 30 { // 30 s of movement and an arm swing each tick, at once
		moved, _ := count(packet.IDPlayerAuthInput, 1)
		if swung, _ := count(packet.IDAnimate, 1); moved || swung {
			t.Fatalf("over after %d", i)
		}
	}
	var now int64 = 1
	for range 20 * 600 { // then 10 minutes as usual
		now += 50
		moved, _ := count(packet.IDPlayerAuthInput, now)
		if used, _ := count(packet.IDInventoryTransaction, now); moved || used {
			t.Fatal("usual play is over")
		}
	}
	dropped, flooded := 0, false
	for range 20000 {
		over, flood := count(packet.IDInteract, now)
		if over {
			dropped++
		}
		flooded = flooded || flood
	}
	if dropped < 10000 || !flooded {
		t.Fatalf("flood of 20000: %d over, flood %v", dropped, flooded)
	}
	if n := testing.AllocsPerRun(100, func() { count(packet.IDText, now) }); n != 0 {
		t.Fatalf("%v allocs", n)
	}
}

func TestLimitLogs(t *testing.T) {
	var b bytes.Buffer
	log := network.LimitLogs(slog.New(slog.NewTextHandler(&b, nil)), 3, time.Hour)
	for range 100 {
		log.Info("again", "v", strings.Repeat("x", 100_000))
	}
	if n := strings.Count(b.String(), "again"); n != 3 || b.Len() > 4000 {
		t.Fatalf("%d lines, %d bytes", n, b.Len())
	}
}

// TestPacketLimitsFile checks a file of limits holds at once and one that is wrong changes nothing.
func TestPacketLimitsFile(t *testing.T) {
	l, err := network.New(network.Config{PacketLimits: network.DefaultPacketLimits(), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	path := filepath.Join(t.TempDir(), network.PacketLimitsFileName)
	if err := l.LoadPacketLimits(path); err != nil {
		t.Errorf("no file: %v", err)
	}
	const group = `{"limitGroups":[{"minecraftPacketIds":[9],"algorithm":{"name":"BucketPacketLimitAlgorithm","params":{"drainRatePerSec":1,"maxBucketSize":%d}}}]}`
	for size, ok := range []bool{false, true} {
		if err := os.WriteFile(path, fmt.Appendf(nil, group, size), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := l.LoadPacketLimits(path); (err == nil) != ok {
			t.Errorf("bucket size %d: %v, want success %v", size, err, ok)
		}
	}
}
