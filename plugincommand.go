package helix

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/command/vanilla"
)

// pluginsCommand is /plugins, Helix's own command: what is on and what each plugin costs, and
// turning one on or off.
func (s *Server) pluginsCommand() (*command.Command, error) {
	return command.NewBuilder("plugins", "Lists the server's plugins, or turns one on or off").
		Permission(command.GameDirectors).
		Overload(func(_ command.Source, _ command.Args, out *command.Output) { out.Print(s.plugins.report()) }).
		Overload(func(src command.Source, args command.Args, out *command.Output) {
			s.switchPlugin(src, args.String("plugin"), "enabled", s.plugins.Enable, out)
		}, command.Lit("enable"), command.ChoiceFunc("plugin", s.pluginNames)).
		Overload(func(src command.Source, args command.Args, out *command.Output) {
			s.switchPlugin(src, args.String("plugin"), "disabled", s.plugins.Disable, out)
		}, command.Lit("disable"), command.ChoiceFunc("plugin", s.pluginNames)).
		Build()
}

// pluginNames are the names /plugins suggests.
func (s *Server) pluginNames(command.Source) []string {
	if s.plugins == nil {
		return nil
	}
	out := make([]string, 0, len(s.plugins.entries))
	for _, e := range s.plugins.entries {
		out = append(out, e.info.Name)
	}
	return out
}

// registerPluginsCommand adds /plugins as a built-in command.
func (s *Server) registerPluginsCommand(ps *player.Setup) error {
	c, err := s.pluginsCommand()
	if err != nil {
		return fmt.Errorf("helix: commands: %w", err)
	}
	player.Commands(ps).Register(vanilla.Owner, c)
	return nil
}

// switchPlugin turns a plugin on or off and tells the source once it is done. The plugin's own
// code may open files or connect somewhere, which a tick must not wait for.
func (s *Server) switchPlugin(src command.Source, name, done string, change func(name string) error, out *command.Output) {
	st, ok := s.plugins.Status(name)
	if !ok {
		out.Error("There is no plugin " + name)
		return
	}
	out.Printf("Plugin %s is being %s", st.Name, done)
	go func() {
		defer s.recovered()
		msg := fmt.Sprintf("Plugin %s is %s", st.Name, done)
		if err := change(name); err != nil {
			msg = fmt.Sprintf("Plugin %s was not %s: %v", st.Name, done, err)
		}
		if p, ok := player.SourcePlayer(src); ok {
			p.Run(func(p *player.Player) { p.Message(msg) })
		}
	}()
}

// report is the plugins as /plugins shows them, the one taking most time first.
func (ps *Plugins) report() string {
	list := ps.List()
	if len(list) == 0 {
		return "No plugins"
	}
	slices.SortStableFunc(list, func(a, b PluginStatus) int { return cmp.Compare(b.Time, a.Time) })
	allocs, up := ps.Allocs(), ps.uptime()
	ticks, seconds := max(1, up.Seconds()*ticksPerSecond), max(1, up.Seconds())
	const megabyte = 1 << 20
	var b strings.Builder
	fmt.Fprintf(&b, "%d plugins, averages since the start:", len(list))
	for _, st := range list {
		fmt.Fprintf(&b, "\n%s %s (%v): %.3f ms/tick, %.2f MB/s allocated", st.Name, st.Version, st.State,
			float64(st.Time)/float64(time.Millisecond)/ticks, float64(allocs[st.Name].Bytes)/megabyte/seconds)
		if st.Panics > 0 {
			fmt.Fprintf(&b, ", %d panics", st.Panics)
		}
	}
	return b.String()
}

const ticksPerSecond = 20

// uptime is how long ago the plugins were started.
func (ps *Plugins) uptime() time.Duration {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.since.IsZero() {
		return 0
	}
	return time.Since(ps.since)
}
