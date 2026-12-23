package sim

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/helix-bedrock/protocol/conn"
)

// The bots of a run may live in a process of their own (Config.BotProcess), so the run's heap
// and CPU are the server's alone. The two talk over loopback TCP, each batch led by its
// length. The bot process says when its bots are in, waits to be told to start, and
// leaves when its input closes.
const (
	// botsJoined is the line the bot process writes once every bot is in the world.
	botsJoined = "joined"
	// botsGo is the line that sets its bots going.
	botsGo = "go"
	// maxBatch bounds the length a peer may give for one batch.
	maxBatch = 64 << 20
	// loopback is the address the server listens for bots on: any free port.
	loopback = "127.0.0.1:0"
)

// tcpTransport is the transport the bots of another process join over.
type tcpTransport struct{ net.Listener }

// SetPong does nothing: nobody pings it.
func (tcpTransport) SetPong([]byte) {}

// Accept waits for the next bot.
func (t tcpTransport) Accept() (net.Conn, error) {
	c, err := t.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return newTCPConn(c), nil
}

// tcpConn carries whole batches over TCP.
type tcpConn struct {
	net.Conn
	r   *bufio.Reader
	mu  sync.Mutex
	out []byte
}

func newTCPConn(c net.Conn) *tcpConn { return &tcpConn{Conn: c, r: bufio.NewReader(c)} }

// ReadPacket reads the next batch.
func (c *tcpConn) ReadPacket() ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(c.r, head[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(head[:])
	if n > maxBatch {
		return nil, fmt.Errorf("sim: batch of %d bytes", n)
	}
	b := make([]byte, n)
	_, err := io.ReadFull(c.r, b)
	return b, err
}

// Read reads the next batch into b.
func (c *tcpConn) Read(b []byte) (int, error) {
	p, err := c.ReadPacket()
	return copy(b, p), err
}

// Write sends b as one batch.
func (c *tcpConn) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.out = binary.LittleEndian.AppendUint32(c.out[:0], uint32(len(b))) //nolint:gosec // far below 4 GiB
	c.out = append(c.out, b...)
	if _, err := c.Conn.Write(c.out); err != nil {
		return 0, err
	}
	return len(b), nil
}

// remoteBots is the bot process of a run.
type remoteBots struct {
	cmd *exec.Cmd
	in  io.WriteCloser
}

// serverOnly reports whether a variable is meant for the server alone: the runtime's debug output
// and memory settings. The bot process would write its own collections into the server's log.
func serverOnly(env string) bool {
	name, _, _ := strings.Cut(env, "=")
	switch strings.ToUpper(name) {
	case "GODEBUG", "GOGC", "GOMEMLIMIT", "GOMAXPROCS":
		return true
	}
	return false
}

// startRemote starts the bot process for n bots of sc and waits until they are in.
func (w *World) startRemote(ctx context.Context, process []string, sc Scenario, n int) (*remoteBots, error) {
	args := slices.Concat(process[1:], []string{
		w.bots.Addr().String(), sc.Name, strconv.Itoa(n), strconv.Itoa(int(w.size)),
		strconv.FormatFloat(float64(w.surface), 'g', -1, 32), strconv.Itoa(int(w.view)),
	})
	cmd := exec.CommandContext(ctx, process[0], args...) //nolint:gosec // the run's own program
	cmd.Stderr = os.Stderr
	cmd.Env = slices.DeleteFunc(os.Environ(), serverOnly)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("sim: bot process: %w", err)
	}
	rb := &remoteBots{cmd: cmd, in: in}
	line, err := bufio.NewReader(out).ReadString('\n')
	if strings.TrimSpace(line) != botsJoined {
		rb.close()
		return nil, fmt.Errorf("sim: bot process did not join: %w", err)
	}
	return rb, nil
}

// start sets the bots going.
func (rb *remoteBots) start() error {
	_, err := fmt.Fprintln(rb.in, botsGo)
	return err
}

// close has the bots leave and waits for their process to end.
func (rb *remoteBots) close() {
	_ = rb.in.Close()
	_ = rb.cmd.Wait()
}

// ServeBots is the bot process: args are what startRemote adds to Config.BotProcess. It
// returns once in closes.
func ServeBots(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) != 6 {
		return errors.New("sim: a bot process is started by a run, not by hand")
	}
	sc, ok := Find(args[1])
	if !ok || sc.Bot == nil {
		return fmt.Errorf("sim: no bots in scenario %q", args[1])
	}
	n, err := strconv.Atoi(args[2])
	if err != nil {
		return err
	}
	size, err := strconv.ParseInt(args[3], 10, 32)
	if err != nil {
		return err
	}
	surface, err := strconv.ParseFloat(args[4], 32)
	if err != nil {
		return err
	}
	view, err := strconv.ParseInt(args[5], 10, 32)
	if err != nil {
		return err
	}
	w := &World{size: int32(size), view: int32(view), surface: float32(surface), dial: func() (conn.Transport, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, "tcp", args[0])
		if err != nil {
			return nil, err
		}
		return newTCPConn(c), nil
	}}
	bs, err := w.login(ctx, n)
	if err != nil {
		return err
	}
	defer bs.Close()
	if _, err := fmt.Fprintln(out, botsJoined); err != nil {
		return err
	}
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		if lines.Text() == botsGo {
			bs.Drive(w, sc.Bot)
		}
	}
	return lines.Err()
}
