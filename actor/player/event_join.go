package player

import "github.com/helix-bedrock/protocol/packet"

// The messages BDS 1.26.60 shows the other players when someone joins or leaves: yellow
// translated text with the player's name as the only parameter.
const (
	JoinMessage = "§e%multiplayer.player.joined"
	QuitMessage = "§e%multiplayer.player.left"
)

// JoinEvent is a player joining the server. It fires on the global owner once the player
// is on the player list, before it gets StartGame, where BDS tells the other players
// that it joined. The joining player itself is not sent the message, as in BDS.
type JoinEvent struct {
	Player *Player
	// Message is the translation key shown to every other player, JoinMessage unless
	// changed. Empty shows nothing.
	Message string
	// Params are the message's parameters: the player's name unless changed.
	Params []string
}

// OnJoin listens to players joining. Listeners run on the global owner: they may change the
// message, send the player messages and reach it with Player.Run.
func OnJoin(s *Setup, fn func(e *JoinEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.joinEv, fn, p, opts...)
}

// QuitEvent is a player leaving the server. It fires on the global owner once the player
// is off the player list, where BDS tells the players still online that it left.
type QuitEvent struct {
	Player *Player
	// Message is the translation key shown to every player still online, QuitMessage
	// unless changed. Empty shows nothing.
	Message string
	// Params are the message's parameters: the player's name unless changed.
	Params []string
}

// OnQuit listens to players leaving. Listeners run on the global owner; the player is
// already out of the world, so only its name, identity and saved state are of use.
func OnQuit(s *Setup, fn func(e *QuitEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.quitEv, fn, p, opts...)
}

// joinMessage tells the listeners that p joined and sends the message they leave to
// everyone else on the list. Global owner only.
func (g *global) joinMessage(p *Player) {
	e := JoinEvent{Player: p, Message: JoinMessage, Params: []string{p.name}}
	if ev := &p.s.game.joinEv; ev.Has() {
		ev.fire(&e)
	}
	if e.Message == "" {
		return
	}
	g.sendOthers(p, translatedText(e.Message, e.Params))
}

// sendOthers sends pk to everyone on the list but p. Global owner only.
func (g *global) sendOthers(p *Player, pk packet.Packet) {
	for _, o := range g.order {
		if o != p {
			o.sendNow(pk)
		}
	}
}

// quitMessage tells the listeners that p left and sends the message they leave to everyone
// still on the list. Global owner only, after p is taken off it.
func (g *global) quitMessage(p *Player) {
	e := QuitEvent{Player: p, Message: QuitMessage, Params: []string{p.name}}
	if ev := &p.s.game.quitEv; ev.Has() {
		ev.fire(&e)
	}
	if e.Message == "" {
		return
	}
	pk := translatedText(e.Message, e.Params)
	for _, o := range g.order {
		o.sendNow(pk)
	}
}

// translatedText is a Text packet the client translates, as BDS builds one.
func translatedText(key string, params []string) *packet.Text {
	return &packet.Text{TextType: packet.TextTypeTranslation, NeedsTranslation: true, Message: key, Parameters: params}
}
