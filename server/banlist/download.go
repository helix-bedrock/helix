package banlist

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/helix-bedrock/helix/server/iprange"
	"github.com/helix-bedrock/helix/server/playerlist"
)

// The owner may name lists of VPN ranges on the web, such as the vpn lists of
// github.com/X4BNet/lists_vpn (output/vpn/ipv4.txt and ipv6.txt). Only then does the server fetch
// them: a plain GET of each list, in the background, with nothing about any player sent, and the
// lists kept in a file of the server folder for the next start without the network. No list is
// complete, and one may hold the address of a player who uses no VPN.

// DownloadedFileName is the file the downloaded lists are kept in, in the server folder.
const DownloadedFileName = "vpn-ranges-downloaded.txt"

// Defaults of the download's settings.
const (
	// DefaultDownloadEvery is how often the lists are fetched again: once a day.
	DefaultDownloadEvery = 24 * time.Hour
	// DefaultDownloadMB is the largest download of all lists together, in MB.
	DefaultDownloadMB = 16
	// DefaultDownloadTimeout is how long fetching one list may take.
	DefaultDownloadTimeout = time.Minute
)

// keptShare is the least share of the last good list's ranges a new download must have: one with
// far fewer is taken for a broken list, and the last good one stays.
const keptShare = 2

// httpsScheme is the only scheme a list is fetched over.
const httpsScheme = "https"

// DownloadConfig configures Download.
type DownloadConfig struct {
	// URLs are the lists, each https; empty fetches nothing.
	URLs []string
	// Every is how often they are fetched again; 0 means DefaultDownloadEvery.
	Every time.Duration
	// MaxBytes is the most bytes of all lists together; 0 means DefaultDownloadMB.
	MaxBytes int64
	// Timeout is how long one list may take; 0 means DefaultDownloadTimeout.
	Timeout time.Duration
	// Log receives what happens; nil means slog.Default().
	Log *slog.Logger
	// Client fetches the lists; nil makes one with Timeout. Either follows only https redirects.
	Client *http.Client
}

// Download fetches the owner's lists of VPN ranges into a Ranges, whose file keeps them.
type Download struct {
	c    DownloadConfig
	urls []*url.URL
	into *Ranges
}

// ErrNotHTTPS is why a list's address is refused: only https is fetched.
var ErrNotHTTPS = errors.New("banlist: a list of ranges is fetched over https only")

// NewDownload checks the lists' addresses. into is the set the lists go to: its file is written
// with each good download and read again.
func NewDownload(c DownloadConfig, into *Ranges) (*Download, error) {
	c.Every = cmp.Or(c.Every, DefaultDownloadEvery)
	c.MaxBytes = cmp.Or(c.MaxBytes, DefaultDownloadMB<<20)
	c.Timeout = cmp.Or(c.Timeout, DefaultDownloadTimeout)
	c.Log = cmp.Or(c.Log, slog.Default())
	client := http.Client{Timeout: c.Timeout}
	if c.Client != nil {
		client = *c.Client
	}
	client.CheckRedirect = httpsOnly
	c.Client = &client
	d := &Download{c: c, into: into}
	for _, s := range c.URLs {
		u, err := url.Parse(strings.TrimSpace(s))
		if err != nil {
			return nil, err
		}
		if u.Scheme != httpsScheme || u.Host == "" {
			return nil, fmt.Errorf("%w: %s", ErrNotHTTPS, u.Redacted())
		}
		d.urls = append(d.urls, u)
	}
	return d, nil
}

// httpsOnly refuses a redirect away from https.
func httpsOnly(req *http.Request, _ []*http.Request) error {
	if req.URL.Scheme != httpsScheme {
		return ErrNotHTTPS
	}
	return nil
}

// Run fetches the lists at once and then every c.Every, until ctx ends. Nothing without lists.
func (d *Download) Run(ctx context.Context) {
	if len(d.urls) == 0 {
		return
	}
	t := time.NewTicker(d.c.Every)
	defer t.Stop()
	for {
		if err := d.Fetch(ctx); err != nil && ctx.Err() == nil {
			d.c.Log.Warn("Cannot fetch the lists of VPN ranges; keeping the last good ones", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Fetch fetches every list once. When all are good, together they replace the set and its file;
// else the last good set stays: a list that does not come, one over the size limit, one with no
// range, or all of them with far fewer ranges than the last good set.
func (d *Download) Fetch(ctx context.Context) error {
	var all bytes.Buffer
	for _, u := range d.urls {
		if err := d.fetch(ctx, u, &all); err != nil {
			return fmt.Errorf("%s: %w", u.Redacted(), err)
		}
		all.WriteByte('\n')
	}
	ranges, skipped, err := ParseRanges(bytes.NewReader(all.Bytes()))
	switch last := d.into.Len(); {
	case err != nil:
		return err
	case len(ranges) == 0:
		return errors.New("the lists hold no range")
	case len(ranges)*keptShare < last:
		return fmt.Errorf("the lists hold %d ranges, far fewer than the %d of the last good ones", len(ranges), last)
	}
	if err := d.save(ranges); err != nil {
		return err
	}
	if err := d.into.Reload(); err != nil {
		return err
	}
	d.c.Log.Info("Fetched the lists of VPN ranges", "lists", len(d.urls), "ranges", len(ranges), "skipped", skipped)
	return nil
}

// fetch appends one list to all, keeping all within c.MaxBytes.
func (d *Download) fetch(ctx context.Context, u *url.URL, all *bytes.Buffer) error {
	ctx, cancel := context.WithTimeout(ctx, d.c.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	resp, err := d.c.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("answered %s", resp.Status)
	}
	room := d.c.MaxBytes - int64(all.Len())
	n, err := all.ReadFrom(io.LimitReader(resp.Body, room+1))
	if err != nil {
		return err
	}
	if n > room {
		return fmt.Errorf("the lists are larger than %d bytes", d.c.MaxBytes)
	}
	return nil
}

// save writes the ranges to the set's file (playerlist.WriteAtomic), one a line.
func (d *Download) save(ranges []iprange.Range[struct{}]) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s Downloaded %s from the lists of vpn-list-urls; written again at each download.\n",
		rangesComment, time.Now().UTC().Format(TimeLayout))
	for _, r := range ranges {
		b.WriteString(r.Prefix.String())
		b.WriteByte('\n')
	}
	return playerlist.WriteAtomic(d.into.Path(), b.Bytes())
}
