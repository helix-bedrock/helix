package banlist_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/helix-bedrock/helix/server/banlist"
)

// lists serves made-up lists of documentation ranges by path; a path not set answers 500.
type lists struct {
	mu    sync.Mutex
	files map[string]string
}

func (l *lists) set(path, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.files[path] = text
}

func (l *lists) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	text, ok := l.files[r.URL.Path]
	l.mu.Unlock()
	if r.URL.Path == "/plain" {
		http.Redirect(w, r, "http://"+r.Host+"/v4", http.StatusFound)
		return
	}
	if !ok {
		http.Error(w, "gone", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write([]byte(text))
}

// TestDownload fetches lists from a local server: they are used and kept for the next start, and a
// broken, far too short or too large download keeps the last good ones.
func TestDownload(t *testing.T) {
	l := &lists{files: map[string]string{
		"/v4": "198.51.100.0/24\n203.0.113.0/25\nnot a range\n0.0.0.0/0\n",
		"/v6": "2001:db8:1::/48\n2001:db8:2::/48\n",
	}}
	srv := httptest.NewTLSServer(l)
	defer srv.Close()
	path := filepath.Join(t.TempDir(), banlist.DownloadedFileName)
	into := banlist.NewRanges(path, nil)
	conf := banlist.DownloadConfig{URLs: []string{srv.URL + "/v4", srv.URL + "/v6"}, Client: srv.Client(), MaxBytes: 1 << 10}
	d, err := banlist.NewDownload(conf, into)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.Fetch(ctx); err != nil {
		t.Fatal(err)
	}
	holds := func(r *banlist.Ranges, addr string) bool { return r.Holds(netip.MustParseAddr(addr)) }
	if into.Len() != 4 || !holds(into, "198.51.100.9") || !holds(into, "2001:db8:2::1") || holds(into, "192.0.2.1") {
		t.Fatalf("after the download %d ranges", into.Len())
	}
	// The next start, without the network.
	if again := banlist.NewRanges(path, nil); again.Len() != 4 || !holds(again, "203.0.113.1") {
		t.Fatalf("the kept file has %d ranges", again.Len())
	}

	keeps := func(why string) {
		t.Helper()
		if err := d.Fetch(ctx); err == nil {
			t.Fatalf("%s: the download was taken", why)
		}
		if into.Len() != 4 || !holds(into, "198.51.100.9") {
			t.Fatalf("%s: the last good list is gone (%d ranges)", why, into.Len())
		}
	}
	l.set("/v6", strings.Repeat("2001:db8:3::/48\n", 100))
	keeps("too large")
	l.set("/v6", "")
	l.set("/v4", "198.51.100.0/24\n")
	keeps("far too short")
	l.mu.Lock()
	delete(l.files, "/v4")
	l.mu.Unlock()
	keeps("broken")

	if _, err := banlist.NewDownload(banlist.DownloadConfig{URLs: []string{"http://example.invalid/list.txt"}}, into); !errors.Is(err, banlist.ErrNotHTTPS) {
		t.Errorf("an http list: %v", err)
	}
	redirect, err := banlist.NewDownload(banlist.DownloadConfig{URLs: []string{srv.URL + "/plain"}, Client: srv.Client()}, into)
	if err != nil {
		t.Fatal(err)
	}
	if err := redirect.Fetch(ctx); !errors.Is(err, banlist.ErrNotHTTPS) {
		t.Errorf("a redirect to http: %v", err)
	}
}
