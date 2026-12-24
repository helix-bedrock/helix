package player

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/helix-bedrock/protocol"
)

// The text of a refused item stack request, for the debug log: what the client asked for beside
// what the server holds.

// logRefusedRequest logs a refused request with its status. The text is only made when the
// debug log is on: a client can send many big requests that are refused.
func (p *Player) logRefusedRequest(req protocol.ItemStackRequest, status uint8) {
	if !p.s.log.Enabled(context.Background(), slog.LevelDebug) {
		return
	}
	p.s.log.Debug("item stack request refused", "name", p.name, "status", status, "request", describeStackRequest(req), "server", p.describeServerSlots(req))
}

// maxDescribedActions is how many actions of a request the debug log shows.
const maxDescribedActions = 64

// describeStackRequest is a request's first maxDescribedActions actions as text, for the debug
// log.
func describeStackRequest(req protocol.ItemStackRequest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "id=%d", req.RequestID)
	for i, a := range req.Actions {
		if i == maxDescribedActions {
			fmt.Fprintf(&b, " and %d more", len(req.Actions)-i)
			break
		}
		fmt.Fprintf(&b, " %T%+v", a, a)
	}
	return b.String()
}

// requestSlots is every slot a request's moving actions name, as the client sent them.
func requestSlots(req protocol.ItemStackRequest) []protocol.StackRequestSlotInfo {
	var out []protocol.StackRequestSlotInfo
	for _, a := range req.Actions {
		switch a := a.(type) {
		case *protocol.TakeStackRequestAction:
			out = append(out, a.Source, a.Destination)
		case *protocol.PlaceStackRequestAction:
			out = append(out, a.Source, a.Destination)
		case *protocol.SwapStackRequestAction:
			out = append(out, a.Source, a.Destination)
		case *protocol.DropStackRequestAction:
			out = append(out, a.Source)
		case *protocol.DestroyStackRequestAction:
			out = append(out, a.Source)
		case *protocol.ConsumeStackRequestAction:
			out = append(out, a.Source)
		}
	}
	return out
}

// describeServerSlots is what the server holds in each slot a refused request names,
// next to the network ID the client gave, for the debug log: a refusal from a client
// and server that disagree on a slot shows which slot and since when.
func (p *Player) describeServerSlots(req protocol.ItemStackRequest) string {
	var b strings.Builder
	for _, info := range requestSlots(req) {
		fmt.Fprintf(&b, " [container=%d slot=%d client=%d", info.Container.ContainerID, info.Slot, info.StackNetworkID)
		if info.Container.ContainerID == protocol.ContainerDynamic {
			b.WriteString(" server=storage]")
			continue
		}
		ref, ok := p.slot(&p.inventory, info.Container.ContainerID, info.Slot)
		if !ok {
			b.WriteString(" server=no such slot]")
			continue
		}
		s := *ref.stack
		fmt.Fprintf(&b, " server=%s x%d id=%d]", s.Name, s.Count, s.NetID)
	}
	return b.String()
}
