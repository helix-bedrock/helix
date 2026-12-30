// Package playerlist keeps the server's lists of players, such as BDS's permissions.json and
// allowlist.json: JSON files in the server folder with an entry for each player, named by XUID,
// by name, or both. What an entry gives a player is up to the list that uses it.
//
// Only identities Xbox Live vouched for are trusted. With online mode off, a client may claim
// any name and any XUID.
//
// API: internal; plugins reach the lists through the server.
package playerlist

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// maxFileSize is the largest file read, in bytes; anything bigger is refused.
const maxFileSize = 8 << 20

// Store is a list's entries and the file they are kept in. The list that uses it guards it with a
// lock of its own: no method may run beside another.
type Store[E any] struct {
	// Path is the file. Empty keeps the entries in memory only.
	Path string
	// Name is what the list is called in the log, "operator list".
	Name string
	// Log receives the warnings about entries that are not valid.
	Log *slog.Logger
	// Decode reads one entry of the file; its error says what is wrong with it.
	Decode func(json.RawMessage) (E, error)
	// Encode is an entry as the file writes it, a value for encoding/json.
	Encode func(E) any
	// Same reports whether two entries are for the same player. The later one is left out.
	Same func(a, b E) bool

	// Entries are the players, in the file's order.
	Entries []E
	// kept are the file's entries that were not valid, written back as they were so a typo
	// is not lost when the list is saved.
	kept []json.RawMessage
	// broken says the file could not be read as a list: the last good list is used, and the
	// file is not overwritten until it reads again.
	broken bool
	// stamp is the file as it was last read or written, to see it change.
	stamp Stamp
}

// Stamp is what tells a file changed: its size and modification time.
type Stamp struct {
	// size is the file's length in bytes.
	size int64
	// mod is when it was last written.
	mod time.Time
	// ok says the file was there.
	ok bool
}

// StampOf is a file's stamp, the zero one when it is not there.
func StampOf(path string) Stamp {
	fi, err := os.Stat(path)
	if err != nil {
		return Stamp{}
	}
	return Stamp{size: fi.Size(), mod: fi.ModTime(), ok: true}
}

// Open reads the file for the first time. A missing one is an empty list, written at once so there
// is a file to edit, as BDS's server ships one; one that cannot be read is logged, and is not
// overwritten until it reads.
func (s *Store[E]) Open() {
	err := s.Load()
	switch {
	case s.Path == "" || err == nil:
	case !errors.Is(err, fs.ErrNotExist):
		s.Log.Error("Cannot read the "+s.Name+"; it is empty until it reads", "file", s.Path, "err", err)
	default:
		if err := s.Save(); err != nil {
			s.Log.Error("Cannot create the "+s.Name, "file", s.Path, "err", err)
		} else {
			s.Log.Info("Created an empty "+s.Name, "file", s.Path)
		}
	}
}

// Changed reports whether the file's size or time changed since it was last read or written: one
// stat, cheap to ask every few seconds.
func (s *Store[E]) Changed() bool { return s.Path != "" && StampOf(s.Path) != s.stamp }

// Load reads the file. When it cannot be read the last good entries stay.
func (s *Store[E]) Load() error {
	if s.Path == "" {
		return nil
	}
	s.stamp = StampOf(s.Path) // The zero stamp when the file is gone, so a gone file is reloaded once.
	data, err := readFile(s.Path)
	if err != nil {
		s.broken = !errors.Is(err, fs.ErrNotExist)
		return err
	}
	entries, kept, err := s.parse(data)
	if err != nil {
		s.broken = true
		return err
	}
	s.Entries, s.kept, s.broken = entries, kept, false
	return nil
}

// readFile reads a small settings file, refusing one too big to be one.
func readFile(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // the path is the server's own setting
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("larger than %d bytes", maxFileSize)
	}
	return bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), nil
}

// parse reads the file's JSON: an array of entries. An empty file is an empty list. Invalid
// entries and repeats are logged and kept aside.
func (s *Store[E]) parse(data []byte) (entries []E, kept []json.RawMessage, err error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil, nil
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, nil, fmt.Errorf("not a JSON list of entries: %w", err)
	}
	for n, r := range raw {
		e, err := s.Decode(r)
		for i := 0; err == nil && i < len(entries); i++ {
			if s.Same(entries[i], e) {
				err = errors.New("the same player is listed earlier")
			}
		}
		if err != nil {
			s.Log.Warn("Skipping an entry of the "+s.Name, "file", s.Path, "entry", n+1, "err", err)
			kept = append(kept, r)
			continue
		}
		entries = append(entries, e)
	}
	return entries, kept, nil
}

// SaveLogged saves the list, logging a failure.
func (s *Store[E]) SaveLogged() {
	if err := s.Save(); err != nil {
		s.Log.Error("Cannot save the "+s.Name, "file", s.Path, "err", err)
	}
}

// errBroken is Save's error while the file does not read.
var errBroken = errors.New("the file does not read as a list; fix it and reload before it is saved")

// Save writes the list to its file atomically (WriteAtomic). A file that does not read is not
// overwritten.
func (s *Store[E]) Save() error {
	if s.Path == "" {
		return nil
	}
	if s.broken {
		return errBroken
	}
	data, err := s.encode()
	if err != nil {
		return err
	}
	if err := WriteAtomic(s.Path, data); err != nil {
		return err
	}
	s.stamp = StampOf(s.Path)
	return nil
}

// WriteAtomic writes a settings file atomically: a temporary file in the same folder, synced,
// then renamed over the file, so a crash leaves the old file or the new one.
func WriteAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }() // Gone already after the rename.
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil { //nolint:gosec // a settings file others may read, as server.properties
		return err
	}
	return os.Rename(name, path)
}

// encode is the file's JSON: the entries, then the invalid ones kept as they were.
func (s *Store[E]) encode() ([]byte, error) {
	out := make([]any, 0, len(s.Entries)+len(s.kept))
	for _, e := range s.Entries {
		out = append(out, s.Encode(e))
	}
	for _, r := range s.kept {
		out = append(out, r)
	}
	data, err := json.MarshalIndent(out, "", "\t")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
