package network

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/server/config"
	"github.com/helix-bedrock/nethernet"
	"github.com/helix-bedrock/protocol/auth"
	"github.com/helix-bedrock/protocol/packet"
)

// NetherNetSettings are the server's settings of the NetherNet transport (helix.Config.NetherNet).
type NetherNetSettings struct {
	// Enabled turns the transport on.
	Enabled bool
	// Address is the TCP address of the HTTP signaling endpoint.
	Address string
	// IdentityKeyPath is the server identity key file. When it is missing,
	// a key is generated for this run only, as BDS does, unless
	// SaveIdentityKey is set.
	IdentityKeyPath string
	// SaveIdentityKey saves a generated identity key to IdentityKeyPath, so
	// players do not have to trust the server again after a restart. BDS
	// saves it only on the "serveridentity save" command.
	SaveIdentityKey bool
	// LAN answers players looking for games on this network, BDS's LAN
	// signaling.
	LAN bool
	// UDPPort carries every connection over one UDP port when not 0, so one
	// forwarded port is enough. BDS gives each connection its own port.
	UDPPort uint16
	// PortMappings is BDS's server-port-mappings: public:local single ports.
	PortMappings string
	// SignInID is BDS's nethernet-id, a UUID. When set, the server signs in to
	// Microsoft's signaling service as BDS does.
	SignInID string
	// ApplicationID and ApplicationTenantID are BDS's application-id and
	// application-tenant-id, the owner's Azure application that signs in with
	// the certificate in AppCertificate.pfx.
	ApplicationID, ApplicationTenantID string
	// UDPPorts is BDS's server-udp-ports: ports or ranges, each maybe
	// public:local, with maybe an address first. With UDPPort 0, connections
	// take their local port from them.
	UDPPorts string
	// PublicIP is BDS's server-public-ip, the address players outside this
	// network reach the server on, for a server behind a router. Empty offers
	// only the machine's own addresses.
	PublicIP string
	// LateIdentityCheck leaves checking who signed a client's identity to the login, as BDS does.
	// By default, online mode refuses a fake one before setting up a connection.
	LateIdentityCheck bool
	// AllowAnonymous accepts clients that send no NetherNet identity. BDS
	// 1.26.60 refuses them (signaling error 37, IdentityNotAllowed) even
	// with online mode off, so it is off by default; turn it on only for
	// custom clients on a trusted network.
	AllowAnonymous bool
	// ConnectTimeout is how long a connection may take from its offer to being open. 0 is
	// DefaultConnectTimeout.
	ConnectTimeout time.Duration
	// SignInTimeout is how long one try at signing in to Microsoft's signaling service may take.
	// 0 is DefaultSignInTimeout.
	SignInTimeout time.Duration
}

// RakNetSettings are the server's settings of the RakNet transport (helix.Config.RakNet).
type RakNetSettings struct {
	// Enabled turns the transport on.
	Enabled bool
	// Address is the UDP address listened on.
	Address string
}

// StartAuth starts the Xbox Live token checks. BDS sets them up at startup; if
// Microsoft's services are down, players are refused with HostWithoutKeys until a retry
// in the background succeeds.
func StartAuth(ctx context.Context, service *auth.Service, log *slog.Logger) {
	if service == nil {
		return
	}
	if err := service.Start(ctx); err != nil {
		log.Warn("Xbox Live checks are not ready; players cannot join until they are", "err", err)
		return
	}
	log.Info("Xbox Live checks ready", "issuer", service.Issuer(), "clock offset", service.Offset())
}

// Settings are what a server listens on.
type Settings struct {
	// NetherNet and RakNet are the engine's own transports.
	NetherNet NetherNetSettings
	RakNet    RakNetSettings
	// Transports are more, served after them.
	Transports []Transport
	// Auth checks the players' Xbox Live tokens, nil when the server does not ask for them.
	Auth *auth.Service
	// Log takes what was opened, the identity key's state and the transports' own lines.
	Log *slog.Logger
}

// Open opens every transport of s and serves it. An error leaves those opened before it to
// Close.
func (l *Listener) Open(s Settings) error {
	if s.NetherNet.Enabled {
		key, err := s.identityKey()
		if err != nil {
			return err
		}
		t, err := NetherNet(NetherNetConfig{
			Address: s.NetherNet.Address, IdentityKey: key, UDPPort: s.NetherNet.UDPPort, UDPPorts: s.NetherNet.UDPPorts, PortMappings: s.NetherNet.PortMappings, LAN: s.NetherNet.LAN, PublicIP: s.NetherNet.PublicIP,
			SignInID: s.NetherNet.SignInID, ApplicationID: s.NetherNet.ApplicationID, ApplicationTenantID: s.NetherNet.ApplicationTenantID,
			AllowAnonymous: s.NetherNet.AllowAnonymous, VerifyToken: s.earlyTokenCheck(),
			ConnectTimeout: s.NetherNet.ConnectTimeout, SignInTimeout: s.NetherNet.SignInTimeout, Log: s.Log.With("part", "nethernet"),
		})
		if err != nil {
			return err
		}
		l.Serve(t)
		s.Log.Info("NetherNet listening", "addr", t.Addr())
	}
	if s.RakNet.Enabled {
		t, err := RakNet(s.RakNet.Address, s.Log.With("part", "raknet"))
		if err != nil {
			return err
		}
		l.Serve(t)
		s.Log.Info("RakNet listening", "addr", t.Addr())
	}
	for _, t := range s.Transports {
		l.Serve(t)
	}
	return nil
}

// earlyTokenCheck is the check of the tokens NetherNet offers carry, in online mode: whether the
// same service vouched for them as for logins. Helix's own rule, beyond BDS, which checks at the
// login only. Without keys yet it lets offers through, and the login says why it cannot.
func (s Settings) earlyTokenCheck() func(string) error {
	if s.Auth == nil || s.NetherNet.LateIdentityCheck {
		return nil
	}
	return func(token string) error {
		if err := s.Auth.VerifySignature(token); err != nil && !errors.Is(err, auth.ErrNoKeys) {
			return err
		}
		return nil
	}
}

// identityKey loads the server identity key, or makes one as BDS does.
func (s Settings) identityKey() (*ecdsa.PrivateKey, error) {
	path := s.NetherNet.IdentityKeyPath
	if path == "" {
		key, err := nethernet.GenerateIdentityKey()
		s.Log.Warn("no identity key file set; players must trust the server again after every restart")
		return key, err
	}
	key, saved, err := nethernet.LoadOrGenerateIdentityKey(path)
	if err != nil {
		return nil, err
	}
	switch {
	case saved:
		s.Log.Info("server identity key loaded", "path", path)
	case s.NetherNet.SaveIdentityKey:
		if err := nethernet.SaveIdentityKey(path, key); err != nil {
			return nil, err
		}
		s.Log.Info("server identity key generated and saved", "path", path)
	default:
		s.Log.Warn("server identity key generated for this run only; players must trust the server again after a restart", "path", path)
	}
	return key, nil
}

// Guests is who is on the server, as the login asks before it lets one more in.
type Guests interface {
	// IsOnline reports whether a player with this identity is online.
	IsOnline(id uuid.UUID) bool
	// IsFull reports whether no more players may join.
	IsFull() bool
	// Admits asks the allowlist about a login: whether the player may join, and whether even when
	// the server is full.
	Admits(lg *Login) (allowed, pastLimit bool)
	// Refuses asks the plugins about a login: whether one refuses it, and what the player is told.
	Refuses(lg *Login) (refused bool, message string)
	// Screen asks about the address a connection comes from (PlayerAddr), before any of its login
	// is read: whether it is turned away, and what it is told. It runs for every connection, so
	// it is to be fast and allocate nothing.
	Screen(addr netip.Addr) (refused bool, message string)
	// Bans asks about a login whose identity was read: whether a ban keeps the player out, and
	// what it is told.
	Bans(lg *Login) (refused bool, message string)
}

// WithGuests adds the checks of a running server to a login: an address turned away before
// anything of the login, a player already online or banned after the login packet, then one the
// allowlist keeps out, a full server and a plugin's refusal just before the login succeeds.
func (s Steps) WithGuests(g Guests) Steps {
	c := guestChecks{g}
	return s.
		Before(StepNetworkSettings, Step{Name: StepScreen, Run: c.screen}).
		After(StepLogin, Step{Name: StepAlreadyOnline, Run: c.alreadyOnline}).
		After(StepAlreadyOnline, Step{Name: StepBanned, Run: c.banned}).
		Before(StepLoginSuccess, Step{Name: StepAllowlist, Run: c.allowlist}).
		Before(StepLoginSuccess, Step{Name: StepServerFull, Run: c.serverFull}).
		Before(StepLoginSuccess, Step{Name: StepPlugins, Run: c.plugins})
}

// The steps WithGuests adds, by Step.Name.
const (
	// StepScreen turns away an address, banned or of a VPN.
	StepScreen = "screen"
	// StepBanned refuses a banned player.
	StepBanned = "banned"
	// StepAlreadyOnline refuses a player who is online.
	StepAlreadyOnline = "already_online"
	// StepAllowlist refuses a player the allowlist does not name.
	StepAllowlist = "allowlist"
	// StepServerFull refuses a login to a full server.
	StepServerFull = "server_full"
	// StepPlugins asks the plugins.
	StepPlugins = "plugins"
)

// guestChecks are the login steps that ask Guests.
type guestChecks struct{ guests Guests }

// alreadyOnline refuses a player whose identity is already online, as
// BDS does with ServerIdConflict.
func (c guestChecks) alreadyOnline(_ context.Context, lg *Login) error {
	id, err := uuid.Parse(lg.Identity.Identity)
	if err == nil && c.guests.IsOnline(id) {
		return Refuse(packet.DisconnectReasonServerIdConflict, "", errors.New("already online"))
	}
	return nil
}

// screen turns away a connection from an address Guests.Screen refuses. The client hears nothing
// before its first packet, so that one packet is read, then the refusal is sent in place of the
// network settings: no place among MaxLogins, no login read.
func (c guestChecks) screen(ctx context.Context, lg *Login) error {
	addr, ok := PlayerAddr(lg.RemoteAddr())
	if !ok {
		return nil
	}
	refused, message := c.guests.Screen(addr)
	if !refused {
		return nil
	}
	if _, err := lg.Read(ctx); err != nil {
		return err
	}
	return Refuse(packet.DisconnectReasonKicked, message, errors.New("address refused"))
}

// banned refuses a player a ban keeps out.
func (c guestChecks) banned(_ context.Context, lg *Login) error {
	if refused, message := c.guests.Bans(lg); refused {
		return Refuse(packet.DisconnectReasonKicked, message, errors.New("banned"))
	}
	return nil
}

// allowlist refuses players the allowlist does not name, with BDS's reason.
func (c guestChecks) allowlist(_ context.Context, lg *Login) error {
	if allowed, _ := c.guests.Admits(lg); !allowed {
		return Refuse(packet.DisconnectReasonNotAllowed, "", errors.New("not on the allowlist"))
	}
	return nil
}

// serverFull refuses players beyond MaxPlayers, as BDS does after
// encryption with ServerFull, but those the allowlist lets in all the same.
func (c guestChecks) serverFull(_ context.Context, lg *Login) error {
	if _, pastLimit := c.guests.Admits(lg); !pastLimit && c.guests.IsFull() {
		return Refuse(packet.DisconnectReasonServerFull, "", errors.New("server full"))
	}
	return nil
}

// plugins fires the LoginEvent: a plugin may refuse the player.
func (c guestChecks) plugins(_ context.Context, lg *Login) error {
	if refused, message := c.guests.Refuses(lg); refused {
		return Refuse(packet.DisconnectReasonKicked, message, errors.New("refused by a plugin"))
	}
	return nil
}

// PortOf returns the port of a listen address, or BDS's default when it has none.
func PortOf(addr string) uint16 {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return config.DefaultServerPort
	}
	var n uint16
	if _, err := fmt.Sscan(p, &n); err != nil {
		return config.DefaultServerPort
	}
	return n
}
