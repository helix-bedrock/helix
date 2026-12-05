// Package chat is Helix's chat. It is one of Helix's own plugins, built only on the public API
// as any plugin could be: the server lists it as "chat", it is turned off and on like any
// other, and a plugin of the server's named "chat" takes its place. Its rules are Helix's own.
//
// A message a player sends goes to the global owner, which owns chat (RFC 0002). There the
// Chat event fires, one message at a time in the order they came, and the message goes to the
// recipients its listeners leave, as the client's own "<name> message" line or in a format of
// a listener's.
package chat

import (
	"math"
	"slices"

	"github.com/helix-bedrock/helix/player"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Chat is a player sending a chat message. Listen with OnChat or player.Listen, in any mode.
var Chat = player.NewEvent[Event]()

// Event is a player sending a chat message. It fires on the global owner, so listeners in the
// default mode run there, one message at a time.
type Event struct {
	player.Cancellable
	// Player is who sent the message.
	Player *player.Player
	// Message is the message, as the player sent it unless a listener changed it. Empty sends
	// nothing.
	Message string
	// Recipients are who gets the message: everyone online, the sender too, unless a listener
	// changes them.
	Recipients []*player.Player
	// Format, when set, makes the line each recipient is shown, in place of the client's own
	// "<name> message": a rank before the name, colours, or a different line for each
	// recipient. It runs on the global owner, once for each recipient.
	Format func(to *player.Player) string
}

// Where is where the sender was at the end of its last tick, so listeners may be scoped
// (player.InDimension, player.InArea). Runs: anywhere.
func (e *Event) Where() (*world.Dimension, cube.Pos) {
	if e.Player == nil {
		return nil, cube.Pos{}
	}
	st := e.Player.State()
	if st.Region == nil {
		return nil, cube.Pos{}
	}
	at := st.Position
	return st.Region.Dimension(), cube.Pos{int(math.Floor(float64(at[0]))), int(math.Floor(float64(at[1]))), int(math.Floor(float64(at[2])))}
}

// OnChat listens to chat messages.
func OnChat(s *player.Setup, fn func(e *Event), p player.Priority, opts ...player.ListenOption) error {
	return player.Listen(s, Chat, fn, p, opts...)
}

// Register adds Helix's chat to a Setup: chat messages from players go to the global owner
// through toGlobal, which runs a function there (a plugin's Tasks().Run), and are sent on
// from there.
func Register(s *player.Setup, toGlobal func(fn func())) error {
	return player.Handle(s, func(p *player.Player, pk *packet.Text) {
		if pk.TextType != packet.TextTypeChat || pk.Message == "" {
			return
		}
		// The client's own SourceName and XUID are not trusted: the server says who spoke.
		msg := pk.Message
		toGlobal(func() { Send(p, msg) })
	})
}

// Send sends msg from p as a chat message: Chat fires, then the message goes to the
// recipients the listeners leave. Nothing is sent for a player that left. Runs: the global
// owner.
func Send(p *player.Player, msg string) {
	if p == nil || p.Left() {
		return
	}
	h := p.Host()
	e := Event{Player: p, Message: msg, Recipients: slices.Clone(h.Online())}
	if Chat.Has(h) {
		Chat.Fire(h, &e)
	}
	if e.Cancelled() || e.Message == "" {
		return
	}
	var line *packet.Text
	if e.Format == nil {
		line = &packet.Text{TextType: packet.TextTypeChat, SourceName: p.Name(), Message: e.Message, XUID: p.XUID()}
	}
	for _, to := range e.Recipients {
		if to == nil || to.Left() {
			continue
		}
		if e.Format != nil {
			to.Send(&packet.Text{TextType: packet.TextTypeRaw, Message: e.Format(to)})
			continue
		}
		to.Send(line)
	}
}
