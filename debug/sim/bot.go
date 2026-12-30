package sim

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/conn"
	"github.com/helix-bedrock/protocol/login"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/protocol/version"
)

const (
	// posHeight is how far above its feet a player's position is on the wire: the
	// standing eye height.
	posHeight = player.StandEyeHeight
	// joinTimeout is how long a bot may take to get into the world.
	joinTimeout = 2 * time.Minute
	// botViewRadius is the chunk radius bots ask for without Config.BotView: a low client
	// setting, so the server's chunk work is real but bots do not spend the machine's CPU on
	// reading chunks.
	botViewRadius = 4
	// headerIDMask takes the packet ID out of a packet header.
	headerIDMask = 0x3ff
)

// keptPackets are the packets a bot decodes; everything else it only counts or drops
// unread, so 400 bots in one process cost the machine as little as they can.
func keptPackets() map[uint32]bool {
	return map[uint32]bool{
		packet.IDNetworkSettings: true, packet.IDServerToClientHandshake: true, packet.IDPlayStatus: true,
		packet.IDResourcePacksInfo: true, packet.IDResourcePackStack: true, packet.IDStartGame: true,
		packet.IDUpdateBlock: true, packet.IDDisconnect: true, packet.IDText: true,
	}
}

// Bot is a client in the same process, or one process of bots: it logs in like a vanilla
// client over a memory or loopback connection, then sends PlayerAuthInput every tick as a client does, and whatever
// actions its scenario gives it.
type Bot struct {
	Name string
	// RuntimeID and UniqueID are the bot's player entity's, from StartGame.
	RuntimeID uint64
	UniqueID  int64

	c   *conn.Conn
	key *ecdsa.PrivateKey
	// Identity is who the bot logged in as; with SelfSigned it joins again as the same player.
	Identity login.IdentityData
	// SelfSigned is the client's self-signed ID, which offline players' data is kept by.
	SelfSigned string
	kept       map[uint32]bool
	// events gets the decoded packets the reader keeps.
	events chan packet.Packet
	// joinDone is closed once the join has ended, in or not: until then the reader waits for room
	// in events, so a burst of world packets cannot push out the one the join waits for.
	joinDone chan struct{}
	// readErr is why the reader stopped.
	readErr atomic.Pointer[error]
	// view is the chunk radius it asks for. subs has it ask for the sub chunks of every chunk
	// it is told of, as a client does; it only counts the answers.
	view int32
	subs bool
	// moves counts movement packets about others received.
	moves atomic.Int64
	// asked is when the bot asked for its view, spawned and lastChunk how long after that it
	// was let into the world and its newest chunk, or the sub chunks of one, came. asked is set before the first
	// chunk can come.
	asked     time.Time
	spawned   time.Duration
	lastChunk atomic.Int64
	lat       *Latencies

	// Rand is the bot's own random source, for its scenario's choices.
	Rand *mrand.Rand

	// The rest is the bot's own, used by its driver goroutine only: where it is, its
	// client tick and input, and its scenario's state (heading, blocks dug, mining now).
	// Pos is the position it sends next, player.StandEyeHeight above its feet.
	Pos  mgl32.Vec3
	tick uint64
	// NextInput is what the bot sends with its next tick; Input fills in the position, the
	// tick and the block actions, and sends it.
	NextInput packet.PlayerAuthInput
	heading   float64
	dug       int
	mining    bool

	// record are the packet IDs NewBot was asked to keep for a test.
	record map[uint32]bool
	// ear, when set, hears every packet it asked for on the goroutine that reads. Set before join.
	ear ear
	// capture, when set, gets every packet the bot receives in the capture tool's format:
	// a little-endian uint32 length, then the raw packet with its header. Set before join.
	capture io.Writer

	// mu guards breaks: the block actions sent and not yet answered, with when; texts,
	// the Text packets received, for tests of what players are told; and got, the packets
	// with an ID in record, oldest first.
	mu     sync.Mutex
	breaks map[protocol.BlockPos]time.Time
	texts  []packet.Text
	got    []packet.Packet
}

// ear is what plays a bot with more than its scenario's own packets, such as a crowd player.
type ear interface {
	// hears are the IDs of the packets it wants decoded; hear gets them, each once and in order.
	hears() []uint32
	hear(pk packet.Packet)
}

// Texts returns a copy of the Text packets the bot has received, oldest first.
func (b *Bot) Texts() []packet.Text {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]packet.Text(nil), b.texts...)
}

// Received returns the packets with id the bot has received, oldest first, if NewBot was
// asked to record id; nil otherwise.
func (b *Bot) Received(id uint32) []packet.Packet {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []packet.Packet
	for _, pk := range b.got {
		if pk.ID() == id {
			out = append(out, pk)
		}
	}
	return out
}

// AllReceived returns every packet NewBot was asked to record, in the order the bot got them.
func (b *Bot) AllReceived() []packet.Packet {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]packet.Packet(nil), b.got...)
}

// NewBot dials the memory transport and logs in, returning once the bot is in the world.
// The bot also decodes and keeps the packets with the IDs in record, for Received.
func NewBot(ctx context.Context, tr *network.Memory, name string, seed uint64, lat *Latencies, record ...uint32) (*Bot, error) {
	return JoinAs(ctx, tr, login.IdentityData{Identity: uuid.NewString(), DisplayName: name}, uuid.NewString(), seed, lat, record...)
}

// JoinAs is NewBot with the identity id and the client's self-signed ID, which offline
// players' data is kept by: a bot that left joins again as the same player with both of its.
func JoinAs(ctx context.Context, tr *network.Memory, id login.IdentityData, selfSigned string, seed uint64, lat *Latencies, record ...uint32) (*Bot, error) {
	return JoinCapturing(ctx, tr, id, selfSigned, seed, lat, nil, record...)
}

// JoinCapturing is JoinAs that also writes every packet received, from the first, to
// capture (when not nil) in the capture tool's format, so its dump tools read Helix too.
func JoinCapturing(ctx context.Context, tr *network.Memory, id login.IdentityData, selfSigned string, seed uint64, lat *Latencies, capture io.Writer, record ...uint32) (*Bot, error) {
	return join(ctx, tr, netip.Addr{}, id, selfSigned, seed, lat, capture, record...)
}

// JoinFrom is JoinAs for a bot the server sees at addr, as a player of the network: for what the
// server does by address, such as bans.
func JoinFrom(ctx context.Context, tr *network.Memory, addr netip.Addr, id login.IdentityData, selfSigned string, seed uint64, lat *Latencies) (*Bot, error) {
	return join(ctx, tr, addr, id, selfSigned, seed, lat, nil)
}

// join dials tr from addr (the zero one is loopback) and joins over the connection.
func join(ctx context.Context, tr *network.Memory, addr netip.Addr, id login.IdentityData, selfSigned string, seed uint64, lat *Latencies, capture io.Writer, record ...uint32) (*Bot, error) {
	mc, err := tr.DialFrom(addr)
	if err != nil {
		return nil, fmt.Errorf("sim: dial: %w", err)
	}
	return joinOver(ctx, mc, id, selfSigned, seed, lat, capture, 0, nil, record...)
}

// joinOver is JoinCapturing over a connection that is open already. With a view, the bot asks for
// chunks that far and for their sub chunks; with 0 it asks for botViewRadius and no sub chunks. e, when
// not nil, hears the packets it wants.
func joinOver(ctx context.Context, mc conn.Transport, id login.IdentityData, selfSigned string, seed uint64, lat *Latencies, capture io.Writer, view int32, e ear, record ...uint32) (*Bot, error) {
	name := id.DisplayName
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return nil, err
	}
	b := &Bot{
		Name: name, key: key, kept: keptPackets(), lat: lat, Rand: mrand.New(mrand.NewPCG(seed, 3)), //nolint:gosec // a scenario's choices
		c:        conn.New(mc, conn.Config{Pool: version.Latest.Packets(false), FromServer: true, DisableLimits: true}),
		Identity: id, SelfSigned: selfSigned,
		events: make(chan packet.Packet, 64), joinDone: make(chan struct{}), breaks: map[protocol.BlockPos]time.Time{},
		record: make(map[uint32]bool, len(record)), capture: capture, view: botViewRadius,
	}
	if view > 0 {
		b.view, b.subs = view, true
		b.kept[packet.IDLevelChunk] = true
	}
	if b.ear = e; e != nil {
		for _, id := range e.hears() {
			b.kept[id] = true
		}
	}
	for _, id := range record {
		b.kept[id], b.record[id] = true, true
	}
	b.c.Hooks().OnRawIn(b.filter)
	go b.read()
	ctx, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()
	err = b.join(ctx)
	close(b.joinDone)
	if err != nil {
		_ = b.c.Close()
		return nil, fmt.Errorf("sim: %s join: %w", name, err)
	}
	return b, nil
}

// filter drops every packet the bot does not decode, counting movement of others.
func (b *Bot) filter(e *conn.RawEvent) conn.Verdict {
	id := headerID(e.Data)
	if b.capture != nil {
		var n [4]byte
		binary.LittleEndian.PutUint32(n[:], uint32(len(e.Data))) //nolint:gosec // a packet is far below 4 GiB
		_, _ = b.capture.Write(n[:])
		_, _ = b.capture.Write(e.Data)
	}
	if id == packet.IDMovePlayer || id == packet.IDMoveActorDelta || id == packet.IDMoveActorAbsolute {
		b.moves.Add(1)
	}
	if (id == packet.IDLevelChunk || id == packet.IDSubChunk) && !b.asked.IsZero() {
		b.lastChunk.Store(int64(time.Since(b.asked)))
	}
	if b.kept[id] {
		return conn.Allow
	}
	return conn.Drop
}

// headerID reads the packet ID from the start of a packet's varuint32 header.
func headerID(data []byte) uint32 {
	var v uint32
	for i := 0; i < len(data) && i < 5; i++ {
		v |= uint32(data[i]&0x7f) << (7 * i)
		if data[i]&0x80 == 0 {
			break
		}
	}
	return v & headerIDMask
}

// read decodes the kept packets until the connection closes: block updates answer the
// bot's breaks here (and are kept when recorded); the rest goes to the join.
func (b *Bot) read() {
	defer close(b.events)
	for {
		pk, err := b.c.ReadPacket()
		if err != nil {
			b.readErr.Store(&err)
			return
		}
		if b.ear != nil {
			b.ear.hear(pk)
		}
		if u, ok := pk.(*packet.UpdateBlock); ok {
			b.answered(u.Position)
			if !b.record[packet.IDUpdateBlock] {
				continue
			}
		}
		if lc, ok := pk.(*packet.LevelChunk); ok && b.subs {
			// A failed send is a closed connection, which the next read reports.
			_ = b.askSubChunks(lc)
			if !b.record[packet.IDLevelChunk] {
				continue
			}
		}
		if txt, ok := pk.(*packet.Text); ok {
			b.mu.Lock()
			b.texts = append(b.texts, *txt)
			b.mu.Unlock()
			if !b.record[packet.IDText] {
				continue
			}
		}
		if b.record[pk.ID()] {
			// The reader never releases what it decodes, so the packet stays the bot's.
			b.mu.Lock()
			b.got = append(b.got, pk)
			b.mu.Unlock()
		}
		// The join reads every one of these. Once it is over nothing waits for them; a full
		// queue drops them rather than stop reading, which would back up the server's writes.
		select {
		case b.events <- pk:
		case <-b.joinDone:
		}
	}
}

// askSubChunks asks for every sub chunk of the chunk lc tells of, as a client does.
func (b *Bot) askSubChunks(lc *packet.LevelChunk) error {
	n, _ := lc.SubChunkLimit.Value()
	req := &packet.SubChunkRequest{
		Dimension: lc.Dimension,
		Position:  protocol.SubChunkPos{lc.Position[0], dimensionBottom(lc.Dimension), lc.Position[1]},
		Offsets:   make([]protocol.SubChunkOffset, 0, max(n, 0)),
	}
	for y := range min(max(n, 0), 24) {
		req.Offsets = append(req.Offsets, protocol.SubChunkOffset{0, int8(y), 0}) //nolint:gosec // below 24
	}
	return b.Send(req)
}

// dimensionBottom is the lowest section of a dimension as clients number it: only the overworld
// goes below 0.
func dimensionBottom(dim int32) int32 {
	if dim == 0 {
		return clientSections().low
	}
	return 0
}

// answered records the delay of the break at pos, if the bot sent one.
func (b *Bot) answered(pos protocol.BlockPos) {
	b.mu.Lock()
	sent, ok := b.breaks[pos]
	delete(b.breaks, pos)
	b.mu.Unlock()
	if ok {
		b.lat.add(time.Since(sent))
	}
}

// expect waits for the next kept packet, which must be a T.
func expect[T packet.Packet](ctx context.Context, b *Bot) (T, error) {
	var zero T
	for {
		select {
		case pk, ok := <-b.events:
			if !ok {
				if err := b.readErr.Load(); err != nil {
					return zero, fmt.Errorf("connection closed: %w", *err)
				}
				return zero, errors.New("connection closed")
			}
			if d, isDisconnect := pk.(*packet.Disconnect); isDisconnect {
				return zero, fmt.Errorf("disconnected: %s", d.Message)
			}
			if v, isT := pk.(T); isT {
				return v, nil
			}
		case <-ctx.Done():
			return zero, fmt.Errorf("waiting for %T: %w", zero, ctx.Err())
		}
	}
}

// Send writes packets and flushes them.
func (b *Bot) Send(pks ...packet.Packet) error {
	for _, pk := range pks {
		if err := b.c.WritePacket(pk); err != nil {
			return err
		}
	}
	return b.c.Flush()
}

// join runs the client side of the login and spawn, as a vanilla client does.
func (b *Bot) join(ctx context.Context) error {
	steps := []func(context.Context) error{b.settings, b.login, b.encrypt, b.packs, b.spawn}
	for _, step := range steps {
		if err := step(ctx); err != nil {
			return err
		}
	}
	return nil
}

// settings asks for the network settings and turns compression on.
func (b *Bot) settings(ctx context.Context) error {
	if err := b.Send(&packet.RequestNetworkSettings{ClientProtocol: protocol.CurrentProtocol}); err != nil {
		return err
	}
	ns, err := expect[*packet.NetworkSettings](ctx, b)
	if err != nil {
		return err
	}
	b.c.EnableCompression(packet.FlateCompression, int(ns.CompressionThreshold))
	return nil
}

// login sends an offline login.
func (b *Bot) login(context.Context) error {
	cd := login.ClientData{
		DeviceOS: 7, GameVersion: protocol.CurrentVersion, LanguageCode: "en_US", ServerAddress: "127.0.0.1:19132", SkinID: "steve", SelfSignedID: b.SelfSigned,
		SkinResourcePatch: base64.StdEncoding.EncodeToString([]byte(`{"geometry":{"default":"geometry.humanoid.custom"}}`)),
	}
	return b.Send(&packet.Login{ClientProtocol: protocol.CurrentProtocol, ConnectionRequest: login.EncodeOffline(b.Identity, cd, b.key, false)})
}

// handshakeToken is the part of the server's handshake token the client needs.
type handshakeToken struct {
	header struct{ X5U string }
	claims struct{ Salt string }
}

// encrypt reads the server's handshake and turns encryption on as the client does.
func (b *Bot) encrypt(ctx context.Context) error {
	hs, err := expect[*packet.ServerToClientHandshake](ctx, b)
	if err != nil {
		return err
	}
	var tok handshakeToken
	if err := parseHandshake(hs.JWT, &tok); err != nil {
		return err
	}
	pub := &ecdsa.PublicKey{}
	if err := login.ParsePublicKey(tok.header.X5U, pub); err != nil {
		return err
	}
	salt, err := base64.StdEncoding.DecodeString(tok.claims.Salt)
	if err != nil {
		return err
	}
	secret, err := sharedSecret(b.key, pub)
	if err != nil {
		return err
	}
	b.c.EnableEncryption(sha256.Sum256(append(salt, secret...)))
	if err := b.Send(&packet.ClientToServerHandshake{}); err != nil {
		return err
	}
	ps, err := expect[*packet.PlayStatus](ctx, b)
	if err != nil {
		return err
	}
	if ps.Status != packet.PlayStatusLoginSuccess {
		return fmt.Errorf("play status %d", ps.Status)
	}
	return nil
}

// parseHandshake reads the header and claims of the handshake JWT.
func parseHandshake(jwt []byte, tok *handshakeToken) error {
	parts := strings.Split(string(jwt), ".")
	if len(parts) != 3 {
		return fmt.Errorf("handshake token has %d parts", len(parts))
	}
	hb, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return err
	}
	cb, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return err
	}
	if err := json.Unmarshal(hb, &tok.header); err != nil {
		return err
	}
	return json.Unmarshal(cb, &tok.claims)
}

// sharedSecret is the ECDH secret of the bot's key and the server's.
func sharedSecret(key *ecdsa.PrivateKey, server *ecdsa.PublicKey) ([]byte, error) {
	priv, err := key.ECDH()
	if err != nil {
		return nil, err
	}
	pub, err := server.ECDH()
	if err != nil {
		return nil, err
	}
	return priv.ECDH(pub)
}

// packs accepts the server's resource packs, having none to download.
func (b *Bot) packs(ctx context.Context) error {
	if _, err := expect[*packet.ResourcePacksInfo](ctx, b); err != nil {
		return err
	}
	if err := b.Send(&packet.ResourcePackClientResponse{Response: packet.PackResponseAllPacksDownloaded}); err != nil {
		return err
	}
	if _, err := expect[*packet.ResourcePackStack](ctx, b); err != nil {
		return err
	}
	return b.Send(&packet.ResourcePackClientResponse{Response: packet.PackResponseCompleted})
}

// spawn reads StartGame, asks for chunks, waits to be let in and says it is in.
func (b *Bot) spawn(ctx context.Context) error {
	sg, err := expect[*packet.StartGame](ctx, b)
	if err != nil {
		return err
	}
	b.RuntimeID, b.UniqueID, b.Pos = sg.EntityRuntimeID, sg.EntityUniqueID, sg.PlayerPosition
	b.asked = time.Now()
	if err := b.Send(&packet.RequestChunkRadius{ChunkRadius: b.view, MaxChunkRadius: uint8(min(b.view, 255))}); err != nil { //nolint:gosec // capped
		return err
	}
	for {
		ps, err := expect[*packet.PlayStatus](ctx, b)
		if err != nil {
			return err
		}
		if ps.Status == packet.PlayStatusPlayerSpawn {
			break
		}
	}
	b.spawned = time.Since(b.asked)
	b.NextInput.InputData = protocol.NewInputFlags(packet.InputFlagCount)
	// Bots say they stand on something, as a client on the ground does: BDS breaks five
	// times slower in the air, and lands every move without it.
	b.NextInput.InputData.Set(packet.InputFlagVerticalCollision)
	return b.Send(&packet.SetLocalPlayerAsInitialised{EntityRuntimeID: b.RuntimeID})
}

// Feet is where the bot stands.
func (b *Bot) Feet() mgl32.Vec3 { return b.Pos.Sub(mgl32.Vec3{0, posHeight, 0}) }

// MoveTo puts the bot's feet at feet on its next input.
func (b *Bot) MoveTo(feet mgl32.Vec3) { b.Pos = feet.Add(mgl32.Vec3{0, posHeight, 0}) }

// Input sends this tick's PlayerAuthInput with actions, if any, and the delta from the
// last position.
func (b *Bot) Input(last mgl32.Vec3, actions []protocol.PlayerBlockAction) error {
	b.tick++
	in := &b.NextInput
	in.Position, in.Delta, in.Tick = b.Pos, b.Pos.Sub(last), b.tick
	in.BlockActions = protocol.Optional[[]protocol.PlayerBlockAction]{}
	if len(actions) > 0 {
		in.BlockActions = protocol.Option(actions)
		now := time.Now()
		b.mu.Lock()
		for _, a := range actions {
			// The first action at a block starts its clock; the ones a survival break
			// sends every tick after it do not.
			if _, waiting := b.breaks[a.BlockPos]; !waiting {
				b.breaks[a.BlockPos] = now
			}
		}
		b.mu.Unlock()
	}
	return b.Send(in)
}

// Waiting reports whether a block action at pos was sent and the server has not answered
// it with a block update yet.
func (b *Bot) Waiting(pos protocol.BlockPos) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.breaks[pos]
	return ok
}

// Close disconnects the bot.
func (b *Bot) Close() error { return b.c.Close() }
