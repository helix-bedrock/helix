package vanilla

// Lines that no text of the vanilla client goes with: it shows the key itself.
const (
	// keyTooManyBlocks refuses an /execute if blocks over too large an area (params: the most
	// blocks it takes, the blocks asked for). BDS writes it so, with the capital L the client's
	// text does not have.
	keyTooManyBlocks = "commands.execute.ifUnlessBLocks.tooManyBlocks"
)

// clientText before a key in a parameter has the client show the key's text in its own language.
const clientText = "%"

// listColour is what the line above a list starts with: green.
const listColour = "§a"

// wordSpace is what stands between two words of a line, and may be in none.
const wordSpace = " "

// fixedWord is a word of a list with one word, or few, named by T.
type fixedWord[T fixedWordKind] string

// fixedWordKind names the list of a fixedWord.
type fixedWordKind interface{ enum() string }

// Type is the list's name in BDS.
func (fixedWord[T]) Type() string { var k T; return k.enum() }
