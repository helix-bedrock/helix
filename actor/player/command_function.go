package player

import (
	"encoding/json"
	"io/fs"
	"sync/atomic"

	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/function"
	"github.com/helix-bedrock/protocol/packet"
)

// functionPermission is the command level every line of a function runs at, as on BDS.
const functionPermission = command.Admin

// functionRun is one run of a function, with all the functions it calls.
type functionRun struct {
	// limit is how many entries it may run in all.
	limit int64
	// entries is how many it ran: every line, a call of another function too. Lines /execute sends
	// to other regions count there, so it is read from several goroutines.
	entries atomic.Int64
}

// LoadFunctions reads the functions of the world's behaviour packs, the topmost pack first, and logs
// those that do not load. Call it once every command is registered. Runs: anywhere.
func (h *Host) LoadFunctions(packs []fs.FS) {
	console := h.Console()
	l, problems := function.Load(packs, func(line string) error { return h.commands.CheckLine(console, line) })
	for _, err := range problems {
		h.log.Warn("function left out", "err", err)
	}
	h.functions.library.Store(l)
}

// Functions are the world's functions, which do not change while it runs, nil
// until LoadFunctions. Runs: anywhere.
func (h *Host) Functions() *function.Library { return h.functions.library.Load() }

// RunFunction runs a function's lines one after the other as src and returns how many entries that
// were: the lines, and those of the functions they call. What the lines answer nobody is told. It ends
// at the functioncommandlimit game rule, which counts the calling functions' entries too. Runs: the
// source's region.
func (h *Host) RunFunction(src command.Source, f *function.Function) int64 {
	c := NewContextSource(src)
	if c.run == nil {
		c.run = &functionRun{limit: int64(h.rules().FunctionCommandLimit)}
	}
	before := c.run.entries.Load()
	for _, line := range f.Lines {
		if c.run.entries.Add(1) > c.run.limit {
			c.run.entries.Add(-1)
			break
		}
		h.commands.Execute(c, line)
	}
	return c.run.entries.Load() - before
}

// rawPart is one part of a raw text message.
type rawPart struct {
	// Text is plain text.
	Text string `json:"text,omitempty"`
	// Translate is the key of a line the client shows in its own language, With its parameters.
	Translate string      `json:"translate,omitempty"`
	With      *rawMessage `json:"with,omitempty"`
}

// rawMessage is a message the client puts together from parts.
type rawMessage struct {
	// Parts are shown one after the other.
	Parts []rawPart `json:"rawtext"`
}

// tellOperatorsRan tells every operator online that the server ran a scheduled function, unless the
// sendcommandfeedback game rule is off. Runs: anywhere.
func (h *Host) tellOperatorsRan(name, entries string) {
	if !h.rules().SendCommandFeedback {
		return
	}
	h.sendOperators(nil, rawText(
		rawPart{Text: "§7§o["}, rawPart{Translate: messagekey.CommandsOriginServer}, rawPart{Text: ": "},
		rawPart{Translate: messagekey.CommandsScheduleFunctionRan, With: &rawMessage{Parts: []rawPart{{Text: entries}, {Text: name}}}},
		rawPart{Text: "]"},
	))
}

// rawText is the text packet showing parts.
func rawText(parts ...rawPart) *packet.Text {
	msg, _ := json.Marshal(rawMessage{Parts: parts}) // strings alone always encode
	return &packet.Text{TextType: packet.TextTypeObject, Message: string(msg) + "\n"}
}

// TellChanged tells the player what a command did to them, a translation key such as
// "gameMode.changed" with its parameters. It goes out as a raw text message, as on BDS 1.26.70,
// where MessageTranslated's lines name the key themselves. Runs: anywhere.
func (p *Player) TellChanged(key string, params ...string) {
	with := &rawMessage{}
	for _, v := range params {
		with.Parts = append(with.Parts, rawPart{Text: v})
	}
	p.send(rawText(rawPart{Translate: key, With: with}))
}

// TellTeleported tells the player a command moved them to what dest names, unless the
// sendcommandfeedback game rule is off. Runs: anywhere.
func (p *Player) TellTeleported(dest string) {
	if !p.Host().rules().SendCommandFeedback {
		return
	}
	p.TellChanged(messagekey.CommandsTpSuccessVictim, dest)
}
