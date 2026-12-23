package helix

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/hx"
	"github.com/helix-bedrock/world/hx/store"
)

// BDS's /save hold keeps the world's own files as they are until /save resume, and /save query
// lists them with the size each is to be copied at. Helix's world files are written in place, so
// they cannot be held that way while the game goes on: hold copies a snapshot of the world into
// a folder of its own instead, and query lists that folder's files. What the list names is read
// and copied the same way, and the copied folder opens as a world.

const (
	// heldSavesDir is the folder in the worlds folder that held copies are made in.
	heldSavesDir = ".save-hold"
	// saveAllTimeout is how long hold waits for the loaded chunks to be saved.
	saveAllTimeout = time.Minute
)

// worldSaves is the server's player.WorldSaver.
type worldSaves struct {
	s *Server

	mu sync.Mutex
	// held is whether Hold was called and Resume not since; ready is whether files is complete.
	held, ready bool
	files       []string
	// err is why the last hold failed, until Files has told it.
	err error
	// stop ends the copying goroutine, which closes done when it ends.
	stop context.CancelFunc
	done chan struct{}
}

// dir is the folder the world's copy is made in.
func (w *worldSaves) dir() string {
	return filepath.Join(w.s.conf.WorldsDir, heldSavesDir, w.s.conf.LevelName)
}

// Hold starts to save the world and copy it. Runs: anywhere.
func (w *worldSaves) Hold() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.held {
		return player.ErrSaveHeld
	}
	ctx, stop := context.WithCancel(context.Background())
	w.held, w.ready, w.files, w.err = true, false, nil, nil
	w.stop, w.done = stop, make(chan struct{})
	go w.run(ctx, w.done)
	return nil
}

// run is Hold's goroutine.
func (w *worldSaves) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	defer w.s.recovered()
	files, err := w.copyWorld(ctx)
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil {
			w.s.log.Error("Hold the world for a backup", "err", err)
		}
		w.held, w.err = false, err
		return
	}
	w.ready, w.files = true, files
}

// copyWorld saves everything as it is now, copies the world and lists the copy's files.
func (w *worldSaves) copyWorld(ctx context.Context) ([]string, error) {
	if w.s.db == nil {
		return nil, errors.New("helix: hold world: it has no files")
	}
	if err := os.RemoveAll(w.dir()); err != nil {
		return nil, fmt.Errorf("helix: hold world: %w", err)
	}
	if err := w.saveNow(ctx); err != nil {
		return nil, err
	}
	target, err := hx.NewDirTarget(w.dir(), store.Options{})
	if err != nil {
		return nil, fmt.Errorf("helix: hold world: %w", err)
	}
	if _, err := w.s.db.World().Backup(ctx, target, hx.BackupOptions{}); err != nil {
		return nil, errors.Join(fmt.Errorf("helix: hold world: %w", err), target.Close(), os.RemoveAll(w.dir()))
	}
	return w.list()
}

// saveNow puts the players, the loaded chunks and level.dat into the store as they are now.
func (w *worldSaves) saveNow(ctx context.Context) error {
	if h := w.s.Host(); h != nil {
		h.SaveAll(ctx.Done())
	}
	late := time.NewTimer(saveAllTimeout)
	defer late.Stop()
	for _, d := range []*world.Dimension{w.s.overworld, w.s.nether, w.s.end} {
		if d == nil {
			continue
		}
		select {
		case <-d.SaveAll():
		case <-ctx.Done():
			return ctx.Err()
		case <-late.C:
			return errors.New("helix: hold world: the chunks were not saved in time")
		}
	}
	if err := w.s.playerSaves.Flush(); err != nil {
		return fmt.Errorf("helix: hold world: %w", err)
	}
	return w.s.saveLevel()
}

// list is every file of the copy as path:size, the path relative to the worlds folder.
func (w *worldSaves) list() ([]string, error) {
	var files []string
	err := filepath.WalkDir(w.dir(), func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(w.s.conf.WorldsDir, path)
		if err != nil {
			return err
		}
		files = append(files, fmt.Sprintf("%s:%d", filepath.ToSlash(rel), info.Size()))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("helix: hold world: %w", err)
	}
	return files, nil
}

// Files are the copy's files once it is complete. Runs: anywhere.
func (w *worldSaves) Files() (files []string, ok bool, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	err, w.err = w.err, nil
	return w.files, w.ready, err
}

// Resume deletes the copy. Runs: anywhere.
func (w *worldSaves) Resume() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.ready {
		return false
	}
	w.release()
	return true
}

// release forgets the held copy and deletes it. w.mu must be held.
func (w *worldSaves) release() {
	w.held, w.ready, w.files = false, false, nil
	if err := os.RemoveAll(filepath.Join(w.s.conf.WorldsDir, heldSavesDir)); err != nil {
		w.s.log.Error("Delete the held copy of the world", "err", err)
	}
}

// close stops a copy being made and deletes a finished one, before the world closes.
func (w *worldSaves) close() {
	w.mu.Lock()
	stop, done := w.stop, w.done
	w.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	<-done
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ready {
		w.release()
	}
}
