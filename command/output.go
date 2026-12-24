package command

import (
	"fmt"
	"slices"
)

// Message is one line of a command's output: a text or one of the game's translation keys
// with its parameters, shown white for success and red for failure.
type Message struct {
	Success bool
	// Text is the text, or the translation key when Translate is set.
	Text      string
	Translate bool
	Params    []string
	// Always shows a success even with the sendcommandfeedback game rule off, as an answer the
	// command is for (/list).
	Always bool
}

// Output is what a command tells its source. The engine sends it as BDS does.
type Output struct {
	messages  []Message
	successes uint32
}

// Print adds a line of success.
func (o *Output) Print(text string) {
	o.messages = append(o.messages, Message{Success: true, Text: text})
	o.successes++
}

// Printf adds a formatted line of success.
func (o *Output) Printf(format string, args ...any) { o.Print(fmt.Sprintf(format, args...)) }

// Error adds a line of failure.
func (o *Output) Error(text string) {
	o.messages = append(o.messages, Message{Text: text})
}

// Errorf adds a formatted line of failure.
func (o *Output) Errorf(format string, args ...any) { o.Error(fmt.Sprintf(format, args...)) }

// Success adds a line of success in the game's words: a translation key such as
// "commands.give.success" and its parameters, shown in each player's language.
func (o *Output) Success(key string, params ...string) {
	o.messages = append(o.messages, Message{Success: true, Text: key, Translate: true, Params: params})
	o.successes++
}

// Answer is Success for a line that is shown even with the sendcommandfeedback game rule off.
func (o *Output) Answer(key string, params ...string) {
	o.Success(key, params...)
	o.messages[len(o.messages)-1].Always = true
}

// Also adds a further line to an answer, such as the line above a list or the list below one, which
// counts as no success of its own. Text that is no key is shown as it is. It is shown even with the
// sendcommandfeedback game rule off when the line before it is.
func (o *Output) Also(key string, params ...string) {
	always := len(o.messages) > 0 && o.messages[len(o.messages)-1].Always
	o.messages = append(o.messages, Message{Success: true, Text: key, Translate: true, Params: params, Always: always})
}

// Fail adds a line of failure in the game's words.
func (o *Output) Fail(key string, params ...string) {
	o.messages = append(o.messages, Message{Text: key, Translate: true, Params: params})
}

// Succeed counts one success without a line, as BDS's commands that work silently do
// (/tellraw).
func (o *Output) Succeed() { o.successes++ }

// Messages are the lines so far.
func (o *Output) Messages() []Message { return slices.Clone(o.messages) }

// Successes is how many lines of success there were: BDS's success count.
func (o *Output) Successes() uint32 { return o.successes }

// Failed reports whether the output has a failure and no success.
func (o *Output) Failed() bool { return o.successes == 0 && len(o.messages) > 0 }

// Append adds another output's lines and successes to this one, as a command that runs
// other commands, such as /execute run, reports theirs.
func (o *Output) Append(other *Output) {
	if other == nil {
		return
	}
	o.messages = append(o.messages, other.messages...)
	o.successes += other.successes
}
