package sim

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"text/tabwriter"
)

const (
	// DefaultNoise is how much the numbers of two runs of the same commit may differ. A run is
	// called slower only when it is slower by more than this.
	DefaultNoise = 0.15
	// historyLine is the longest line of the history file read.
	historyLine = 16 << 20
)

// WriteCrowd writes a run as a table, a row a step, and what is wrong with it.
func WriteCrowd(out io.Writer, r CrowdReport) error {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', tabwriter.AlignRight)
	_, _ = fmt.Fprintln(tw, "players\tonline\ttps\tslowest\tdip\tin it\ttick p50\tp95\tp99\tmax\tmissed\tregions\tjoin p95\tview p50\tp95\tfull\tchunks/s\tcores\ttick\tbots\tother\tMB\tgc\tKB/s each\tanswer p50\tp95\t")
	for i := range r.Steps {
		s := &r.Steps[i]
		a := &s.Rates
		_, _ = fmt.Fprintf(tw, "%d\t%d\t%.2f\t%.2f\t%.1f\t%dp %de\t%s\t%s\t%s\t%s\t%d\t%d\t%.1fs\t%.1fs\t%.1fs\t%.0f%%\t%.0f\t%.2f\t%.2f\t%.2f\t%.2f\t%.0f\t%.0f%%\t%.0f\t%s\t%s\t\n",
			s.Players, s.Online, a.TPS, a.Slowest, a.Dip, a.SlowPlayers, a.SlowEntities, ms(a.Tick.Median), ms(a.Tick.P95), ms(a.Tick.P99), ms(a.Tick.Worst),
			a.Missed, a.Regions, s.Joins.P95.Seconds(), s.Views.Median.Seconds(), s.Views.P95.Seconds(), s.ViewShare*100, s.ChunksASecond, s.Cores, a.TickCores,
			s.BotCores, s.ForeignCores, s.MemoryMB, s.GCShare*100, s.KBPerPlayer, ms(s.Answers.Median), ms(s.Answers.P95))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	limit := "not reached"
	if r.Limit > 0 {
		limit = fmt.Sprintf("%d players: %s", r.Limit, orNone(r.Steps[len(r.Steps)-1].Limit))
	}
	_, err := fmt.Fprintf(out, "commit %s, view %d, %d cores, memory limit %d MB\nlimit: %s\n", r.Commit, r.View, r.Cores, r.MemoryLimitMB, limit)
	if err == nil && len(r.Invalid) > 0 {
		_, err = fmt.Fprintln(out, "NOT VALID:")
		for _, why := range r.Invalid {
			_, _ = fmt.Fprintln(out, "  "+why)
		}
	}
	return err
}

// Remember adds the run to the history file at path, a line of JSON, and says how it compares
// with the last valid run made the same way: slower lists what got worse by more than noise. A run
// that is not valid is kept but compared with nothing, and against is then empty.
func (r *CrowdReport) Remember(path string, noise float64) (against string, slower []string, err error) {
	last, err := r.lastLike(path)
	if err != nil {
		return "", nil, err
	}
	line, err := json.Marshal(r)
	if err != nil {
		return "", nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // the person running the tool picks the file
	if err != nil {
		return "", nil, err
	}
	_, err = f.Write(append(line, '\n'))
	if err := errors.Join(err, f.Close()); err != nil || last == nil || len(r.Invalid) > 0 {
		return "", nil, err
	}
	return fmt.Sprintf("%s of %s", last.Commit, last.Time.Format("2006-01-02 15:04")), r.slowerThan(last, noise), nil
}

// lastLike is the last valid run in the history made the same way as r, nil for none.
func (r *CrowdReport) lastLike(path string) (*CrowdReport, error) {
	f, err := os.Open(path) //nolint:gosec // the person running the tool picks the file
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var last *CrowdReport
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, historyLine)
	for lines.Scan() {
		var o CrowdReport
		if err := json.Unmarshal(lines.Bytes(), &o); err != nil {
			return nil, fmt.Errorf("sim: history %s: %w", path, err)
		}
		if o.Kind == r.Kind && o.Mix == r.Mix && o.View == r.View && o.Cores == r.Cores && o.MemoryLimitMB == r.MemoryLimitMB && len(o.Invalid) == 0 {
			last = &o
		}
	}
	return last, lines.Err()
}

// slowerThan lists what is worse than in o by more than noise, at the largest step both have.
func (r *CrowdReport) slowerThan(o *CrowdReport, noise float64) (out []string) {
	if r.Limit > 0 && (o.Limit == 0 || r.Limit < o.Limit) {
		out = append(out, fmt.Sprintf("the limit is %d players", r.Limit))
	}
	for i := len(r.Steps) - 1; i >= 0; i-- {
		now := &r.Steps[i]
		at := slices.IndexFunc(o.Steps, func(s CrowdStep) bool { return s.Players == now.Players })
		if at < 0 {
			continue
		}
		was := &o.Steps[at]
		for _, m := range []struct {
			name     string
			now, was float64
		}{
			{"server cores", now.Cores, was.Cores},
			{"cores for ticks", now.Rates.TickCores, was.Rates.TickCores},
			{"tick p95 in seconds", now.Rates.Tick.P95.Seconds(), was.Rates.Tick.P95.Seconds()},
			{"answer p95 in seconds", now.Answers.P95.Seconds(), was.Answers.P95.Seconds()},
			{"memory in MB", now.MemoryMB, was.MemoryMB},
		} {
			if m.now > m.was*(1+noise) {
				out = append(out, fmt.Sprintf("%d players: %s %.4g, was %.4g", now.Players, m.name, m.now, m.was))
			}
		}
		break
	}
	return out
}
