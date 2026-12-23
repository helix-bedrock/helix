package vanilla

import (
	"cmp"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/plugin/manager"
	"github.com/helix-bedrock/helix/world"
)

// The words of /plugins.
const (
	// pluginsName is the command's name.
	pluginsName = "plugins"
	// argPlugin is the argument that names a plugin.
	argPlugin = "plugin"
	// wordEnable turns a plugin on.
	wordEnable = "enable"
	// wordDisable turns a plugin off.
	wordDisable = "disable"
)

// PluginsCommand is what /plugins works on.
type PluginsCommand struct {
	// Plugins returns the server's plugins, nil before there are any.
	Plugins func() *manager.Manager
	// OnPanic takes a panic while a plugin was turned on or off, and where it happened.
	OnPanic func(v any, stack []byte)
}

// command is /plugins, Helix's own command: what is on and what each plugin costs, and
// turning one on or off.
func (c PluginsCommand) command() (*command.Command, error) {
	return command.NewBuilder(pluginsName, "Lists the server's plugins, or turns one on or off").
		Permission(command.GameDirectors).
		Overload(func(_ command.Source, _ command.Args, out *command.Output) { out.Print(pluginReport(c.Plugins())) }).
		Overload(func(src command.Source, args command.Args, out *command.Output) {
			c.turn(src, args.String(argPlugin), commandword.Enabled, c.Plugins().Enable, out)
		}, command.Lit(wordEnable), command.ChoiceFunc(argPlugin, c.names)).
		Overload(func(src command.Source, args command.Args, out *command.Output) {
			c.turn(src, args.String(argPlugin), commandword.Disabled, c.Plugins().Disable, out)
		}, command.Lit(wordDisable), command.ChoiceFunc(argPlugin, c.names)).
		Build()
}

// names are the names /plugins suggests.
func (c PluginsCommand) names(command.Source) []string {
	if m := c.Plugins(); m != nil {
		return m.Names()
	}
	return nil
}

// Register adds /plugins as a built-in command.
func (c PluginsCommand) Register(ps *player.Setup) error {
	cmd, err := c.command()
	if err != nil {
		return fmt.Errorf("helix: commands: %w", err)
	}
	player.Commands(ps).Register(Owner, cmd)
	return nil
}

// turn turns a plugin on or off and tells the source once it is done. The plugin's own
// code may open files or connect somewhere, which a tick must not wait for.
func (c PluginsCommand) turn(src command.Source, name, done string, change func(name string) error, out *command.Output) {
	st, ok := c.Plugins().Status(name)
	if !ok {
		out.Error("There is no plugin " + name)
		return
	}
	out.Printf("Plugin %s is being %s", st.Name, done)
	go func() {
		defer func() {
			if v := recover(); v != nil {
				c.OnPanic(v, debug.Stack())
			}
		}()
		msg := fmt.Sprintf("Plugin %s is %s", st.Name, done)
		if err := change(name); err != nil {
			msg = fmt.Sprintf("Plugin %s was not %s: %v", st.Name, done, err)
		}
		if p, ok := player.SourcePlayer(src); ok {
			p.Run(func(p *player.Player) { p.Message(msg) })
		}
	}()
}

// pluginReport is the plugins as /plugins shows them, the one taking most time first.
func pluginReport(m *manager.Manager) string {
	list := m.List()
	if len(list) == 0 {
		return "No plugins"
	}
	slices.SortStableFunc(list, func(a, b manager.Status) int { return cmp.Compare(b.Time, a.Time) })
	allocs, up := m.Allocs(), m.Uptime()
	ticks, seconds := max(1, up.Seconds()*world.MaxTPS), max(1, up.Seconds())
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
