package open

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime/debug"

	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/function"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/game/tickingarea"
	"github.com/helix-bedrock/helix/server/pack"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/helix/world/level"
	"github.com/helix-bedrock/world/convert"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/mcdb/leveldat"
)

// Close saves and closes the stores. Replaced stores are closed too:
// the server owns every store it was given.
func (w *World) Close() error {
	var errs []error
	var dims []*world.Dimension
	for _, d := range []*world.Dimension{w.Overworld, w.Nether, w.End} {
		if d != nil {
			dims = append(dims, d)
		}
	}
	errs = append(errs, world.CloseAll(dims...))
	if w.PlayerSaves != nil {
		errs = append(errs, w.PlayerSaves.Close())
	}
	if w.Scheduler != nil {
		// level.dat keeps the world's tick, which saved tick times count in.
		if w.db != nil {
			w.db.LevelDat().CurrentTick = w.Scheduler.CurrentTick()
			w.saveSettings()
			errs = append(errs, w.saveClock())
		}
		w.Scheduler.Close()
	}
	errs = append(errs, w.saveScoreboard(), w.saveMobEvents(), w.saveTickingAreas(), w.saveSchedule(), w.Packs.Close())
	if st := w.conf.Storage.World; st != nil {
		errs = append(errs, st.Close())
	}
	if st, ok := w.conf.Storage.Players.(interface{ Close() error }); ok {
		errs = append(errs, st.Close())
	}
	if w.db != nil {
		errs = append(errs, w.db.Close())
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("helix: close world: %w", err)
	}
	return nil
}

// SaveLevel writes level.dat with the world tick and the time as they are now, never while the world is being put back to
// an earlier tick (player.Host.Apart).
func (w *World) SaveLevel() (err error) {
	if w.conf.Host == nil || w.conf.Host() == nil {
		return w.saveLevel()
	}
	w.conf.Host().Apart(func() { err = w.saveLevel() })
	return err
}

// saveLevel is SaveLevel once nothing copies the world.
func (w *World) saveLevel() error {
	w.levelMu.Lock()
	defer w.levelMu.Unlock()
	if err := errors.Join(w.saveScoreboard(), w.saveMobEvents(), w.saveTickingAreas(), w.saveSchedule()); err != nil {
		return err
	}
	if w.db == nil {
		return nil
	}
	w.db.LevelDat().CurrentTick = w.Scheduler.CurrentTick()
	w.saveSettings()
	if w.Weather != nil {
		l, ldat := w.Weather.Saved(), w.db.LevelDat()
		ldat.RainLevel, ldat.LightningLevel, ldat.RainTime, ldat.LightningTime = l.Rain, l.Thunder, l.RainTime, l.ThunderTime
	}
	if err := w.saveClock(); err != nil {
		return err
	}
	if err := w.db.SaveLevelDat(); err != nil {
		return fmt.Errorf("helix: %w", err)
	}
	return nil
}

// saveSettings puts what commands change of the level into level.dat: the difficulty, the
// game rules, the world's spawn, whether cheats are on and that the achievements are lost.
func (w *World) saveSettings() {
	h := w.conf.Host()
	if h == nil {
		return
	}
	d := w.db.LevelDat()
	d.Difficulty = h.Difficulty()
	h.GameRules().Save(d)
	d.CheatsEnabled, d.CommandsEnabled = h.Cheats(), h.Cheats()
	if h.AchievementsLost() {
		d.HasBeenLoadedInCreative = true
	}
	at := h.WorldSpawn()
	d.SpawnX, d.SpawnY, d.SpawnZ = int32(at[0]), int32(at[1]), int32(at[2]) //nolint:gosec // block coordinates fit int32
}

// saveClock keeps the time as BDS does: the Time in level.dat, which is what it reads back, and
// the WorldClocks key, which says whether the clock is paused.
func (w *World) saveClock() error {
	if w.Clock == nil {
		return nil
	}
	w.db.LevelDat().Time = int64(w.Clock.Time())
	value, err := w.Clock.Save()
	if err != nil {
		return fmt.Errorf("helix: %w", err)
	}
	return w.db.StoreLevel(dbkey.WorldClocks, value)
}

// openClock starts the world's clock at the time of level.dat, paused if it was. An unreadable
// WorldClocks key is logged and leaves it running.
func (w *World) openClock(ldat *leveldat.Data) {
	w.Clock = daytime.NewClock(w.Scheduler.CurrentTick, int32(min(ldat.Time, math.MaxInt32)), ldat.DoDayLightCycle) //nolint:gosec // capped
	value, err := w.db.LoadLevel(dbkey.WorldClocks)
	if err != nil && !errors.Is(err, mcdb.ErrNotFound) {
		w.conf.Log.Warn("world clocks unreadable; the clock runs", "err", err)
	}
	if err := w.Clock.LoadPaused(value); err != nil {
		w.conf.Log.Warn("world clocks unreadable; the clock runs", "err", err)
	}
}

// openScoreboard loads the world's scoreboard from its scoreboard key, as BDS keeps it. An
// unreadable one is logged and the world starts with an empty one, which is saved over it
// only once something changes.
func (w *World) openScoreboard() {
	value, err := w.Store.LoadLevel(dbkey.Scoreboard)
	if err != nil && !errors.Is(err, mcdb.ErrNotFound) {
		w.conf.Log.Warn("scoreboard unreadable; starting without it", "err", err)
	}
	b, err := scoreboard.Load(value)
	if err != nil {
		w.conf.Log.Warn("scoreboard unreadable; starting without it", "err", err)
	}
	w.Scoreboard = b
}

// saveScoreboard writes the scoreboard to its key if it changed since it was last saved.
func (w *World) saveScoreboard() error {
	if w.Scoreboard == nil || w.Store == nil || !w.Scoreboard.Dirty() {
		return nil
	}
	value, err := w.Scoreboard.Save()
	if err != nil {
		return fmt.Errorf("helix: %w", err)
	}
	if err := w.Store.StoreLevel(dbkey.Scoreboard, value); err != nil {
		w.Scoreboard.Unsaved()
		return fmt.Errorf("helix: save scoreboard: %w", err)
	}
	return nil
}

// openMobEvents loads the mob event switches from their key.
func (w *World) openMobEvents() {
	value, err := w.Store.LoadLevel(dbkey.MobEvents)
	if err != nil && !errors.Is(err, mcdb.ErrNotFound) {
		w.conf.Log.Warn("mob events unreadable; all of them are on", "err", err)
	}
	if w.MobEvents, err = gamerule.LoadMobEvents(value); err != nil {
		w.conf.Log.Warn("mob events unreadable; all of them are on", "err", err)
	}
}

// saveMobEvents writes the mob event switches to their key if one changed since it was last
// saved.
func (w *World) saveMobEvents() error {
	if w.MobEvents == nil || w.Store == nil || !w.MobEvents.Dirty() {
		return nil
	}
	value, err := w.MobEvents.Save()
	if err != nil {
		return fmt.Errorf("helix: %w", err)
	}
	if err := w.Store.StoreLevel(dbkey.MobEvents, value); err != nil {
		w.MobEvents.Unsaved()
		return fmt.Errorf("helix: save mob events: %w", err)
	}
	return nil
}

// openTickingAreas loads the world's ticking areas, one level key each. An unreadable one is
// logged and left out.
func (w *World) openTickingAreas() {
	var err error
	if w.TickingAreas, err = tickingarea.Load(w.Store.ForEachLevel); err != nil {
		w.conf.Log.Warn("ticking areas unreadable; starting without them", "err", err)
	}
}

// saveTickingAreas writes the ticking areas added and deletes the ones removed since the last
// save.
func (w *World) saveTickingAreas() error {
	if w.TickingAreas == nil || w.Store == nil || !w.TickingAreas.Dirty() {
		return nil
	}
	return w.TickingAreas.Save(w.Store.StoreLevel, w.Store.DeleteLevel)
}

// openPacks opens the behaviour packs the world in dir uses. What is wrong with one is logged and it is
// left out.
func (w *World) openPacks(dir string) {
	var err error
	if w.Packs, err = pack.Open(filepath.Dir(w.conf.WorldsDir), dir); err != nil {
		w.conf.Log.Warn("behaviour packs left out", "err", err)
	}
	for i, p := range w.Packs {
		w.conf.Log.Info("Behaviour pack", "place", i, "name", p.Name, "id", p.ID, "version", p.Version, "path", p.Path)
	}
}

// openSchedule loads the functions /schedule set to run later. An unreadable one is logged, left out
// and stays in the world.
func (w *World) openSchedule() {
	var err error
	if w.Schedule, err = function.LoadSchedule(w.Store.ForEachLevel); err != nil {
		w.conf.Log.Warn("scheduled functions left out", "err", err)
	}
}

// saveSchedule writes what changed of the functions set to run later since the last save.
func (w *World) saveSchedule() error {
	if w.Schedule == nil || w.Store == nil || !w.Schedule.Dirty() {
		return nil
	}
	return w.Schedule.Save(w.Store.StoreLevel, w.Store.DeleteLevel)
}

// Export writes the open world into a new BDS world in dst, which must not hold a database, while
// it stays open: what is exported is the newest save round when it begins. progress, if not nil,
// is called every few seconds. Runs: anywhere.
func (w *World) Export(dst string, progress func(convert.Progress)) error {
	if w.db == nil {
		return errors.New("helix: export: no world open")
	}
	return level.ExportOpen(w.db, dst, progress)
}

// recovered is deferred by the world's own goroutines: it recovers a panic and passes it on.
func (w *World) recovered() {
	if v := recover(); v != nil {
		w.conf.OnPanic(v, debug.Stack())
	}
}
