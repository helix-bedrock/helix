// Package pack finds the behaviour packs a world uses: the ones its world_behavior_packs.json names,
// where the server keeps its packs, as folders or as .mcpack files.
//
// API: advanced. What is read of a pack follows the game's own format.
package pack

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// The names of the files and folders packs are kept in.
const (
	// ListFile lists, in a world's folder, the behaviour packs it uses, the topmost first.
	ListFile = "world_behavior_packs.json"
	// Folder holds behaviour packs, in the server's folder and in a world's.
	Folder = "behavior_packs"
	// DevelopmentFolder holds the server's behaviour packs that are being worked on.
	DevelopmentFolder = "development_behavior_packs"
	// manifestFile describes a pack, in its root.
	manifestFile = "manifest.json"
	// archiveSuffix ends the name of a pack in one file.
	archiveSuffix = ".mcpack"
)

// maxManifest is the size of the largest manifest read, in bytes: Helix's own bound.
const maxManifest = 1 << 20

// ErrMissing is a pack a world's list names that the server does not have.
var ErrMissing = errors.New("pack not found")

// Version is a pack's version: major, minor and patch.
type Version [3]int

// String is the version as it is written, such as 1.0.0.
func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// UnmarshalJSON reads both ways a manifest writes a version: [1, 0, 0] and "1.0.0".
func (v *Version) UnmarshalJSON(b []byte) error {
	var numbers []int
	if err := json.Unmarshal(b, &numbers); err != nil {
		var text string
		if json.Unmarshal(b, &text) != nil {
			return fmt.Errorf("pack: version: %w", err)
		}
		text, _, _ = strings.Cut(text, "-")
		for _, part := range strings.Split(text, ".") {
			n, err := strconv.Atoi(part)
			if err != nil {
				return fmt.Errorf("pack: version %q: %w", text, err)
			}
			numbers = append(numbers, n)
		}
	}
	*v = Version{}
	copy(v[:], numbers)
	return nil
}

// Pack is a behaviour pack.
type Pack struct {
	// Name is the pack's name, from its manifest.
	Name string
	// ID is what a world's list names it by.
	ID uuid.UUID
	// Version is the pack's own version.
	Version Version
	// Path is where the pack is: its folder or its file.
	Path string
	// Files are the pack's files, read until Close.
	Files fs.FS
	// closer closes the pack's file, nil for a folder.
	closer io.Closer
}

// Close lets go of the pack's file.
func (p *Pack) Close() error {
	if p.closer == nil {
		return nil
	}
	return p.closer.Close()
}

// Stack is the packs a world uses, the topmost first: of two packs with the same file the one above
// is the one that counts.
type Stack []*Pack

// Close lets go of the files of every pack.
func (s Stack) Close() error {
	errs := make([]error, 0, len(s))
	for _, p := range s {
		errs = append(errs, p.Close())
	}
	return errors.Join(errs...)
}

// Files are the packs' files, in the same order.
func (s Stack) Files() []fs.FS {
	out := make([]fs.FS, len(s))
	for i, p := range s {
		out[i] = p.Files
	}
	return out
}

// listed is one pack of a world's list.
type listed struct {
	// ID is the pack's.
	ID uuid.UUID `json:"pack_id"`
}

// manifest is what is read of a pack's manifest.
type manifest struct {
	// Header names the pack.
	Header struct {
		// Name is the pack's name.
		Name string `json:"name"`
		// ID is the pack's.
		ID uuid.UUID `json:"uuid"`
		// Version is the pack's.
		Version Version `json:"version"`
	} `json:"header"`
}

// Open finds the packs the world in the folder worldDir uses, in the order of its list. They stand in the
// world's own folder or in one of serverDir's; as on BDS a pack is found by its ID, whatever version the list
// names, and of several copies the newest counts. It returns what could be opened together with what was
// wrong with the rest. Close the Stack once its files are read.
func Open(serverDir, worldDir string) (Stack, error) {
	raw, err := os.ReadFile(filepath.Join(worldDir, ListFile)) //nolint:gosec // the server's own world folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("pack: %w", err)
	}
	var list []listed
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("pack: %s: %w", ListFile, err)
	}
	if len(list) == 0 {
		return nil, nil
	}
	used := map[uuid.UUID]*Pack{}
	for _, l := range list {
		used[l.ID] = nil
	}
	var errs []error
	for _, dir := range []string{
		filepath.Join(worldDir, Folder), filepath.Join(serverDir, DevelopmentFolder), filepath.Join(serverDir, Folder),
	} {
		errs = append(errs, find(dir, used))
	}
	var stack Stack
	for _, l := range list {
		switch p := used[l.ID]; {
		case p == nil:
			errs = append(errs, fmt.Errorf("pack: %s: %w", l.ID, ErrMissing))
		case !slices.Contains(stack, p):
			stack = append(stack, p)
		}
	}
	return stack, errors.Join(errs...)
}

// find opens the packs of a folder that used asks for, and keeps the newest of each.
func find(dir string, used map[uuid.UUID]*Pack) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("pack: %w", err)
	}
	var errs []error
	for _, e := range entries {
		p, err := open(filepath.Join(dir, e.Name()))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if p == nil {
			continue
		}
		old, wanted := used[p.ID]
		if !wanted || old != nil && slices.Compare(p.Version[:], old.Version[:]) <= 0 {
			errs = append(errs, p.Close())
			continue
		}
		if old != nil {
			errs = append(errs, old.Close())
		}
		used[p.ID] = p
	}
	return errors.Join(errs...)
}

// open reads the manifest of the pack at path; nil for something that is no pack.
func open(path string) (*Pack, error) {
	p := &Pack{Path: path, Files: os.DirFS(path)}
	if strings.EqualFold(filepath.Ext(path), archiveSuffix) {
		z, err := zip.OpenReader(path)
		if err != nil {
			return nil, fmt.Errorf("pack: %s: %w", path, err)
		}
		p.Files, p.closer = z, z
	}
	m, err := readManifest(p.Files)
	if err != nil {
		closed := p.Close()
		if errors.Is(err, fs.ErrNotExist) {
			return nil, closed
		}
		return nil, fmt.Errorf("pack: %s: %w", path, errors.Join(err, closed))
	}
	p.Name, p.ID, p.Version = m.Header.Name, m.Header.ID, m.Header.Version
	return p, nil
}

// readManifest reads the manifest among a pack's files.
func readManifest(files fs.FS) (m manifest, err error) {
	f, err := files.Open(manifestFile)
	if err != nil {
		return m, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxManifest))
	if err = errors.Join(err, f.Close()); err != nil {
		return m, err
	}
	return m, json.Unmarshal(raw, &m)
}
