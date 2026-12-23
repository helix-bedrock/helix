// Package names checks that no string literal of this repo is a name without a name: identifiers,
// keys and file names are typed values or constants (AGENTS.md, "No hard-coded values").
package names

import (
	"testing"

	"github.com/helix-bedrock/helix-data/namecheck"
)

// TestNames fails on every literal beyond those debt.txt allows, one "folder count" line for each
// package. The file may be missing: then none are allowed. Its counts may only go down.
func TestNames(t *testing.T) {
	problems, err := namecheck.Check("../..", "debt.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}
