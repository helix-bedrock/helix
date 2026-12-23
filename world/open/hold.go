package open

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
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
	// DefaultSaveAllTimeout is Config.SaveAllTimeout when it is 0.
	DefaultSaveAllTimeout = time.Minute
)

// HeldSaves is the server's player.WorldSaver.
type HeldSaves struct {
	w *World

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
func (h *HeldSaves) dir() string {
	return filepath.Join(h.w.conf.WorldsDir, heldSavesDir, h.w.conf.LevelName)
}

// Hold starts to save the world and copy it. Runs: anywhere.
func (h *HeldSaves) Hold() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.held {
		return player.ErrSaveHeld
	}
	ctx, stop := context.WithCancel(context.Background())
	h.held, h.ready, h.files, h.err = true, false, nil, nil
	h.stop, h.done = stop, make(chan struct{})
	go h.run(ctx, h.done)
	return nil
}

// run is Hold's goroutine.
func (h *HeldSaves) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	defer h.w.recovered()
	files, err := h.copyWorld(ctx)
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil {
			h.w.conf.Log.Error("Hold the world for a backup", "err", err)
		}
		h.held, h.err = false, err
		return
	}
	h.ready, h.files = true, files
}

// copyWorld saves everything as it is now, copies the world and lists the copy's files.
func (h *HeldSaves) copyWorld(ctx context.Context) ([]string, error) {
	if h.w.db == nil {
		return nil, errors.New("helix: hold world: it has no files")
	}
	if err := os.RemoveAll(h.dir()); err != nil {
		return nil, fmt.Errorf("helix: hold world: %w", err)
	}
	if err := h.saveNow(ctx); err != nil {
		return nil, err
	}
	target, err := hx.NewDirTarget(h.dir(), store.Options{})
	if err != nil {
		return nil, fmt.Errorf("helix: hold world: %w", err)
	}
	if _, err := h.w.db.World().Backup(ctx, target, hx.BackupOptions{}); err != nil {
		return nil, errors.Join(fmt.Errorf("helix: hold world: %w", err), target.Close(), os.RemoveAll(h.dir()))
	}
	return h.list()
}

// saveNow puts the players, the loaded chunks and level.dat into the store as they are now.
func (h *HeldSaves) saveNow(ctx context.Context) error {
	if host := h.w.conf.Host(); host != nil {
		host.SaveAll(ctx.Done())
	}
	late := time.NewTimer(cmp.Or(h.w.conf.SaveAllTimeout, DefaultSaveAllTimeout))
	defer late.Stop()
	for _, d := range h.w.Dimensions() {
		select {
		case <-d.SaveAll():
		case <-ctx.Done():
			return ctx.Err()
		case <-late.C:
			return errors.New("helix: hold world: the chunks were not saved in time")
		}
	}
	if err := h.w.PlayerSaves.Flush(); err != nil {
		return fmt.Errorf("helix: hold world: %w", err)
	}
	return h.w.SaveLevel()
}

// list is every file of the copy as path:size, the path relative to the worlds folder.
func (h *HeldSaves) list() ([]string, error) {
	var files []string
	err := filepath.WalkDir(h.dir(), func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(h.w.conf.WorldsDir, path)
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
func (h *HeldSaves) Files() (files []string, ok bool, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	err, h.err = h.err, nil
	return h.files, h.ready, err
}

// Resume deletes the copy. Runs: anywhere.
func (h *HeldSaves) Resume() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.ready {
		return false
	}
	h.release()
	return true
}

// release forgets the held copy and deletes it. h.mu must be held.
func (h *HeldSaves) release() {
	h.held, h.ready, h.files = false, false, nil
	if err := os.RemoveAll(filepath.Join(h.w.conf.WorldsDir, heldSavesDir)); err != nil {
		h.w.conf.Log.Error("Delete the held copy of the world", "err", err)
	}
}

// Close stops a copy being made and deletes a finished one, before the world closes.
func (h *HeldSaves) Close() {
	h.mu.Lock()
	stop, done := h.stop, h.done
	h.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	<-done
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ready {
		h.release()
	}
}
