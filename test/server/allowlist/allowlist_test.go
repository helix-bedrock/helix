package allowlist_test

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/server/allowlist"
)

// joiner is a player joining.
type joiner struct {
	name, xuid string
	// known says Xbox Live vouched for it.
	known bool
}

func (j joiner) Name() string        { return j.name }
func (j joiner) XUID() string        { return j.xuid }
func (j joiner) Authenticated() bool { return j.known }

// open opens a list in a new folder whose file holds text, "" for no file.
func open(t *testing.T, text string, trusted, on bool) (*allowlist.List, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), allowlist.FileName)
	if text != "" {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return allowlist.New(allowlist.Config{Path: path, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Trusted: trusted, On: on}), path
}

// TestAdmits checks who may join: everybody while the list is off, else those it names, of whom one
// named only by name is bound to the first account with it.
func TestAdmits(t *testing.T) {
	l, path := open(t, `[{"ignoresPlayerLimit":true,"name":"Steve"},{"ignoresPlayerLimit":false,"name":"Alex","xuid":"7"}]`, true, true)
	check := func(j joiner, allowed, pastLimit bool) {
		t.Helper()
		if a, p := l.Admits(j); a != allowed || p != pastLimit {
			t.Errorf("%+v: allowed %v past the limit %v, want %v %v", j, a, p, allowed, pastLimit)
		}
	}
	check(joiner{"steve", "5", true}, true, true)
	check(joiner{"Steve", "6", true}, false, false)
	check(joiner{"Renamed", "7", true}, true, false)
	check(joiner{"Steve", "5", false}, false, false)
	check(joiner{"Nobody", "9", true}, false, false)
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"xuid": "5"`) || !strings.Contains(string(data), "Renamed") {
		t.Errorf("file %s, %v: want Steve bound to 5 and Alex renamed", data, err)
	}
	if err := l.SetOn(false); err != nil {
		t.Fatal(err)
	}
	check(joiner{"Nobody", "9", true}, true, false)
	check(joiner{"Nobody", "9", false}, true, false)
}

// TestNeedsOnlineMode checks the list cannot be on when any client may claim any name.
func TestNeedsOnlineMode(t *testing.T) {
	l, _ := open(t, "", false, true)
	if l.On() || !errors.Is(l.SetOn(true), allowlist.ErrNotTrusted) {
		t.Error("the list is on without online mode")
	}
}

// TestAddRemove checks names are listed once, by their exact text, and kept in the file.
func TestAddRemove(t *testing.T) {
	l, path := open(t, "", true, false)
	for _, step := range []struct {
		do   func(string) error
		name string
		ok   bool
	}{
		{l.Add, "Foo", true}, {l.Add, "Foo", false}, {l.Add, "foo", true}, {l.Add, "", false},
		{l.Remove, "FOO", false}, {l.Remove, "Foo", true}, {l.Remove, "Foo", false},
	} {
		if err := step.do(step.name); (err == nil) != step.ok {
			t.Errorf("%q: %v, want success %v", step.name, err, step.ok)
		}
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Reload(); err == nil || len(l.List()) != 1 {
		t.Errorf("a broken file: %v, %d entries, want an error and the last good entry", err, len(l.List()))
	}
	if err := l.Add("Bar"); err == nil {
		t.Error("a broken file was overwritten")
	}
}
