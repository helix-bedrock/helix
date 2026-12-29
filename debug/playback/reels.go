package playback

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/helix-bedrock/helix/debug/playback/film"
)

// What is wrong with a name or with the folder of the saved recordings.
var (
	ErrName   = fmt.Errorf("playback: a name has 1 to %d letters, digits, _ and -", longestName)
	ErrExists = errors.New("playback: a recording of that name is saved already; delete it first")
	ErrFull   = errors.New("playback: the saved recordings take all the room they may have (playback-save-size); delete some")
)

// longestName is how many letters the name of a saved recording may have.
const longestName = 64

// reelFile is what the name of a saved recording's file ends in, reelNew what is added while it is written.
const (
	reelFile = ".film"
	reelNew  = ".new"
)

// reels are the saved recordings: one file each in a folder of the world. Nothing outside the folder is ever touched,
// whatever a name or a link in the folder says.
type reels struct {
	// dir is the folder, made with the first recording, most how many bytes they may take together.
	dir  string
	most int64
	mu   sync.Mutex
}

// reelName is the file of the recording called name. Capitals do not count, as they do not on every disk.
func reelName(name string) (string, error) {
	name = strings.ToLower(name)
	bad := func(c rune) bool { return (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' && c != '-' }
	if name == "" || len(name) > longestName || strings.ContainsFunc(name, bad) {
		return "", ErrName
	}
	return name + reelFile, nil
}

// free says whether a recording may be saved as name.
func (l *reels) free(name string) error {
	file, err := reelName(name)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(l.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("playback: %w", err)
	}
	defer func() { _ = root.Close() }()
	if _, err := root.Lstat(file); err == nil {
		return ErrExists
	}
	return nil
}

// write saves f as name. A file is there whole or not at all.
func (l *reels) write(name string, f *film.Film) error {
	if err := l.free(name); err != nil {
		return err
	}
	file, err := reelName(name)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(l.dir, 0o750); err != nil {
		return fmt.Errorf("playback: %w", err)
	}
	root, err := os.OpenRoot(l.dir)
	if err != nil {
		return fmt.Errorf("playback: %w", err)
	}
	defer func() { _ = root.Close() }()
	left := l.most
	files, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return fmt.Errorf("playback: %w", err)
	}
	for _, e := range files {
		if info, err := e.Info(); err == nil && e.Name() != file+reelNew {
			left -= info.Size()
		}
	}
	out, err := root.Create(file + reelNew)
	if err != nil {
		return fmt.Errorf("playback: %w", err)
	}
	err = errors.Join(f.Write(&atMost{out, left}), out.Close())
	if err == nil {
		err = root.Rename(file+reelNew, file)
	}
	if err != nil {
		_ = root.Remove(file + reelNew)
		if errors.Is(err, ErrFull) {
			return ErrFull
		}
		return fmt.Errorf("playback: %w", err)
	}
	return nil
}

// atMost writes to w until left bytes are written, then fails with ErrFull.
type atMost struct {
	w    io.Writer
	left int64
}

// Write is io.Writer.
func (a *atMost) Write(b []byte) (int, error) {
	if a.left -= int64(len(b)); a.left < 0 {
		return 0, ErrFull
	}
	return a.w.Write(b)
}

// read loads the recording saved as name.
func (l *reels) read(name string, most film.Limits) (*film.Film, error) {
	var f *film.Film
	err := l.with(name, func(root *os.Root, file string) error {
		in, err := root.Open(file)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		f, err = film.Read(in, most)
		return err
	})
	return f, err
}

// remove deletes the recording saved as name.
func (l *reels) remove(name string) error {
	return l.with(name, func(root *os.Root, file string) error { return root.Remove(file) })
}

// with calls fn with the file of the recording saved as name, which is a plain file. When there is none the error says
// which there are.
func (l *reels) with(name string, fn func(root *os.Root, file string) error) error {
	file, err := reelName(name)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	root, err := os.OpenRoot(l.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return l.missing(name, nil)
	} else if err != nil {
		return fmt.Errorf("playback: %w", err)
	}
	defer func() { _ = root.Close() }()
	if info, err := root.Lstat(file); err != nil || !info.Mode().IsRegular() {
		return l.missing(name, root)
	}
	if err := fn(root, file); err != nil {
		return fmt.Errorf("playback: %s: %w", name, err)
	}
	return nil
}

// missing is the error for a recording that is not in root.
func (l *reels) missing(name string, root *os.Root) error {
	var there []string
	if root != nil {
		files, _ := fs.ReadDir(root.FS(), ".") // the names are only a help
		for _, e := range files {
			if n, ok := strings.CutSuffix(e.Name(), reelFile); ok {
				there = append(there, n)
			}
		}
	}
	if len(there) == 0 {
		return fmt.Errorf("playback: %q is not saved, nor is any other recording: %w", name, fs.ErrNotExist)
	}
	slices.Sort(there)
	return fmt.Errorf("playback: %q is not saved; there are %s: %w", name, strings.Join(there, ", "), fs.ErrNotExist)
}
