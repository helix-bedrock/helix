package ops_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/helix-bedrock/helix/server/ops"
)

// player is an Identity for tests.
type player struct {
	name, xuid string
	auth       bool
}

// Name is the test player's name.
func (p player) Name() string { return p.name }

// XUID is the test player's XUID.
func (p player) XUID() string { return p.xuid }

// Authenticated says whether the test player's login was vouched for.
func (p player) Authenticated() bool { return p.auth }

// quiet is a logger that drops everything.
var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// open writes content (unless empty) to a permissions.json in a new folder and opens it.
func open(t *testing.T, content string, trusted bool) (*ops.List, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), ops.FileName)
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return ops.New(ops.Config{Path: path, Log: quiet, Trusted: trusted}), path
}

// readEntries reads the file back as BDS's entries.
func readEntries(t *testing.T, path string) []ops.FileEntry {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // a test's own file
	if err != nil {
		t.Fatal(err)
	}
	var out []ops.FileEntry
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("saved file does not read: %v\n%s", err, data)
	}
	return out
}

// A BDS file loads, Add saves it with the name beside the XUID, and it reads back the same.
func TestLoadAndSave(t *testing.T) {
	l, path := open(t, `[{"permission":"operator","xuid":"2535400000000001"},{"permission":"Custom","xuid":"2535400000000002"}]`, true)
	if got := l.List(); len(got) != 2 || got[0].Level != ops.Operator || got[1].Level != ops.Custom {
		t.Fatalf("loaded %+v", got)
	}
	if err := l.Add(ops.Entry{Name: "Steve", Level: ops.Operator}); err != nil {
		t.Fatal(err)
	}
	got := readEntries(t, path)
	if len(got) != 3 || got[2] != (ops.FileEntry{Permission: "operator", Name: "Steve"}) || got[0].XUID != "2535400000000001" {
		t.Fatalf("saved %+v", got)
	}
	again := ops.New(ops.Config{Path: path, Log: quiet, Trusted: true})
	if len(again.List()) != 3 {
		t.Fatalf("read back %+v", again.List())
	}
	if removed, err := l.Remove("steve"); !removed || err != nil {
		t.Fatalf("remove: %v %v", removed, err)
	}
	if got := readEntries(t, path); len(got) != 2 {
		t.Fatalf("after remove %+v", got)
	}
}

// A missing file is an empty list, created at once as an empty file that reads back empty; no
// temporary files stay.
func TestMissingFile(t *testing.T) {
	l, path := open(t, "", true)
	if len(l.List()) != 0 {
		t.Fatal("not empty")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("empty file not created: %v", err)
	}
	if err := l.Reload(); err != nil || len(l.List()) != 0 {
		t.Fatalf("created file reads back as %v, %v", l.List(), err)
	}
	if err := l.Add(ops.Entry{XUID: "123", Level: ops.Operator}); err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(filepath.Dir(path))
	if len(files) != 1 {
		t.Fatalf("files left: %v", files)
	}
}

// Invalid entries are skipped and kept as they were when the file is saved again.
func TestInvalidEntries(t *testing.T) {
	l, path := open(t, `[
		{"permission":"operator","xuid":"not a number"},
		{"permission":"king","name":"Alex"},
		{"permission":"operator"},
		"text",
		{"permission":"operator","xuid":"77"},
		{"permission":"member","xuid":"77"}
	]`, true)
	if got := l.List(); len(got) != 1 || got[0].XUID != "77" || got[0].Level != ops.Operator {
		t.Fatalf("loaded %+v", got)
	}
	if err := l.Add(ops.Entry{Name: "Steve", Level: ops.Operator}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path) //nolint:gosec // a test's own file
	for _, kept := range []string{"not a number", "king", `"text"`} {
		if !strings.Contains(string(data), kept) {
			t.Errorf("invalid entry %q lost on save:\n%s", kept, data)
		}
	}
	if err := l.Add(ops.Entry{Level: ops.Operator}); err == nil {
		t.Error("an entry with no name or XUID was added")
	}
	if err := l.Add(ops.Entry{XUID: "12a", Level: ops.Operator}); err == nil {
		t.Error("a bad XUID was added")
	}
}

// A file that does not read keeps the last good list, is not overwritten, and reads again once
// fixed.
func TestBrokenFile(t *testing.T) {
	l, path := open(t, `[{"permission":"operator","xuid":"1"}]`, true)
	bad := []byte(`[{"permission":"operator","xuid":"1"`)
	if err := os.WriteFile(path, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Reload(); err == nil {
		t.Fatal("broken file read")
	}
	if !l.IsOperator(player{"A", "1", true}) {
		t.Fatal("last good list lost")
	}
	if err := l.Add(ops.Entry{XUID: "2", Level: ops.Operator}); err == nil {
		t.Fatal("a broken file was overwritten")
	}
	if data, _ := os.ReadFile(path); string(data) != string(bad) { //nolint:gosec // a test's own file
		t.Fatalf("broken file changed: %s", data)
	}
	if err := os.WriteFile(path, []byte(`{"permission":"operator"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Reload(); err == nil {
		t.Fatal("an object instead of a list read")
	}
	if err := os.WriteFile(path, []byte(`[{"permission":"operator","xuid":"3"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Reload(); err != nil {
		t.Fatal(err)
	}
	if l.IsOperator(player{"A", "1", true}) || !l.IsOperator(player{"B", "3", true}) {
		t.Fatalf("fixed file not used: %+v", l.List())
	}
}

// A name entry binds to the first authenticated player with the name: the XUID is saved, and
// from then on only that XUID matches; the label follows the player's name.
func TestNameBinding(t *testing.T) {
	l, path := open(t, `[{"permission":"operator","name":"Steve"}]`, true)
	if lv, ok := l.Bind(player{"steve", "100", true}); !ok || lv != ops.Operator {
		t.Fatal("authenticated player with the name not bound")
	}
	if got := readEntries(t, path); len(got) != 1 || got[0].XUID != "100" || got[0].Name != "steve" {
		t.Fatalf("binding not saved: %+v", got)
	}
	if _, ok := l.Bind(player{"Steve", "200", true}); ok {
		t.Fatal("another account with the name matched a bound entry")
	}
	if lv, ok := l.Bind(player{"Renamed", "100", true}); !ok || lv != ops.Operator {
		t.Fatal("bound XUID not matched under a new name")
	}
	if got := readEntries(t, path); got[0].Name != "Renamed" {
		t.Fatalf("label not updated: %+v", got)
	}
}

// Nothing binds or matches unless the login was vouched for and online mode is on.
func TestNoBindingOffline(t *testing.T) {
	const file = `[{"permission":"operator","name":"Steve"},{"permission":"operator","xuid":"100"}]`
	offline, path := open(t, file, false)
	for _, p := range []player{{"Steve", "300", true}, {"Steve", "300", false}, {"Alex", "100", true}} {
		if _, ok := offline.Bind(p); ok {
			t.Errorf("offline list matched %+v", p)
		}
		if offline.IsOperator(p) {
			t.Errorf("offline list made %+v an operator", p)
		}
	}
	if got := readEntries(t, path); got[0].XUID != "" {
		t.Fatalf("offline list bound a name: %+v", got)
	}
	online, _ := open(t, file, true)
	for _, p := range []player{{"Steve", "300", false}, {"Alex", "100", false}} {
		if _, ok := online.Bind(p); ok {
			t.Errorf("unauthenticated login matched %+v", p)
		}
	}
	if got := online.List(); got[0].XUID != "" {
		t.Fatalf("unauthenticated login bound a name: %+v", got)
	}
}

// An entry with an XUID is never matched by its name.
func TestXUIDEntryNotMatchedByName(t *testing.T) {
	l, _ := open(t, `[{"permission":"operator","name":"Steve","xuid":"100"}]`, true)
	if _, ok := l.Bind(player{"Steve", "999", true}); ok {
		t.Fatal("XUID entry matched by name")
	}
	if l.IsOperator(player{"Steve", "999", true}) {
		t.Fatal("XUID entry made a namesake an operator")
	}
	if !l.IsOperator(player{"Other", "100", true}) {
		t.Fatal("XUID entry not matched by XUID")
	}
}

// Two players with the same name joining at once: exactly one binds the entry.
func TestConcurrentBind(t *testing.T) {
	for range 20 {
		l, path := open(t, `[{"permission":"operator","name":"Steve"}]`, true)
		var wg sync.WaitGroup
		var bound atomic.Int32
		var winner atomic.Value
		for i := range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				xuid := string(rune('1' + i))
				if _, ok := l.Bind(player{"Steve", xuid, true}); ok {
					bound.Add(1)
					winner.Store(xuid)
				}
			}()
		}
		wg.Wait()
		if bound.Load() != 1 {
			t.Fatalf("%d players bound one entry", bound.Load())
		}
		if got := readEntries(t, path); len(got) != 1 || got[0].XUID != winner.Load() {
			t.Fatalf("saved %+v, winner %v", got, winner.Load())
		}
	}
}

// Reload picks up a changed level and tells OnChange; ReloadIfChanged sees an edit.
func TestReloadUpdatesLevel(t *testing.T) {
	l, path := open(t, `[{"permission":"operator","xuid":"100"}]`, true)
	var changes atomic.Int32
	l.OnChange(func() { changes.Add(1) })
	p := player{"Steve", "100", true}
	if !l.IsOperator(p) {
		t.Fatal("not an operator")
	}
	if err := os.WriteFile(path, []byte(`[{"permission":"visitor","xuid":"100"},{"permission":"operator","xuid":"200"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	l.ReloadIfChanged()
	if lv, ok := l.Lookup(p); !ok || lv != ops.Visitor {
		t.Fatalf("level after reload %v %v", lv, ok)
	}
	if changes.Load() != 1 {
		t.Fatalf("OnChange ran %d times", changes.Load())
	}
	l.ReloadIfChanged()
	if changes.Load() != 1 {
		t.Fatal("reloaded an unchanged file")
	}
	if err := l.Add(ops.Entry{XUID: "100", Level: ops.Operator}); err != nil {
		t.Fatal(err)
	}
	l.ReloadIfChanged()
	if changes.Load() != 2 || !l.IsOperator(p) {
		t.Fatalf("own write reloaded or lost: %d changes", changes.Load())
	}
}

// An entry with only a name has no permission written: it is an operator.
func TestEntryWithoutPermission(t *testing.T) {
	e, err := ops.DecodeEntry([]byte(`{"name": "Steve"}`))
	if err != nil || e.Level != ops.Operator || e.Name != "Steve" {
		t.Fatalf("got %+v, %v", e, err)
	}
	if _, err := ops.DecodeEntry([]byte(`{"name": "Steve", "permission": "admin"}`)); err == nil {
		t.Fatal("an unknown permission was taken")
	}
}
