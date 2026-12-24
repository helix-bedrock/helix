package pack_test

import (
	"archive/zip"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/helix-bedrock/helix/server/pack"
)

// IDs of the test's packs.
const (
	idOne     = "11111111-2222-4333-8444-000000000001"
	idTwo     = "11111111-2222-4333-8444-000000000002"
	idZip     = "11111111-2222-4333-8444-000000000003"
	idMissing = "11111111-2222-4333-8444-000000000004"
)

// manifest is a pack's manifest.
func manifest(name, id, version string) string {
	return `{"format_version":2,"header":{"name":"` + name + `","uuid":"` + id + `","version":` + version + `},"modules":[]}`
}

// write puts a file into the test's server folder.
func write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestOpen checks that a world's packs are found in each folder they may stand in, in the order of its
// list, the newest copy of each.
func TestOpen(t *testing.T) {
	t.Parallel()
	server := t.TempDir()
	world := filepath.Join(server, "worlds", "w")
	write(t, filepath.Join(server, pack.Folder, "one", "manifest.json"), manifest("old", idOne, "[1,0,0]"))
	write(t, filepath.Join(server, pack.DevelopmentFolder, "one", "manifest.json"), manifest("new", idOne, "[1,2,0]"))
	write(t, filepath.Join(world, pack.Folder, "two", "manifest.json"), manifest("two", idTwo, "[1,0,0]"))
	f, err := os.Create(filepath.Join(server, pack.Folder, "zip.mcpack")) //nolint:gosec // the test's folder
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, text := range map[string]string{"manifest.json": manifest("zip", idZip, "[0,0,1]"), "functions/a.mcfunction": "say a"} {
		e, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(z.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	list := `[{"pack_id":"` + idTwo + `","version":[1,0,0]},{"pack_id":"` + idMissing + `","version":[1,0,0]},{"pack_id":"` +
		idZip + `","version":[0,0,1]},{"pack_id":"` + idOne + `","version":[1,0,0]}]`
	write(t, filepath.Join(world, pack.ListFile), list)
	stack, err := pack.Open(server, world)
	if !errors.Is(err, pack.ErrMissing) {
		t.Errorf("error %v, want the missing pack", err)
	}
	defer func() {
		if err := stack.Close(); err != nil {
			t.Error(err)
		}
	}()
	names := make([]string, 0, len(stack))
	for _, p := range stack {
		names = append(names, p.Name+" "+p.Version.String())
	}
	if len(names) != 3 || names[0] != "two 1.0.0" || names[1] != "zip 0.0.1" || names[2] != "new 1.2.0" {
		t.Fatalf("packs %q", names)
	}
	if text, err := fs.ReadFile(stack[1].Files, "functions/a.mcfunction"); err != nil || string(text) != "say a" {
		t.Errorf("file of the zip: %q, %v", text, err)
	}
}

// TestOpenNone checks a world without packs.
func TestOpenNone(t *testing.T) {
	t.Parallel()
	if stack, err := pack.Open(t.TempDir(), t.TempDir()); len(stack) != 0 || err != nil {
		t.Errorf("%v, %v", stack, err)
	}
}
