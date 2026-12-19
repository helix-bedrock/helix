package commands

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/player"
)

// rawText is a parsed rawtext message, {"rawtext":[...]}, as /tellraw and /titleraw take
// it, matching BDS: each part is text, a translation with its parameters, a selector or a
// score.
type rawText struct {
	// Parts are the message's parts, in order.
	Parts []rawPart `json:"rawtext"`
}

// rawPart is one part of a rawtext message; one field is set.
type rawPart struct {
	// Text is plain text.
	Text *string `json:"text,omitempty"`
	// Translate is a translation key, with With its parameters.
	Translate *string `json:"translate,omitempty"`
	// With are the translation's parameters: a list of strings or a rawtext message.
	With json.RawMessage `json:"with,omitempty"`
	// Selector names who a selector finds, ", " between them.
	Selector *string `json:"selector,omitempty"`
	// Score is a score's value.
	Score *rawScore `json:"score,omitempty"`
}

// rawScore is a score part: whose score (a name, a selector, or "*" for the one reading the
// message) for which objective.
type rawScore struct {
	// Name is whose score.
	Name string `json:"name"`
	// Objective is the objective's name.
	Objective string `json:"objective"`
}

// parseRawText reads a rawtext message; ok is false when it is not valid JSON of that
// shape.
func parseRawText(s string) (rawText, bool) {
	var r rawText
	dec := json.NewDecoder(strings.NewReader(s))
	if err := dec.Decode(&r); err != nil || r.Parts == nil {
		return rawText{}, false
	}
	return r, true
}

// resolvedText is a rawtext message once its selectors and scores are worked out, as the
// client is sent it: only text and translate parts.
type resolvedText struct {
	// Parts are the resolved parts.
	Parts []resolvedPart `json:"rawtext"`
}

// resolvedPart is one part of a resolved message.
type resolvedPart struct {
	// Text is plain text, a selector's names or a score.
	Text *string `json:"text,omitempty"`
	// Translate is a translation key.
	Translate *string `json:"translate,omitempty"`
	// With are the translation's parameters, as typed or resolved.
	With any `json:"with,omitempty"`
}

// rawResolver works rawtext out for one reader, as seen from a command's source.
type rawResolver struct {
	// src is the command's source, which selectors and names are resolved from.
	src command.Source
	// board is the world's scoreboard.
	board *scoreboard.Board
	// reader is the player the message is for, which "*" in a score means; nil for none.
	reader *player.Player
}

// resolve is the message with its selectors and scores worked out, as JSON.
func (r rawResolver) resolve(t rawText) string {
	b, err := json.Marshal(r.parts(t.Parts, 0))
	if err != nil {
		return `{"rawtext":[]}`
	}
	return string(b)
}

// maxRawDepth is how deep rawtext may nest in translation parameters before the rest is
// left out, so a message cannot recurse without end.
const maxRawDepth = 16

// parts resolves a list of parts.
func (r rawResolver) parts(in []rawPart, depth int) resolvedText {
	out := resolvedText{Parts: make([]resolvedPart, 0, len(in))}
	for _, p := range in {
		switch {
		case p.Text != nil:
			out.Parts = append(out.Parts, resolvedPart{Text: p.Text})
		case p.Translate != nil:
			rp := resolvedPart{Translate: p.Translate}
			if len(p.With) > 0 {
				rp.With = r.with(p.With, depth)
			}
			out.Parts = append(out.Parts, rp)
		case p.Selector != nil:
			text := r.selectorNames(*p.Selector)
			out.Parts = append(out.Parts, resolvedPart{Text: &text})
		case p.Score != nil:
			text := r.score(*p.Score)
			out.Parts = append(out.Parts, resolvedPart{Text: &text})
		}
	}
	return out
}

// with resolves a translation's parameters: a list of strings stays as it is, a rawtext
// message is resolved.
func (r rawResolver) with(raw json.RawMessage, depth int) any {
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	var nested rawText
	if depth < maxRawDepth && json.Unmarshal(raw, &nested) == nil && nested.Parts != nil {
		return r.parts(nested.Parts, depth+1)
	}
	return nil
}

// selectorNames are the names a selector finds, ", " between them.
func (r rawResolver) selectorNames(s string) string {
	sel, ok := command.ParseSelector(s)
	if !ok {
		return ""
	}
	targets := r.src.Targets(sel)
	names := make([]string, 0, len(targets))
	for _, t := range targets {
		names = append(names, t.Name())
	}
	return strings.Join(names, ", ")
}

// score is the text of a score part: the score of the one it names, or "" when there is
// none. "*" is the reader.
func (r rawResolver) score(s rawScore) string {
	if r.board == nil {
		return ""
	}
	var k scoreboard.Key
	switch s.Name {
	case "*":
		if r.reader == nil {
			return ""
		}
		k, _ = player.ScoreKey(r.reader)
	default:
		sel, ok := command.ParseSelector(s.Name)
		if !ok {
			return ""
		}
		if sel.Kind == "" {
			k = scoreboard.FakeKey(sel.Name)
			if found := r.src.Targets(sel); len(found) > 0 {
				k, _ = player.ScoreKey(found[0])
			}
			break
		}
		found := r.src.Targets(sel)
		if len(found) == 0 {
			return ""
		}
		var good bool
		if k, good = player.ScoreKey(found[0]); !good {
			return ""
		}
	}
	v, ok := r.board.Score(s.Objective, k)
	if !ok {
		return ""
	}
	return strconv.Itoa(int(v))
}
