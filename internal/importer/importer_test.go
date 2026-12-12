package importer

import (
	"errors"
	"testing"
)

func TestDryRunWrites(t *testing.T) {
	imp := &Import{dryRun: true}
	if err := imp.write(); !errors.Is(err, ErrDryRun) {
		t.Errorf("write() in a dry run = %v, want ErrDryRun", err)
	}
	imp = &Import{}
	if err := imp.write(); err != nil || !imp.wrote {
		t.Errorf("write() = %v, wrote %v", err, imp.wrote)
	}
}
