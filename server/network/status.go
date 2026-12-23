package network

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Status is what the server list shows.
type Status struct {
	// Name is the first line, the MOTD.
	Name string
	// LevelName is the second line on LAN.
	LevelName string
	// Players and MaxPlayers are the player counts.
	Players, MaxPlayers int
	// GameMode is the number of the world's default game mode.
	GameMode int32
	// ServerID identifies the server to clients that ping it.
	ServerID int64
	// Port and PortV6 are the IPv4 and IPv6 ports.
	Port, PortV6 uint16
	// Hardcore says the world is hardcore.
	Hardcore bool
	// OnlineAuth says signed-in players' tokens are checked, and SelfSignedAuth
	// that players who are not signed in are taken.
	OnlineAuth, SelfSignedAuth bool
}

// gameModeWords are the words server lists have for the game modes a world can start players in.
var gameModeWords = map[int32]string{
	packet.GameTypeSurvival: "Survival", packet.GameTypeCreative: "Creative", packet.GameTypeAdventure: "Adventure",
}

// gameModeUnknown is written for any other game mode.
const gameModeUnknown = "Unknown"

// gameModeWord is the word for the status's game mode.
func (s Status) gameModeWord() string { return cmp.Or(gameModeWords[s.GameMode], gameModeUnknown) }

// pong is the status in the RakNet pong format, which NetherNet's status
// endpoint reads too. ';' would end a field, so it is removed from names.
func (s Status) pong() []byte {
	clean := func(v string) string { return strings.ReplaceAll(v, ";", "") }
	return fmt.Appendf(nil, "MCPE;%s;%d;%s;%d;%d;%d;%s;%s;%d;%d;%d;0;",
		clean(s.Name), protocol.CurrentProtocol, protocol.CurrentVersion, s.Players, s.MaxPlayers,
		s.ServerID, clean(s.LevelName), s.gameModeWord(), s.GameMode, s.Port, s.PortV6)
}
