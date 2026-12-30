// Package network accepts Bedrock players over RakNet and NetherNet and runs
// the login sequence the way the Bedrock Dedicated Server 1.26.60 does, up to
// the point where the player is ready to be sent a world.
//
// The login is a list of named steps (see [DefaultSteps]). A server may
// replace any step, remove it, or add its own before or after it, such as
// an allow list or a server-full check. A step refuses a player by returning
// a [Refusal], which sends the player the disconnect reason BDS sends, so the
// client shows its own translated message.
//
// API: internal; plugins reach players through actor/player.
package network

import (
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/helix-bedrock/helix/server/skin"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/conn"
	"github.com/helix-bedrock/protocol/login"
	"github.com/helix-bedrock/protocol/packet"
)

// Transport is a listener of one kind of connection, such as RakNet or
// NetherNet. [RakNet] and [NetherNet] make the built-in ones.
type Transport interface {
	// Accept waits for the next connection. Connections must implement
	// conn.Transport (whole batches per read).
	Accept() (net.Conn, error)
	// Addr is the address listened on.
	Addr() net.Addr
	// SetPong sets the answer to server list pings, in the RakNet pong
	// format. A transport that also has SetStatus(Status) gets that instead.
	SetPong(b []byte)
	// Close stops the transport.
	Close() error
}

// ClientPacketLimit is the most bytes one packet a client sends may have once inflated.
// Measured on BDS 1.26.70: an item with 10,480,000 bytes of data in a client's equipment packet
// passes, one with 10,490,000 has the server close the connection (10 MiB).
const ClientPacketLimit = 10 << 20

// Config configures a [Listener]. Start from [DefaultConfig].
type Config struct {
	// Log receives connection events. If nil, nothing is logged.
	Log *slog.Logger
	// Steps is the login sequence. If nil, DefaultSteps().
	Steps Steps
	// Verifier checks Xbox Live tokens (an *auth.Service). If nil, the server
	// is offline: identities are read without verification.
	Verifier login.TokenVerifier
	// AllowLegacyChain accepts the old certificate chain login.
	AllowLegacyChain bool
	// HandshakeKey is the P-384 key that signs every encryption handshake;
	// BDS holds one key for the whole server too. If nil, one is generated.
	HandshakeKey *ecdsa.PrivateKey
	// Compression is the batch compression. If nil, flate (BDS's "zlib") at
	// packet.DefaultFlateLevel; packet.NewFlateCompression picks another level.
	Compression packet.Compression
	// CompressionThreshold is the smallest batch compressed. BDS's default
	// is 1.
	CompressionThreshold uint16
	// MaxBatchSize is the largest decompressed batch a client may send.
	// BDS allows 10 MiB.
	MaxBatchSize int
	// ShieldID is the shield's item network ID. Item stacks of the shield
	// carry an extra field, so packets with items cannot be read or written
	// right without it. The server sets it from its item registry.
	ShieldID int32
	// ReadTimeout is how long the login waits for each packet from the
	// client before giving up. 0 waits forever.
	ReadTimeout time.Duration
	// LoginTimeout is how long the whole login may take, its wait for a place included. The
	// resource pack step goes by PackTimeout instead. 0 is no limit.
	LoginTimeout time.Duration
	// PackTimeout is how long the resource pack step waits for each packet: the player may be
	// asked whether to download packs. 0 leaves what is left of LoginTimeout.
	PackTimeout time.Duration
	// MaxLogins is how many logins may run at once, from their first packet to the skin step; more
	// wait. It bounds the CPU and memory a flood of logins can take. 0 means no limit.
	MaxLogins int
	// Guard limits logins in progress, in all and from each address.
	Guard GuardConfig
	// PacketLimits limits what players may send after the login.
	PacketLimits PacketLimits
	// Skins is what skins are allowed; see the skin package.
	Skins skin.Policy
	// FlushInterval sends queued packets this often. 0 sends only on Flush.
	FlushInterval time.Duration
	// Hooks run for every connection: packet logging and metrics attach
	// here. May be nil.
	Hooks *conn.Hooks
	// Packs are the resource packs sent to every player. New copies the slice;
	// the packs themselves must not change after New.
	Packs []Pack
	// PacksRequired makes players accept the packs to join.
	PacksRequired bool
	// Experiments are sent in the resource pack stack.
	Experiments []protocol.ExperimentData
}

// DefaultConfig returns the configuration BDS 1.26.60 uses by default, where
// it is known: zlib compression from 1 byte, batches up to 10 MiB.
func DefaultConfig() Config {
	return Config{
		CompressionThreshold: 1,
		MaxBatchSize:         ClientPacketLimit,
		ReadTimeout:          30 * time.Second,
		LoginTimeout:         time.Minute,
		PackTimeout:          5 * time.Minute,
		MaxLogins:            128,
		Guard:                DefaultGuard(),
		PacketLimits:         DefaultPacketLimits(),
		Skins:                skin.DefaultPolicy(),
		FlushInterval:        50 * time.Millisecond,
	}
}

// Listener runs the login sequence for players from any number of
// transports and hands over the ones that finish it. It is safe for use by
// many goroutines at once.
type Listener struct {
	conf  Config
	log   *slog.Logger
	steps Steps
	sem   chan struct{}
	guard *Guard
	// limits is nil when packets are not limited.
	limits atomic.Pointer[limitTable]

	incoming chan *Conn
	closed   chan struct{}
	// ctx is cancelled on Close; logins in progress stop with it.
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
	wg     sync.WaitGroup

	// pendingMu guards pending: the login in progress of each verified player.
	pendingMu sync.Mutex
	pending   map[string]*Login

	mu         sync.Mutex
	transports []Transport
	pong       []byte
	status     Status
}

// New returns a Listener. It accepts nothing until [Listener.Serve].
func New(conf Config) (*Listener, error) {
	if conf.Log == nil {
		conf.Log = slog.New(slog.DiscardHandler)
	}
	if conf.Compression == nil {
		conf.Compression = packet.FlateCompression
	}
	if conf.HandshakeKey == nil {
		k, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("network: handshake key: %w", err)
		}
		conf.HandshakeKey = k
	}
	if conf.HandshakeKey.Curve != elliptic.P384() {
		return nil, errors.New("network: handshake key must be P-384")
	}
	// Logins read the packs and experiments later on their own goroutines, so
	// the Listener keeps its own copies: a caller changing its slices after New
	// changes nothing.
	conf.Packs = slices.Clone(conf.Packs)
	conf.Experiments = slices.Clone(conf.Experiments)
	conf.Log = LimitLogs(conf.Log, logBurst, logWindow)
	steps := conf.Steps
	if steps == nil {
		steps = DefaultSteps()
	}
	ctx, cancel := context.WithCancel(context.Background())
	l := &Listener{conf: conf, log: conf.Log, steps: steps, incoming: make(chan *Conn), closed: make(chan struct{}), ctx: ctx, cancel: cancel, pending: map[string]*Login{}, guard: NewGuard(conf.Guard)}
	l.limits.Store(newLimitTable(conf.PacketLimits))
	if conf.MaxLogins > 0 {
		l.sem = make(chan struct{}, conf.MaxLogins)
	}
	return l, nil
}

// Serve accepts connections from t until t or the Listener is closed. The
// Listener closes t when it closes.
func (l *Listener) Serve(t Transport) {
	l.mu.Lock()
	select {
	case <-l.closed:
		l.mu.Unlock()
		_ = t.Close()
		return
	default:
	}
	l.transports = append(l.transports, t)
	if l.pong != nil {
		sendStatus(t, l.status, l.pong)
	}
	l.mu.Unlock()
	l.wg.Add(1)
	go l.accept(t)
}

// PendingLogins is how many logins are in progress. Runs: anywhere.
func (l *Listener) PendingLogins() int { return l.guard.inProgress() }

// SetStatus sets what the server list shows on every transport.
func (l *Listener) SetStatus(s Status) {
	b := s.pong()
	l.mu.Lock()
	l.pong = b
	l.status = s
	ts := append([]Transport(nil), l.transports...)
	l.mu.Unlock()
	for _, t := range ts {
		sendStatus(t, s, b)
	}
}

// sendStatus gives a transport the status in the fullest form it takes.
func sendStatus(t Transport, s Status, pong []byte) {
	if st, ok := t.(interface{ SetStatus(Status) }); ok {
		st.SetStatus(s)
		return
	}
	t.SetPong(pong)
}

// Accept returns the next player that finished the login sequence.
func (l *Listener) Accept() (*Conn, error) {
	select {
	case c := <-l.incoming:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

// Close stops every transport and waits for their accept loops. Players
// still logging in are disconnected; players already accepted are not.
func (l *Listener) Close() error {
	var err error
	l.once.Do(func() {
		close(l.closed)
		l.cancel()
		l.mu.Lock()
		ts := l.transports
		l.mu.Unlock()
		for _, t := range ts {
			err = errors.Join(err, t.Close())
		}
		l.wg.Wait()
	})
	return err
}

func (l *Listener) accept(t Transport) {
	defer l.wg.Done()
	for {
		nc, err := t.Accept()
		if err != nil {
			select {
			case <-l.closed:
			default:
				l.log.Error("transport stopped", "addr", t.Addr(), "err", err)
			}
			return
		}
		ct, ok := nc.(conn.Transport)
		if !ok {
			l.log.Error("connection does not carry whole batches", "type", fmt.Sprintf("%T", nc))
			_ = nc.Close()
			continue
		}
		done, ok := l.guard.Enter(nc.RemoteAddr(), time.Now())
		if !ok {
			l.log.Info("connection refused: too many logins", "addr", nc.RemoteAddr())
			// A NetherNet close waits for the client, and this goroutine takes every connection.
			go func() { _ = nc.Close() }()
			continue
		}
		l.wg.Add(1)
		go func() {
			defer done()
			l.login(ct)
		}()
	}
}

// replaceLogin makes lg its player's login in progress and ends an earlier one: one account holds
// one place at most, and a player who lost a connection is not kept out by it. Only for players
// whose identity was verified.
func (l *Listener) replaceLogin(lg *Login) {
	l.pendingMu.Lock()
	old := l.pending[lg.Identity.XUID]
	l.pending[lg.Identity.XUID] = lg
	l.pendingMu.Unlock()
	if old != nil && old != lg {
		go func() { _ = old.c.Transport().Close() }()
	}
}

// endLogin forgets lg as its player's login in progress.
func (l *Listener) endLogin(lg *Login) {
	l.pendingMu.Lock()
	if l.pending[lg.Identity.XUID] == lg {
		delete(l.pending, lg.Identity.XUID)
	}
	l.pendingMu.Unlock()
}

// extend starts the login's time limit again, unless it has run out.
func (lg *Login) extend(d time.Duration) {
	if lg.deadline != nil && d > 0 && lg.deadline.Stop() {
		lg.deadline.Reset(d)
	}
}

// hold takes the login's place among MaxLogins, waiting for one.
func (lg *Login) hold(ctx context.Context) error {
	if lg.held || lg.l.sem == nil {
		return nil
	}
	select {
	case lg.l.sem <- struct{}{}:
		lg.held = true
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-lg.l.closed:
		return net.ErrClosed
	}
}

// release gives back the login's place among MaxLogins. Safe to call again.
func (lg *Login) release() {
	if lg.held {
		lg.held = false
		<-lg.l.sem
	}
}

// login runs the steps for one connection and hands it over.
func (l *Listener) login(t conn.Transport) {
	defer l.wg.Done()
	log := l.log.With("addr", t.RemoteAddr())
	// A login is all untrusted input: whatever goes wrong in one ends only its own connection.
	defer func() {
		if v := recover(); v != nil {
			log.Error("login panicked", "panic", v, "stack", string(debug.Stack()))
			_ = t.Close()
		}
	}()
	// NetherNet and RakNet have no read deadlines, so closing is what ends a blocked read.
	var deadline *time.Timer
	if d := l.conf.LoginTimeout; d > 0 {
		deadline = time.AfterFunc(d, func() { _ = t.Close() })
		defer deadline.Stop()
	}
	c := conn.New(t, conn.Config{
		Log: log, FlushInterval: l.conf.FlushInterval, Shared: l.conf.Hooks, MaxBatchSize: l.conf.MaxBatchSize, ShieldID: l.conf.ShieldID,
		// Every player sends one 20 times a second: read into the same few packets, released
		// after the region tick handles them (player package), it allocates nothing.
		ReusePackets: []uint32{packet.IDPlayerAuthInput},
	})
	// Closing the Listener stops a read the login is blocked in.
	stop := context.AfterFunc(l.ctx, func() {
		if t.SetReadDeadline(time.Now()) != nil {
			_ = t.Close()
		}
	})
	defer stop()

	lg := &Login{l: l, c: c, log: log, deadline: deadline}
	defer lg.release()
	defer l.endLogin(lg)
	for _, st := range l.steps {
		if err := st.Run(l.ctx, lg); err != nil {
			lg.fail(st.Name, err)
			// A close may wait for the client to acknowledge it: not in a login's place.
			lg.release()
			_ = c.Close()
			return
		}
	}
	if deadline != nil && !deadline.Stop() {
		lg.release()
		_ = c.Close()
		return
	}
	pc := &Conn{c: c, login: lg}
	if l.limits.Load() != nil {
		pc.limiter = newPacketLimiter(&l.limits)
	}
	select {
	case l.incoming <- pc:
	case <-l.closed:
		// The server is stopping: the player may already be gone, so a
		// failed send is only worth a debug line.
		if err := pc.Disconnect(packet.DisconnectReasonShutdown, ""); err != nil {
			l.log.Debug("disconnect on shutdown", "err", err)
		}
	}
}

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
