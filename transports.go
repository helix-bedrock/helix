package helix

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"net"

	"github.com/google/uuid"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/nethernet"
	"github.com/helix-bedrock/protocol/auth"
	"github.com/helix-bedrock/protocol/packet"
)

// startAuth starts the Xbox Live token checks. BDS sets them up at startup; if
// Microsoft's services are down, players are refused with HostWithoutKeys until a retry
// in the background succeeds.
func (s *Server) startAuth(ctx context.Context) {
	if s.auth == nil {
		return
	}
	if err := s.auth.Start(ctx); err != nil {
		s.log.Warn("Xbox Live checks are not ready; players cannot join until they are", "err", err)
		return
	}
	s.log.Info("Xbox Live checks ready", "issuer", s.auth.Issuer(), "clock offset", s.auth.Offset())
}

// accept admits every connection the listener takes until it closes.
func (s *Server) accept(host *player.Host) {
	for {
		c, err := s.listener.Accept()
		if err != nil {
			break
		}
		host.Admit(c, s.updateStatus)
	}
	_ = s.listener.Close()
}

func (s *Server) openTransports() error {
	if s.conf.NetherNet.Enabled {
		key, err := s.identityKey()
		if err != nil {
			return err
		}
		t, err := network.NetherNet(network.NetherNetConfig{
			Address: s.conf.NetherNet.Address, IdentityKey: key, UDPPort: s.conf.NetherNet.UDPPort, UDPPorts: s.conf.NetherNet.UDPPorts, PortMappings: s.conf.NetherNet.PortMappings, LAN: s.conf.NetherNet.LAN, PublicIP: s.conf.NetherNet.PublicIP,
			SignInID: s.conf.NetherNet.SignInID, ApplicationID: s.conf.NetherNet.ApplicationID, ApplicationTenantID: s.conf.NetherNet.ApplicationTenantID,
			AllowAnonymous: s.conf.NetherNet.AllowAnonymous, VerifyToken: s.earlyTokenCheck(), Log: s.log.With("part", "nethernet"),
		})
		if err != nil {
			return err
		}
		s.listener.Serve(t)
		s.log.Info("NetherNet listening", "addr", t.Addr())
	}
	if s.conf.RakNet.Enabled {
		t, err := network.RakNet(s.conf.RakNet.Address, s.log.With("part", "raknet"))
		if err != nil {
			return err
		}
		s.listener.Serve(t)
		s.log.Info("RakNet listening", "addr", t.Addr())
	}
	for _, t := range s.conf.Transports {
		s.listener.Serve(t)
	}
	return nil
}

// earlyTokenCheck is the check of the tokens NetherNet offers carry, in online mode: whether the
// same service vouched for them as for logins. Helix's own rule, beyond BDS, which checks at the
// login only. Without keys yet it lets offers through, and the login says why it cannot.
func (s *Server) earlyTokenCheck() func(string) error {
	if s.auth == nil || s.conf.NetherNet.LateIdentityCheck {
		return nil
	}
	return func(token string) error {
		if err := s.auth.VerifySignature(token); err != nil && !errors.Is(err, auth.ErrNoKeys) {
			return err
		}
		return nil
	}
}

// identityKey loads the server identity key, or makes one as BDS does.
func (s *Server) identityKey() (*ecdsa.PrivateKey, error) {
	path := s.conf.NetherNet.IdentityKeyPath
	if path == "" {
		key, err := nethernet.GenerateIdentityKey()
		s.log.Warn("no identity key file set; players must trust the server again after every restart")
		return key, err
	}
	key, saved, err := nethernet.LoadOrGenerateIdentityKey(path)
	if err != nil {
		return nil, err
	}
	switch {
	case saved:
		s.log.Info("server identity key loaded", "path", path)
	case s.conf.NetherNet.SaveIdentityKey:
		if err := nethernet.SaveIdentityKey(path, key); err != nil {
			return nil, err
		}
		s.log.Info("server identity key generated and saved", "path", path)
	default:
		s.log.Warn("server identity key generated for this run only; players must trust the server again after a restart", "path", path)
	}
	return key, nil
}

// checkAlreadyOnline refuses a player whose identity is already online, as
// BDS does with ServerIdConflict.
func (s *Server) checkAlreadyOnline(_ context.Context, lg *network.Login) error {
	if s.online(lg.Identity.Identity) {
		return network.Refuse(packet.DisconnectReasonServerIdConflict, "", errors.New("already online"))
	}
	return nil
}

// checkServerFull refuses players beyond MaxPlayers, as BDS does after
// encryption with ServerFull.
func (s *Server) checkServerFull(_ context.Context, _ *network.Login) error {
	if s.PlayerCount() >= s.maxPlayers() {
		return network.Refuse(packet.DisconnectReasonServerFull, "", errors.New("server full"))
	}
	return nil
}

// checkPlugins fires the LoginEvent: a plugin may refuse the player.
func (s *Server) checkPlugins(_ context.Context, lg *network.Login) error {
	host := s.players.Load()
	if host == nil {
		return nil
	}
	if refused, message := host.Login(lg); refused {
		return network.Refuse(packet.DisconnectReasonKicked, message, errors.New("refused by a plugin"))
	}
	return nil
}

func (s *Server) online(identity string) bool {
	id, err := uuid.Parse(identity)
	if err != nil {
		return false
	}
	host := s.players.Load()
	if host == nil {
		return false
	}
	_, ok := host.Find(id)
	return ok
}

// maxPlayers is how many players may be online at once: the configuration's number until
// /setmaxplayers changes it.
func (s *Server) maxPlayers() int {
	if h := s.Host(); h != nil {
		return h.MaxPlayers()
	}
	return s.conf.MaxPlayers
}

func (s *Server) updateStatus() {
	st := network.Status{
		Name: s.conf.Name, LevelName: s.conf.LevelName, Players: s.PlayerCount(), MaxPlayers: s.maxPlayers(),
		GameMode: "Survival", ServerID: s.serverID, Port: port(s.conf.NetherNet.Address), PortV6: port(s.conf.NetherNet.Address),
		OnlineAuth: s.conf.OnlineMode, SelfSignedAuth: !s.conf.OnlineMode,
	}
	s.listener.SetStatus(st)
}

// port returns the port of an address, or 19132.
func port(addr string) uint16 {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return 19132
	}
	var n uint16
	if _, err := fmt.Sscan(p, &n); err != nil {
		return 19132
	}
	return n
}
