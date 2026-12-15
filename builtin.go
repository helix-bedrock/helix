package helix

import "github.com/helix-bedrock/helix/server/chat"

// builtin is one of Helix's own plugins: a feature built only on the public API, as any
// plugin is, that every server has. It shows in /plugins and is turned off and on like any
// other, and a plugin of the server's with the same name takes its place.
type builtin struct {
	Plugin
	info  Info
	setup func(s *Setup, p *Plugin) error
}

func (b *builtin) Info() Info { return b.info }

func (b *builtin) Setup(s *Setup) error { return b.setup(s, &b.Plugin) }

// builtins are Helix's own plugins, made new for each server.
func builtins() []AnyPlugin {
	return []AnyPlugin{
		&builtin{
			info: Info{Name: "chat", Description: "Players' chat messages, through the chat.Chat event."},
			setup: func(s *Setup, p *Plugin) error {
				return chat.Register(s.Player, func(fn func()) { p.Tasks().Run(fn) })
			},
		},
	}
}
