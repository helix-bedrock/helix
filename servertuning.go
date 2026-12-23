package helix

import (
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/server/plugin"
)

// SetItemLifetime changes how many ticks old items vanish at, for every item
// without its own lifetime, also those already in the world. Vanilla's is 6000;
// player.ItemLifetimeForever keeps them. Does nothing until Run started: to set
// it from the start, use player.Systems' ItemLifetime in Config.Setup.
func (s *Server) SetItemLifetime(by *plugin.Owner, ticks int32) {
	if host := s.players.Load(); host != nil {
		host.SetItemLifetime(by, ticks)
	}
}

// SetTuning changes a player.Tune for every player without its own value, false if
// it could not. Does nothing until Run started: to set a default from the start, use
// player.Setup's SetTuning in Config.Setup.
func (s *Server) SetTuning(by *plugin.Owner, t player.Tune, v float32) bool {
	host := s.players.Load()
	return host != nil && host.SetTuning(by, t, v)
}

// EditEnchantment changes a registered enchantment while the server runs. fn gets a
// copy, and may run more than once.
func (s *Server) EditEnchantment(by *plugin.Owner, id int16, fn func(e *player.Enchantment)) bool {
	host := s.players.Load()
	return host != nil && host.EditEnchantment(by, id, fn)
}

// ClearTuning puts a player.Tune back to its default.
func (s *Server) ClearTuning(by *plugin.Owner, t player.Tune) {
	if host := s.players.Load(); host != nil {
		host.ClearTuning(by, t)
	}
}

// ClearAllTuning puts every player.Tune back to its default.
func (s *Server) ClearAllTuning(by *plugin.Owner) {
	if host := s.players.Load(); host != nil {
		host.ClearAllTuning(by)
	}
}
