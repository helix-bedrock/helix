package player

import (
	"bytes"
	"testing"

	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// TestSharedRawEncodesOnce checks a shared packet is encoded once, gives the same bytes
// as encoding it directly, and is encoded again once the server swaps it.
func TestSharedRawEncodesOnce(t *testing.T) {
	s := (&Host{}).putOn(&Server{})
	pk := &packet.TrimData{Patterns: []protocol.TrimPattern{{ItemName: "minecraft:x", PatternID: "x"}}}
	a, err := s.sharedRaw.encoded(s, pk)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := packet.NewRawWriter(0).Encode(pk)
	if !bytes.Equal(a, want) {
		t.Fatalf("shared bytes %x, want %x", a, want)
	}
	if b, _ := s.sharedRaw.encoded(s, pk); &b[0] != &a[0] {
		t.Fatal("same packet encoded twice")
	}
	edited := &packet.TrimData{}
	if b, _ := s.sharedRaw.encoded(s, edited); bytes.Equal(a, b) {
		t.Fatal("swapped packet served the old bytes")
	}
}
