package vanilla

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/scoreboard"
)

// Rawtext, as /tellraw and /titleraw take it, matching BDS 1.26.70: {"rawtext":[...]}
// whose parts are text, translate (with "with" a list of strings or a rawtext message),
// selector and score. Selectors and scores are worked out when the command runs, except
// "*", which is each reader's own name or score; the client is sent the result with only
// text and translate parts, and a "*" score part as written when the reader has no score.

// rawNode is one part of a rawtext message once read; one field is set.
type rawNode struct {
	// text is plain text.
	text *string
	// translate is a translation key, with withList or withRaw its parameters.
	translate *string
	// withList are a translation's parameters as plain strings.
	withList []string
	// withRaw are a translation's parameters as a rawtext message.
	withRaw []rawNode
	// hasWith says "with" was given.
	hasWith bool
	// selector is a selector part as typed.
	selector *string
	// score is a score part.
	score *rawScore
}

// rawScore is a score part: whose score (a name, a selector, or "*" for the reader) for
// which objective.
type rawScore struct {
	// name is whose score.
	name string
	// objective is the objective's name.
	objective string
}

// rawStar is the name of a selector or score part that means the reader, compared
// exactly as BDS does.
const rawStar = "*"

// maxRawDepth is how deep rawtext may nest in translation parameters; deeper is refused,
// so a message cannot recurse without end.
const maxRawDepth = 16

// rawError is why a message is not rawtext: BDS's key.
type rawError string

// The keys BDS answers a message that is not rawtext with.
const (
	rawJSON          rawError = messagekey.CommandsTellrawJsonStringException
	rawNoData        rawError = messagekey.CommandsTellrawErrorNoData
	rawNotArray      rawError = messagekey.CommandsTellrawErrorNotArray
	rawNotObject     rawError = messagekey.CommandsTellrawErrorItemIsNotObject
	rawTextType      rawError = messagekey.CommandsTellrawErrorTextNotString
	rawTranslateType rawError = messagekey.CommandsTellrawErrorTranslateNotString
	rawSelectorType  rawError = messagekey.CommandsTellrawErrorSelectorNotString
	rawScoreType     rawError = messagekey.CommandsTellrawErrorScoreNotObject
	rawScoreName     rawError = messagekey.CommandsTellrawErrorScoreNameNotString
	rawScoreObj      rawError = messagekey.CommandsTellrawErrorScoreObjectiveNotString
	rawWithType      rawError = messagekey.CommandsTellrawErrorWithNotArrayOrRawText
)

// parseRawText reads a rawtext message, or says why it is not one.
func parseRawText(s string) ([]rawNode, rawError) {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil, rawJSON
	}
	return rawMessage(v, 0)
}

// The fields of raw text.
const (
	// rawKeyRawText holds the list of parts of a message.
	rawKeyRawText = "rawtext"
	// rawKeyText is a part's plain text.
	rawKeyText = "text"
	// rawKeySelector is a selector whose finds a part names.
	rawKeySelector = "selector"
	// rawKeyScore is a part that shows a score: rawKeyName's in rawKeyObjective.
	rawKeyScore = "score"
	// rawKeyName is whose score is shown.
	rawKeyName = "name"
	// rawKeyObjective is the objective the score is in.
	rawKeyObjective = "objective"
	// rawKeyTranslate is the key of a line the client shows in its own language.
	rawKeyTranslate = "translate"
	// rawKeyWith are that line's parameters.
	rawKeyWith = "with"
)

// rawMessage reads {"rawtext":[...]}.
func rawMessage(v any, depth int) ([]rawNode, rawError) {
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, rawNoData
	}
	list, found := obj[rawKeyRawText]
	if !found {
		return nil, rawNoData
	}
	items, ok := list.([]any)
	if !ok {
		return nil, rawNotArray
	}
	out := make([]rawNode, 0, len(items))
	for _, it := range items {
		n, err := rawItem(it, depth)
		if err != "" {
			return nil, err
		}
		out = append(out, n)
	}
	return out, ""
}

// rawItem reads one part.
func rawItem(v any, depth int) (rawNode, rawError) {
	obj, ok := v.(map[string]any)
	if !ok {
		return rawNode{}, rawNotObject
	}
	var n rawNode
	if t, found := obj[rawKeyText]; found {
		s, ok := t.(string)
		if !ok {
			return rawNode{}, rawTextType
		}
		n.text = &s
		return n, ""
	}
	if t, found := obj[rawKeySelector]; found {
		s, ok := t.(string)
		if !ok {
			return rawNode{}, rawSelectorType
		}
		n.selector = &s
		return n, ""
	}
	if t, found := obj[rawKeyScore]; found {
		sc, ok := t.(map[string]any)
		if !ok {
			return rawNode{}, rawScoreType
		}
		name, ok := sc[rawKeyName].(string)
		if !ok {
			return rawNode{}, rawScoreName
		}
		objective, ok := sc[rawKeyObjective].(string)
		if !ok {
			return rawNode{}, rawScoreObj
		}
		n.score = &rawScore{name: name, objective: objective}
		return n, ""
	}
	if t, found := obj[rawKeyTranslate]; found {
		s, ok := t.(string)
		if !ok {
			return rawNode{}, rawTranslateType
		}
		n.translate = &s
		w, found := obj[rawKeyWith]
		if !found {
			return n, ""
		}
		n.hasWith = true
		switch with := w.(type) {
		case []any:
			for _, e := range with {
				str, ok := e.(string)
				if !ok {
					return rawNode{}, rawWithType
				}
				n.withList = append(n.withList, str)
			}
		case map[string]any:
			if depth >= maxRawDepth {
				return rawNode{}, rawWithType
			}
			nested, err := rawMessage(with, depth+1)
			if err != "" {
				return rawNode{}, err
			}
			n.withRaw = nested
		default:
			return rawNode{}, rawWithType
		}
	}
	return n, ""
}

// outText is a resolved message as the client is sent it.
type outText struct {
	// Parts are its parts.
	Parts []outPart `json:"rawtext"`
}

// outPart is one resolved part: text, or a translation with its parameters.
type outPart struct {
	// Text is plain text, a selector's names or scores.
	Text *string `json:"text,omitempty"`
	// Translate is a translation key.
	Translate *string `json:"translate,omitempty"`
	// With are the translation's parameters: a list of strings or an outText.
	With any `json:"with,omitempty"`
	// Score is a "*" score part the reader has no score for, sent on as it was written,
	// as BDS does.
	Score *outScore `json:"score,omitempty"`
}

// outScore is a score part sent unresolved.
type outScore struct {
	// Name is whose score: "*".
	Name string `json:"name"`
	// Objective is the objective's name.
	Objective string `json:"objective"`
}

// rawResolver works rawtext out as seen from a command's source.
type rawResolver struct {
	// src is the command's source, which selectors and names are resolved from.
	src command.Source
	// board is the world's scoreboard.
	board *scoreboard.Board
}

// fix works out every part but those with "*" now, as BDS does when the command runs; the
// result is then resolved for each reader with forReader.
func (r rawResolver) fix(in []rawNode) []rawNode {
	out := make([]rawNode, 0, len(in))
	for _, n := range in {
		switch {
		case n.selector != nil && *n.selector != rawStar:
			text := r.selectorNames(*n.selector)
			out = append(out, rawNode{text: &text})
		case n.score != nil && n.score.name != rawStar:
			text := r.scores(*n.score)
			out = append(out, rawNode{text: &text})
		case n.withRaw != nil:
			n.withRaw = r.fix(n.withRaw)
			out = append(out, n)
		default:
			out = append(out, n)
		}
	}
	return out
}

// forReader is a fixed message as one player reads it, as JSON: "*" is the reader's name
// tag in a selector part and its score in a score part, which stays as written when it
// has none, as BDS sends it. A part that comes to nothing is left out.
func (r rawResolver) forReader(in []rawNode, reader *player.Player) string {
	b, err := json.Marshal(r.out(in, reader))
	if err != nil {
		return `{"rawtext":[]}`
	}
	return string(b)
}

// out is the parts as the client is sent them.
func (r rawResolver) out(in []rawNode, reader *player.Player) outText {
	o := outText{Parts: make([]outPart, 0, len(in))}
	text := func(s string) {
		if s != "" {
			o.Parts = append(o.Parts, outPart{Text: &s})
		}
	}
	for _, n := range in {
		switch {
		case n.text != nil:
			if *n.text != "" {
				o.Parts = append(o.Parts, outPart{Text: n.text})
			}
		case n.selector != nil:
			if reader != nil {
				text(reader.NameTag())
			}
		case n.score != nil:
			if v, ok := r.readerScore(reader, n.score.objective); ok {
				text(strconv.Itoa(int(v)))
				continue
			}
			o.Parts = append(o.Parts, outPart{Score: &outScore{Name: n.score.name, Objective: n.score.objective}})
		case n.translate != nil:
			p := outPart{Translate: n.translate}
			switch {
			case n.withRaw != nil:
				p.With = r.out(n.withRaw, reader)
			case n.hasWith:
				p.With = append([]string{}, n.withList...)
			}
			o.Parts = append(o.Parts, p)
		}
	}
	return o
}

// readerScore is the reader's own score in an objective, for a "*" score part; ok is
// false when the reader has no score there (or the objective does not exist).
func (r rawResolver) readerScore(reader *player.Player, objective string) (int32, bool) {
	if reader == nil || r.board == nil {
		return 0, false
	}
	k, ok := player.ScoreKey(reader)
	if !ok {
		return 0, false
	}
	return r.board.Score(objective, k)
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

// scores are the scores of whom a score part names, ", " between them, skipping those
// without one: a selector's finds, or for a plain name no one has, the fake player or
// player of that name on the scoreboard.
func (r rawResolver) scores(s rawScore) string {
	if r.board == nil || !r.board.HasObjective(s.objective) {
		return ""
	}
	sel, ok := command.ParseSelector(s.name)
	if !ok {
		return ""
	}
	var keys []scoreboard.Key
	found := r.src.Targets(sel)
	for _, t := range found {
		if k, ok := player.ScoreKey(t); ok {
			keys = append(keys, k)
		}
	}
	if len(found) == 0 && sel.Kind == "" {
		keys = append(keys, scoreboard.FakeKey(sel.Name))
	}
	var parts []string
	for _, k := range keys {
		if v, ok := r.board.Score(s.objective, k); ok {
			parts = append(parts, strconv.Itoa(int(v)))
		}
	}
	return strings.Join(parts, ", ")
}
