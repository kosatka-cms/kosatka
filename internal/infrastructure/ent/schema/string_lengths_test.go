package schema

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// TestStringLengthsInCharacters - a string's limit is in characters
// (MaxRuneLen), as the column's is in both databases and as the forms
// tell: ent's MaxLen counts bytes, so a Cyrillic or a Greek text would fit
// only half as long. The core's schemas and the modules'.
func TestStringLengthsInCharacters(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	modules, err := filepath.Glob(filepath.FromSlash("../../../modules/*/ent/schema/*.go"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 || len(modules) == 0 {
		t.Fatalf("%d schemas of the core, %d of the modules", len(files), len(modules))
	}
	maxLen := regexp.MustCompile(`\.\s*MaxLen\(`)
	for _, f := range append(files, modules...) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(f) != "string_lengths_test.go" && maxLen.Match(b) {
			t.Errorf("%s: MaxLen counts bytes - use MaxRuneLen", f)
		}
	}
}
