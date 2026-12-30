package banlist

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/helix/server/iprange"
	"github.com/helix-bedrock/helix/server/playerlist"
)

// MaxRangesFileSize is the largest list of ranges read, in bytes: room for millions of lines.
const MaxRangesFileSize = 64 << 20

// rangesComment starts a comment, to the end of its line.
const rangesComment = "#"

// local are the ranges of addresses that never leave a network: this machine's own (loopback)
// and the private ones (RFC 1918 and RFC 4193). A list of ranges to keep out never holds them, so
// a wrong line cannot keep out the console's tools or players on the same network.
var local = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("fc00::/7"),
}

// Local says p is or holds part of a local range.
func Local(p netip.Prefix) bool {
	for _, l := range local {
		if iprange.Holds(l, p.Addr()) || iprange.Holds(p, l.Addr()) {
			return true
		}
	}
	return false
}

// Ranges is a set of address ranges the owner keeps in a text file: one address or CIDR range a
// line, # to the end of a line a comment. Helix uses it for the addresses of VPNs and proxies. A
// line that does not read, or that holds a local range (Local), is skipped and counted. A lookup
// takes no lock and allocates nothing.
type Ranges struct {
	// path is the file; empty is no list.
	path string
	log  *slog.Logger

	// mu serializes reading the file.
	mu    sync.Mutex
	stamp playerlist.Stamp
	// table is the set as looked up.
	table atomic.Pointer[iprange.Table[struct{}]]
	// count is how many ranges the set has.
	count atomic.Int64
}

// NewRanges reads the set at path. Empty path is a set that holds nothing. A missing file or one
// that cannot be read is logged and holds nothing until it reads.
func NewRanges(path string, log *slog.Logger) *Ranges {
	r := &Ranges{path: path, log: cmp.Or(log, slog.Default())}
	if path != "" {
		_ = r.Reload() // Reload logs it.
	}
	return r
}

// Path is the file.
func (r *Ranges) Path() string { return r.path }

// Len is how many ranges the set has.
func (r *Ranges) Len() int {
	if r == nil {
		return 0
	}
	return int(r.count.Load())
}

// Holds says one of the ranges holds addr. A nil set holds nothing.
func (r *Ranges) Holds(addr netip.Addr) bool {
	if r == nil {
		return false
	}
	_, ok := r.table.Load().Lookup(addr)
	return ok
}

// Reload reads the file again; a nil set has none. When it cannot be read that is logged and returned, and the last
// good set stays.
func (r *Ranges) Reload() error {
	if r == nil || r.path == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reload()
}

// reload is Reload with r.mu held.
func (r *Ranges) reload() error {
	r.stamp = playerlist.StampOf(r.path)
	ranges, skipped, err := readRanges(r.path)
	if err != nil {
		r.log.Error("Cannot read the list of ranges; keeping the last good one", "file", r.path, "err", err)
		return err
	}
	if skipped > 0 {
		r.log.Warn("Skipped lines of the list of ranges that are no range or hold a local one", "file", r.path, "lines", skipped)
	}
	r.table.Store(iprange.Build(ranges))
	r.count.Store(int64(len(ranges)))
	r.log.Info("Read the list of ranges", "file", r.path, "ranges", len(ranges))
	return nil
}

// ReloadIfChanged reloads the file when its size or time changed: one stat.
func (r *Ranges) ReloadIfChanged() {
	if r == nil || r.path == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if playerlist.StampOf(r.path) != r.stamp {
		_ = r.reload() // reload logs it.
	}
}

// readRanges reads a file of ranges.
func readRanges(path string) (ranges []iprange.Range[struct{}], skipped int, err error) {
	f, err := os.Open(path) //nolint:gosec // the path is the server's own setting
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()
	return ParseRanges(io.LimitReader(f, MaxRangesFileSize+1))
}

// ErrRangesTooLarge is why a list of ranges larger than MaxRangesFileSize is refused.
var ErrRangesTooLarge = fmt.Errorf("a list of ranges larger than %d bytes", MaxRangesFileSize)

// ParseRanges reads a list of ranges, counting the lines it skips. More than MaxRangesFileSize
// bytes is ErrRangesTooLarge.
func ParseRanges(in io.Reader) (ranges []iprange.Range[struct{}], skipped int, err error) {
	sc := bufio.NewScanner(in)
	read := 0
	for sc.Scan() {
		line := sc.Bytes()
		if read += len(line) + 1; read > MaxRangesFileSize {
			return nil, 0, ErrRangesTooLarge
		}
		if i := bytes.Index(line, []byte(rangesComment)); i >= 0 {
			line = line[:i]
		}
		text := strings.TrimSpace(string(line))
		if text == "" {
			continue
		}
		p, err := iprange.Parse(text)
		if err != nil || Local(p) {
			skipped++
			continue
		}
		ranges = append(ranges, iprange.Range[struct{}]{Prefix: p})
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return nil, 0, fmt.Errorf("a line longer than %d bytes: %w", bufio.MaxScanTokenSize, err)
		}
		return nil, 0, err
	}
	return ranges, skipped, nil
}
